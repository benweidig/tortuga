package git

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/benweidig/tortuga/v3/internal/model"
)

// branchRefs names the remote branches that belong to the current branch.
type branchRefs struct {
	upstream       string // full ref name, empty if none is configured
	push           string // full ref name that git push updates
	upstreamRemote string
	pushRemote     string
	canPush        bool // false if git push refuses because its target is unclear
}

func currentBranchRefs(path string) (branchRefs, error) {
	branch, _, err := runGit(path, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		// A detached HEAD has no upstream.
		return branchRefs{}, nil
	}

	const format = "%(upstream)%00%(push)%00%(upstream:remotename)%00%(push:remotename)"
	stdout, stderr, err := runGit(path, "for-each-ref", "--format="+format, branch)
	if err != nil {
		return branchRefs{}, fmt.Errorf("git for-each-ref: %s", firstLine(stderr))
	}

	// A branch without commits is not listed.
	fields := strings.Split(stdout, "\x00")
	if len(fields) != 4 {
		return branchRefs{}, nil
	}

	refs := branchRefs{
		upstream:       fields[0],
		push:           fields[1],
		upstreamRemote: fields[2],
		pushRemote:     fields[3],
		canPush:        fields[1] != "",
	}

	if refs.push == "" {
		refs.push = "refs/remotes/" + refs.pushRemote + "/" + strings.TrimPrefix(branch, "refs/heads/")
		refs.canPush = refs.pushRemote != refs.upstreamRemote && hasSimplePushDefault(path)
	}

	return refs, nil
}

// hasSimplePushDefault reports whether push.default is "simple", the default.
// With it, git push uses the branch's own name when the push remote differs from
// the upstream remote, but git reports no push target for the branch.
func hasSimplePushDefault(path string) bool {
	value, _, _ := runGit(path, "config", "--get", "push.default")
	return value == "" || value == "simple"
}

// Fetch updates the upstream remote and the push remote of the current branch.
// Without an upstream it runs a plain git fetch.
func Fetch(ctx context.Context, path string) *model.GitError {
	if gitErr := runNetwork(ctx, path, "fetch", "fetch", "--quiet"); gitErr != nil {
		return gitErr
	}

	refs, err := currentBranchRefs(path)
	if err != nil {
		return &model.GitError{Kind: model.ErrUnknown, Message: err.Error()}
	}

	if refs.upstream == "" || refs.pushRemote == refs.upstreamRemote || !isRemote(path, refs.pushRemote) {
		return nil
	}

	return runNetwork(ctx, path, "fetch", "fetch", "--quiet", refs.pushRemote)
}

// isRemote reports whether name is a configured remote. A push remote can also
// be a plain URL, which has no remote branches to update.
func isRemote(path, name string) bool {
	stdout, _, _ := runGit(path, "remote")
	return slices.Contains(strings.Split(stdout, "\n"), name)
}

// Tracking compares the current branch with its upstream and its push target.
func Tracking(path string) (model.Tracking, error) {
	refs, err := currentBranchRefs(path)
	if err != nil {
		return model.Tracking{}, err
	}

	if refs.upstream == "" || !refExists(path, refs.upstream) {
		return model.Tracking{NoUpstream: true}, nil
	}

	tracking := model.Tracking{NoPushTarget: !refs.canPush}

	tracking.Behind, err = revListCount(path, "HEAD.."+refs.upstream)
	if err != nil {
		return model.Tracking{}, err
	}

	// A branch that was never pushed is compared with its upstream.
	pushed := refs.upstream
	if refExists(path, refs.push) {
		pushed = refs.push
	}

	tracking.Ahead, err = revListCount(path, pushed+"..HEAD")
	if err != nil {
		return model.Tracking{}, err
	}

	if tracking.Behind > 0 && pushed != refs.upstream {
		count, err := revListCount(path, refs.upstream+".."+pushed)
		if err != nil {
			return model.Tracking{}, err
		}
		tracking.PushedElsewhere = count > 0
	}

	return tracking, nil
}

func refExists(path, ref string) bool {
	_, _, err := runGit(path, "rev-parse", "--verify", "--quiet", ref)
	return err == nil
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
