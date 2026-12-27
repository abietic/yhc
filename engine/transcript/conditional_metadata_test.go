package transcript

import (
	"errors"
	"os"
	"testing"

	"github.com/abietic/yhc/engine/internal/filelease"
)

func TestConditionalMetadataGuardsAppendThroughSync(t *testing.T) {
	writer := NewRecorder("s", t.TempDir())
	other := NewRecorder("s", writer.Dir)
	defer writer.Close()
	defer other.Close()
	if err := writer.RecordMetadata("first", "old"); err != nil {
		t.Fatal(err)
	}
	base, err := writer.LoadRefProjection()
	if err != nil {
		t.Fatal(err)
	}
	writer.beforeEncode = func(string) error { return other.RecordMetadata("interleaved", "new") }
	marker := &MetadataEntry{Key: "settled", Value: "once"}
	if err := writer.CommitMetadataAtRevision(base.Revision, marker); !errors.Is(err, ErrTranscriptRevisionChanged) {
		t.Fatalf("stale snapshot: %v", err)
	}
	writer.beforeEncode = nil
	current, err := writer.LoadRefProjection()
	if err != nil || len(current.Metadata) != 2 || current.Metadata[1].Key != "interleaved" {
		t.Fatalf("lost concurrent write or appended on conflict: %v, %v", current, err)
	}
	var conflict error
	writer.afterSync = func(string) error {
		conflict = other.RecordMetadata("too-early", "rejected")
		return nil
	}
	if err := writer.CommitMetadataAtRevision(current.Revision, marker); err != nil {
		t.Fatal(err)
	}
	writer.afterSync = nil
	if !errors.Is(conflict, filelease.ErrBusy) {
		t.Fatalf("writer bypassed conditional sync: %v", conflict)
	}
	if err := other.RecordMetadata("after", "allowed"); err != nil {
		t.Fatal(err)
	}
	if err := writer.CommitMetadataAtRevision(current.Revision, nil); !errors.Is(err, ErrTranscriptRevisionChanged) {
		t.Fatalf("confirmed a stale revision: %v", err)
	}
	got, err := writer.LoadRefProjection()
	if err != nil || len(got.Metadata) != 4 || got.Metadata[2].Key != marker.Key || got.Metadata[3].Key != "after" {
		t.Fatalf("unexpected projection: %v, %v", got, err)
	}
}

func TestConditionalMetadataNeverCreatesOrRepairsSource(t *testing.T) {
	writer := NewRecorder("s", t.TempDir())
	defer writer.Close()
	marker := &MetadataEntry{Key: "settled", Value: "once"}
	if err := writer.CommitMetadataAtRevision("missing", marker); !errors.Is(err, ErrTranscriptRevisionChanged) {
		t.Fatalf("missing source: %v", err)
	}
	if _, err := os.Stat(writer.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source recreated: %v", err)
	}
	if err := writer.RecordMetadata("first", "old"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	base, err := writer.LoadRefProjection()
	if err != nil {
		t.Fatal(err)
	}
	writer.partialLineRepairPending = true
	if err := writer.CommitMetadataAtRevision(base.Revision, marker); !errors.Is(err, ErrTranscriptRevisionChanged) {
		t.Fatalf("pending repair: %v", err)
	}
	after, err := writer.LoadRefProjection()
	if err != nil || base.Revision != after.Revision || !writer.partialLineRepairPending {
		t.Fatalf("unexpected repair: %v, %v", after, err)
	}
}

func TestConditionalMetadataRewriteLease(t *testing.T) {
	for _, tc := range []struct {
		name    string
		rewrite func(*Recorder) error
	}{
		{"atomic", func(r *Recorder) error { return r.AtomicReplace(nil) }},
		{"checkpoint", func(r *Recorder) error { return r.ReplaceWithReplacements(nil, nil) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := NewRecorder("s", t.TempDir())
			defer r.Close()
			if err := r.RecordMetadata("first", "old"); err != nil {
				t.Fatal(err)
			}
			base, err := r.LoadRefProjection()
			if err != nil {
				t.Fatal(err)
			}
			lock, err := filelease.TryEmpty(r.Path() + filelease.RuntimeInputLockSuffix)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			if err := tc.rewrite(r); !errors.Is(err, filelease.ErrBusy) {
				t.Fatalf("rewrite during recovery: %v", err)
			}
			current, err := r.LoadRefProjection()
			if err != nil || base.Revision != current.Revision {
				t.Fatalf("conflicting rewrite changed the transcript: %v, %v", current, err)
			}
			lock.Close()
			if err := tc.rewrite(r); err != nil {
				t.Fatalf("rewrite after recovery: %v", err)
			}
			if err := tc.rewrite(r); err != nil {
				t.Fatalf("rewrite retained the lease: %v", err)
			}
		})
	}
}

func TestConditionalMetadataRequiresJournalSupport(t *testing.T) {
	// An old implementation of Journal must keep compiling. Falling back to
	// its plain RecordMetadata would reopen the read-to-write window.
	legacy := struct{ Journal }{}
	writer, err := NewRecorderWithJournal("s", t.TempDir(), legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.CommitMetadataAtRevision("r", &MetadataEntry{Key: "k"}); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("journal without a conditional append: %v", err)
	}
}
