package worktree

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

type pausedBranchRead struct {
	Git
	entered chan struct{}
	resume  chan struct{}
}

func (g *pausedBranchRead) BranchCommit(ctx context.Context, root, branch string) (string, bool, error) {
	select {
	case g.entered <- struct{}{}:
		select {
		case <-g.resume:
		case <-ctx.Done():
			return "", false, ctx.Err()
		}
	default:
	}
	return g.Git.BranchCommit(ctx, root, branch)
}

// Stop retry admission after inspecting a live checkout but before looking
// up its ref. A second remover used to delete the branch in this window.
func TestCleanupRetryHoldsAdmissionThroughRemoval(t *testing.T) {
	root := t.TempDir()
	git := newFakeGit(t, root)
	cfg := ServiceConfig{ProjectRoot: root, Git: git}
	service := NewService(cfg)
	owner := testOwner("cleanup")
	record, err := service.Create(t.Context(), CreateRequest{Owner: owner})
	if err != nil {
		t.Fatal(err)
	}
	git.removeErr = errors.New("first removal failed")
	if failed, err := service.Remove(t.Context(), record.ID, owner); err == nil || failed.State != StateCleanupFailed {
		t.Fatalf("first removal: %s, %v", failed.State, err)
	}
	git.removeErr = nil
	gate := &pausedBranchRead{Git: git, entered: make(chan struct{}, 1), resume: make(chan struct{})}
	cfg.Git = gate
	retry := NewService(cfg)
	done := make(chan error, 1)
	go func() {
		_, err := retry.RetryCleanup(t.Context(), record.ID, owner)
		done <- err
	}()
	select {
	case <-gate.entered:
	case err := <-done:
		t.Fatalf("retry never inspected the branch: %v", err)
	case <-time.After(5 * time.Second):
		close(gate.resume)
		t.Fatal("retry never reached Git")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, competingErr := service.Remove(ctx, record.ID, owner)
	close(gate.resume)
	if err := <-done; err != nil || !errors.Is(competingErr, context.DeadlineExceeded) {
		t.Fatalf("retry=%v, competing remove=%v", err, competingErr)
	}
	if git.removeCalls != 2 || git.deleteCalls != 1 {
		t.Fatalf("remove attempts=%d, ref deletes=%d", git.removeCalls, git.deleteCalls)
	}
}

func TestWorktreeExecutionAdmissionAndHandoff(t *testing.T) {
	root := t.TempDir()
	git := newFakeGit(t, root)
	service := NewService(ServiceConfig{ProjectRoot: root, Git: git, OperationTimeout: time.Second})
	owner := testOwner("execution")
	record, err := service.Create(t.Context(), CreateRequest{Owner: owner})
	if err != nil {
		t.Fatal(err)
	}
	execution, err := service.BeginExecution(t.Context(), record)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := service.RetryCleanup(ctx, record.ID, owner); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled waiter: %v", err)
	}
	retained, err := execution.Finish(ctx)
	if !errors.Is(err, context.Canceled) || retained.State != StateRetained || retained.LastErrorCategory != ErrorCategoryCancelled {
		t.Fatalf("cancelled execution: %s %s, %v", retained.State, retained.LastErrorCategory, err)
	}
	if execution, err := service.BeginExecution(t.Context(), record); err == nil {
		execution.Close()
		t.Fatal("accepted stale admission")
	}
	// Retaining an already retained checkout need not change its revision.
	// A different process could have used it since the previous admission.
	git.status[retained.Path] = " M new.go\n"
	if execution, err := service.BeginExecution(t.Context(), retained); err == nil {
		execution.Close()
		t.Fatal("accepted fresh changes after continuation admission")
	}
	delete(git.status, retained.Path)
	execution, err = service.BeginExecution(t.Context(), retained)
	if err != nil {
		t.Fatal(err)
	}
	execution.Close()
	if _, err := execution.Finish(t.Context()); err == nil || git.removeCalls != 0 {
		t.Fatalf("abandoned launch authorized cleanup: %v", err)
	}
	if removed, err := service.RetryCleanup(t.Context(), record.ID, owner); err != nil || removed.State != StateRemoved {
		t.Fatalf("cleanup after cancelled launch: %s, %v", removed.State, err)
	}
}

func TestWorktreeExecutionRejectsReplacedAuthority(t *testing.T) {
	root := t.TempDir()
	git := newFakeGit(t, root)
	service := NewService(ServiceConfig{ProjectRoot: root, Git: git})
	record, err := service.Create(t.Context(), CreateRequest{Owner: testOwner("authority")})
	if err != nil {
		t.Fatal(err)
	}
	execution, err := service.BeginExecution(t.Context(), record)
	if err != nil {
		t.Fatal(err)
	}
	defer execution.Close()
	// Simulate an older writer that does not participate in the lease.
	if _, err := service.transition(record.ID, StateReady, StateReady, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := execution.Finish(t.Context()); err == nil || git.removeCalls != 0 || git.deleteCalls != 0 {
		t.Fatalf("cleanup used a stale revision: %v", err)
	}
	if err := os.WriteFile(service.lockPath(record.ID), []byte("foreign"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RetryCleanup(t.Context(), record.ID, record.Owner); err == nil || git.removeCalls != 0 {
		t.Fatalf("cleanup used an invalid lock: %v", err)
	}
}

const cleanupProcessID = "cleanup-owner"

// The child pauses at an explicit execution or Git boundary. Closing stdin
// lets it finish without relying on the relative speed of the processes.
type pausedCommandGit struct {
	CommandGit
	cut string
}

func (g pausedCommandGit) pause(cut string) {
	if cut == g.cut {
		_, _ = os.Stdout.WriteString("!")
		_, _ = io.Copy(io.Discard, os.Stdin)
	}
}

func (g pausedCommandGit) AddWorktree(ctx context.Context, root, path, branch, base string) error {
	if err := g.CommandGit.AddWorktree(ctx, root, path, branch, base); err != nil {
		return err
	}
	g.pause("create")
	return nil
}

func (g pausedCommandGit) RemoveWorktree(ctx context.Context, root, path string) error {
	if err := g.CommandGit.RemoveWorktree(ctx, root, path); err != nil {
		return err
	}
	g.pause("remove")
	return nil
}

func (g pausedCommandGit) DeleteBranch(ctx context.Context, root, branch, expected string) error {
	if err := g.CommandGit.DeleteBranch(ctx, root, branch, expected); err != nil {
		return err
	}
	g.pause("deleted")
	return nil
}

func TestWorktreeLifecycleAcrossProcesses(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
	owner := testOwner(cleanupProcessID)
	id := func() string { return cleanupProcessID }
	if cut := os.Getenv("YHC_TEST_WORKTREE_CUT"); cut != "" {
		root, err := os.Getwd()
		if err != nil || !sameCanonicalPath(root, os.Getenv("YHC_TEST_WORKTREE_ROOT")) || filepath.Dir(root) == root {
			t.Fatal("child must use its isolated repository")
		}
		git := pausedCommandGit{cut: cut}
		service := NewService(ServiceConfig{ProjectRoot: root, Git: git, ID: id})
		switch cut {
		case "create":
			_, err = service.Create(t.Context(), CreateRequest{Owner: owner})
		case "execution":
			record, recoverErr := service.RecoverForContinuation(t.Context(), id(), owner)
			if recoverErr != nil {
				t.Fatal(recoverErr)
			}
			execution, beginErr := service.BeginExecution(t.Context(), record)
			if beginErr != nil {
				t.Fatal(beginErr)
			}
			git.pause(cut)
			_, err = execution.Finish(t.Context())
		case "remove", "deleted":
			_, err = service.Remove(t.Context(), id(), owner)
		default:
			t.Fatal("unknown worktree test cut")
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, tc := range []struct {
		name, cut string
		state     State
		crash     bool
	}{
		{"create", "create", StateCreating, false},
		{"execution", "execution", StateReady, false},
		{"nested-project", "execution", StateReady, false},
		{"remove", "remove", StateRemoving, false},
		{"executor-crash", "execution", StateReady, true},
		{"crash", "remove", StateRemoving, true},
		{"deleted", "deleted", StateRemoving, true},
		{"advanced", "remove", StateRemoving, true},
		{"symbolic", "remove", StateRemoving, true},
		{"checked-out", "remove", StateRemoving, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			runTestGit(t, root, "init", "-b", "master")
			runTestGit(t, root, "config", "user.email", "test@example.com")
			runTestGit(t, root, "config", "user.name", "Test User")
			runTestGit(t, root, "config", "commit.gpgsign", "false")
			runTestGit(t, root, "commit", "--allow-empty", "-m", "base")
			if tc.name == "nested-project" {
				root = filepath.Join(root, "nested")
				if err := os.Mkdir(root, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			service := NewService(ServiceConfig{ProjectRoot: root, ID: id})
			if tc.cut != "create" {
				if _, err := service.Create(t.Context(), CreateRequest{Owner: owner}); err != nil {
					t.Fatal(err)
				}
			}
			finish := startWorktreeOperation(t, root, tc.cut)
			before, found, err := service.Get(t.Context(), id())
			if err != nil || !found || before.State != tc.state {
				t.Fatalf("paused owner: state=%s found=%v err=%v", before.State, found, err)
			}
			if !tc.crash {
				for name, call := range map[string]func(context.Context, string, Owner) (Record, error){
					"continue": service.RecoverForContinuation, "retry": service.RetryCleanup, "remove": service.Remove,
				} {
					ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
					_, err := call(ctx, id(), owner)
					cancel()
					if !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("%s crossed live %s: %v", name, tc.state, err)
					}
				}
				if after, _, err := service.Get(t.Context(), id()); err != nil || after.Revision != before.Revision {
					t.Fatal("contender changed the live owner's record")
				}
			}
			finish(tc.crash)
			ref := "refs/heads/" + before.Branch
			switch tc.name {
			case "advanced":
				runTestGit(t, root, "commit", "--allow-empty", "-m", "new head")
				runTestGit(t, root, "update-ref", ref, "HEAD")
			case "symbolic":
				runTestGit(t, root, "symbolic-ref", ref, "refs/heads/master")
			case "checked-out":
				runTestGit(t, root, "switch", before.Branch)
			}
			result, err := service.RetryCleanup(t.Context(), id(), owner)
			if tc.name == "symbolic" || tc.name == "checked-out" {
				runTestGit(t, root, "show-ref", "--verify", "refs/heads/master")
				runTestGit(t, root, "show-ref", "--verify", ref)
				if err == nil || result.State != StateCleanupFailed {
					t.Fatalf("lost branch ownership: state=%s, %v", result.State, err)
				}
				return
			}
			commit, exists, lookupErr := CommandGit{}.BranchCommit(t.Context(), root, before.Branch)
			if tc.name == "advanced" {
				if err == nil || result.State != StateCleanupFailed || lookupErr != nil || !exists || commit == before.BaseCommit {
					t.Fatalf("advanced branch: state=%s exists=%v err=%v lookup=%v", result.State, exists, err, lookupErr)
				}
				return
			}
			if err != nil || result.State != StateRemoved || lookupErr != nil || exists {
				t.Fatalf("cleanup: state=%s exists=%v err=%v lookup=%v", result.State, exists, err, lookupErr)
			}
			if _, err := os.Lstat(before.Path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("checkout still present: %v", err)
			}
			if tc.cut == "deleted" && result.Revision != before.Revision+1 {
				t.Fatalf("already deleted checkout should only need Removed, got revision %d after %d", result.Revision, before.Revision)
			}
			again, err := NewService(ServiceConfig{ProjectRoot: root}).RetryCleanup(t.Context(), id(), owner)
			if err != nil || again.State != StateRemoved || again.Revision != result.Revision {
				t.Fatalf("repeat: %s revision=%d, %v", again.State, again.Revision, err)
			}
		})
	}
}

func startWorktreeOperation(t *testing.T, root, cut string) func(bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorktreeLifecycleAcrossProcesses$")
	cmd.Dir = root
	home := t.TempDir()
	cmd.Env = []string{
		"YHC_TEST_WORKTREE_CUT=" + cut, "YHC_TEST_WORKTREE_ROOT=" + root,
		"HOME=" + home, "USERPROFILE=" + home, "TMPDIR=" + home, "TMP=" + home, "TEMP=" + home,
		"PATH=" + os.Getenv("PATH"), "SYSTEMROOT=" + os.Getenv("SYSTEMROOT"),
		"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
	}
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	})
	var signal [1]byte
	if _, err := io.ReadFull(out, signal[:]); err != nil || signal[0] != '!' {
		_ = in.Close()
		log, _ := io.ReadAll(out)
		t.Fatalf("child did not reach %s: %v %s%s", cut, err, signal[:], log)
	}
	return func(crash bool) {
		if crash {
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
		}
		_ = in.Close()
		log, _ := io.ReadAll(out)
		if err := cmd.Wait(); (err != nil) != crash {
			t.Fatalf("child exit: %v %s", err, log)
		}
	}
}
