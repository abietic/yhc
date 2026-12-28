package transcript

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestTranscriptLineLimitIncludesDelimiter(t *testing.T) {
	entry := recordEntry{Kind: "metadata", MetaKey: "note", MetaValue: "x"}
	if err := ensureTranscriptEntryIdentity(&entry); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	entry.MetaValue += strings.Repeat("x", maxTranscriptLine-len(raw)-1)
	var line bytes.Buffer
	if err := encodeNewTranscriptEntry(&line, entry); err != nil {
		t.Fatal(err)
	}
	if line.Len() != maxTranscriptLine {
		t.Fatalf("encoded length %d", line.Len())
	}
	r := NewRecorder("exact", t.TempDir())
	if err := os.WriteFile(r.Path(), line.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := r.LoadFull()
	if err != nil || len(loaded.Metadata) != 1 || loaded.Metadata[0].Value != entry.MetaValue {
		t.Fatalf("exact limit did not round trip: %v", err)
	}
	entry.MetaValue += "x"
	if err := encodeNewTranscriptEntry(&line, entry); !errors.Is(err, ErrRecordTooLarge) || line.Len() != maxTranscriptLine {
		t.Fatalf("published oversized record: %v", err)
	}
}

func TestOversizedRecordPreservesPublishedTranscript(t *testing.T) {
	// An escaped field is larger on disk than its source bytes.
	text := strings.Repeat("&", 1500000)
	messages := []*schema.Message{schema.UserMessage(text)}
	for _, tc := range []struct {
		name  string
		write func(*Recorder, TranscriptRevision) error
	}{
		{"append", func(r *Recorder, _ TranscriptRevision) error { return r.RecordMessages(messages) }},
		{"metadata", func(r *Recorder, rev TranscriptRevision) error {
			return r.CommitMetadataAtRevision(rev, &MetadataEntry{Key: "note", Value: text})
		}},
		{"compact", func(r *Recorder, _ TranscriptRevision) error {
			return r.RecordLifecycleBoundary(LifecycleCompact, messages, nil, nil)
		}},
		{"replace", func(r *Recorder, _ TranscriptRevision) error { return r.Replace(messages) }},
		{"atomic", func(r *Recorder, _ TranscriptRevision) error { return r.AtomicReplace(messages) }},
		{"branch", func(r *Recorder, _ TranscriptRevision) error {
			_, err := r.BranchProjectionWithState("fork", []BranchMessage{{Message: messages[0]}}, BranchState{})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := NewSyncRecorder("saved", t.TempDir())
			defer r.Close()
			if err := r.RecordMessages([]*schema.Message{schema.UserMessage("saved")}); err != nil {
				t.Fatal(err)
			}
			before, err := r.LoadFull()
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.write(r, before.Revision); !errors.Is(err, ErrRecordTooLarge) || IsDurabilityUncertain(err) {
				t.Fatalf("oversized record: %v", err)
			}
			after, err := r.LoadFull()
			if err != nil || before.Revision != after.Revision || r.partialLineRepairPending {
				t.Fatalf("changed source or requested a repair: %v", err)
			}
			if _, err := NewRecorder("fork", r.Dir).Stat(); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected branch: %v", err)
			}
			if err := r.RecordMetadata("note", "ok"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
