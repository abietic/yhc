package session

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/internal/mediastore"
	"github.com/abietic/yhc/engine/internal/promptrecord"
	"github.com/abietic/yhc/engine/transcript"
)

func TestP302aBranchAndExportRejectBeforeDestinationMutation(t *testing.T) {
	dir := t.TempDir()
	createP302aSession(t, dir, "source")

	branch, err := BranchSession(BranchOptions{
		SourceSessionID: "source",
		MessageIndex:    1,
		NewSessionID:    "child",
		Dir:             dir,
	})
	if !errors.Is(err, ErrMediaBranchUnsupported) || branch != nil {
		t.Fatalf("BranchSession = %#v, %v", branch, err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "child.jsonl")); !errors.Is(
		statErr,
		os.ErrNotExist,
	) {
		t.Fatalf("branch rejection created child: %v", statErr)
	}

	exported, err := ExportSession(ExportOptions{
		SessionID: "source",
		Dir:       dir,
		Format:    ExportJSON,
	})
	if !errors.Is(err, ErrMediaExportUnsupported) || exported != nil {
		t.Fatalf("ExportSession = %#v, %v", exported, err)
	}
}

func TestP302aDeleteRemovesTranscriptBeforeValidatedMedia(t *testing.T) {
	dir := t.TempDir()
	transcriptPath := createP302aSession(t, dir, "delete-rich")
	result, err := DeleteSession(DeleteOptions{
		SessionID: "delete-rich",
		Dir:       dir,
	})
	if err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if !result.TranscriptRemoved || !result.MediaRemoved {
		t.Fatalf("DeleteResult = %#v", result)
	}
	for _, path := range []string{
		transcriptPath,
		transcriptPath + mediaSidecarSuffix,
	} {
		if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("deleted path remains %s: %v", filepath.Base(path), statErr)
		}
	}
}

func TestP302aDeleteMediaPreflightRejectsWithoutMutation(t *testing.T) {
	t.Run("unexpected entry", func(t *testing.T) {
		dir := t.TempDir()
		transcriptPath := createP302aSession(t, dir, "unexpected")
		unexpected := filepath.Join(
			transcriptPath+mediaSidecarSuffix,
			"private.txt",
		)
		if err := os.WriteFile(unexpected, []byte("private"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := DeleteSession(DeleteOptions{
			SessionID: "unexpected",
			Dir:       dir,
		}); err == nil {
			t.Fatal("DeleteSession accepted unexpected media entry")
		}
		assertP302aDeletePathExists(t, transcriptPath)
		assertP302aDeletePathExists(t, unexpected)
	})

	t.Run("symlinked blob", func(t *testing.T) {
		dir := t.TempDir()
		transcriptPath := createP302aSession(t, dir, "symlink")
		blob := findP302aBlob(t, transcriptPath+mediaSidecarSuffix)
		outside := filepath.Join(t.TempDir(), "outside")
		if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(blob); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, blob); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if _, err := DeleteSession(DeleteOptions{
			SessionID: "symlink",
			Dir:       dir,
		}); err == nil {
			t.Fatal("DeleteSession accepted symlinked blob")
		}
		assertP302aDeletePathExists(t, transcriptPath)
		data, err := os.ReadFile(outside)
		if err != nil || string(data) != "outside" {
			t.Fatalf("outside target changed: %q, %v", data, err)
		}
	})

	t.Run("root replacement race", func(t *testing.T) {
		dir := t.TempDir()
		transcriptPath := createP302aSession(t, dir, "replace")
		mediaRoot := transcriptPath + mediaSidecarSuffix
		owned := mediaRoot + ".owned"
		outside := t.TempDir()
		_, err := DeleteSession(DeleteOptions{
			SessionID: "replace",
			Dir:       dir,
			beforeMutation: func() {
				if renameErr := os.Rename(mediaRoot, owned); renameErr != nil {
					t.Fatalf("rename media root: %v", renameErr)
				}
				if linkErr := os.Symlink(outside, mediaRoot); linkErr != nil {
					t.Fatalf("replace media root: %v", linkErr)
				}
			},
		})
		if err == nil {
			t.Fatal("DeleteSession accepted media root replacement")
		}
		assertP302aDeletePathExists(t, transcriptPath)
		entries, readErr := os.ReadDir(outside)
		if readErr != nil || len(entries) != 0 {
			t.Fatalf("replacement mutated outside: %v, %v", entries, readErr)
		}
	})
}

func createP302aSession(
	t *testing.T,
	dir string,
	sessionID string,
) string {
	t.Helper()
	recorder := transcript.NewRecorder(sessionID, dir)
	transcriptPath := recorder.Path()
	data := p302aSessionPNG(t)
	store := mediastore.New(transcriptPath + mediaSidecarSuffix)
	ref, err := store.Put(context.Background(), data, mediastore.Metadata{
		MIMEType: "image/png",
		Width:    12,
		Height:   12,
		Kind:     "prompt_image",
	})
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	record := promptrecord.Record{
		Version: promptrecord.Version1,
		TurnID:  "turn-" + sessionID,
		Parts: []promptrecord.Part{{
			Kind: promptrecord.PartImage,
			Image: &promptrecord.ImagePart{
				Ref:    ref,
				Detail: "auto",
			},
		}},
	}
	message, err := record.Materialize(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	if err := recorder.RecordUserPrompt(record, message); err != nil {
		t.Fatal(err)
	}
	if err := recorder.RecordMessages([]*schema.Message{{
		Role:    schema.Assistant,
		Content: "answer",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Close(); err != nil {
		t.Fatal(err)
	}
	return transcriptPath
}

func p302aSessionPNG(t *testing.T) []byte {
	t.Helper()
	source := image.NewRGBA(image.Rect(0, 0, 12, 12))
	for y := range 12 {
		for x := range 12 {
			source.SetRGBA(x, y, color.RGBA{
				R: uint8(x * 17),
				G: uint8(y * 19),
				B: uint8((x + y) * 9),
				A: 0xff,
			})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, source); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

func findP302aBlob(t *testing.T, root string) string {
	t.Helper()
	var blob string
	err := filepath.WalkDir(root, func(
		path string,
		entry os.DirEntry,
		walkErr error,
	) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() &&
			entry.Name() != "manifest.json" &&
			entry.Name()[0] != '.' {
			blob = path
		}
		return nil
	})
	if err != nil || blob == "" {
		t.Fatalf("find blob: path=%q err=%v", blob, err)
	}
	return blob
}

func assertP302aDeletePathExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("expected path %s: %v", filepath.Base(path), err)
	}
}
