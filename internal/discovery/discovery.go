package discovery

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/benweidig/tortuga/v3/internal/git"
	"github.com/benweidig/tortuga/v3/internal/model"
)

var ErrNoRepos = errors.New("no git repositories found")

// FindRepos discovers git repositories relative to root using three strategies
// in order, stopping at the first that produces results:
//
//  1. Root is itself a git repo
//  2. Direct children of root are git repos
//  3. Walk upward from root to find a parent repo
//
// Unless noIgnores is true, any repository containing a ".tortugaignore" file
// is excluded. For strategies 1 and 3 this means ErrNoRepos is returned. For
// strategy 2 only the ignored children are dropped; if all children are
// ignored ErrNoRepos is returned rather than falling through to strategy 3.
//
// A root that is not a directory is an error, so a mistyped path never selects
// a parent repo.
func FindRepos(root string, noIgnores bool) ([]model.Repo, error) {
	// The upward search needs all parent directories in the path.
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("cannot resolve directory: %w", err)
	}

	if info, err := os.Stat(root); err != nil {
		return nil, fmt.Errorf("cannot open directory: %w", err)
	} else if !info.IsDir() {
		return nil, fmt.Errorf("not a directory: %s", root)
	}

	if isGitRepo(root) {
		if !noIgnores && isIgnored(root) {
			return nil, ErrNoRepos
		}
		return reposFrom([]string{root}), nil
	}

	if children, err := gitChildren(root); err == nil && len(children) > 0 {
		if !noIgnores {
			children = filterIgnored(children)
		}
		if len(children) > 0 {
			return reposFrom(children), nil
		}
		return nil, ErrNoRepos
	}

	if ancestor, err := findAncestorRepo(root); err == nil {
		if !noIgnores && isIgnored(ancestor) {
			return nil, ErrNoRepos
		}
		return reposFrom([]string{ancestor}), nil
	}

	return nil, ErrNoRepos
}

// isIgnored reports whether path contains a ".tortugaignore" file.
func isIgnored(path string) bool {
	_, err := os.Stat(filepath.Join(path, ".tortugaignore"))
	return err == nil
}

// filterIgnored returns a new slice with any paths containing ".tortugaignore" removed.
func filterIgnored(paths []string) []string {
	result := make([]string, 0, len(paths))
	for _, p := range paths {
		if !isIgnored(p) {
			result = append(result, p)
		}
	}
	return result
}

// isGitRepo reports whether path contains a .git entry (file or directory).
func isGitRepo(path string) bool {
	_, err := os.Stat(filepath.Join(path, ".git"))
	return err == nil
}

// gitChildren returns the paths of direct children of root that are git repos,
// in the order returned by os.ReadDir (alphabetical). Links to repos are
// included, unless the same repo is already in the result.
func gitChildren(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}

	// Real directories are collected first, so they win over links to them.
	seen := make(map[string]bool)
	for _, e := range entries {
		if e.IsDir() {
			if target, err := filepath.EvalSymlinks(filepath.Join(root, e.Name())); err == nil {
				seen[target] = true
			}
		}
	}

	var paths []string
	for _, e := range entries {
		child := filepath.Join(root, e.Name())

		if !e.IsDir() {
			if e.Type()&os.ModeSymlink == 0 {
				continue
			}

			target, err := filepath.EvalSymlinks(child)
			if err != nil || seen[target] {
				continue
			}
			seen[target] = true
		}

		if isGitRepo(child) {
			paths = append(paths, child)
		}
	}

	return paths, nil
}

// findAncestorRepo walks upward from path until it finds a directory containing
// .git, stopping at the filesystem root.
func findAncestorRepo(path string) (string, error) {
	for {
		parent := filepath.Dir(path)

		if parent == path {
			// Reached filesystem root without finding a repo
			return "", ErrNoRepos
		}
		path = parent

		if isGitRepo(path) {
			return path, nil
		}
	}
}

// reposFrom builds a []model.Repo from a list of paths, detecting the branch
// and the shared git directory for each.
func reposFrom(paths []string) []model.Repo {
	repos := make([]model.Repo, 0, len(paths))

	for _, p := range paths {
		branch, err := git.LocalBranch(p)

		if err != nil {
			// Detached HEAD — LocalBranch returns an error and the SHA/descriptor
			branch = "(detached)"
		}

		commonDir, err := git.CommonDir(p)
		if err != nil {
			// The fetch phase reports why git cannot read the repo.
			commonDir = p
		}

		repos = append(repos, model.Repo{
			Path:      p,
			Name:      filepath.Base(p),
			Branch:    branch,
			CommonDir: commonDir,
		})
	}

	return repos
}
