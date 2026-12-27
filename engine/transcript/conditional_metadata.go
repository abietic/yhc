package transcript

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/abietic/yhc/engine/internal/filelease"
)

// CommitMetadataAtRevision appends and confirms one entry only if the exact
// projection is still current. A nil entry retries the durability barrier
// without appending a second copy. Journals must opt into this atomic operation.
func (r *Recorder) CommitMetadataAtRevision(expected TranscriptRevision, entry *MetadataEntry) error {
	if r == nil || expected == "" || entry != nil && entry.Key == "" {
		return ErrTranscriptRevisionChanged
	}
	if r.journal != nil {
		journal, ok := r.journal.(interface {
			CommitMetadataAtRevision(TranscriptRevision, *MetadataEntry) error
		})
		if !ok {
			return fmt.Errorf("conditional journal metadata: %w", errors.ErrUnsupported)
		}
		return journal.CommitMetadataAtRevision(expected, entry)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	// Never recreate a missing transcript or repair its tail to make a
	// previously read revision match.
	if r.partialLineRepairPending || r.Path() == "" {
		return ErrTranscriptRevisionChanged
	}
	if r.file == nil {
		file, err := os.OpenFile(r.Path(), os.O_APPEND|os.O_WRONLY, 0)
		if errors.Is(err, os.ErrNotExist) {
			return ErrTranscriptRevisionChanged
		}
		if err != nil {
			return err
		}
		r.file = file
	}
	if entry == nil {
		release, err := r.lockAppendLocked(expected)
		if err != nil {
			return err
		}
		defer release()
		return r.confirmConditionalWriteLocked()
	}
	return r.encodeEntryAtRevisionLocked(recordEntry{
		Timestamp: time.Now().UTC(), Kind: "metadata", MetaKey: entry.Key, MetaValue: entry.Value,
	}, "commit transcript metadata", expected)
}

// Ordinary writers share the lease. Only a conditional commit needs the
// entire interval from fingerprint verification through sync to itself.
func (r *Recorder) lockAppendLocked(expected TranscriptRevision) (func(), error) {
	unlock, err := filelease.TryAppend(r.file, expected != "")
	if err != nil {
		return nil, err
	}
	gate, err := filelease.TryTranscript(r.Path(), false)
	if err != nil {
		unlock()
		return nil, err
	}
	release := func() {
		unlock()
		gate.Close()
	}
	if expected != "" {
		if err := verifyAppendRevision(r.file, expected); err != nil {
			release()
			return nil, err
		}
	} else if err := verifyPublishedFile(r.file); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func verifyAppendRevision(writer *os.File, expected TranscriptRevision) error {
	reader, err := os.Open(writer.Name())
	if errors.Is(err, os.ErrNotExist) {
		return ErrTranscriptRevisionChanged
	}
	if err != nil {
		return err
	}
	defer reader.Close() //nolint:errcheck
	target, err := writer.Stat()
	if err != nil {
		return err
	}
	current, err := reader.Stat()
	if err != nil {
		return err
	}
	if !current.Mode().IsRegular() || !os.SameFile(target, current) {
		return ErrTranscriptRevisionChanged
	}
	return verifyTranscriptRevision(reader, current, expected)
}

func verifyTranscriptRevision(reader *os.File, current os.FileInfo, expected TranscriptRevision) error {
	// Scanner accepts a final JSON object with no line ending. Appending
	// another record would silently turn both objects into one corrupt line.
	if size := current.Size(); size > 0 {
		var last [1]byte
		if _, err := reader.ReadAt(last[:], size-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			return ErrTranscriptRevisionChanged
		}
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, reader); err != nil {
		return err
	}
	if TranscriptRevision(fmt.Sprintf("sha256:%x", hash.Sum(nil))) != expected {
		return ErrTranscriptRevisionChanged
	}
	return nil
}

// Atomic rewrites publish by rename. Syncing a detached file can succeed
// even though its new entry isn't part of the published transcript.
func (r *Recorder) confirmConditionalWriteLocked() error {
	if err := r.syncAndConfirmOpenFileLocked(); err != nil {
		return err
	}
	if err := verifyPublishedFile(r.file); err != nil {
		_ = r.closeFileLocked()
		return err
	}
	return nil
}

func verifyPublishedFile(file *os.File) error {
	opened, err := file.Stat()
	if err != nil {
		return err
	}
	published, err := os.Stat(file.Name())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if published == nil || !os.SameFile(opened, published) {
		return ErrTranscriptRevisionChanged
	}
	return nil
}
