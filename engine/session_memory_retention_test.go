package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

func addMemoryEntries(t *testing.T, store *compact.MemoryStore, count int) {
	t.Helper()
	for index := 0; index < count; index++ {
		if err := store.Add(compact.MemoryEntry{Content: string(rune('a' + index)), CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMemoryRetentionModuleKeepsDefaultAndSelectedRetention(t *testing.T) {
	tests := []struct {
		name       string
		profile    *plugins.RuntimeProfile
		shared     bool
		entries    int
		wantRetain int
	}{
		{name: "default-session", shared: false, entries: 101, wantRetain: defaultSessionMemoryRetention},
		{name: "default-shared", shared: true, entries: 501, wantRetain: defaultSharedMemoryRetention},
		{name: "selected-session", profile: mustMemoryRetentionProfile(t, 3, 2), shared: false, entries: 3, wantRetain: 2},
		{name: "selected-shared", profile: mustMemoryRetentionProfile(t, 3, 2), shared: true, entries: 4, wantRetain: 3},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			store := sessionMemoryStore(test.profile, dir, "session", test.shared)
			addMemoryEntries(t, store, test.entries)
			reloaded := sessionMemoryStore(test.profile, dir, "session", test.shared)
			if err := reloaded.Load(); err != nil {
				t.Fatal(err)
			}
			if got := len(reloaded.GetAll()); got != test.wantRetain {
				t.Fatalf("retained entries = %d, want %d", got, test.wantRetain)
			}
		})
	}
}

func mustMemoryRetentionProfile(t *testing.T, shared, session int) *plugins.RuntimeProfile {
	t.Helper()
	profile, err := plugins.NewRuntimeProfile(NewMemoryRetentionModule("test.memory-retention", shared, session))
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func TestMemoryRetentionModuleRebindsOrdinaryAndStagedRestore(t *testing.T) {
	for _, staged := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "staged"}[staged], func(t *testing.T) {
			initialDir, selectedDir := t.TempDir(), t.TempDir()
			const sessionID = "retention-target"
			writeP234aRestoreSource(t, selectedDir, sessionID, t.TempDir())
			config := p234aEngineConfig(t, initialDir, "retention-host")
			config.RuntimeProfile = mustMemoryRetentionProfile(t, 3, 2)
			eng, err := openQueryEngineWithOptions(config, queryEngineConstructionOptions{restoreStaging: staged})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(eng.Close)
			info := session.SessionInfo{
				SessionID:      sessionID,
				CWD:            t.TempDir(),
				TranscriptDir:  selectedDir,
				TranscriptPath: transcript.NewRecorder(sessionID, selectedDir).Path(),
			}
			if _, err := eng.ResumeSessionInfo(t.Context(), info); err != nil {
				t.Fatal(err)
			}
			if staged {
				if err := eng.CommitRestoreStaging(); err != nil {
					t.Fatal(err)
				}
			}
			addMemoryEntries(t, eng.memoryStore, 3)
			if got := len(eng.memoryStore.GetAll()); got != 2 {
				t.Fatalf("restored memory retention = %d, want 2", got)
			}
			if _, err := os.Stat(filepath.Join(selectedDir, sessionID, "memory.json")); err != nil {
				t.Fatalf("restored memory path: %v", err)
			}
			if _, err := os.Stat(filepath.Join(initialDir, "retention-host", "memory.json")); !os.IsNotExist(err) {
				t.Fatalf("restored memory wrote initial path: %v", err)
			}
		})
	}
}

func TestMemoryRetentionModuleKeepsChildActivitiesDisabled(t *testing.T) {
	profile := mustMemoryRetentionProfile(t, 3, 2)
	eng := NewQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile, SessionID: "child", AgentID: "child", CWD: t.TempDir(), TranscriptDir: t.TempDir(),
		ChatModel: &longSessionServicesModel{},
	})
	t.Cleanup(eng.Close)
	if inputs := eng.sessionActivityInputs(); inputs.Background != nil {
		t.Fatal("child engine started a long-session activity")
	}
	addMemoryEntries(t, eng.memoryStore, 3)
	if got := len(eng.memoryStore.GetAll()); got != 2 {
		t.Fatalf("child memory retention = %d, want 2", got)
	}
}

func TestMemoryRetentionModulePreservesExplicitLongServiceConstruction(t *testing.T) {
	profile := mustMemoryRetentionProfile(t, 3, 2)
	dir := t.TempDir()
	eng := NewQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile, SessionID: "embedded", AgentID: "child", CWD: dir, TranscriptDir: dir,
		EnableLongSessionServices: true,
	})
	t.Cleanup(eng.Close)
	addMemoryEntries(t, eng.memoryStore, 4)
	if got := len(eng.memoryStore.GetAll()); got != 3 {
		t.Fatalf("explicit long-service retention = %d, want 3", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "memory", "memory.json")); err != nil {
		t.Fatalf("explicit long-service memory path: %v", err)
	}
}

func TestMemoryRetentionModuleRestoresSharedStoreOnlyForModeledRoot(t *testing.T) {
	for _, modeled := range []bool{false, true} {
		t.Run(map[bool]string{false: "no-model", true: "modeled"}[modeled], func(t *testing.T) {
			cfg := p234aEngineConfig(t, t.TempDir(), "source")
			cfg.EnableLongSessionServices = true
			if modeled {
				cfg.ChatModel = &longSessionServicesModel{}
			}
			targetDir := t.TempDir()
			const id = "restored"
			project := t.TempDir()
			writeP234aRestoreSource(t, targetDir, id, project)
			eng := NewQueryEngine(cfg)
			t.Cleanup(eng.Close)
			if _, err := eng.ResumeSessionInfo(t.Context(), session.SessionInfo{
				SessionID: id, CWD: project, TranscriptDir: targetDir, TranscriptPath: transcript.NewRecorder(id, targetDir).Path(),
			}); err != nil {
				t.Fatal(err)
			}
			addMemoryEntries(t, eng.memoryStore, 1)
			want := id
			if modeled {
				want = "memory"
			}
			if _, err := os.Stat(filepath.Join(targetDir, want, "memory.json")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMemoryRetentionModuleRejectsNonPositiveLimits(t *testing.T) {
	for _, limits := range [][2]int{{0, 1}, {1, 0}, {-1, 1}} {
		if _, err := plugins.NewRuntimeProfile(NewMemoryRetentionModule("test.invalid-memory", limits[0], limits[1])); err == nil {
			t.Fatalf("limits %v accepted", limits)
		}
	}
}

func TestMemoryRetentionModuleCanBeDisabledBySelection(t *testing.T) {
	module := NewMemoryRetentionModule("test.memory-retention", 3, 2)
	profile, err := plugins.ComposeSelectedRuntimeProfile(
		map[string]bool{module.Name: false},
		append(plugins.BuiltinRuntimeModules(), module)...,
	)
	if err != nil {
		t.Fatal(err)
	}
	store := sessionMemoryStore(profile, t.TempDir(), "session", false)
	addMemoryEntries(t, store, 3)
	if got := len(store.GetAll()); got != 3 {
		t.Fatalf("disabled module retained %d entries, want the default capacity", got)
	}
}
