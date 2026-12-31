package runner_test

import (
	"path/filepath"
	"testing"

	"github.com/benweidig/tortuga/internal/model"
	"github.com/benweidig/tortuga/internal/ui"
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
