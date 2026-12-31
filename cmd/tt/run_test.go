package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const runMainEnv = "TORTUGA_TEST_RUN_MAIN"

// TestMain lets the test binary act as tt, so tests can observe exit codes and
// signals of a real process.
func TestMain(m *testing.M) {
	if os.Getenv(runMainEnv) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestRun_FailedFetchExitsNonZero(t *testing.T) {
	for _, flag := range []string{"-y", "-i", "-n"} {
		t.Run(flag, func(t *testing.T) {
			// ARRANGE
			clone := newClone(t)
			gitRun(t, clone, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing"))

			// ACT
			out, err := ttCommand(flag, clone).CombinedOutput()

			// ASSERT
			if code := exitCodeOf(t, err); code != 1 {
				t.Errorf("expected exit code 1, got %d\n%s", code, out)
			}
		})
	}
}

func TestRun_InterruptRestoresLocalChanges(t *testing.T) {
	// ARRANGE
	clone := newClone(t)
	writeFile(t, filepath.Join(clone, "local"), "committed")
	gitRun(t, clone, "add", ".")
	gitRun(t, clone, "commit", "-m", "local")
	writeFile(t, filepath.Join(clone, "README"), "uncommitted")
	started := filepath.Join(t.TempDir(), "started")
	writeFile(t, filepath.Join(clone, ".git", "hooks", "pre-push"), "#!/bin/sh\ntouch '"+started+"'\nsleep 10\n")
	cmd := ttCommand("-y", clone)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitForFile(t, started)
	interrupted := time.Now()

	// ACT
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()

	// ASSERT
	if code := exitCodeOf(t, err); code != 1 {
		t.Errorf("expected exit code 1, got %d", code)
	}
	if elapsed := time.Since(interrupted); elapsed > 5*time.Second {
		t.Errorf("expected the push to be stopped, tt ran for another %v", elapsed)
	}
	content, _ := os.ReadFile(filepath.Join(clone, "README"))
	if string(content) != "uncommitted" {
		t.Errorf("uncommitted change was not restored, README is %q", content)
	}
	if stashes := gitRun(t, clone, "stash", "list"); stashes != "" {
		t.Errorf("expected no stash entries, got %q", stashes)
	}
}

func TestRun_PipedOutputIsPlain(t *testing.T) {
	// ARRANGE
	clone := newClone(t)
	writeFile(t, filepath.Join(clone, "local"), "committed")
	gitRun(t, clone, "add", ".")
	gitRun(t, clone, "commit", "-m", "local")

	// ACT
	out, err := ttCommand("-y", clone).CombinedOutput()

	// ASSERT
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.ContainsAny(string(out), "\x1b\r⠋") {
		t.Errorf("expected no control codes or spinner, got %q", out)
	}
	if tables := strings.Count(string(out), "REPOSITORY"); tables != 2 {
		t.Errorf("expected one table per phase, got %d\n%s", tables, out)
	}
}

func ttCommand(args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), runMainEnv+"=1")
	return cmd
}

func exitCodeOf(t *testing.T, err error) int {
	t.Helper()
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatal(err)
	}
	return exitErr.ExitCode()
}

// newClone returns a clone of a new remote with one commit.
func newClone(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, role := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+role+"_NAME", "Test")
		t.Setenv("GIT_"+role+"_EMAIL", "test@example.com")
	}

	base := t.TempDir()
	clone := filepath.Join(base, "clone")
	gitRun(t, base, "init", "--bare", "-b", "main", "remote.git")
	gitRun(t, base, "clone", "remote.git", clone)
	writeFile(t, filepath.Join(clone, "README"), "base")
	gitRun(t, clone, "add", ".")
	gitRun(t, clone, "commit", "-m", "init")
	gitRun(t, clone, "push", "origin", "HEAD")
	return clone
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return
		}
	}
	t.Fatalf("%s was not created", path)
}
