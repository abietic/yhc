package tools

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type lostCloseReceipt struct{ *os.File }

func (w lostCloseReceipt) Close() error {
	return errors.Join(w.File.Close(), io.ErrUnexpectedEOF)
}

func TestToolWriteReceipt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "messages")
	if err := writeToolFile(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := writeToolFile(filepath.Join(path, "blocked"), nil); err == nil || errors.Is(err, ErrToolResultUnknown) {
		t.Fatalf("failed open: %v", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	err = finishToolWrite(lostCloseReceipt{f}, []byte("second"))
	if !errors.Is(err, ErrToolResultUnknown) || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("lost close receipt: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "firstsecond" {
		t.Fatalf("effects=%q err=%v", got, err)
	}
}
