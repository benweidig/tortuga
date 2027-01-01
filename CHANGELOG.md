# Changelog

## v3.1.0 - Happy New Year

- `[NEW]` A Nix flake: `nix run github:benweidig/tortuga`.

- `[NEW]` Links to repositories are followed.
  Each repository is listed once.

- `[NEW]` The push remote is fetched too when it differs from the upstream remote, as in a fork.

- `[NEW]` Refused connections and pushes rejected by a remote hook have a clear message.

- `[CHANGE]` `go install` has a new path and names the program `tt`:
  `go install github.com/benweidig/tortuga/v3/cmd/tt@latest`.
  The old path installs v2.0.0.

- `[CHANGE]` Without a terminal, such as in a pipe or a log file, each phase prints one plain table when it is finished.

- `[CHANGE]` A branch without a clear push target is compared with the remote branch of the same name and rebased, but not pushed.

- `[CHANGE]` A branch that tracks another branch, such as `main`, and is already pushed under its own name is no longer rebased.
  New commits are still pushed.

- `[CHANGE]` Changes are stashed only before a rebase, no longer for a push.
  Staged changes are staged again afterwards.

- `[CHANGE]` Repositories with an unfinished merge, rebase, cherry-pick or revert are skipped.

- `[CHANGE]` A repository whose branch or latest commit changed since the fetch is skipped.

- `[CHANGE]` Git never asks for a password.
  A repository that needs one fails instead of blocking the run.

- `[CHANGE]` A single fetch or push stops after 10 minutes.

- `[CHANGE]` A second directory and a directory that does not exist are errors.

- `[CHANGE]` If every fetch fails, `tt` exits with 1.

- `[CHANGE]` The `.deb` package and the PKGBUILD depend on `git`.

- `[FIX]` Local merge commits are kept by the rebase.
  They were flattened before.

- `[FIX]` Worktrees of the same repository could lose local changes or restore them into the wrong worktree.

- `[FIX]` An older stash entry could be restored instead of the one `tt` created.

- `[FIX]` A rebase that stopped on a conflict stayed unfinished.
  It is now aborted, and local changes are restored.

- `[FIX]` Ctrl-C stops a running fetch or push and restores stashed changes before `tt` exits.

- `[FIX]` Flags after the directory were ignored.

- `[FIX]` Long rows broke the display in narrow terminals.

- `[FIX]` Errors were not recognised when Git used another language than English.

## v3.0.3 - Don't Ask

- `[FIX]` `tt` no longer asks what to do if there is nothing to do (#14).

## v3.0.2 - Two Flags and a Fix

- `[NEW]` Add `--incoming-only`/`-i`.

- `[NEW]` Ignore repositories that contain a `.tortugaignore` file. `--no-ignores` overrides it.

- `[FIX]` The PKGBUILD template produces a valid file.

## v3.0.1 - The Little Things

- `[CHANGE]` Render the full table after the work is done.

- `[FIX]` Checkmarks are no longer faint.

- `[FIX]` The status no longer flickers during sync.

- `[NEW]` Detect conflicts when stashed changes are restored.

## v3.0.0 - The Rewrite

- `[CHANGE]` Rewrite most of the code to reduce dependencies and complexity.

- `[NEW]` Run at most 8 Git operations at once.

- `[CHANGE]` Drop Windows support.

Older versions are described in the [GitHub releases](https://github.com/benweidig/tortuga/releases).
