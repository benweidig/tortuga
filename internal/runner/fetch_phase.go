// Package runner executes git operations concurrently. It owns all goroutines
// and semaphore logic, and reports progress through a serial onUpdate callback
// so callers (the ui package) never need to synchronise against each other.
package runner

import (
	"context"
	"sync"

	"github.com/benweidig/tortuga/v3/internal/git"
	"github.com/benweidig/tortuga/v3/internal/model"
)

// repoUpdate carries a single state snapshot from a worker goroutine to the
// serial drain loop. Using an index rather than a pointer keeps Repo as a
// plain value type and avoids any data races on the slice.
type repoUpdate struct {
	index int
	repo  model.Repo
}

// RunFetchPhase concurrently fetches status for every repo and calls onUpdate after
// each state change. It blocks until all repos are done. onUpdate is always
// called serially - the caller does not need to synchronise it. Cancelling ctx
// stops running fetches and lets the remaining ones fail.
func RunFetchPhase(ctx context.Context, repos []model.Repo, sem chan struct{}, onUpdate func(idx int, repo model.Repo)) {
	updates := make(chan repoUpdate, len(repos))
	locks := repoLocks(repos)

	var wg sync.WaitGroup
	for i, repo := range repos {
		wg.Go(func() {
			// Lock before taking a slot, so a waiting worktree does not block one.
			lock := locks[repo.CommonDir]
			lock.Lock()
			defer lock.Unlock()

			sem <- struct{}{}
			defer func() { <-sem }()

			repo.FetchStatus = model.FetchRunning
			updates <- repoUpdate{i, repo}

			updates <- repoUpdate{i, fetchRepo(ctx, repo)}
		})
	}

	go func() {
		wg.Wait()
		close(updates)
	}()

	for u := range updates {
		onUpdate(u.index, u.repo)
	}
}

// fetchRepo returns repo with the state after a fetch.
func fetchRepo(ctx context.Context, repo model.Repo) model.Repo {
	failed := func(gitErr *model.GitError) model.Repo {
		repo.FetchStatus = model.FetchError
		repo.Err = gitErr
		return repo
	}
	unknown := func(err error) model.Repo {
		return failed(&model.GitError{Kind: model.ErrUnknown, Message: err.Error()})
	}

	if gitErr := git.Fetch(ctx, repo.Path); gitErr != nil {
		return failed(gitErr)
	}

	// A repo without commits has no head and no upstream to sync with.
	repo.Head, _ = git.Head(repo.Path)

	var err error
	if repo.Tracking, err = git.Tracking(repo.Path); err != nil {
		return unknown(err)
	}

	if repo.InProgress, err = git.InProgress(repo.Path); err != nil {
		return unknown(err)
	}

	if repo.Status, err = git.GetStatus(repo.Path); err != nil {
		return unknown(err)
	}

	repo.FetchStatus = model.FetchDone
	return repo
}
