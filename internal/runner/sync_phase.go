package runner

import (
	"context"
	"sync"

	"github.com/benweidig/tortuga/v3/internal/git"
	"github.com/benweidig/tortuga/v3/internal/model"
)

// RunSyncPhase concurrently executes sync work for every repo and calls onUpdate
// after each step. push controls whether ahead commits are pushed.
// Blocks until all repos are done. onUpdate is always called serially.
// Cancelling ctx stops running pushes and starts no further step, but stashed
// changes are still restored.
func RunSyncPhase(ctx context.Context, repos []model.Repo, push bool, sem chan struct{}, onUpdate func(idx int, repo model.Repo)) {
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

			runWork(ctx, i, repo, push, updates)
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

func runWork(ctx context.Context, idx int, r model.Repo, push bool, updates chan<- repoUpdate) {
	if ctx.Err() != nil {
		r.WorkStatus = model.WorkError
		r.Err = &model.GitError{Kind: model.ErrInterrupted, Message: "sync interrupted"}
		updates <- repoUpdate{idx, r}
		return
	}

	// The user can start an operation after the fetch, while the prompt is open.
	if gitErr := git.CheckNotInProgress(r.Path); gitErr != nil {
		r.WorkStatus = model.WorkError
		r.Err = gitErr
		updates <- repoUpdate{idx, r}
		return
	}

	// Only what the table showed may be rebased or pushed.
	branch, _ := git.LocalBranch(r.Path)
	head, _ := git.Head(r.Path)
	if branch != r.Branch || head != r.Head {
		r.WorkStatus = model.WorkError
		r.Err = &model.GitError{Kind: model.ErrChanged, Message: "changed since fetch - run tt again"}
		updates <- repoUpdate{idx, r}
		return
	}

	status, err := git.GetStatus(r.Path)
	if err != nil {
		r.WorkStatus = model.WorkError
		r.Err = &model.GitError{Kind: model.ErrUnknown, Message: err.Error()}
		updates <- repoUpdate{idx, r}
		return
	}
	r.Status = status

	stash := ""

	// A push does not touch the working tree.
	if r.NeedsRebase() && r.Status.IsDirty() {
		r.WorkStatus = model.WorkStashing
		updates <- repoUpdate{idx, r}

		commit, err := git.Stash(r.Path)
		if err != nil {
			r.WorkStatus = model.WorkError
			r.Err = &model.GitError{Kind: model.ErrUnknown, Message: err.Error()}
			updates <- repoUpdate{idx, r}
			return
		}
		stash = commit
	}

	if r.NeedsRebase() {
		r.WorkStatus = model.WorkPulling
		updates <- repoUpdate{idx, r}

		if gitErr := git.Rebase(ctx, r.Path); gitErr != nil {
			r.WorkStatus = model.WorkError
			r.Err = gitErr
			updates <- repoUpdate{idx, r}
			if stash != "" {
				unstash(idx, r, stash, updates)
			}
			return
		}
	}

	if r.NeedsPush() && push {
		r.WorkStatus = model.WorkPushing
		updates <- repoUpdate{idx, r}

		if gitErr := git.Push(ctx, r.Path); gitErr != nil {
			r.WorkStatus = model.WorkError
			r.Err = gitErr
			updates <- repoUpdate{idx, r}
			if stash != "" {
				unstash(idx, r, stash, updates)
			}
			return
		}
	}

	if stash != "" {
		unstash(idx, r, stash, updates)
		return
	}

	r.WorkStatus = model.WorkDone
	updates <- repoUpdate{idx, r}
}

func unstash(idx int, r model.Repo, stash string, updates chan<- repoUpdate) {
	// Snapshot the state before transitioning to WorkUnstashing so we can
	// restore it if stash pop succeeds but the earlier operation had failed.
	// Without this, a successful pop would overwrite WorkError with WorkDone,
	// hiding the failure in the status cell.
	prevStatus := r.WorkStatus
	prevErr := r.Err

	r.WorkStatus = model.WorkUnstashing
	updates <- repoUpdate{idx, r}

	if gitErr := git.StashPop(r.Path, stash); gitErr != nil {
		r.WorkStatus = model.WorkError
		r.Err = gitErr
		if prevErr != nil {
			r.Err = &model.GitError{Kind: prevErr.Kind, Message: prevErr.Message + "; " + gitErr.Message}
		}
	} else if prevStatus == model.WorkError {
		r.WorkStatus = model.WorkError
		r.Err = prevErr
	} else {
		r.WorkStatus = model.WorkDone
	}
	updates <- repoUpdate{idx, r}
}
