package git

import (
	"regexp"
	"strings"

	"github.com/benweidig/tortuga/v3/internal/model"
)

// remoteRejection matches the reason in "! [remote rejected] main -> main (reason)".
var remoteRejection = regexp.MustCompile(`\[remote rejected\].*\((.+)\)`)

// ClassifyError maps git stderr output to a GitError with a human-readable message.
// step is the operation name ("fetch", "pull", "push", "stash", "stash pop") and is
// used to disambiguate patterns that can appear in multiple contexts.
func ClassifyError(stderr, step string) *model.GitError {
	s := stderr

	// The output of a remote hook can contain any text, so this comes first.
	if match := remoteRejection.FindStringSubmatch(s); match != nil {
		return &model.GitError{
			Kind:    model.ErrPushRejected,
			Message: "push rejected by remote - " + match[1],
		}
	}

	if containsAny(s, "Authentication failed", "Permission denied (", "could not read Username", "could not read Password") {
		return &model.GitError{
			Kind:    model.ErrAuthFailed,
			Message: "authentication failed — check credentials",
		}
	}

	if containsAny(s, "Repository not found") || (strings.Contains(s, "repository '") && strings.Contains(s, "not found")) {
		return &model.GitError{
			Kind:    model.ErrRepoNotFound,
			Message: "remote repository not found",
		}
	}

	if containsAny(s, "Could not resolve host", "Connection timed out", "Operation timed out", "unable to connect",
		"Connection refused", "Failed to connect to", "No route to host", "Network is unreachable") {
		return &model.GitError{
			Kind:    model.ErrNoNetwork,
			Message: "could not reach remote",
		}
	}

	if strings.Contains(s, "Not possible to fast-forward") {
		return &model.GitError{
			Kind:    model.ErrNotFastForward,
			Message: "cannot fast-forward — branches have diverged",
		}
	}

	if step == "stash pop" && strings.Contains(s, "CONFLICT") {
		return &model.GitError{
			Kind:    model.ErrStashConflict,
			Message: "stash pop conflict — changes preserved in stash",
		}
	}

	if containsAny(s, "[rejected]", "Updates were rejected") {
		return &model.GitError{
			Kind:    model.ErrPushRejected,
			Message: "push rejected — pull first",
		}
	}

	if containsAny(s, "no upstream branch", "no tracking information") {
		return &model.GitError{
			Kind:    model.ErrNoUpstream,
			Message: "no upstream branch configured",
		}
	}

	// Fallback: use first non-empty line of stderr
	msg := firstLine(stderr)

	return &model.GitError{
		Kind:    model.ErrUnknown,
		Message: msg,
	}
}

func containsAny(s string, substrings ...string) bool {
	for _, sub := range substrings {
		if strings.Contains(s, sub) {
			return true
		}
	}

	return false
}

// firstLine returns the first line that is neither empty nor rebase progress.
func firstLine(s string) string {
	for line := range strings.FieldsFuncSeq(s, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimSpace(line)

		if line != "" && !strings.HasPrefix(line, "Rebasing (") {
			return line
		}
	}

	return s
}
