package appserver

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abietic/yhc/internal/webui"
)

func TestRichAssetsServeEmbeddedBytesUnderWorkbenchPolicy(t *testing.T) {
	s := &Server{webAssets: webui.Assets}
	mux := http.NewServeMux()
	for pathname := range webAssetPaths {
		mux.HandleFunc("GET "+pathname, s.handleWebAsset)
	}
	for _, name := range []string{"blocks.mjs", "math.mjs", "highlight.mjs", "diagram.mjs", "blocks.css", "KaTeX_Main-Regular.woff2", "THIRD-PARTY.md", "missing.js"} {
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/rich/"+name, nil))
		if name == "THIRD-PARTY.md" || name == "missing.js" {
			if res.Code != http.StatusNotFound {
				t.Errorf("%s: %d", name, res.Code)
			}
			continue
		}
		data, err := fs.ReadFile(webui.Assets, "assets/rich/"+name)
		if err != nil || res.Code != http.StatusOK || res.Body.String() != string(data) {
			t.Fatalf("%s embedded asset mismatch: status %d, %v", name, res.Code, err)
		}
		csp := res.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "style-src 'self'") || !strings.Contains(csp, "font-src 'self'") || strings.Contains(csp, "unsafe-") {
			t.Errorf("%s unexpected policy: %s", name, csp)
		}
	}
}
