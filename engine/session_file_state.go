package engine

import "github.com/abietic/yhc/engine/transcript"

// Call before startup publication or under QueryEngine.mu. Bootstrap may seed
// the cache from an embedder or child. Resume and /clear start a fresh history.
func (e *QueryEngine) bindSessionFileState(seed *FileStateCache, loaded *transcript.LoadResult) {
	if seed == nil {
		seed = NewFileStateCache()
	}
	if loaded != nil {
		seed.mergeSnapshots(loaded.FileSnapshots)
	}
	e.fileStateCache = seed
	e.subagentExecutor.bindParentFileState(seed)
}

func (cache *FileStateCache) mergeSnapshots(snapshots []map[string]transcript.FileState) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for _, snapshot := range snapshots {
		for _, file := range snapshot {
			if file.WasRead {
				cache.ReadFiles[file.Path] = true
			}
			if file.WasEdit {
				cache.EditFiles[file.Path] = true
			}
			if file.WasWrite {
				cache.WriteFiles[file.Path] = true
			}
		}
	}
}

func (e *SubAgentExecutor) bindParentFileState(cache *FileStateCache) {
	if e == nil {
		return
	}
	e.projectResourcesMu.Lock()
	defer e.projectResourcesMu.Unlock()
	e.ParentFileState = cache
}

func (e *SubAgentExecutor) cloneParentFileState() *FileStateCache {
	e.projectResourcesMu.RLock()
	cache := e.ParentFileState
	e.projectResourcesMu.RUnlock()
	return cloneFileStateCache(cache)
}

func snapshotFileStateCache(cache *FileStateCache) map[string]transcript.FileState {
	if cache == nil {
		return nil
	}
	cache.mu.RLock()
	defer cache.mu.RUnlock()
	snapshot := make(map[string]transcript.FileState)
	for path := range cache.ReadFiles {
		state := snapshot[path]
		state.Path = path
		state.WasRead = true
		snapshot[path] = state
	}
	for path := range cache.EditFiles {
		state := snapshot[path]
		state.Path = path
		state.WasEdit = true
		snapshot[path] = state
	}
	for path := range cache.WriteFiles {
		state := snapshot[path]
		state.Path = path
		state.WasWrite = true
		snapshot[path] = state
	}
	return snapshot
}

// cloneFileStateCache deep copies a FileStateCache.
func cloneFileStateCache(src *FileStateCache) *FileStateCache {
	if src == nil {
		return nil
	}
	src.mu.RLock()
	defer src.mu.RUnlock()
	dst := &FileStateCache{
		ReadFiles:  make(map[string]bool, len(src.ReadFiles)),
		EditFiles:  make(map[string]bool, len(src.EditFiles)),
		WriteFiles: make(map[string]bool, len(src.WriteFiles)),
	}
	for k, v := range src.ReadFiles {
		dst.ReadFiles[k] = v
	}
	for k, v := range src.EditFiles {
		dst.EditFiles[k] = v
	}
	for k, v := range src.WriteFiles {
		dst.WriteFiles[k] = v
	}
	return dst
}
