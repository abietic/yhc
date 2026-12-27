package engine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/abietic/yhc/engine/internal/filelease"
	"github.com/abietic/yhc/tools"
)

// The losing claimant can take the ledger lock just long enough to check
// its old digest after the winner has persisted the claim. Pause it there.
func TestSessionWriterClaimHandoff(t *testing.T) {
	if dir := sessionWriterChildDir(t); dir != "" {
		if os.Getenv("YHC_TEST_GOAL_GRAPH_STORE") == "sqlite" {
			dir = filepath.Join(dir, ".yhc-storage", "sqlite-session")
		}
		path := RuntimeInputPersistencePath(filepath.Join(dir, goalGraphSession+".jsonl"))
		lock, err := filelease.TryEmpty(path + ".lock")
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		fmt.Println("held")
		if _, err := io.ReadFull(os.Stdin, make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
		if os.Getenv("YHC_TEST_GOAL_GRAPH_CUT") == "changed" {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("bundled SQLite provider requires Python 3")
				}
			}
			for _, cut := range []string{"release", "changed", "cancel", "held"} {
				t.Run(cut, func(t *testing.T) { testClaimHandoff(t, backend, cut) })
			}
		})
	}
}

func testClaimHandoff(t *testing.T, backend, cut string) {
	t.Helper()
	dir := t.TempDir()
	config := sessionWriterConfig(t, dir, backend, &canonicalScriptModel{}, tools.NewRegistry())
	config.GoalCapability = &GoalCapabilityConfig{Enabled: true}
	eng := NewQueryEngine(config)
	t.Cleanup(eng.Close)
	if _, err := eng.goalService.create(goalCreateRequest{Objective: "claim handoff"}); err != nil {
		t.Fatal(err)
	}
	now := eng.goalUsageNow()
	finishP243EligibleTurn(t, eng, "predecessor", &now)
	item, ok, err := eng.ClaimNextGoalContinuation()
	if err != nil || !ok {
		t.Fatalf("claim: %t, %v", ok, err)
	}
	turnID := item.GoalContinuation.ContinuationTurnID
	if _, err := eng.beginPlanTurn(turnID); err != nil {
		t.Fatal(err)
	}
	defer eng.endPlanTurn(turnID)
	ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
	defer stop()
	cmd := sessionWriterChild(ctx, "TestSessionWriterClaimHandoff", dir, backend, cut, "hold")
	cmd.Stderr = os.Stderr
	release, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			stop()
			_ = cmd.Wait()
		}
	}()
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "held\n" {
		t.Fatalf("holder: %q %v", line, err)
	}
	unlock := func() error {
		if _, err := release.Write([]byte{1}); err != nil {
			return err
		}
		return cmd.Wait()
	}
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		result := make(chan error, 1)
		go func() { result <- eng.holdSubmittedTurn(ctx, turnID, item.ID) }()
		// Let the first acquisition meet the real file lock. The fake clock
		// cannot advance until we have released the contender or cancelled.
		synctest.Wait()
		if cut == "cancel" {
			cancel()
		}
		if cut == "changed" || cut == "release" {
			if err := unlock(); err != nil {
				t.Fatal(err)
			}
		}
		started := time.Now()
		err := <-result
		if cut == "held" || cut == "cancel" {
			if e := unlock(); e != nil {
				t.Fatal(e)
			}
		}
		switch cut {
		case "release":
			if err != nil || eng.releaseSessionTurnLease == nil {
				t.Fatalf("winning claim lost on handoff: %v", err)
			}
		case "cancel":
			if !errors.Is(err, ctx.Err()) || time.Since(started) != 0 {
				t.Fatalf("did not stop waiting: %v", err)
			}
		default:
			if !errors.Is(err, errRuntimeInputChanged) || eng.releaseSessionTurnLease != nil {
				t.Fatalf("unexpected admission: %v", err)
			}
			if cut == "changed" && !eng.inputCoordinator.stale.Load() {
				t.Fatal("did not recheck ledger digest")
			}
			if time.Since(started) > time.Second {
				t.Fatal("unbounded lease wait")
			}
		}
	})
}
