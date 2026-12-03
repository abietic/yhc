package plugins

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/abietic/yhc/engine/session"
	"github.com/cloudwego/eino/schema"
)

// conformanceProfile opens a selected storage package through the same profile
// assembly used by a configured host. YHC_STORAGE_TEST_PACKAGE may point at a
// trusted package directory for a third-party provider check.
func conformanceProfile(tb testing.TB, dir string) *RuntimeProfile {
	tb.Helper()
	dir, err := filepath.Abs(dir)
	if err != nil {
		tb.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		tb.Fatal(err)
	}
	var parsed PluginManifest
	if err := json.Unmarshal(manifest, &parsed); err != nil {
		tb.Fatalf("read storage package manifest: %v", err)
	}
	if parsed.Name == "" {
		tb.Fatalf("package %s has no manifest name", dir)
	}
	selection := Selection{
		Packages: map[string]SelectedPackage{parsed.Name: {Path: dir, Enabled: true}},
		Core:     CoreSelection{Persistence: "package." + pluginKey(parsed.Name) + ".persistence"},
	}
	var base *RuntimeProfile
	profile, err := base.ConfigureInstalled("", selection)
	if err != nil {
		tb.Fatal(err)
	}
	return profile
}

func storageConformancePackage(t testing.TB) string {
	t.Helper()
	packageDir := os.Getenv("YHC_STORAGE_TEST_PACKAGE")
	if packageDir == "" {
		if _, err := exec.LookPath("python3"); err != nil {
			t.Skip("bundled SQLite example requires Python 3")
		}
		packageDir = filepath.Join("..", "..", "examples", "plugins", "sqlite-session")
	}
	return packageDir
}

func TestSessionStorageConformance(t *testing.T) {
	packageDir := storageConformancePackage(t)
	profile := conformanceProfile(t, packageDir)
	if err := profile.ProbePersistence(t.Context()); err != nil {
		t.Fatalf("probe selected storage provider: %v", err)
	}
	provider := profile.compiled().providers.externalStorage
	if provider == nil {
		t.Fatal("selected package did not install a storage provider")
	}

	root := t.TempDir()
	store := profile.StorageProvider()
	recorder, err := store.OpenRecorder("contract", root)
	if err != nil {
		t.Fatal(err)
	}
	if err := recorder.RecordMessages([]*schema.Message{schema.UserMessage("stored through protocol v1")}); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Close(); err != nil {
		t.Fatal(err)
	}
	volume, err := profile.SessionDataDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	projection := filepath.Join(volume, "contract.jsonl")
	if err := os.Remove(projection); err != nil {
		t.Fatal(err)
	}
	info := session.SessionInfo{SessionID: "contract", TranscriptPath: projection, TranscriptDir: volume}
	loaded, err := store.InspectFull(info)
	if err != nil || loaded == nil || len(loaded.Messages) != 1 || loaded.Messages[0].Content != "stored through protocol v1" {
		t.Fatalf("hydrate deleted projection: result=%#v err=%v", loaded, err)
	}

	failure := errors.New("codec failed after writing")
	err = provider.transact(t.Context(), volume, true, func() error {
		if writeErr := os.WriteFile(filepath.Join(volume, "aborted.jsonl"), []byte("partial"), 0o600); writeErr != nil {
			return writeErr
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatalf("write callback failure = %v", err)
	}
	assertTransientProjectionGone(t, provider, volume, "aborted.jsonl")

	if err := provider.transact(t.Context(), volume, false, func() error {
		return os.WriteFile(filepath.Join(volume, "readonly.jsonl"), []byte("must not commit"), 0o600)
	}); err != nil {
		t.Fatal(err)
	}
	assertTransientProjectionGone(t, provider, volume, "readonly.jsonl")
	if err := os.Remove(projection); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	loaded, err = store.InspectFull(info)
	if err != nil || loaded == nil || len(loaded.Messages) != 1 || loaded.Messages[0].Content != "stored through protocol v1" {
		t.Fatalf("last committed session lost after abort or read-only transaction: result=%#v err=%v", loaded, err)
	}
}

func assertTransientProjectionGone(t *testing.T, provider *storageProcess, volume, name string) {
	t.Helper()
	if err := provider.transact(t.Context(), volume, false, func() error {
		_, err := os.Stat(filepath.Join(volume, name))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return errors.New("uncommitted projection survived provider transaction")
	}); err != nil {
		t.Fatal(err)
	}
}
