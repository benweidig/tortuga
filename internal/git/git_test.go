package git_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/benweidig/tortuga/v3/internal/git"
	"github.com/benweidig/tortuga/v3/internal/model"
)

// initRepo creates a git repo in dir with one initial commit.
func initRepo(t *testing.T, dir string) {
	t.Helper()
	must(t, run(dir, "git", "init"))
	must(t, run(dir, "git", "config", "user.email", "test@test.com"))
	must(t, run(dir, "git", "config", "user.name", "Test"))
	must(t, os.WriteFile(filepath.Join(dir, "README"), []byte("hello"), 0644))
	must(t, run(dir, "git", "add", "."))
	must(t, run(dir, "git", "commit", "-m", "init"))
}

// initBareRepo creates a bare git repo and clones it into cloneDir,
// returning the path to the clone (which has the bare repo as its remote).
func initBareRepo(t *testing.T) (bareDir, cloneDir string) {
	t.Helper()
	bareDir = t.TempDir()
	must(t, run(bareDir, "git", "init", "--bare"))

	cloneDir = t.TempDir()
	must(t, run(cloneDir, "git", "clone", bareDir, "."))
	must(t, run(cloneDir, "git", "config", "user.email", "test@test.com"))
	must(t, run(cloneDir, "git", "config", "user.name", "Test"))

	// Create initial commit and push so the remote is not empty
	must(t, os.WriteFile(filepath.Join(cloneDir, "README"), []byte("hello"), 0644))
	must(t, run(cloneDir, "git", "add", "."))
	must(t, run(cloneDir, "git", "commit", "-m", "init"))
	must(t, run(cloneDir, "git", "push", "origin", "HEAD"))
	return bareDir, cloneDir
}

func run(dir string, args ...string) error {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	return cmd.Run()
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// --- IsAvailable ---

func TestIsAvailable(t *testing.T) {
	if err := git.IsAvailable(); err != nil {
		t.Errorf("expected git to be available: %v", err)
	}
}

// --- GetStatus ---

func TestGetStatus_Clean(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)

	info, err := git.GetStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.IsDirty() {
		t.Error("expected clean repo")
	}
	if info.ChangedFiles != 0 || info.UnversionedFiles != 0 {
		t.Errorf("expected no changes, got changed=%d unversioned=%d", info.ChangedFiles, info.UnversionedFiles)
	}
}

func TestGetStatus_ModifiedTrackedFile(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)
	must(t, os.WriteFile(filepath.Join(dir, "README"), []byte("changed"), 0644))

	info, err := git.GetStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDirty() {
		t.Error("expected dirty repo")
	}
	if info.ChangedFiles != 1 {
		t.Errorf("expected 1 changed file, got %d", info.ChangedFiles)
	}
}

func TestGetStatus_UntrackedFile(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)
	must(t, os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new"), 0644))

	info, err := git.GetStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDirty() {
		t.Error("expected dirty repo")
	}
	if info.UnversionedFiles != 1 {
		t.Errorf("expected 1 unversioned file, got %d", info.UnversionedFiles)
	}
}

// --- Tracking ---

func TestTracking_NoUpstream(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)

	tracking, err := git.Tracking(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !tracking.NoUpstream {
		t.Error("expected NoUpstream=true for repo without upstream")
	}
	if tracking.Ahead != 0 || tracking.Behind != 0 {
		t.Errorf("expected (0,0), got (%d,%d)", tracking.Ahead, tracking.Behind)
	}
}

func TestTracking_Ahead(t *testing.T) {
	_, cloneDir := initBareRepo(t)

	// Make a local commit not pushed yet
	must(t, os.WriteFile(filepath.Join(cloneDir, "new.txt"), []byte("x"), 0644))
	must(t, run(cloneDir, "git", "add", "."))
	must(t, run(cloneDir, "git", "commit", "-m", "local"))

	tracking, err := git.Tracking(cloneDir)
	if err != nil {
		t.Fatal(err)
	}
	if tracking.Ahead != 1 || tracking.Behind != 0 {
		t.Errorf("expected (1,0), got (%d,%d)", tracking.Ahead, tracking.Behind)
	}
}

func TestTracking_Behind(t *testing.T) {
	bareDir, cloneDir := initBareRepo(t)

	// Make a commit in a second clone and push it
	clone2 := t.TempDir()
	must(t, run(clone2, "git", "clone", bareDir, "."))
	must(t, run(clone2, "git", "config", "user.email", "test@test.com"))
	must(t, run(clone2, "git", "config", "user.name", "Test"))
	must(t, os.WriteFile(filepath.Join(clone2, "other.txt"), []byte("y"), 0644))
	must(t, run(clone2, "git", "add", "."))
	must(t, run(clone2, "git", "commit", "-m", "remote"))
	must(t, run(clone2, "git", "push", "origin", "HEAD"))

	// Fetch in cloneDir so it knows about the remote commit
	must(t, run(cloneDir, "git", "fetch"))

	tracking, err := git.Tracking(cloneDir)
	if err != nil {
		t.Fatal(err)
	}
	if tracking.Ahead != 0 || tracking.Behind != 1 {
		t.Errorf("expected (0,1), got (%d,%d)", tracking.Ahead, tracking.Behind)
	}
}

func TestTracking_Diverged(t *testing.T) {
	bareDir, cloneDir := initBareRepo(t)

	// Remote gets a commit
	clone2 := t.TempDir()
	must(t, run(clone2, "git", "clone", bareDir, "."))
	must(t, run(clone2, "git", "config", "user.email", "test@test.com"))
	must(t, run(clone2, "git", "config", "user.name", "Test"))
	must(t, os.WriteFile(filepath.Join(clone2, "remote.txt"), []byte("r"), 0644))
	must(t, run(clone2, "git", "add", "."))
	must(t, run(clone2, "git", "commit", "-m", "remote"))
	must(t, run(clone2, "git", "push", "origin", "HEAD"))

	// cloneDir gets a different local commit
	must(t, os.WriteFile(filepath.Join(cloneDir, "local.txt"), []byte("l"), 0644))
	must(t, run(cloneDir, "git", "add", "."))
	must(t, run(cloneDir, "git", "commit", "-m", "local"))

	// Fetch so cloneDir knows about remote commit
	must(t, run(cloneDir, "git", "fetch"))

	tracking, err := git.Tracking(cloneDir)
	if err != nil {
		t.Fatal(err)
	}
	if tracking.Ahead != 1 || tracking.Behind != 1 {
		t.Errorf("expected (1,1), got (%d,%d)", tracking.Ahead, tracking.Behind)
	}
}

// --- Stash / StashPop ---

func TestStash_StashPop(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)

	// Dirty the repo
	must(t, os.WriteFile(filepath.Join(dir, "README"), []byte("dirty"), 0644))

	commit, err := git.Stash(dir)
	if err != nil {
		t.Fatalf("Stash: %v", err)
	}
	if commit == "" {
		t.Fatal("expected a stash entry")
	}

	info, err := git.GetStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.IsDirty() {
		t.Error("expected clean after stash")
	}

	if gitErr := git.StashPop(dir, commit); gitErr != nil {
		t.Fatalf("StashPop: %v", gitErr)
	}

	info, err = git.GetStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDirty() {
		t.Error("expected dirty after stash pop")
	}
}

func TestStash_IncludesUntracked(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)

	// Only an untracked file
	must(t, os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new"), 0644))

	commit, err := git.Stash(dir)
	if err != nil {
		t.Fatalf("Stash: %v", err)
	}
	if commit == "" {
		t.Fatal("expected a stash entry")
	}

	info, err := git.GetStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.IsDirty() {
		t.Error("expected clean after stash --include-untracked")
	}
}

// --- Rebase ---

func TestRebase_FastForward(t *testing.T) {
	bareDir, cloneDir := initBareRepo(t)

	// Push a new commit from clone2
	clone2 := t.TempDir()
	must(t, run(clone2, "git", "clone", bareDir, "."))
	must(t, run(clone2, "git", "config", "user.email", "test@test.com"))
	must(t, run(clone2, "git", "config", "user.name", "Test"))
	must(t, os.WriteFile(filepath.Join(clone2, "extra.txt"), []byte("e"), 0644))
	must(t, run(clone2, "git", "add", "."))
	must(t, run(clone2, "git", "commit", "-m", "extra"))
	must(t, run(clone2, "git", "push", "origin", "HEAD"))

	// Fetch so @{u} is up to date (mirrors real Phase 1 → Phase 2 flow)
	must(t, run(cloneDir, "git", "fetch"))

	gitErr := git.Rebase(t.Context(), cloneDir)
	if gitErr != nil {
		t.Fatalf("Rebase: %v", gitErr)
	}

	tracking, err := git.Tracking(cloneDir)
	if err != nil {
		t.Fatal(err)
	}
	if tracking.Behind != 0 {
		t.Errorf("expected behind=0 after rebase, got %d", tracking.Behind)
	}
}

func TestRebase_Conflict(t *testing.T) {
	bareDir, cloneDir := initBareRepo(t)

	// Remote edits the same file as cloneDir — forces a rebase conflict
	clone2 := t.TempDir()
	must(t, run(clone2, "git", "clone", bareDir, "."))
	must(t, run(clone2, "git", "config", "user.email", "test@test.com"))
	must(t, run(clone2, "git", "config", "user.name", "Test"))
	must(t, os.WriteFile(filepath.Join(clone2, "README"), []byte("remote"), 0644))
	must(t, run(clone2, "git", "add", "."))
	must(t, run(clone2, "git", "commit", "-m", "remote"))
	must(t, run(clone2, "git", "push", "origin", "HEAD"))

	// cloneDir edits the same file differently
	must(t, os.WriteFile(filepath.Join(cloneDir, "README"), []byte("local"), 0644))
	must(t, run(cloneDir, "git", "add", "."))
	must(t, run(cloneDir, "git", "commit", "-m", "local"))

	// Fetch so @{u} is up to date (mirrors real Phase 1 → Phase 2 flow)
	must(t, run(cloneDir, "git", "fetch"))

	gitErr := git.Rebase(t.Context(), cloneDir)
	if gitErr == nil {
		t.Fatal("expected Rebase to fail on conflicting changes")
	}
	if gitErr.Kind != model.ErrRebaseConflict {
		t.Errorf("expected ErrRebaseConflict, got %v: %s", gitErr.Kind, gitErr.Message)
	}
	if operation, err := git.InProgress(cloneDir); err != nil || operation != "" {
		t.Errorf("expected no operation in progress, got %q, %v", operation, err)
	}
}

func TestRebase_KeepsUnfinishedRebase(t *testing.T) {
	// ARRANGE
	dir := t.TempDir()
	initRepo(t, dir)
	must(t, run(dir, "git", "checkout", "-b", "other"))
	must(t, os.WriteFile(filepath.Join(dir, "README"), []byte("other"), 0644))
	must(t, run(dir, "git", "commit", "-am", "other"))
	must(t, run(dir, "git", "checkout", "-b", "mine", "HEAD~1"))
	must(t, os.WriteFile(filepath.Join(dir, "README"), []byte("mine"), 0644))
	must(t, run(dir, "git", "commit", "-am", "mine"))
	if err := run(dir, "git", "rebase", "other"); err == nil {
		t.Fatal("expected the rebase to stop on a conflict")
	}

	// ACT
	gitErr := git.Rebase(t.Context(), dir)

	// ASSERT
	if gitErr == nil || gitErr.Kind != model.ErrInProgress {
		t.Errorf("expected ErrInProgress, got %v", gitErr)
	}
	if operation, err := git.InProgress(dir); err != nil || operation != "rebase" {
		t.Errorf("expected the rebase to be still in progress, got %q, %v", operation, err)
	}
}

func TestStashPop_RestoresOnlyTheGivenEntry(t *testing.T) {
	// ARRANGE
	dir := t.TempDir()
	initRepo(t, dir)
	must(t, os.WriteFile(filepath.Join(dir, "ours"), []byte("x"), 0644))
	commit, err := git.Stash(dir)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, "newer"), []byte("x"), 0644))
	_, err = git.Stash(dir)
	must(t, err)

	// ACT
	gitErr := git.StashPop(dir, commit)

	// ASSERT
	if gitErr != nil {
		t.Fatalf("StashPop: %v", gitErr)
	}
	if _, err := os.Stat(filepath.Join(dir, "ours")); err != nil {
		t.Errorf("expected the given entry to be restored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "newer")); err == nil {
		t.Error("expected the newer entry to stay in the stash")
	}
}

// --- Push ---

func TestPush(t *testing.T) {
	_, cloneDir := initBareRepo(t)

	must(t, os.WriteFile(filepath.Join(cloneDir, "new.txt"), []byte("n"), 0644))
	must(t, run(cloneDir, "git", "add", "."))
	must(t, run(cloneDir, "git", "commit", "-m", "new"))

	gitErr := git.Push(t.Context(), cloneDir)
	if gitErr != nil {
		t.Fatalf("Push: %v", gitErr)
	}

	tracking, err := git.Tracking(cloneDir)
	if err != nil {
		t.Fatal(err)
	}
	if tracking.Ahead != 0 {
		t.Errorf("expected ahead=0 after push, got %d", tracking.Ahead)
	}
}

// --- Fetch ---

func TestFetch(t *testing.T) {
	bareDir, cloneDir := initBareRepo(t)

	// Push a new commit from clone2
	clone2 := t.TempDir()
	must(t, run(clone2, "git", "clone", bareDir, "."))
	must(t, run(clone2, "git", "config", "user.email", "test@test.com"))
	must(t, run(clone2, "git", "config", "user.name", "Test"))
	must(t, os.WriteFile(filepath.Join(clone2, "extra.txt"), []byte("e"), 0644))
	must(t, run(clone2, "git", "add", "."))
	must(t, run(clone2, "git", "commit", "-m", "extra"))
	must(t, run(clone2, "git", "push", "origin", "HEAD"))

	// Before fetch, cloneDir should not see the new commit
	before, err := git.Tracking(cloneDir)
	if err != nil {
		t.Fatal(err)
	}
	if before.Behind != 0 {
		t.Errorf("expected behind=0 before fetch, got %d", before.Behind)
	}

	gitErr := git.Fetch(t.Context(), cloneDir)
	if gitErr != nil {
		t.Fatalf("Fetch: %v", gitErr)
	}

	// After fetch, cloneDir should be behind by 1
	after, err := git.Tracking(cloneDir)
	if err != nil {
		t.Fatal(err)
	}
	if after.Behind != 1 {
		t.Errorf("expected behind=1 after fetch, got %d", after.Behind)
	}
}

func TestFetch_DoesNotAskForCredentials(t *testing.T) {
	// ARRANGE
	dir := t.TempDir()
	initRepo(t, dir)
	seen := filepath.Join(t.TempDir(), "seen")
	useSSHCommand(t, dir, "echo \"$GIT_TERMINAL_PROMPT\" > '"+seen+"'; exit 1")

	// ACT
	gitErr := git.Fetch(t.Context(), dir)

	// ASSERT
	if gitErr == nil {
		t.Error("expected the fetch to fail")
	}
	content, err := os.ReadFile(seen)
	must(t, err)
	if strings.TrimSpace(string(content)) != "0" {
		t.Errorf("expected GIT_TERMINAL_PROMPT=0, got %q", content)
	}
}

func TestFetch_TimesOut(t *testing.T) {
	// ARRANGE
	dir := t.TempDir()
	initRepo(t, dir)
	useSSHCommand(t, dir, "sleep 10")
	defer git.SetNetworkTimeout(200 * time.Millisecond)()
	start := time.Now()

	// ACT
	gitErr := git.Fetch(t.Context(), dir)

	// ASSERT
	if gitErr == nil || gitErr.Kind != model.ErrTimeout {
		t.Errorf("expected ErrTimeout, got %v", gitErr)
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Errorf("expected ssh to be stopped, took %v", elapsed)
	}
}

// useSSHCommand adds an SSH remote whose connection runs the given script.
func useSSHCommand(t *testing.T, dir, script string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ssh.sh")
	must(t, os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0755))
	t.Setenv("GIT_SSH_COMMAND", path)
	must(t, run(dir, "git", "remote", "add", "origin", "ssh://git@example.invalid/x.git"))
}

// --- ClassifyError ---

func TestClassifyError_Auth(t *testing.T) {
	e := git.ClassifyError("Authentication failed for 'https://github.com/foo'", "fetch")
	if e.Kind != model.ErrAuthFailed {
		t.Errorf("expected ErrAuthFailed, got %v", e.Kind)
	}
}

func TestClassifyError_NoNetwork(t *testing.T) {
	e := git.ClassifyError("fatal: Could not resolve host: github.com", "fetch")
	if e.Kind != model.ErrNoNetwork {
		t.Errorf("expected ErrNoNetwork, got %v", e.Kind)
	}
}

func TestClassifyError_PushRejected(t *testing.T) {
	e := git.ClassifyError("! [rejected]  main -> main (fetch first)\nUpdates were rejected", "push")
	if e.Kind != model.ErrPushRejected {
		t.Errorf("expected ErrPushRejected, got %v", e.Kind)
	}
}

func TestClassifyError_StashConflict(t *testing.T) {
	e := git.ClassifyError("CONFLICT (content): Merge conflict in README", "stash pop")
	if e.Kind != model.ErrStashConflict {
		t.Errorf("expected ErrStashConflict, got %v", e.Kind)
	}
}

func TestClassifyError_StashConflictWrongStep(t *testing.T) {
	// CONFLICT in a non-stash-pop context should not classify as ErrStashConflict
	e := git.ClassifyError("CONFLICT (content): Merge conflict in README", "pull")
	if e.Kind == model.ErrStashConflict {
		t.Error("should not classify as ErrStashConflict for pull step")
	}
}

func TestClassifyError_Unknown(t *testing.T) {
	e := git.ClassifyError("some completely unknown error message", "fetch")
	if e.Kind != model.ErrUnknown {
		t.Errorf("expected ErrUnknown, got %v", e.Kind)
	}
	if e.Message != "some completely unknown error message" {
		t.Errorf("unexpected message: %q", e.Message)
	}
}

func TestClassifyError_Messages(t *testing.T) {
	const unreachable = "could not reach remote"
	tests := []struct{ name, stderr, step, want string }{
		{"ssh refused", "ssh: connect to host h port 22: Connection refused\nfatal: Could not read from remote repository.", "fetch", unreachable},
		{"https refused", "fatal: unable to access 'https://h/': Failed to connect to h port 443 after 1 ms: Couldn't connect to server", "fetch", unreachable},
		{"no route", "ssh: connect to host h port 22: No route to host", "fetch", unreachable},
		{"remote hook", "remote: policy text\nTo /r\n ! [remote rejected] main -> main (pre-receive hook declined)\nerror: failed to push some refs", "push", "push rejected by remote - pre-receive hook declined"},
		{"rebase progress", "Rebasing (1/2)\rRebasing (2/2)\rerror: gpg failed to sign the data", "rebase", "error: gpg failed to sign the data"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := git.ClassifyError(tt.stderr, tt.step).Message; got != tt.want {
				t.Errorf("expected %q, got %q", tt.want, got)
			}
		})
	}
}

func TestFetch_AsksForEnglishMessages(t *testing.T) {
	// ARRANGE
	dir := t.TempDir()
	initRepo(t, dir)
	seen := filepath.Join(t.TempDir(), "seen")
	t.Setenv("LANGUAGE", "de")
	useSSHCommand(t, dir, "echo \"$LANGUAGE\" > '"+seen+"'; exit 1")

	// ACT
	git.Fetch(t.Context(), dir)

	// ASSERT
	content, err := os.ReadFile(seen)
	must(t, err)
	if strings.TrimSpace(string(content)) != "C" {
		t.Errorf("expected LANGUAGE=C, got %q", content)
	}
}
