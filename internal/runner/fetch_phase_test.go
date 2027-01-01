package runner_test

import (
	"path/filepath"
	"testing"

	"github.com/benweidig/tortuga/v3/internal/model"
	"github.com/benweidig/tortuga/v3/internal/ui"
)

func TestRunFetchPhase_ReportsUnfinishedMerge(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	f.git(f.clone, "checkout", "-b", "feature")
	f.write(filepath.Join(f.clone, "feature.txt"), "feature")
	f.git(f.clone, "add", ".")
	f.git(f.clone, "commit", "-m", "feature")
	f.git(f.clone, "checkout", "main")
	f.git(f.clone, "merge", "--no-ff", "--no-commit", "feature")
	f.pushUpstream("main", "upstream.txt", "new")

	// ACT
	repos := f.fetch()

	// ASSERT
	if repos[0].FetchStatus != model.FetchDone || repos[0].InProgress != "merge" {
		t.Errorf("expected a merge in progress, got status %v, %q", repos[0].FetchStatus, repos[0].InProgress)
	}
	if work := ui.FilterRepos(repos, ui.ActionSync); len(work) != 0 {
		t.Errorf("expected the repo to be left out of the sync, got %v", work)
	}
}

func TestRunFetchPhase_FetchesPushRemote(t *testing.T) {
	// ARRANGE
	f := newFixture(t)
	fork := f.addFork()
	f.git(f.clone, "fetch", "fork")
	f.commit("local.txt")
	head := f.git(f.clone, "rev-parse", "HEAD")
	// The commit reaches the fork without updating the clone's fork branch.
	f.git(f.clone, "push", fork, "main")

	// ACT
	repos := f.fetch()

	// ASSERT
	if repos[0].Ahead != 0 {
		t.Errorf("expected ahead=0, got %d", repos[0].Ahead)
	}
	if got := f.git(f.clone, "rev-parse", "refs/remotes/fork/main"); got != head {
		t.Errorf("expected fork/main at %s, got %s", head, got)
	}
}
