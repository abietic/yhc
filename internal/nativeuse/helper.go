package nativeuse

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

var (
	ErrHelperRejected = errors.New("native helper rejected request")
	errUnavailable    = errors.New("native helper unavailable")
)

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

// Only one request may reach the helper at a time, including preview reads.
// A dispatched write must settle before a new observation or human takeover.
type swiftHelper struct {
	cmd        *exec.Cmd
	input      io.WriteCloser
	mu         sync.Mutex
	awaiting   chan swiftReply
	slot       chan struct{}
	exited     chan struct{}
	abort      context.CancelFunc
	id         uint64
	maxRequest int
}

func startHelper(ctx context.Context, path, flag, target string, abort context.CancelFunc) (*swiftHelper, error) {
	cmd := exec.CommandContext(ctx, path, flag, target)
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, errUnavailable
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, errUnavailable
	}
	h := &swiftHelper{cmd: cmd, input: input, slot: make(chan struct{}, 1), exited: make(chan struct{}), abort: abort, maxRequest: 4096*6 + 512}
	if flag == "--window" {
		h.maxRequest += 512
	}

	if err := cmd.Start(); err != nil {
		input.Close()
		output.Close()
		return nil, errUnavailable
	}
	go h.readReplies(output)
	go func() { _ = cmd.Wait(); close(h.exited); abort() }()
	return h, nil
}

type swiftReply struct {
	ID    uint64         `json:"id"`
	OK    *bool          `json:"ok"`
	Value map[string]any `json:"value"`
	Code  string         `json:"code"`
}

func (h *swiftHelper) fail() {
	h.abort()
	_ = h.cmd.Process.Kill()
}

func (h *swiftHelper) readReplies(output io.Reader) {
	scanner := bufio.NewScanner(output)
	scanner.Buffer(make([]byte, 8192), 2<<20)
	for scanner.Scan() {
		var reply swiftReply
		if json.Unmarshal(scanner.Bytes(), &reply) != nil || reply.OK == nil {
			break
		}
		h.mu.Lock()
		waiting := h.awaiting
		if waiting == nil || reply.ID != h.id {
			h.mu.Unlock()
			break
		}
		h.awaiting = nil
		waiting <- reply
		h.mu.Unlock()
	}
	h.fail()
}

func (h *swiftHelper) call(ctx context.Context, action string, fields map[string]any, dispatched func()) (map[string]any, error) {
	select {
	case h.slot <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-h.exited:
		return nil, errUnavailable
	}
	defer func() { <-h.slot }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	h.mu.Lock()
	id := h.id + 1
	h.mu.Unlock()
	payload := make(map[string]any, len(fields)+2)
	for k, v := range fields {
		payload[k] = v
	}
	payload["id"], payload["action"] = id, action
	line, err := json.Marshal(payload)
	if err != nil || len(line) > h.maxRequest {
		return nil, ErrHelperRejected
	}
	done := make(chan swiftReply, 1)
	h.mu.Lock()
	h.id, h.awaiting = id, done
	h.mu.Unlock()
	if dispatched != nil {
		dispatched()
	}
	// A stalled child may block a pipe write too. Termination releases the writer.
	go func() {
		if _, err := h.input.Write(append(line, '\n')); err != nil {
			h.fail()
		}
	}()
	// Once dispatched a cancellation cannot retract a write. Wait for its outcome
	// or close the entire transport before admitting another observation.
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case reply := <-done:
		if !*reply.OK {
			return nil, helperRejectedError{code: reply.Code}
		}
		return reply.Value, nil
	case <-timer.C:
		h.fail()
	case <-h.exited:
	}
	return nil, errUnavailable
}

func (h *swiftHelper) stop() {
	_ = h.input.Close()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-h.exited:
		return
	case <-timer.C:
	}
	_ = h.cmd.Process.Signal(syscall.SIGTERM)
	timer.Reset(time.Second)
	select {
	case <-h.exited:
		return
	case <-timer.C:
	}
	_ = h.cmd.Process.Kill()
	<-h.exited
}
