package transcript

import (
	"errors"
	"os"
)

// WriterView reads the last history ID and the most recent value for key
// while the caller holds the writer lease. It does not verify the prefix.
// Recovery and conditional publication must still use the full projection.
func (r *Recorder) WriterView(key string) (head, value string, err error) {
	if r == nil {
		return "", "", nil
	}
	if j, ok := r.journal.(*transactionalJournal); ok {
		err = j.read(func() error {
			head, value, err = j.native.WriterView(key)
			return err
		})
		return head, value, err
	}
	if r.journal == nil {
		if head, value, ok, err := readWriterTail(r.Path(), key); ok || err != nil {
			return head, value, err
		}
	}
	loaded, err := r.LoadRefProjection()
	if err != nil {
		return "", "", err
	}
	for i := len(loaded.Metadata) - 1; i >= 0; i-- {
		if loaded.Metadata[i].Key == key {
			return loaded.HistoryHead(), loaded.Metadata[i].Value, nil
		}
	}
	return loaded.HistoryHead(), "", nil
}

// Use the same record and prompt decoders as a full read. Large or legacy
// entries, or a tail that cannot be interpreted, use the normal loader.
func readWriterTail(path, key string) (string, string, bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", "", true, nil
	}
	if err != nil {
		return "", "", false, err
	}
	defer f.Close() //nolint:errcheck
	info, err := f.Stat()
	if err != nil {
		return "", "", false, err
	}
	if !info.Mode().IsRegular() {
		return "", "", false, ErrTranscriptRevisionChanged
	}
	var head, value string
	found := false
	budget := defaultMessagePageBytes
	for end := info.Size(); end > 0 && (head == "" || !found); {
		line, start, _, n, complete, err := readTranscriptLineBefore(f, end, budget)
		if err != nil || !complete {
			return "", "", false, err
		}
		end, budget = start, budget-n
		record, err := decodeMessagePageRecord(line)
		if err != nil || record.EntryID == nil || !isPersistedEntryIdentity(*record.EntryID) || projectPromptRecord(&record) != nil {
			return "", "", false, nil
		}
		if !found && record.Kind == "metadata" && record.MetaKey == key {
			value, found = record.MetaValue, true
		}
		if head == "" && (record.Message != nil || isLifecycleBoundaryKind(LifecycleBoundaryKind(record.Kind))) {
			head = record.EntryID.ID
		}
	}
	return head, value, true, nil
}
