// Package git wraps git operations via os/exec. All functions operate on a
// repository identified by its directory path. No git library is used so that
// real-world edge cases (network errors, auth prompts, unusual git versions)
// surface as plain stderr text that ClassifyError can map to structured errors.
package git

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/benweidig/tortuga/internal/model"
)

// networkTimeout limits a single fetch or push.
var networkTimeout = 10 * time.Minute

// killDelay is how long a stopped git command may take to clean up.
const killDelay = 5 * time.Second

// runGit executes a local git command in the given directory and returns stdout
// and stderr. It is never interrupted, so it cannot leave a repo half changed.
func runGit(path string, args ...string) (stdout, stderr string, err error) {
	return runGitContext(context.Background(), path, args...)
}

// runNetwork executes a git command that talks to a remote. It stops when ctx
// is cancelled or after networkTimeout.
func runNetwork(ctx context.Context, path, step string, args ...string) *model.GitError {
	timeoutCtx, cancel := context.WithTimeout(ctx, networkTimeout)
	defer cancel()

	_, stderr, err := runGitContext(timeoutCtx, path, args...)

	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return interrupted(step)
	case timeoutCtx.Err() != nil:
		return &model.GitError{
			Kind:    model.ErrTimeout,
			Message: fmt.Sprintf("%s timed out after %s", step, networkTimeout),
		}
	default:
		return ClassifyError(stderr, step)
	}
}

func interrupted(step string) *model.GitError {
	return &model.GitError{Kind: model.ErrInterrupted, Message: step + " interrupted"}
}

func runGitContext(ctx context.Context, path string, args ...string) (stdout, stderr string, err error) {
	var outBuf, errBuf bytes.Buffer
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", path}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	cmd.WaitDelay = killDelay
	detach(cmd)
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()

	return strings.TrimSpace(outBuf.String()), strings.TrimSpace(errBuf.String()), err
}

// IsAvailable returns an error if git is not found in PATH.
func IsAvailable() error {
	_, err := exec.LookPath("git")
	return err
}

// LocalBranch returns the name of the currently checked-out branch. Returns an
// error when the repo is in detached-HEAD state (branch name would be "HEAD").
func LocalBranch(path string) (string, error) {
	stdout, _, err := runGit(path, "rev-parse", "--abbrev-ref", "HEAD")

	if err != nil {
		return "", err
	}

	if stdout == "HEAD" {
		return stdout, errors.New("detached HEAD")
	}

	return stdout, nil
}

// UpstreamBranch returns the full symbolic name of the upstream tracking branch
// (e.g. "origin/main"). Returns an error if no upstream is configured.
func UpstreamBranch(path string) (string, error) {
	stdout, _, err := runGit(path, "rev-parse", "--symbolic-full-name", "--abbrev-ref", "@{u}")

	if err != nil {
		return "", err
	}

	return stdout, nil
}

// Fetch runs "git fetch --quiet" against all remotes in the repo.
func Fetch(ctx context.Context, path string) *model.GitError {
	return runNetwork(ctx, path, "fetch", "fetch", "--quiet")
}

// AheadBehind returns the number of local commits not yet pushed (ahead, via
// @{push}) and remote commits not yet pulled (behind, via @{upstream}).
// hasUpstream is false when no tracking branch is configured, in which case
// ahead and behind are both 0.
func AheadBehind(path string) (ahead, behind int, hasUpstream bool, err error) {
	if _, err := UpstreamBranch(path); err != nil {
		return 0, 0, false, nil
	}

	behind, err = revListCount(path, "HEAD..@{upstream}")
	if err != nil {
		return 0, 0, true, err
	}

	ahead, err = revListCount(path, "@{push}..HEAD")
	if err != nil {
		return 0, 0, true, err
	}

	return ahead, behind, true, nil
}

// PushedElsewhere reports whether the branch pushes to another branch than its
// upstream, and that branch has commits the upstream lacks. This is the case for
// a pushed feature branch that tracks main. Rebasing it would rewrite the pushed
// commits, and the remote would reject the next push.
func PushedElsewhere(path string) (bool, error) {
	upstream, _, err := runGit(path, "rev-parse", "--symbolic-full-name", "@{upstream}")
	if err != nil {
		return false, err
	}

	push, _, err := runGit(path, "rev-parse", "--symbolic-full-name", "@{push}")
	if err != nil {
		return false, err
	}

	if push == upstream {
		return false, nil
	}

	count, err := revListCount(path, "@{upstream}..@{push}")
	return count > 0, err
}

func revListCount(path, rangeSpec string) (int, error) {
	stdout, _, err := runGit(path, "rev-list", "--count", rangeSpec)

	if err != nil {
		return 0, err
	}

	n, err := strconv.Atoi(stdout)

	if err != nil {
		return 0, fmt.Errorf("unexpected rev-list output: %q", stdout)
	}

	return n, nil
}

// GetStatus returns parsed status information for the repo.
func GetStatus(path string) (model.StatusInfo, error) {
	var info model.StatusInfo

	stdout, _, err := runGit(path, "status", "--porcelain")
	if err != nil {
		return info, fmt.Errorf("git status: %w", err)
	}

	scanner := bufio.NewScanner(strings.NewReader(stdout))
	for scanner.Scan() {
		row := scanner.Text()

		if len(row) < 3 {
			continue
		}

		statusCode := strings.TrimSpace(row[0:3])

		if len(statusCode) == 0 {
			continue
		}

		switch statusCode[0] {
		case 'M', 'T', 'A', 'D', 'R', 'C', 'U':
			info.ChangedFiles++
		case '?':
			info.UnversionedFiles++
		}
	}

	return info, nil
}

// CommonDir returns the absolute git directory that all worktrees of a
// repository share. It holds the refs, including the stash.
func CommonDir(path string) (string, error) {
	stdout, _, err := runGit(path, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}

	// git prints the directory relative to path, except in a linked worktree.
	if !filepath.IsAbs(stdout) {
		stdout = filepath.Join(path, stdout)
	}

	abs, err := filepath.Abs(stdout)
	if err != nil {
		return "", err
	}

	return filepath.EvalSymlinks(abs)
}

// operationMarkers maps files in the git directory to the unfinished operation
// they indicate. A rebase can also leave CHERRY_PICK_HEAD, so it comes first.
var operationMarkers = []struct{ file, operation string }{
	{"rebase-merge", "rebase"},
	{"rebase-apply", "rebase"},
	{"MERGE_HEAD", "merge"},
	{"CHERRY_PICK_HEAD", "cherry-pick"},
	{"REVERT_HEAD", "revert"},
	{"sequencer", "cherry-pick or revert"},
}

// InProgress returns the name of the unfinished operation in the repo, such as
// "merge" or "rebase", or an empty string if there is none.
func InProgress(path string) (string, error) {
	gitDir, stderr, err := runGit(path, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", fmt.Errorf("git rev-parse: %s", firstLine(stderr))
	}

	for _, marker := range operationMarkers {
		if _, err := os.Stat(filepath.Join(gitDir, marker.file)); err == nil {
			return marker.operation, nil
		}
	}

	return "", nil
}

// Stash runs "git stash --include-untracked", saving both tracked and
// untracked changes so the working tree is clean before a rebase. It returns
// the commit of the new entry. The commit is empty when git had nothing to
// save, which happens when only a submodule is dirty.
func Stash(path string) (string, error) {
	before := latestStash(path)
	_, stderr, err := runGit(path, "stash", "--include-untracked")
	after := latestStash(path)

	if err != nil {
		msg := firstLine(stderr)
		if after != before {
			msg += " - changes preserved in stash"
		}
		return "", fmt.Errorf("git stash: %s", msg)
	}

	if after == before {
		return "", nil
	}

	return after, nil
}

// latestStash returns the commit of the newest stash entry, or an empty string
// if the stash is empty.
func latestStash(path string) string {
	stdout, _, _ := runGit(path, "rev-parse", "--quiet", "--verify", "refs/stash")
	return stdout
}

// Rebase runs "git rebase --rebase-merges @{u}" to integrate upstream commits.
// Local merge commits are recreated instead of being flattened. Rebase is
// preferred over merge to keep a linear history; @{u} (the upstream tracking
// branch) is used directly so the remote ref is always current after a Fetch.
//
// A rebase that stops halfway is aborted, so the branch is back at its previous
// commit when Rebase fails. An operation that was already unfinished is left
// alone and reported as ErrInProgress. Cancelling ctx prevents the rebase from
// starting, but does not stop a running one.
func Rebase(ctx context.Context, path string) *model.GitError {
	if ctx.Err() != nil {
		return interrupted("rebase")
	}

	if gitErr := CheckNotInProgress(path); gitErr != nil {
		return gitErr
	}

	_, stderr, err := runGit(path, "rebase", "--rebase-merges", "@{u}")
	if err == nil {
		return nil
	}

	gitErr := ClassifyError(stderr, "rebase")

	if operation, _ := InProgress(path); operation != "rebase" {
		return gitErr
	}

	// A rebase also stops for other reasons, such as a failed commit signature.
	if unmerged, _, _ := runGit(path, "ls-files", "--unmerged"); unmerged != "" {
		gitErr = &model.GitError{
			Kind:    model.ErrRebaseConflict,
			Message: "rebase conflict - rebase aborted, rebase manually",
		}
	}

	if _, _, err := runGit(path, "rebase", "--abort"); err != nil {
		return &model.GitError{
			Kind:    model.ErrInProgress,
			Message: "rebase failed and could not be aborted - run git rebase --abort",
		}
	}

	return gitErr
}

// CheckNotInProgress returns ErrInProgress if the repo has an unfinished
// operation. Stashing or rebasing would destroy its state.
func CheckNotInProgress(path string) *model.GitError {
	operation, err := InProgress(path)
	if err != nil {
		return &model.GitError{Kind: model.ErrUnknown, Message: err.Error()}
	}

	if operation != "" {
		return &model.GitError{
			Kind:    model.ErrInProgress,
			Message: operation + " in progress - finish or abort it first",
		}
	}

	return nil
}

// Push runs "git push" using the default remote and tracking branch.
func Push(ctx context.Context, path string) *model.GitError {
	return runNetwork(ctx, path, "push", "push")
}

// StashPop restores the stash entry with the given commit, as returned by
// Stash. If a conflict occurs the working tree is left in a conflicted state
// and the stash entry is kept.
func StashPop(path, commit string) *model.GitError {
	list, stderr, err := runGit(path, "stash", "list", "--format=%H")
	if err != nil {
		return ClassifyError(stderr, "stash pop")
	}

	// git stash pop takes a position, and another process can add entries.
	index := slices.Index(strings.Split(list, "\n"), commit)
	if index < 0 {
		return &model.GitError{
			Kind:    model.ErrUnknown,
			Message: "stash entry is gone - restore it with git stash apply " + commit,
		}
	}

	stdout, stderr, err := runGit(path, "stash", "pop", fmt.Sprintf("stash@{%d}", index))

	if err != nil {
		// git stash pop writes CONFLICT lines to stdout, not stderr, so combine
		// both to ensure ClassifyError can match the conflict pattern.
		return ClassifyError(stdout+"\n"+stderr, "stash pop")
	}

	return nil
}
