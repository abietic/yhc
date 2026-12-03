package engine

import (
	"path/filepath"

	"github.com/abietic/yhc/engine/storage"
)

// sessionResultStorageBinding owns the result-storage identity for one live
// engine session. Constructing ResultStorage is deliberately lazy: no output
// directory is created until a tool result is actually retained.
//
// Callers hold QueryEngine.mu while rebinding, so a turn receives either the
// previous complete storage instance or the newly published one.
type sessionResultStorageBinding struct {
	storage *storage.ResultStorage
}

func (b *sessionResultStorageBinding) bind(transcriptDir, sessionID string) {
	b.storage = storage.NewResultStorage(filepath.Join(transcriptDir, sessionID))
}
