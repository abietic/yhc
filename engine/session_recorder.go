package engine

import (
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

// A lease is local to one operation. The active engine owns its recorder;
// borrowers may flush it, but only the owner can close or hand it off.
type sessionRecorderLease struct {
	recorder *transcript.Recorder
	owned    bool
}

func openSessionRecorder(storage session.Storage, id, dir string) (sessionRecorderLease, error) {
	rec, err := storage.OpenRecorder(id, dir)
	if err != nil {
		return sessionRecorderLease{}, err
	}
	return sessionRecorderLease{recorder: rec.RetainHandle(), owned: true}, nil
}

func (e *QueryEngine) acquireSessionRecorder(id, dir string) (sessionRecorderLease, error) {
	e.mu.Lock()
	profile := e.config.RuntimeProfile
	e.mu.Unlock()
	return openSessionRecorder(profile.StorageProvider(), id, dir)
}

func (l *sessionRecorderLease) transfer() *transcript.Recorder {
	l.owned = false
	return l.recorder
}

// release is used on failure or abandonment. It never closes a borrower.
func (l *sessionRecorderLease) release() error {
	if !l.owned {
		return nil
	}
	return l.transfer().ReleaseHandle(false)
}

func (l *sessionRecorderLease) finish() error {
	if !l.owned {
		return l.recorder.Flush()
	}
	return l.transfer().ReleaseHandle(true)
}

// closeActiveRecorder runs after the checkpoint barrier or after staging abort.
func (e *QueryEngine) closeActiveRecorder(persist bool) {
	e.recorderMu.Lock()
	defer e.recorderMu.Unlock()
	e.mu.Lock()
	rec := e.transcript
	e.mu.Unlock()
	_ = rec.ReleaseHandle(persist)
}
