package runner_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/benweidig/tortuga/v3/internal/discovery"
	"github.com/benweidig/tortuga/v3/internal/model"
	"github.com/benweidig/tortuga/v3/internal/runner"
)

// --- Worktrees ---

func TestRunSyncPhase_WorktreesKeepTheirOwnChanges(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	names := []string{"w1", "w2", "w3"}
	for _, name := range names {
		f.git(f.clone, "push", "origin", "main:"+name)
		f.git(f.clone, "worktree", "add", "-b", name, filepath.Join(f.root, name), "origin/"+name)
		f.pushUpstream(name, "upstream.txt", "new")
		f.write(filepath.Join(f.root, name, "note-"+name), name)
	}
	// Keeps every stash open long enough for the worktrees to overlap.
	f.write(filepath.Join(f.clone, ".git", "hooks", "pre-rebase"), "#!/bin/sh\nsleep 0.2\n")
	repos := f.fetch()

	// ACT
	result := sync(t, repos)

	// ASSERT
	for _, name := range names {
		if repo := find(t, result, name); repo.Err != nil {
			t.Errorf("%s: unexpected error: %v", name, repo.Err)
		}
		notes, _ := filepath.Glob(filepath.Join(f.root, name, "note-*"))
		if len(notes) != 1 || filepath.Base(notes[0]) != "note-"+name {
			t.Errorf("%s: expected only note-%s, got %v", name, name, notes)
		}
	}
	if stashes := f.git(f.clone, "stash", "list"); stashes != "" {
		t.Errorf("expected no stash entries, got %q", stashes)
	}
}

// --- Stash ---

func TestRunSyncPhase_KeepsOlderStashWhenNothingWasStashed(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	f.git(f.clone, "-c", "protocol.file.allow=always", "submodule", "add", f.bare, "sub")
	f.git(f.clone, "commit", "-m", "add submodule")
	f.git(f.clone, "push")
	f.write(filepath.Join(f.clone, "README"), "older work")
	f.git(f.clone, "stash")
	before := f.git(f.clone, "stash", "list", "--format=%H")
	// git status reports a dirty submodule, but git stash does not save it.
	f.write(filepath.Join(f.clone, "sub", "README"), "dirty")
	f.pushUpstream("main", "upstream.txt", "new")
	repos := f.fetch()

	// ACT
	result := sync(t, repos)

	// ASSERT
	if repo := find(t, result, "clone"); repo.Err != nil {
		t.Errorf("unexpected error: %v", repo.Err)
	}
	if after := f.git(f.clone, "stash", "list", "--format=%H"); after != before {
		t.Errorf("expected stash %q to be untouched, got %q", before, after)
	}
	if got := f.read(filepath.Join(f.clone, "README")); got != "base" {
		t.Errorf("older stash was applied, README is %q", got)
	}
}

// --- Operation in progress ---

func TestRunSyncPhase_KeepsUnfinishedMerge(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	f.git(f.clone, "checkout", "-b", "feature")
	f.write(filepath.Join(f.clone, "feature.txt"), "feature")
	f.git(f.clone, "add", ".")
	f.git(f.clone, "commit", "-m", "feature")
	f.git(f.clone, "checkout", "main")
	f.pushUpstream("main", "upstream.txt", "new")
	repos := f.fetch()
	// The merge starts after the fetch, as it can while the prompt is open.
	f.git(f.clone, "merge", "--no-ff", "--no-commit", "feature")
	repos[0].Status.ChangedFiles = 1

	// ACT
	result := sync(t, repos)

	// ASSERT
	if _, err := os.Stat(filepath.Join(f.clone, ".git", "MERGE_HEAD")); err != nil {
		t.Errorf("merge state was lost: %v", err)
	}
	repo := find(t, result, "clone")
	if repo.Err == nil || !strings.Contains(repo.Err.Message, "merge in progress") {
		t.Errorf("expected a merge in progress error, got %v", repo.Err)
	}
}

// --- Rebase conflict ---

func TestRunSyncPhase_RebaseConflictRestoresTheRepo(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	f.write(filepath.Join(f.clone, "README"), "local")
	f.git(f.clone, "commit", "-am", "local")
	head := f.git(f.clone, "rev-parse", "HEAD")
	f.write(filepath.Join(f.clone, "note"), "uncommitted")
	f.pushUpstream("main", "README", "remote")
	repos := f.fetch()

	// ACT
	result := sync(t, repos)

	// ASSERT
	repo := find(t, result, "clone")
	if repo.WorkStatus != model.WorkError {
		t.Errorf("expected WorkError, got %v", repo.WorkStatus)
	}
	if repo.Err == nil || !strings.Contains(repo.Err.Message, "rebase conflict") {
		t.Errorf("expected a rebase conflict error, got %v", repo.Err)
	}
	if branch := f.git(f.clone, "rev-parse", "--abbrev-ref", "HEAD"); branch != "main" {
		t.Errorf("expected branch main, got %q", branch)
	}
	if got := f.git(f.clone, "rev-parse", "HEAD"); got != head {
		t.Errorf("expected HEAD %s, got %s", head, got)
	}
	if got := f.read(filepath.Join(f.clone, "note")); got != "uncommitted" {
		t.Errorf("uncommitted change was not restored, got %q", got)
	}
	if stashes := f.git(f.clone, "stash", "list"); stashes != "" {
		t.Errorf("expected no stash entries, got %q", stashes)
	}
}

// --- Merge commits ---

func TestRunSyncPhase_KeepsLocalMergeCommits(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	f.git(f.clone, "checkout", "-b", "feature")
	f.commit("feature.txt")
	f.git(f.clone, "checkout", "main")
	f.git(f.clone, "merge", "--no-ff", "-m", "merge feature", "feature")
	f.pushUpstream("main", "upstream.txt", "new")
	repos := f.fetch()

	// ACT
	result := sync(t, repos)

	// ASSERT
	if repo := find(t, result, "clone"); repo.Err != nil {
		t.Fatalf("unexpected error: %v", repo.Err)
	}
	if merges := f.git(f.clone, "log", "--merges", "--format=%s", "@{u}..HEAD"); merges != "merge feature" {
		t.Errorf("expected the merge commit to be kept, got %q", merges)
	}
	if behind := f.git(f.clone, "rev-list", "--count", "HEAD..@{u}"); behind != "0" {
		t.Errorf("expected behind=0, got %s", behind)
	}
}

func TestRunSyncPhase_LocalMergeOfUpstream(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	f.commit("local.txt")
	f.pushUpstream("main", "first.txt", "new")
	f.git(f.clone, "fetch")
	f.git(f.clone, "merge", "-m", "merge upstream", "@{u}")
	f.pushUpstream("main", "second.txt", "new")
	repos := f.fetch()

	// ACT
	result := sync(t, repos)

	// ASSERT
	if repo := find(t, result, "clone"); repo.Err != nil {
		t.Fatalf("unexpected error: %v", repo.Err)
	}
	for _, file := range []string{"local.txt", "first.txt", "second.txt"} {
		f.read(filepath.Join(f.clone, file))
	}
}

// --- Push branch differs from upstream ---

func TestRunSyncPhase_DoesNotRewritePushedBranch(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	f.git(f.clone, "config", "push.default", "current")
	f.git(f.clone, "checkout", "-b", "feature", "origin/main")
	f.commit("pushed.txt")
	f.git(f.clone, "push", "origin", "feature")
	f.commit("unpushed.txt")
	head := f.git(f.clone, "rev-parse", "HEAD")
	f.pushUpstream("main", "upstream.txt", "new")
	repos := f.fetch()

	// ACT
	result := syncAndPush(t, repos)

	// ASSERT
	if repo := find(t, result, "clone"); repo.Err != nil {
		t.Errorf("unexpected error: %v", repo.Err)
	}
	if got := f.git(f.clone, "rev-parse", "HEAD"); got != head {
		t.Errorf("expected HEAD %s, got %s", head, got)
	}
	if got := f.git(f.bare, "rev-parse", "feature"); got != head {
		t.Errorf("expected remote feature at %s, got %s", head, got)
	}
}

func TestRunSyncPhase_RebasesWhenPushBranchHasNoOwnCommits(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	f.git(f.clone, "config", "push.default", "current")
	f.git(f.clone, "checkout", "-b", "feature", "origin/main")
	f.git(f.clone, "push", "origin", "feature")
	f.pushUpstream("main", "upstream.txt", "new")
	repos := f.fetch()

	// ACT
	result := syncAndPush(t, repos)

	// ASSERT
	if repo := find(t, result, "clone"); repo.Err != nil {
		t.Errorf("unexpected error: %v", repo.Err)
	}
	if behind := f.git(f.clone, "rev-list", "--count", "HEAD..@{u}"); behind != "0" {
		t.Errorf("expected behind=0, got %s", behind)
	}
}

func TestRunSyncPhase_DefaultPushSettingWithoutPushTarget(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	f.git(f.clone, "checkout", "-b", "feature", "origin/main")
	f.commit("local.txt")
	f.pushUpstream("main", "upstream.txt", "new")
	repos := f.fetch()

	// ACT
	result := syncAndPush(t, repos)

	// ASSERT
	if repo := find(t, result, "clone"); repo.Err != nil {
		t.Errorf("unexpected error: %v", repo.Err)
	}
	if counts := f.git(f.clone, "rev-list", "--left-right", "--count", "@{u}...HEAD"); counts != "0\t1" {
		t.Errorf("expected the branch to be rebased, got %q", counts)
	}
	if branches := f.git(f.bare, "branch", "--format=%(refname:short)"); branches != "main" {
		t.Errorf("expected nothing to be pushed, remote has %q", branches)
	}
}

func TestRunSyncPhase_PushesToForkWithDefaultPushSetting(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	fork := f.addFork()
	f.git(f.clone, "checkout", "-b", "feature", "origin/main")
	f.commit("local.txt")
	head := f.git(f.clone, "rev-parse", "HEAD")
	repos := f.fetch()

	// ACT
	result := syncAndPush(t, repos)

	// ASSERT
	if repo := find(t, result, "clone"); repo.Err != nil {
		t.Errorf("unexpected error: %v", repo.Err)
	}
	if got := f.git(fork, "rev-parse", "feature"); got != head {
		t.Errorf("expected fork feature at %s, got %s", head, got)
	}
}

// --- Staged changes ---

func TestRunSyncPhase_KeepsStagedChanges(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	f.write(filepath.Join(f.clone, "staged"), "one")
	f.git(f.clone, "add", "staged")
	f.write(filepath.Join(f.clone, "staged"), "two")
	f.write(filepath.Join(f.clone, "README"), "unstaged")
	before := f.git(f.clone, "status", "--porcelain")
	f.pushUpstream("main", "upstream.txt", "new")
	repos := f.fetch()

	// ACT
	result := sync(t, repos)

	// ASSERT
	if repo := find(t, result, "clone"); repo.Err != nil {
		t.Errorf("unexpected error: %v", repo.Err)
	}
	if after := f.git(f.clone, "status", "--porcelain"); after != before {
		t.Errorf("expected status %q, got %q", before, after)
	}
}

func TestRunSyncPhase_RestoresUnstagedWhenStagingConflicts(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	f.write(filepath.Join(f.clone, "README"), "staged")
	f.git(f.clone, "add", "README")
	f.write(filepath.Join(f.clone, "README"), "base")
	f.write(filepath.Join(f.clone, "note"), "untracked")
	f.pushUpstream("main", "README", "upstream")
	repos := f.fetch()

	// ACT
	result := sync(t, repos)

	// ASSERT
	if repo := find(t, result, "clone"); repo.Err != nil {
		t.Errorf("unexpected error: %v", repo.Err)
	}
	if got := f.read(filepath.Join(f.clone, "note")); got != "untracked" {
		t.Errorf("expected the untracked file to be restored, got %q", got)
	}
	if stashes := f.git(f.clone, "stash", "list"); stashes != "" {
		t.Errorf("expected no stash entries, got %q", stashes)
	}
}

func TestRunSyncPhase_PushDoesNotStash(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	f.commit("local.txt")
	f.write(filepath.Join(f.clone, "README"), "uncommitted")
	f.write(filepath.Join(f.clone, ".git", "hooks", "pre-push"), "#!/bin/sh\ngrep -q uncommitted README\n")
	repos := f.fetch()

	// ACT
	result := syncAndPush(t, repos)

	// ASSERT
	if repo := find(t, result, "clone"); repo.Err != nil {
		t.Errorf("expected the change to stay in place during the push: %v", repo.Err)
	}
}

// --- Changes after the fetch ---

func TestRunSyncPhase_SkipsRepoThatMovedAfterFetch(t *testing.T) {
	tests := map[string]func(f *fixture){
		"new commit":      func(f *fixture) { f.commit("late.txt") },
		"switched branch": func(f *fixture) { f.git(f.clone, "checkout", "-b", "other", "--track", "origin/main") },
	}
	for name, move := range tests {
		t.Run(name, func(t *testing.T) {
			// ARRANGE
			f := newFixture(t)
			f.commit("local.txt")
			f.pushUpstream("main", "upstream.txt", "new")
			repos := f.fetch()
			move(f)
			head := f.git(f.clone, "rev-parse", "HEAD")
			remote := f.git(f.bare, "rev-parse", "main")

			// ACT
			result := syncAndPush(t, repos)

			// ASSERT
			repo := find(t, result, "clone")
			if repo.Err == nil || !strings.Contains(repo.Err.Message, "changed since fetch") {
				t.Errorf("expected a changed since fetch error, got %v", repo.Err)
			}
			if got := f.git(f.clone, "rev-parse", "HEAD"); got != head {
				t.Errorf("expected HEAD %s, got %s", head, got)
			}
			if got := f.git(f.bare, "rev-parse", "main"); got != remote {
				t.Errorf("expected remote main at %s, got %s", remote, got)
			}
		})
	}
}

func TestRunSyncPhase_StashesEditsMadeAfterFetch(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	f.pushUpstream("main", "upstream.txt", "new")
	repos := f.fetch()
	f.write(filepath.Join(f.clone, "README"), "late edit")

	// ACT
	result := sync(t, repos)

	// ASSERT
	if repo := find(t, result, "clone"); repo.Err != nil {
		t.Errorf("unexpected error: %v", repo.Err)
	}
	if got := f.read(filepath.Join(f.clone, "README")); got != "late edit" {
		t.Errorf("expected the edit to be kept, got %q", got)
	}
}

// --- Fixture ---

// fixture is a bare remote with two clones: "clone" below root is the repo
// under test, seed pushes the upstream commits.
type fixture struct {
	t                       *testing.T
	root, bare, seed, clone string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, role := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+role+"_NAME", "Test")
		t.Setenv("GIT_"+role+"_EMAIL", "test@example.com")
	}

	base := t.TempDir()
	f := &fixture{
		t:    t,
		root: filepath.Join(base, "root"),
		bare: filepath.Join(base, "remote.git"),
		seed: filepath.Join(base, "seed"),
	}
	f.clone = filepath.Join(f.root, "clone")

	f.git(base, "init", "--bare", "-b", "main", f.bare)
	f.git(base, "clone", f.bare, f.seed)
	f.write(filepath.Join(f.seed, "README"), "base")
	f.git(f.seed, "add", ".")
	f.git(f.seed, "commit", "-m", "init")
	f.git(f.seed, "push", "origin", "HEAD")
	f.git(base, "clone", f.bare, f.clone)
	return f
}

func (f *fixture) git(dir string, args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *fixture) write(path, content string) {
	f.t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) read(path string) string {
	f.t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		f.t.Error(err)
	}
	return string(content)
}

// addFork adds a second remote named "fork" that the clone pushes to.
func (f *fixture) addFork() string {
	f.t.Helper()
	fork := filepath.Join(filepath.Dir(f.root), "fork.git")
	f.git(f.root, "clone", "--bare", f.bare, fork)
	f.git(f.clone, "remote", "add", "fork", fork)
	f.git(f.clone, "config", "remote.pushDefault", "fork")
	return fork
}

// commit adds one file to the clone and commits it.
func (f *fixture) commit(file string) {
	f.t.Helper()
	f.write(filepath.Join(f.clone, file), file)
	f.git(f.clone, "add", ".")
	f.git(f.clone, "commit", "-m", file)
}

// pushUpstream commits one file to branch on the remote.
func (f *fixture) pushUpstream(branch, file, content string) {
	f.t.Helper()
	f.git(f.seed, "fetch")
	f.git(f.seed, "checkout", "-B", branch, "origin/"+branch)
	f.write(filepath.Join(f.seed, file), content)
	f.git(f.seed, "add", ".")
	f.git(f.seed, "commit", "-m", "upstream")
	f.git(f.seed, "push", "origin", branch)
}

// fetch discovers the repos below root and runs the fetch phase on them.
func (f *fixture) fetch() []model.Repo {
	f.t.Helper()
	repos, err := discovery.FindRepos(f.root, false)
	if err != nil {
		f.t.Fatal(err)
	}
	runner.RunFetchPhase(f.t.Context(), repos, make(chan struct{}, 5), func(i int, r model.Repo) { repos[i] = r })
	for _, r := range repos {
		if r.Err != nil {
			f.t.Fatalf("fetch %s: %v", r.Name, r.Err)
		}
	}
	return repos
}

func sync(t *testing.T, repos []model.Repo) []model.Repo {
	t.Helper()
	return runSync(t, repos, false)
}

func syncAndPush(t *testing.T, repos []model.Repo) []model.Repo {
	t.Helper()
	return runSync(t, repos, true)
}

func runSync(t *testing.T, repos []model.Repo, push bool) []model.Repo {
	t.Helper()
	runner.RunSyncPhase(t.Context(), repos, push, make(chan struct{}, 5), func(i int, r model.Repo) { repos[i] = r })
	return repos
}

func find(t *testing.T, repos []model.Repo, name string) model.Repo {
	t.Helper()
	for _, r := range repos {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("repo %s not found", name)
	return model.Repo{}
}
