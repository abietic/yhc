package session

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	defaultSessionPageSize = 25
	maxSessionPageSize     = 100
	defaultSessionScanCap  = 512
	maxSessionScanCap      = 10_000
	sessionCursorVersion   = 1
)

// SessionScope controls which registered transcript roots participate in a query.
type SessionScope string

const (
	SessionScopeCWD        SessionScope = "cwd"
	SessionScopeRepository SessionScope = "repository"
	SessionScopeAll        SessionScope = "all"
)

// SessionQuery is the bounded, cursor-based session listing contract used by
// interactive pickers. Offset-based ListSessions remains for compatibility.
type SessionQuery struct {
	Scope         SessionScope
	CWD           string
	TranscriptDir string
	CatalogPath   string
	Limit         int
	Cursor        string
	ScanLimit     int
	Filter        ListFilter
	Sort          SortOrder
}

// SessionPage is one bounded query result. Total is intentionally omitted:
// computing an exact filtered total would require eagerly reading every file.
type SessionPage struct {
	Sessions   []SessionInfo
	NextCursor string
	HasMore    bool
	Scanned    int
}

type sessionCursor struct {
	Version     int    `json:"v"`
	Fingerprint string `json:"q"`
	SortValue   int64  `json:"s"`
	SessionID   string `json:"id"`
	Path        string `json:"p"`
}

type sessionCandidate struct {
	root      SessionRoot
	sessionID string
	path      string
	mtimeNano int64
	size      int64
}

// QuerySessions discovers candidates with stat-only IO, then reads head/tail
// metadata incrementally until the page is full or the scan cap is reached.
func QuerySessions(query SessionQuery) (*SessionPage, error) {
	query = normalizeSessionQuery(query)
	roots, err := querySessionRoots(query)
	if err != nil {
		return nil, err
	}
	candidates, err := gatherSessionCandidates(roots, query.Filter)
	if err != nil {
		return nil, err
	}
	sortSessionCandidates(candidates, query.Sort)

	fingerprint := sessionQueryFingerprint(query)
	cursor, err := decodeSessionCursor(query.Cursor, fingerprint)
	if err != nil {
		return nil, err
	}
	start := candidateStart(candidates, cursor, query.Sort)
	page := &SessionPage{Sessions: make([]SessionInfo, 0, query.Limit)}
	seen := make(map[string]struct{}, query.Limit)
	lastScanned := -1
	for index := start; index < len(candidates) && page.Scanned < query.ScanLimit; index++ {
		candidate := candidates[index]
		page.Scanned++
		lastScanned = index
		info, readErr := ReadSessionLite(candidate.path)
		if readErr != nil || info == nil {
			continue
		}
		info.SessionID = candidate.sessionID
		info.LastModified = time.Unix(0, candidate.mtimeNano)
		info.FileSize = candidate.size
		info.TranscriptDir = candidate.root.TranscriptDir
		info.TranscriptPath = candidate.path
		if info.CWD == "" {
			info.CWD = candidate.root.CWD
		}
		if !matchesFilter(info, &query.Filter) {
			continue
		}
		key := info.StableKey()
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		page.Sessions = append(page.Sessions, *info)
		if len(page.Sessions) == query.Limit {
			break
		}
	}
	if lastScanned >= 0 && lastScanned+1 < len(candidates) {
		page.HasMore = true
		page.NextCursor, err = encodeSessionCursor(fingerprint, candidates[lastScanned], query.Sort)
		if err != nil {
			return nil, err
		}
	}
	return page, nil
}

func normalizeSessionQuery(query SessionQuery) SessionQuery {
	switch query.Scope {
	case SessionScopeCWD, SessionScopeRepository, SessionScopeAll:
	default:
		query.Scope = SessionScopeRepository
	}
	if query.Limit <= 0 {
		query.Limit = defaultSessionPageSize
	} else if query.Limit > maxSessionPageSize {
		query.Limit = maxSessionPageSize
	}
	if query.ScanLimit <= 0 {
		query.ScanLimit = defaultSessionScanCap
	} else if query.ScanLimit > maxSessionScanCap {
		query.ScanLimit = maxSessionScanCap
	}
	return query
}

func querySessionRoots(query SessionQuery) ([]SessionRoot, error) {
	cwd, err := canonicalPath(query.CWD)
	if err != nil {
		return nil, err
	}
	transcriptDir := query.TranscriptDir
	if transcriptDir == "" {
		transcriptDir = GetSessionDir(cwd)
	}
	transcriptDir, err = canonicalPath(transcriptDir)
	if err != nil {
		return nil, err
	}
	current := SessionRoot{
		CWD:           cwd,
		TranscriptDir: transcriptDir,
		RepositoryKey: repositoryKey(cwd),
	}
	roots, err := LoadSessionRoots(query.CatalogPath)
	if err != nil {
		return nil, err
	}
	roots = append(roots, current)

	unique := make(map[string]SessionRoot, len(roots))
	for _, root := range roots {
		rootCWD, cwdErr := canonicalPath(root.CWD)
		rootDir, dirErr := canonicalPath(root.TranscriptDir)
		if cwdErr != nil || dirErr != nil || rootDir == "" {
			continue
		}
		root.CWD, root.TranscriptDir = rootCWD, rootDir
		if root.RepositoryKey == "" && query.Scope == SessionScopeRepository {
			root.RepositoryKey = repositoryKey(rootCWD)
		}
		switch query.Scope {
		case SessionScopeCWD:
			if !samePath(root.CWD, current.CWD) {
				continue
			}
		case SessionScopeRepository:
			if current.RepositoryKey == "" {
				if !samePath(root.CWD, current.CWD) {
					continue
				}
			} else if root.RepositoryKey != current.RepositoryKey {
				continue
			}
		case SessionScopeAll:
		}
		unique[root.TranscriptDir] = root
	}
	result := make([]SessionRoot, 0, len(unique))
	for _, root := range unique {
		result = append(result, root)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].TranscriptDir < result[j].TranscriptDir })
	return result, nil
}

func gatherSessionCandidates(roots []SessionRoot, filter ListFilter) ([]sessionCandidate, error) {
	var candidates []sessionCandidate
	for _, root := range roots {
		entries, err := os.ReadDir(root.TranscriptDir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read session dir %s: %w", root.TranscriptDir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasSuffix(name, ".jsonl") {
				continue
			}
			sessionID := strings.TrimSuffix(name, ".jsonl")
			if !isValidSessionFileID(sessionID) {
				continue
			}
			info, infoErr := entry.Info()
			if infoErr != nil || info.Size() == 0 {
				continue
			}
			if !filter.After.IsZero() && info.ModTime().Before(filter.After) {
				continue
			}
			if !filter.Before.IsZero() && info.ModTime().After(filter.Before) {
				continue
			}
			candidates = append(candidates, sessionCandidate{
				root:      root,
				sessionID: sessionID,
				path:      filepath.Join(root.TranscriptDir, name),
				mtimeNano: info.ModTime().UnixNano(),
				size:      info.Size(),
			})
		}
	}
	return candidates, nil
}

func sortSessionCandidates(candidates []sessionCandidate, order SortOrder) {
	sort.Slice(candidates, func(i, j int) bool {
		return sessionCandidateLess(candidates[i], candidates[j], order)
	})
}

func sessionCandidateLess(left, right sessionCandidate, order SortOrder) bool {
	switch order {
	case SortOldestFirst:
		if left.mtimeNano != right.mtimeNano {
			return left.mtimeNano < right.mtimeNano
		}
	case SortMostMessages:
		if left.size != right.size {
			return left.size > right.size
		}
	default:
		if left.mtimeNano != right.mtimeNano {
			return left.mtimeNano > right.mtimeNano
		}
	}
	if left.sessionID != right.sessionID {
		return left.sessionID > right.sessionID
	}
	return left.path < right.path
}

func candidateStart(candidates []sessionCandidate, cursor *sessionCursor, order SortOrder) int {
	if cursor == nil {
		return 0
	}
	for index := range candidates {
		candidate := candidates[index]
		if candidateSortValue(candidate, order) == cursor.SortValue &&
			candidate.sessionID == cursor.SessionID && candidate.path == cursor.Path {
			return index + 1
		}
	}
	// If the anchor disappeared, compare against its stable sort tuple. This
	// keeps moving/deleted files from resetting pagination to the first page.
	anchor := sessionCandidate{sessionID: cursor.SessionID, path: cursor.Path}
	if order == SortMostMessages {
		anchor.size = cursor.SortValue
	} else {
		anchor.mtimeNano = cursor.SortValue
	}
	for index := range candidates {
		if candidateComesAfter(candidates[index], anchor, order) {
			return index
		}
	}
	return len(candidates)
}

func candidateComesAfter(candidate, anchor sessionCandidate, order SortOrder) bool {
	return sessionCandidateLess(anchor, candidate, order)
}

func sessionQueryFingerprint(query SessionQuery) string {
	contextPath, _ := canonicalPath(query.CWD)
	payload := struct {
		Scope   SessionScope `json:"scope"`
		Sort    SortOrder    `json:"sort"`
		Filter  ListFilter   `json:"filter"`
		Context string       `json:"context"`
	}{query.Scope, query.Sort, query.Filter, contextPath}
	data, _ := json.Marshal(payload)
	sum := sha256.Sum256(data)
	return base64.RawURLEncoding.EncodeToString(sum[:12])
}

func encodeSessionCursor(fingerprint string, candidate sessionCandidate, order SortOrder) (string, error) {
	cursor := sessionCursor{
		Version:     sessionCursorVersion,
		Fingerprint: fingerprint,
		SortValue:   candidateSortValue(candidate, order),
		SessionID:   candidate.sessionID,
		Path:        candidate.path,
	}
	data, err := json.Marshal(cursor)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func decodeSessionCursor(value, fingerprint string) (*sessionCursor, error) {
	if value == "" {
		return nil, nil
	}
	data, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("invalid session cursor: %w", err)
	}
	var cursor sessionCursor
	if err := json.Unmarshal(data, &cursor); err != nil {
		return nil, fmt.Errorf("invalid session cursor: %w", err)
	}
	if cursor.Version != sessionCursorVersion || cursor.Fingerprint != fingerprint {
		return nil, errors.New("session cursor does not match the current query")
	}
	return &cursor, nil
}

func candidateSortValue(candidate sessionCandidate, order SortOrder) int64 {
	if order == SortMostMessages {
		return candidate.size
	}
	return candidate.mtimeNano
}
