// Package nativeuse serves MCP and floating-preview requests for one approved Swift target.
package nativeuse

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	maxModelQueue    = 8
	maxTextBytes     = 4096
	maxDocumentBytes = 64 * 1024
	maxElements      = 128
	maxFrameBytes    = 1024 * 1024
)

var ErrHelperRejected = errors.New("native helper rejected request")

type helperRejectedError struct{ code string }

func (e helperRejectedError) Error() string { return "native helper rejected request" }
func (e helperRejectedError) Unwrap() error { return ErrHelperRejected }

func helperCode(err error) string {
	var rejected helperRejectedError
	if errors.As(err, &rejected) {
		return rejected.code
	}
	return ""
}

// helperCall is injected by the Desktop host.  dispatched is called exactly
// when its request has been accepted for writing to the helper stdin.
type helperCall func(context.Context, string, map[string]any, func()) (map[string]any, error)

type session struct {
	mu         sync.Mutex
	kind       string
	call       helperCall
	id         string
	state      string
	epoch      int64
	closed     bool
	queued     int
	tail       chan struct{}
	claim      *claim
	observe    *observation
	preview    bool
	lastAppend time.Time
}

type claim struct {
	public, helperRevision string
	epoch                  int64
}

type observation struct {
	public, helperRevision string
	allowed                map[string]map[string]bool
}

func newSession(kind string, call helperCall) *session {
	return &session{kind: kind, call: call, id: uuid.NewString(), state: "active", tail: closedChannel()}
}

func closedChannel() chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

func (s *session) statusLocked() (map[string]any, error) {
	if s.closed {
		return nil, unavailable(s.kind)
	}
	return map[string]any{"kind": s.kind, "state": s.state, "session": s.id, "epoch": s.epoch}, nil
}

func (s *session) validLocked(binding map[string]any) bool {
	if binding == nil || s.closed {
		return false
	}
	id, idOK := binding["session"].(string)
	epoch, epochOK := integer(binding["epoch"])
	return idOK && epochOK && id == s.id && epoch == s.epoch
}

func (s *session) close() {
	s.mu.Lock()
	s.closed = true
	s.claim = nil
	s.observe = nil
	s.mu.Unlock()
}

func (s *session) enqueue(ctx context.Context, operation func(int64) (map[string]any, error)) (map[string]any, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, unavailable(s.kind)
	}
	if s.kind == "textedit" && s.state != "active" {
		s.mu.Unlock()
		return nil, paused()
	}
	if s.queued >= maxModelQueue {
		s.mu.Unlock()
		return nil, stale(s.kind)
	}
	previous := s.tail
	done := make(chan struct{})
	s.tail = done
	s.queued++
	epoch := s.epoch
	s.mu.Unlock()

	defer func() {
		close(done)
		s.mu.Lock()
		s.queued--
		s.mu.Unlock()
	}()
	// A cancelled waiter must not release successors before its predecessor settles.
	<-previous
	if err := ctx.Err(); err != nil {
		return nil, cancelled(s.kind)
	}
	s.mu.Lock()
	valid := !s.closed && (s.kind != "textedit" || (s.state == "active" && s.epoch == epoch))
	s.mu.Unlock()
	if !valid {
		return nil, stale(s.kind)
	}
	return operation(epoch)
}

func (s *session) tool(ctx context.Context, name string, args map[string]any) (map[string]any, error) {
	if args == nil {
		args = map[string]any{}
	}
	if s.kind == "computer" {
		switch name {
		case "observe":
			if len(args) != 0 {
				return nil, unavailable(s.kind)
			}
			return s.computerObserve(ctx)
		case "press", "type_text", "scroll", "press_key":
			return s.computerAct(ctx, name, args)
		case "screenshot":
			if len(args) != 0 {
				return nil, unavailable(s.kind)
			}
			return s.computerScreenshot(ctx)
		default:
			return nil, unavailable(s.kind)
		}
	}
	switch name {
	case "observe_document":
		if len(args) != 0 {
			return nil, unavailable(s.kind)
		}
		return s.textObserve(ctx)
	case "append_text":
		return s.textAppend(ctx, args)
	default:
		return nil, unavailable(s.kind)
	}
}

func (s *session) control(ctx context.Context, action string, binding map[string]any) (map[string]any, error) {
	s.mu.Lock()
	if action == "status" {
		result, err := s.statusLocked()
		s.mu.Unlock()
		return result, err
	}
	if !s.validLocked(binding) {
		s.mu.Unlock()
		return nil, stale(s.kind)
	}
	if action == "preview" {
		if s.preview || (s.kind == "textedit" && s.state != "active" && s.state != "paused") {
			s.mu.Unlock()
			return nil, stale(s.kind)
		}
		s.preview = true
		epoch := s.epoch
		s.mu.Unlock()
		defer func() { s.mu.Lock(); s.preview = false; s.mu.Unlock() }()
		return s.previewFrame(ctx, epoch)
	}
	if s.kind != "textedit" {
		s.mu.Unlock()
		return nil, stale(s.kind)
	}
	switch action {
	case "pause":
		if s.state != "active" {
			s.mu.Unlock()
			return nil, stale(s.kind)
		}
		s.state = "pausing"
		s.epoch++
		s.claim = nil
		wait := s.tail
		s.mu.Unlock()
		// Complete the transition even if the caller leaves during a dispatched write.
		<-wait
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed {
			return nil, unavailable(s.kind)
		}
		s.state = "paused"
		return s.statusLocked()
	case "resume":
		if s.state != "paused" {
			s.mu.Unlock()
			return nil, stale(s.kind)
		}
		s.epoch++
		s.claim = nil
		s.state = "active"
		result, err := s.statusLocked()
		s.mu.Unlock()
		return result, err
	default:
		s.mu.Unlock()
		return nil, stale(s.kind)
	}
}

func (s *session) computerObserve(ctx context.Context) (map[string]any, error) {
	return s.enqueue(ctx, func(_ int64) (map[string]any, error) {
		s.mu.Lock()
		s.observe = nil
		s.mu.Unlock()
		value, err := s.call(ctx, "observe", nil, nil)
		if err != nil {
			return nil, s.callError(err, false)
		}
		revision, elements, allowed, ok := validComputerObservation(value)
		if !ok || ctx.Err() != nil {
			return nil, stale(s.kind)
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return nil, stale(s.kind)
		}
		public := uuid.NewString()
		s.observe = &observation{public: public, helperRevision: revision, allowed: allowed}
		s.mu.Unlock()
		result := map[string]any{"revision": public, "elements": elements}
		if receipt := stringValue(value["readbackReceipt"]); validRevision(receipt) {
			result["readbackReceipt"] = receipt
		}
		return result, nil
	})
}

func (s *session) computerAct(ctx context.Context, action string, args map[string]any) (map[string]any, error) {
	return s.enqueue(ctx, func(_ int64) (map[string]any, error) {
		s.mu.Lock()
		observed := s.observe
		if observed == nil || observed.public != stringValue(args["revision"]) {
			s.mu.Unlock()
			return nil, stale(s.kind)
		}
		ref := stringValue(args["ref"])
		verb := action
		if action == "scroll" {
			verb += ":" + stringValue(args["direction"])
		}
		if action == "press_key" {
			verb += ":" + stringValue(args["key"])
		}
		if ref == "" || !observed.allowed[ref][verb] || !validActionArgs(action, args) {
			s.mu.Unlock()
			return nil, stale(s.kind)
		}
		s.observe = nil
		s.mu.Unlock()
		fields := map[string]any{"revision": observed.helperRevision, "ref": ref}
		for _, key := range []string{"text", "direction", "key"} {
			if value, exists := args[key]; exists {
				fields[key] = value
			}
		}
		dispatched := false
		value, err := s.call(ctx, action, fields, func() { dispatched = true })
		if err != nil {
			return nil, s.callError(err, dispatched)
		}
		if performed, ok := value["performed"].(bool); !ok || !performed || ctx.Err() != nil {
			return nil, unknown(s.kind)
		}
		s.mu.Lock()
		closed := s.closed
		s.mu.Unlock()
		if closed {
			return nil, unknown(s.kind)
		}
		result := map[string]any{"performed": true}
		if action == "type_text" {
			if receipt := stringValue(value["writeReceipt"]); validRevision(receipt) {
				result["writeReceipt"] = receipt
			}
		}
		return result, nil
	})
}

func (s *session) computerScreenshot(ctx context.Context) (map[string]any, error) {
	return s.enqueue(ctx, func(_ int64) (map[string]any, error) {
		s.mu.Lock()
		status, err := s.statusLocked()
		s.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return s.previewFrameWithStatus(ctx, int64Value(status["epoch"]), status, true)
	})
}

func (s *session) textObserve(ctx context.Context) (map[string]any, error) {
	return s.enqueue(ctx, func(epoch int64) (map[string]any, error) {
		value, err := s.call(ctx, "observe", nil, nil)
		if err != nil {
			return nil, s.callError(err, false)
		}
		text, textOK := value["text"].(string)
		revision, revisionOK := value["revision"].(string)
		if !textOK || len([]byte(text)) > maxDocumentBytes || !digest(revision) || !revisionOK || ctx.Err() != nil {
			return nil, stale(s.kind)
		}
		s.mu.Lock()
		if s.closed || s.state != "active" || s.epoch != epoch {
			s.mu.Unlock()
			return nil, stale(s.kind)
		}
		public := uuid.NewString()
		s.claim = &claim{public: public, helperRevision: revision, epoch: epoch}
		s.mu.Unlock()
		return map[string]any{"text": text, "revision": public}, nil
	})
}

func (s *session) textAppend(ctx context.Context, args map[string]any) (map[string]any, error) {
	return s.enqueue(ctx, func(epoch int64) (map[string]any, error) {
		revision := stringValue(args["revision"])
		content := stringValue(args["text"])
		s.mu.Lock()
		claimed := s.claim
		if !safeText(content) || claimed == nil || claimed.public != revision || claimed.epoch != epoch {
			s.mu.Unlock()
			return nil, stale(s.kind)
		}
		s.claim = nil
		s.mu.Unlock()
		dispatched := false
		value, err := s.call(ctx, "append", map[string]any{"revision": claimed.helperRevision, "text": content}, func() { dispatched = true })
		if err != nil {
			return nil, s.callError(err, dispatched)
		}
		revisionAfter, ok := value["revision"].(string)
		if ctx.Err() != nil || !ok || !digest(revisionAfter) {
			return nil, unknown(s.kind)
		}
		s.mu.Lock()
		closed := s.closed
		s.lastAppend = time.Now()
		s.mu.Unlock()
		if closed {
			return nil, unknown(s.kind)
		}
		return map[string]any{"appended": true}, nil
	})
}

func (s *session) previewFrame(ctx context.Context, epoch int64) (map[string]any, error) {
	s.mu.Lock()
	status, err := s.statusLocked()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return s.previewFrameWithStatus(ctx, epoch, status, false)
}

func (s *session) previewFrameWithStatus(ctx context.Context, epoch int64, status map[string]any, imageOnly bool) (map[string]any, error) {
	value, err := s.call(ctx, "frame", nil, nil)
	if err != nil {
		return nil, s.callError(err, false)
	}
	width, widthOK := integer(value["width"])
	height, heightOK := integer(value["height"])
	jpeg, jpegOK := value["jpeg"].(string)
	limitWidth, limitHeight := int64(1024), int64(768)
	if s.kind == "computer" {
		limitWidth, limitHeight = 2048, 1536
	}
	if !widthOK || !heightOK || width < 1 || height < 1 || width > limitWidth || height > limitHeight || !jpegOK || !validJPEG(jpeg) || ctx.Err() != nil {
		return nil, stale(s.kind)
	}
	s.mu.Lock()
	valid := !s.closed && s.epoch == epoch && (s.kind == "computer" || s.state == "active" || s.state == "paused")
	if s.kind == "textedit" {
		status["lastAction"] = nil
		if time.Since(s.lastAppend) < 2*time.Second {
			status["lastAction"] = "append"
		}
	}
	s.mu.Unlock()
	if !valid {
		return nil, stale(s.kind)
	}
	if imageOnly {
		return map[string]any{"width": width, "height": height, "jpeg": jpeg}, nil
	}
	status["document"] = int64(0)
	status["width"] = width
	status["height"] = height
	status["jpeg"] = jpeg
	status["marker"] = nil
	return status, nil
}

func (s *session) callError(err error, dispatched bool) error {
	// ComputerWindow checks these conditions before attempting the AX
	// operation. "unsupported" can also mean that a write was attempted.
	if dispatched {
		if s.kind != "computer" {
			return unknown(s.kind)
		}
		switch helperCode(err) {
		case "stale", "window", "access", "sensitive", "invalid", "screen":
		default:
			return unknown(s.kind)
		}
	}
	if errors.Is(err, ErrHelperRejected) {
		if s.kind == "computer" {
			switch helperCode(err) {
			case "window":
				return publicMessageError("The approved window is unavailable.")
			case "access":
				return publicMessageError("Accessibility permission is unavailable.")
			case "screen":
				return publicMessageError("Screen recording permission is unavailable.")
			case "sensitive":
				return publicMessageError("The approved window contains sensitive input.")
			case "unsupported":
				return publicMessageError("The requested window operation is unsupported.")
			case "invalid":
				return publicMessageError("The window request is invalid.")
			case "stale":
				return stale(s.kind)
			default:
				return unavailable(s.kind)
			}
		}
		return stale(s.kind)
	}
	if errors.Is(err, context.Canceled) {
		return cancelled(s.kind)
	}
	return unavailable(s.kind)
}

func validComputerObservation(value map[string]any) (string, []any, map[string]map[string]bool, bool) {
	revision, revisionOK := value["revision"].(string)
	elements, elementsOK := value["elements"].([]any)
	if !revisionOK || !validRevision(revision) || !elementsOK || len(elements) > maxElements {
		return "", nil, nil, false
	}
	allowed := make(map[string]map[string]bool, len(elements))
	for _, raw := range elements {
		element, ok := raw.(map[string]any)
		if !ok {
			return "", nil, nil, false
		}
		ref := stringValue(element["ref"])
		role := stringValue(element["role"])
		actions, actionsOK := element["actions"].([]any)
		if !validRef(ref) || role == "" || len(role) > 96 || !actionsOK || len(actions) > 16 || allowed[ref] != nil || !optionalSmallText(element, "label") || !optionalSmallText(element, "value") {
			return "", nil, nil, false
		}
		verbs := map[string]bool{}
		for _, rawAction := range actions {
			action, ok := rawAction.(string)
			if !ok || !nativeAction(action) {
				return "", nil, nil, false
			}
			verbs[action] = true
		}
		allowed[ref] = verbs
	}
	return revision, elements, allowed, true
}

func validActionArgs(action string, args map[string]any) bool {
	switch action {
	case "press":
		return len(args) == 2
	case "type_text":
		return len(args) == 3 && safeText(stringValue(args["text"]))
	case "scroll":
		direction := stringValue(args["direction"])
		return len(args) == 3 && (direction == "up" || direction == "down" || direction == "left" || direction == "right")
	case "press_key":
		key := stringValue(args["key"])
		return len(args) == 3 && (key == "Enter" || key == "Escape")
	default:
		return false
	}
}

func nativeAction(value string) bool {
	switch value {
	case "press", "type_text", "scroll:up", "scroll:down", "scroll:left", "scroll:right", "press_key:Enter", "press_key:Escape":
		return true
	default:
		return false
	}
}

func safeText(value string) bool {
	return value != "" && len([]byte(value)) <= maxTextBytes && utf8.ValidString(value)
}

func validRef(value string) bool {
	return len(value) > 0 && len(value) <= 128 && strings.IndexFunc(value, func(r rune) bool {
		return !(r == '.' || r == '_' || r == ':' || r == '-' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	}) < 0
}
func validRevision(value string) bool { return validRef(value) }
func digest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'f' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func optionalSmallText(value map[string]any, key string) bool {
	raw, exists := value[key]
	if !exists {
		return true
	}
	text, ok := raw.(string)
	return ok && safeText(text) && len(text) <= 512
}
func stringValue(value any) string { result, _ := value.(string); return result }
func integer(value any) (int64, bool) {
	switch n := value.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		return int64(n), n == float64(int64(n))
	default:
		return 0, false
	}
}
func int64Value(value any) int64 { result, _ := integer(value); return result }
func validJPEG(value string) bool {
	decoded, err := base64.StdEncoding.DecodeString(value)
	return err == nil && len(decoded) > 0 && len(decoded) <= maxFrameBytes
}

// These sentences are protocol results shown to the model or the user.
type publicMessageError string

func (m publicMessageError) Error() string { return string(m) }

func unavailable(kind string) error {
	if kind == "textedit" {
		return publicMessageError("TextEdit document is unavailable.")
	}
	return publicMessageError("Computer window is unavailable.")
}

func stale(kind string) error {
	if kind == "textedit" {
		return publicMessageError("Observe the document again before writing.")
	}
	return publicMessageError("Observe the window again before acting.")
}

type unknownOutcomeError string

func (e unknownOutcomeError) Error() string { return string(e) }

func unknown(kind string) error {
	if kind == "textedit" {
		return unknownOutcomeError("Append outcome unknown. Observe before another write.")
	}
	return unknownOutcomeError("Action outcome unknown. Observe before another action.")
}
func paused() error { return publicMessageError("Human takeover is active.") }
func cancelled(kind string) error {
	if kind == "textedit" {
		return publicMessageError("Document operation was cancelled.")
	}
	return publicMessageError("Window operation was cancelled.")
}
