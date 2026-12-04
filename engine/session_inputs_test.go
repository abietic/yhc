package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/abietic/yhc/engine/session"
	"github.com/cloudwego/eino/schema"
)

func TestSessionInputBindingCrossProjectRestoreUsesTargetLedgerAndMedia(t *testing.T) {
	hostDir := filepath.Join(t.TempDir(), "host")
	targetDir := filepath.Join(t.TempDir(), "target")
	targetCWD := t.TempDir()
	const targetID = "target-inputs"
	writeP234aRestoreSource(t, targetDir, targetID, targetCWD)

	config := p234aEngineConfig(t, hostDir, "host-inputs")
	config.Model = "gpt-4o"
	config.ModelResolver = promptInputOpenAIResolver()
	config.PromptCapabilityResolver = DefaultPromptCapabilityResolver()
	engine := NewQueryEngine(config)
	t.Cleanup(engine.Close)
	recordDelivery := func(id string) {
		t.Helper()
		m := schema.UserMessage("delivered")
		m.Extra = map[string]any{"runtime_item_id": id}
		if err := engine.transcript.RecordMessages([]*schema.Message{m}); err != nil {
			t.Fatal(err)
		}
	}
	recordDelivery("host-receipt")
	if _, err := engine.ResumeSessionInfo(t.Context(), session.SessionInfo{
		SessionID:      targetID,
		CWD:            targetCWD,
		TranscriptDir:  targetDir,
		TranscriptPath: filepath.Join(targetDir, targetID+".jsonl"),
	}); err != nil {
		t.Fatalf("resume target: %v", err)
	}

	recordDelivery("target-receipt") // written after the starting delivery snapshot
	covered, err := engine.inputCoordinator.ResolveDelivered([]string{"host-receipt", "target-receipt"})
	if _, ok := covered["target-receipt"]; err != nil || !ok || len(covered) != 1 {
		t.Fatalf("target transcript coverage = %v, %v", covered, err)
	}

	queued, err := engine.EnqueueUserInput(UserTurnInput{
		Prompt: "inspect target image",
		Images: []UserImage{{
			MIMEType:   "image/png",
			Base64Data: testUserImagePNGBase64,
		}},
	})
	if err != nil {
		t.Fatalf("enqueue target image: %v", err)
	}

	targetTranscript := filepath.Join(targetDir, targetID+".jsonl")
	wantLedger := RuntimeInputPersistencePath(targetTranscript)
	if got := engine.inputCoordinator.path; got != wantLedger {
		t.Fatalf("runtime input ledger = %q, want %q", got, wantLedger)
	}
	if got := engine.inputCoordinator.mediaStore.Root(); got != targetTranscript+".media" {
		t.Fatalf("runtime input media root = %q, want %q", got, targetTranscript+".media")
	}
	if _, err := os.Stat(wantLedger); err != nil {
		t.Fatalf("target ledger: %v", err)
	}
	if _, err := os.Stat(filepath.Join(targetTranscript+".media", "manifest.json")); err != nil {
		t.Fatalf("target media manifest: %v", err)
	}
	if _, err := os.Stat(RuntimeInputPersistencePath(filepath.Join(hostDir, "host-inputs.jsonl"))); !os.IsNotExist(err) {
		t.Fatalf("host ledger after target enqueue: %v", err)
	}

	item, found, err := engine.ClaimNextRuntimeItem()
	if err != nil || !found {
		t.Fatalf("claim target input: found=%v err=%v", found, err)
	}
	if item.ID != queued.ID || item.Scope != (RuntimeInputScope{
		SessionID: targetID,
		ThreadID:  targetID,
	}) {
		t.Fatalf("target input scope = %#v", item)
	}
}
