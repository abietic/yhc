package provider

import (
	"crypto/sha256"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/abietic/yhc/engine/internal/providerorigin"
)

// The Responses client can be shared across conversations. Only standalone
// calls without engine dispatch state use its per-client session.
type openCodeGoTransport struct {
	standalone string
}

func newOpenCodeGoHTTPClient() *http.Client {
	return &http.Client{
		Transport: openCodeGoTransport{standalone: uuid.NewString()},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (t openCodeGoTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	id := providerorigin.DispatchSessionID(req.Context())
	if id == "" {
		id = t.standalone
	}
	// Send a stable, header-safe identifier even for user-named sessions.
	digest := sha256.Sum256([]byte("yhc/opencode-go/" + id))
	forward := req.Clone(req.Context())
	forward.Header.Set("User-Agent", "yhc")
	forward.Header.Set("X-Opencode-Session", fmt.Sprintf("ses_%x", digest[:16]))
	return http.DefaultTransport.RoundTrip(forward)
}
