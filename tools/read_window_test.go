package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReadLineWindowMatchesSplit(t *testing.T) {
	records := []string{"", "汉字", "\r", "\xff", "tab\t", "👩‍💻", "", ""}
	for n := 1; n <= len(records); n++ {
		text := strings.Join(records[:n], "\n")
		data := []byte(text)
		lines := strings.Split(text, "\n")
		for offset := range lines {
			for end := offset + 1; end <= len(lines); end++ {
				got := readLineWindow(data, len(lines), offset, end-offset)
				if !slices.Equal(got, lines[offset:end]) {
					t.Fatalf("input %q, lines [%d:%d] = %q, want %q", text, offset, end, got, lines[offset:end])
				}
			}
		}
		if string(data) != text {
			t.Fatal("window changed the content used for read verification")
		}
	}
}

func BenchmarkReadTextPage(b *testing.B) {
	for _, width := range []int{10, 100} {
		n := 1_000_000 / width
		path := filepath.Join(b.TempDir(), "source.txt")
		text := strings.Repeat(strings.Repeat("a", width-1)+"\n", n)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			b.Fatal(err)
		}
		for _, offset := range []int{0, n / 2, n - defaultLineLimit} {
			b.Run(fmt.Sprintf("width=%d/offset=%d", width, offset), func(b *testing.B) {
				args, err := json.Marshal(map[string]any{"file_path": path, "offset": offset})
				if err != nil {
					b.Fatal(err)
				}
				input := string(args)
				ctx := WithFileReadGuards(b.Context(), NewFileReadGuards())
				tool := ReadTool()
				b.ReportAllocs()
				for b.Loop() {
					if out, err := tool.ExecuteCtx(ctx, input); err != nil || out == "" {
						b.Fatalf("Read returned %d bytes, error %v", len(out), err)
					}
				}
			})
		}
	}
}
