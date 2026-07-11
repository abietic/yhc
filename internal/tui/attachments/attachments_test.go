package attachments

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestIsLargePasteCountsCharactersNotUTF8Bytes(t *testing.T) {
	if IsLargePaste(strings.Repeat("界", PasteThreshold)) {
		t.Fatal("paste at the character threshold was classified as large")
	}
	if !IsLargePaste(strings.Repeat("界", PasteThreshold+1)) {
		t.Fatal("paste over the character threshold was not classified as large")
	}
}

func TestNormalizePastedImagePath(t *testing.T) {
	path := filepath.Join("tmp", "my image.png")
	if got, ok := NormalizePastedImagePath(`"` + path + `"`); !ok || got != path {
		t.Fatalf("quoted path = %q, %v", got, ok)
	}
	if _, ok := NormalizePastedImagePath("notes.txt"); ok {
		t.Fatal("text file was classified as an image path")
	}
}
