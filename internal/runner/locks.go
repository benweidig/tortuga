package runner

import (
	"sync"

	"github.com/benweidig/tortuga/v3/internal/model"
)

// repoLocks returns one mutex per git directory. Worktrees of the same
// repository share their refs and their stash, so work on them must not overlap.
func repoLocks(repos []model.Repo) map[string]*sync.Mutex {
	locks := make(map[string]*sync.Mutex, len(repos))
	for _, repo := range repos {
		if locks[repo.CommonDir] == nil {
			locks[repo.CommonDir] = &sync.Mutex{}
		}
	}
	return locks
}
