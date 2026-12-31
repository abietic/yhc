package tools

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"slices"
	"time"
	"unicode/utf8"
)

const maxReadPageSpans = 128

// Text spans use zero-based line and byte positions and exclude their end.
// The end of a complete line is represented as the start of the next line.
type (
	readTextPosition struct{ line, byteOffset int }
	readTextSpan     struct{ start, end readTextPosition }
)

func compareReadTextPositions(a, b readTextPosition) int {
	if a.line != b.line {
		return cmp.Compare(a.line, b.line)
	}
	return cmp.Compare(a.byteOffset, b.byteOffset)
}

type readPageOwner struct{ session, thread, agent string }

func readPageOwnerFromContext(ctx context.Context) readPageOwner {
	if ctx == nil {
		return readPageOwner{}
	}
	return readPageOwner{SessionIDFromCtx(ctx), ThreadIDFromCtx(ctx), AgentIDFromCtx(ctx)}
}

type readPageCoverage struct {
	sha256 string
	owner  readPageOwner
	spans  []readTextSpan
	total  int
}

func canRecordReadPage(ctx context.Context, size int) bool {
	// Use the existing bounded verification path for complete paged reads.
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return false
	}
	return size <= maxReadGuardFileBytes && (BoundFileReadGuards(ctx) != nil || SessionIDFromCtx(ctx) != "")
}

// Record only the text actually delivered in a numbered page, including the
// visible prefix of a shortened line. A page with invalid UTF-8 gets no spans.
func displayedReadPageSpans(offset int, lines []string) []readTextSpan {
	var spans []readTextSpan
	start := readTextPosition{line: offset}
	for i, line := range lines {
		if !utf8.ValidString(line) {
			return nil
		}
		if len(line) > maxCharsPerLine {
			end := readTextPosition{line: offset + i, byteOffset: readLineChunkEnd(line, 0)}
			spans = append(spans, readTextSpan{start, end})
			start = readTextPosition{line: offset + i + 1}
		}
	}
	if end := (readTextPosition{line: offset + len(lines)}); start != end {
		spans = append(spans, readTextSpan{start, end})
	}
	return spans
}

// recordFileReadPage promotes only complete coverage of the same observed bytes
// in the same session. Pending spans stay in this process and guard owner.
func recordFileReadPage(ctx context.Context, path string, data []byte, observed []readTextSpan, total int) bool {
	// strings.Split adds an empty record after the final newline. A page
	// that reaches the last source line already covers that boundary.
	if last := &observed[len(observed)-1]; last.end == (readTextPosition{line: total - 1}) &&
		len(data) > 0 && data[len(data)-1] == '\n' {
		last.end.line = total
	}
	guards := fileReadGuardsFromContext(ctx)
	owner := readPageOwnerFromContext(ctx)
	hash := sha256.Sum256(data)
	digest := hex.EncodeToString(hash[:])
	guards.Lock()
	defer guards.Unlock()

	previous := guards.m[path]
	entry := ReadFileEntry{IsPartial: true, sha256: digest, size: int64(len(data))}
	spans := observed
	if previous != nil {
		if !previous.IsPartial {
			if (previous.sha256 == "" && !guards.restored) ||
				(previous.sha256 == digest && (!previous.paged || previous.pageOwner == owner)) {
				return false
			}
			// Keep the earlier complete observation while collecting the new version.
			entry = *previous
		}
		if pages := previous.pages; pages != nil && pages.sha256 == digest && pages.owner == owner {
			spans = mergeReadPageSpans(slices.Concat(spans, pages.spans))
		}
	}
	entry.Timestamp = time.Now().UnixMilli()
	complete := len(spans) == 1 && spans[0] == (readTextSpan{end: readTextPosition{line: total}})
	if complete {
		entry = ReadFileEntry{Timestamp: entry.Timestamp, sha256: digest, size: int64(len(data)), paged: true, pageOwner: owner}
	} else {
		if len(spans) > maxReadPageSpans {
			spans = observed[:min(len(observed), maxReadPageSpans)]
		}
		entry.pages = &readPageCoverage{sha256: digest, owner: owner, spans: spans, total: total}
	}
	guards.m[path] = &entry
	guards.revision++
	return complete
}

// A rejection hint may use only current pages from the caller's own observation.
func readPageRejectionHint(ctx context.Context, path string) string {
	guards := fileReadGuardsFromContext(ctx)
	guards.RLock()
	entry := guards.m[path]
	if entry == nil || entry.pages == nil || entry.pages.owner != readPageOwnerFromContext(ctx) {
		guards.RUnlock()
		return ""
	}
	pages, root, restored := entry.pages, guards.root, guards.restored
	guards.RUnlock()

	current, err := readCurrentGuardFile(root, path, restored)
	if err != nil || current.SHA256 != pages.sha256 {
		return ""
	}
	start, end := readTextPosition{}, readTextPosition{line: pages.total}
	for _, span := range pages.spans {
		if compareReadTextPositions(start, span.start) < 0 {
			end = span.start
			break
		}
		start = span.end
	}
	if compareReadTextPositions(start, end) >= 0 {
		return ""
	}
	if start.byteOffset != 0 {
		return fmt.Sprintf(". Next unread bytes: use Read with line=%d and byte_offset=%d",
			start.line+1, start.byteOffset)
	}
	endLine := end.line
	if end.byteOffset > 0 {
		endLine++
	}
	endLine = min(endLine, start.line+maxLinesToRead)
	return fmt.Sprintf(". Next unread lines: %d-%d. Use Read with offset=%d and limit=%d",
		start.line+1, endLine, start.line, endLine-start.line)
}

func mergeReadPageSpans(spans []readTextSpan) []readTextSpan {
	slices.SortFunc(spans, func(a, b readTextSpan) int { return compareReadTextPositions(a.start, b.start) })
	merged := spans[:1]
	for _, span := range spans[1:] {
		last := &merged[len(merged)-1]
		if compareReadTextPositions(span.start, last.end) <= 0 {
			if compareReadTextPositions(span.end, last.end) > 0 {
				last.end = span.end
			}
		} else {
			merged = append(merged, span)
		}
	}
	return merged
}
