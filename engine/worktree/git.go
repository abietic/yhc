package worktree

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type Repository struct {
	Root      string
	CommonDir string
}

type Inspection struct {
	Repository
	Head   string
	Branch string
}

// Git exposes only the explicit-directory operations owned by the lifecycle
// service. Every operation must honor ctx.
type Git interface {
	Repository(ctx context.Context, cwd string) (Repository, error)
	ResolveCommit(ctx context.Context, cwd, ref string) (string, error)
	BranchCommit(ctx context.Context, repoRoot, branch string) (string, bool, error)
	AddWorktree(ctx context.Context, repoRoot, path, branch, baseCommit string) error
	InspectWorktree(ctx context.Context, path string) (Inspection, error)
	StatusPorcelain(ctx context.Context, path string) (string, error)
	CountCommits(ctx context.Context, path, baseCommit string) (int, error)
	RemoveWorktree(ctx context.Context, repoRoot, path string) error
	RestoreWorktree(ctx context.Context, repoRoot, path, branch string) error
	DeleteBranch(ctx context.Context, repoRoot, branch, expectedCommit string) error
}

type CommandGit struct{}

func (CommandGit) Repository(ctx context.Context, cwd string) (Repository, error) {
	root, err := runGit(ctx, cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return Repository{}, fmt.Errorf("resolve repository root: %w", err)
	}
	commonDir, err := runGit(ctx, cwd, "rev-parse", "--git-common-dir")
	if err != nil {
		return Repository{}, fmt.Errorf("resolve repository common directory: %w", err)
	}
	canonicalRoot, err := canonicalExistingPath(strings.TrimSpace(root))
	if err != nil {
		return Repository{}, fmt.Errorf("canonicalize repository root: %w", err)
	}
	common := strings.TrimSpace(commonDir)
	if !filepath.IsAbs(common) {
		common = filepath.Join(cwd, common)
	}
	canonicalCommon, err := canonicalExistingPath(common)
	if err != nil {
		return Repository{}, fmt.Errorf("canonicalize repository common directory: %w", err)
	}
	return Repository{Root: canonicalRoot, CommonDir: canonicalCommon}, nil
}

func (CommandGit) ResolveCommit(ctx context.Context, cwd, ref string) (string, error) {
	if strings.TrimSpace(ref) == "" {
		ref = "HEAD"
	}
	out, err := runGit(ctx, cwd, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve commit %q: %w", ref, err)
	}
	commit := strings.TrimSpace(out)
	if commit == "" {
		return "", fmt.Errorf("resolve commit %q: empty result", ref)
	}
	return commit, nil
}

func (CommandGit) BranchCommit(
	ctx context.Context,
	repoRoot string,
	branch string,
) (string, bool, error) {
	out, err := runGit(
		ctx,
		repoRoot,
		"rev-parse",
		"--verify",
		"--quiet",
		"refs/heads/"+branch+"^{commit}",
	)
	if err != nil {
		var commandErr *gitCommandError
		if errors.As(err, &commandErr) && commandErr.ExitCode == 1 {
			return "", false, nil
		}
		return "", false, fmt.Errorf("inspect branch %q: %w", branch, err)
	}
	return strings.TrimSpace(out), true, nil
}

func (CommandGit) AddWorktree(
	ctx context.Context,
	repoRoot string,
	path string,
	branch string,
	baseCommit string,
) error {
	_, err := runGit(ctx, repoRoot, "worktree", "add", "-b", branch, path, baseCommit)
	if err != nil {
		return fmt.Errorf("add worktree: %w", err)
	}
	return nil
}

func (git CommandGit) InspectWorktree(ctx context.Context, path string) (Inspection, error) {
	repository, err := git.Repository(ctx, path)
	if err != nil {
		return Inspection{}, err
	}
	head, err := git.ResolveCommit(ctx, path, "HEAD")
	if err != nil {
		return Inspection{}, err
	}
	branch, err := runGit(ctx, path, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return Inspection{}, fmt.Errorf("resolve worktree branch: %w", err)
	}
	return Inspection{
		Repository: repository,
		Head:       strings.TrimSpace(head),
		Branch:     strings.TrimSpace(branch),
	}, nil
}

func (CommandGit) StatusPorcelain(ctx context.Context, path string) (string, error) {
	out, err := runGit(
		ctx,
		path,
		"status",
		"--porcelain=v1",
		"--untracked-files=all",
		"--ignored=matching",
	)
	if err != nil {
		return "", fmt.Errorf("inspect worktree status: %w", err)
	}
	return strings.TrimSpace(out), nil
}

func (CommandGit) CountCommits(
	ctx context.Context,
	path string,
	baseCommit string,
) (int, error) {
	out, err := runGit(ctx, path, "rev-list", "--count", baseCommit+"..HEAD")
	if err != nil {
		return 0, fmt.Errorf("count worktree commits: %w", err)
	}
	count, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("parse worktree commit count: %w", err)
	}
	return count, nil
}

func (CommandGit) RemoveWorktree(ctx context.Context, repoRoot, path string) error {
	if _, err := runGit(ctx, repoRoot, "worktree", "remove", path); err != nil {
		return fmt.Errorf("remove worktree: %w", err)
	}
	return nil
}

func (CommandGit) RestoreWorktree(
	ctx context.Context,
	repoRoot string,
	path string,
	branch string,
) error {
	if _, err := runGit(ctx, repoRoot, "worktree", "add", path, branch); err != nil {
		return fmt.Errorf("restore retained worktree: %w", err)
	}
	return nil
}

func (CommandGit) DeleteBranch(
	ctx context.Context,
	repoRoot string,
	branch string,
	expectedCommit string,
) error {
	if _, err := runGit(
		ctx,
		repoRoot,
		"update-ref",
		"-d",
		"refs/heads/"+branch,
		expectedCommit,
	); err != nil {
		return fmt.Errorf("delete owned branch %q: %w", branch, err)
	}
	return nil
}

type gitCommandError struct {
	Args     []string
	ExitCode int
	Output   string
	Err      error
}

func (e *gitCommandError) Error() string {
	output := strings.TrimSpace(e.Output)
	if len(output) > 2048 {
		output = output[:2048]
	}
	if output == "" {
		return fmt.Sprintf("git %s: %v", strings.Join(e.Args, " "), e.Err)
	}
	return fmt.Sprintf("git %s: %s: %v", strings.Join(e.Args, " "), output, e.Err)
}

func (e *gitCommandError) Unwrap() error {
	return e.Err
}

func runGit(ctx context.Context, cwd string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = cwd
	output, err := command.CombinedOutput()
	if err == nil {
		return string(output), nil
	}
	exitCode := -1
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		exitCode = exitErr.ExitCode()
	}
	return "", &gitCommandError{
		Args:     append([]string(nil), args...),
		ExitCode: exitCode,
		Output:   string(output),
		Err:      err,
	}
}
