package transcript

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/internal/filelease"
)

// TurnCommit is the final append following a verified tool batch. Retire
// removes that batch's checkpoint and decision under the caller's input
// lease. It must not reenter this recorder or the storage provider.
type TurnCommit struct {
	Revision   TranscriptRevision
	Settlement MetadataEntry
	Assistant  *schema.Message
	Completed  MetadataEntry
	Retire     func() error
}

// CommitTurn publishes an interrupted settlement before retiring the batch.
// A second publication adds the answer and completed snapshot together.
// A journal must opt in: two independent Record calls cannot implement this.
func (r *Recorder) CommitTurn(turn TurnCommit) error {
	if r == nil || turn.Revision == "" || turn.Settlement.Key == "" || turn.Completed.Key == "" ||
		turn.Assistant == nil || turn.Assistant.Role != schema.Assistant || len(turn.Assistant.ToolCalls) != 0 || turn.Retire == nil {
		return errors.New("invalid transcript turn commit")
	}
	if r.journal != nil {
		journal, ok := r.journal.(interface{ CommitTurn(TurnCommit) error })
		if !ok {
			return fmt.Errorf("conditional journal turn: %w", errors.ErrUnsupported)
		}
		return journal.CommitTurn(turn)
	}
	return r.commitTurn(turn, func(_ bool, apply func() error) error { return apply() })
}

func (j *transactionalJournal) CommitTurn(turn TurnCommit) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.native.commitTurn(turn, func(write bool, apply func() error) error {
		return j.runLocked(context.Background(), write, apply)
	})
}

func (r *Recorder) commitTurn(turn TurnCommit, transact func(bool, func() error) error) error {
	path := r.Path()
	r.mu.Lock()
	releaseWriter, err := r.holdWriterLocked()
	r.mu.Unlock()
	if err != nil {
		return err
	}
	defer releaseWriter()
	gate, err := filelease.TryTranscript(path, true)
	if err != nil {
		return err
	}
	defer gate.Close()

	// Freeze all IDs and private origin bindings before touching the source.
	r.mu.Lock()
	answer := r.recordEntryForMessageLocked(turn.Assistant)
	marker, final, err := r.encodeTurnLocked(turn, &answer)
	r.mu.Unlock()
	if err != nil {
		return err
	}
	revision := turn.Revision
	publish := func(data []byte) error {
		var next TranscriptRevision
		if err := transact(true, func() error {
			r.mu.Lock()
			defer r.mu.Unlock()
			if !gate.ValidFor(path + filelease.TranscriptLockSuffix) {
				return ErrTranscriptRevisionChanged
			}
			var err error
			next, err = r.publishTurnLocked(revision, data)
			return err
		}); err != nil {
			return err
		}
		// A provider can replace the entire local projection on commit.
		// Reopen the authoritative version before retiring or reporting success.
		confirmed := false
		err := transact(false, func() error {
			if err := confirmTurnRevision(path, next, gate); err != nil {
				return err
			}
			confirmed = true
			return nil
		})
		if err == nil && !confirmed {
			err = ErrTranscriptRevisionChanged
		}
		if err != nil {
			return &DurabilityUncertainError{Operation: "confirm turn publication", Err: err}
		}
		revision = next
		return nil
	}
	if err := publish(marker); err != nil {
		return fmt.Errorf("commit interrupted tool batch: %w", err)
	}
	if err := turn.Retire(); err != nil {
		return err
	}
	if err := publish(final); err != nil {
		return fmt.Errorf("commit final answer: %w", err)
	}
	r.mu.Lock()
	r.trackMessageIdentityLocked(answer)
	r.lastHistoryWrite = answer.EntryID.ID
	r.mu.Unlock()
	return nil
}

func confirmTurnRevision(path string, expected TranscriptRevision, gate *filelease.EmptyLock) error {
	if expected == "" || !gate.ValidFor(path+filelease.TranscriptLockSuffix) {
		return ErrTranscriptRevisionChanged
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrTranscriptRevisionChanged
	}
	if err := verifyTranscriptRevision(file, info, expected); err != nil {
		return err
	}
	return verifyPublishedFile(file)
}

func (r *Recorder) encodeTurnLocked(turn TurnCommit, answer *recordEntry) ([]byte, []byte, error) {
	if err := ensureTranscriptEntryIdentity(answer); err != nil {
		return nil, nil, err
	}
	if err := r.attachAssistantOriginsLocked(answer); err != nil {
		return nil, nil, err
	}
	metadata := func(m MetadataEntry) recordEntry {
		return recordEntry{Timestamp: time.Now().UTC(), Kind: "metadata", MetaKey: m.Key, MetaValue: m.Value}
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	endOfMarker := 0
	for i, entry := range []recordEntry{metadata(turn.Settlement), *answer, metadata(turn.Completed)} {
		start := buf.Len()
		if err := encodeNewTranscriptEntry(encoder, entry); err != nil {
			return nil, nil, err
		}
		if buf.Len()-start > maxTranscriptLine {
			return nil, nil, errors.New("turn record exceeds transcript reader limit")
		}
		if i == 0 {
			endOfMarker = buf.Len()
		}
	}
	return buf.Bytes()[:endOfMarker], buf.Bytes()[endOfMarker:], nil
}

// Copy the exact prefix, including legacy fields, private media references,
// entry IDs and usage. A short write must leave the previous version intact.
func (r *Recorder) publishTurnLocked(expected TranscriptRevision, data []byte) (TranscriptRevision, error) {
	if r.partialLineRepairPending {
		return "", ErrTranscriptRevisionChanged
	}
	if r.file != nil {
		if err := verifyPublishedFile(r.file); err != nil {
			return "", err
		}
		if err := r.closeFileLocked(); err != nil {
			return "", err
		}
	}
	path := r.Path()
	src, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer src.Close()
	unlock, err := filelease.TryAppend(src, true)
	if err != nil {
		return "", err
	}
	defer unlock()
	info, err := src.Stat()
	if err != nil {
		return "", err
	}
	var last [1]byte
	if !info.Mode().IsRegular() || info.Size() == 0 || r.writerEndChangedLocked(info.Size()) {
		return "", ErrTranscriptRevisionChanged
	}
	if _, err := src.ReadAt(last[:], info.Size()-1); err != nil || last[0] != '\n' {
		return "", ErrTranscriptRevisionChanged
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return "", err
	}
	published := false
	defer func() {
		if !published {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	hash := sha256.New()
	out := io.MultiWriter(tmp, hash)
	if _, err := io.Copy(out, src); err != nil {
		return "", err
	}
	revision := func() TranscriptRevision { return TranscriptRevision(fmt.Sprintf("sha256:%x", hash.Sum(nil))) }
	if revision() != expected {
		return "", ErrTranscriptRevisionChanged
	}
	if _, err := out.Write(data); err != nil {
		return "", err
	}
	if err := r.syncTranscriptFile(tmp); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	current, err := os.Stat(path)
	if err != nil || !os.SameFile(info, current) || info.Size() != current.Size() {
		return "", ErrTranscriptRevisionChanged
	}
	if runtime.GOOS == "windows" {
		// Windows does not grant FILE_SHARE_DELETE. Keep the stable gate
		// held and fail without unlinking if any other handle blocks rename.
		if err := src.Close(); err != nil {
			return "", err
		}
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	published = true
	if r.writer != nil {
		r.writerEnd = info.Size() + int64(len(data))
	}
	if err := r.syncTranscriptDir(dir); err != nil {
		return "", &DurabilityUncertainError{Operation: "sync turn directory", Err: err}
	}
	r.parentDirSyncPending = false
	if err := r.confirmSyncedPath(); err != nil {
		return "", err
	}
	return revision(), nil
}
