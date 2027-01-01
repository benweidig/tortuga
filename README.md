![CI Workflow](https://github.com/benweidig/tortuga/actions/workflows/ci.yml/badge.svg)

# Tortuga 🐢

**Fast, parallel Git operations across multiple repositories**

Tortuga is a modern CLI tool for managing multiple Git repositories simultaneously.
It can fetch, rebase, and push changes across all your repositories with a single command, providing real-time progress updates.

![Tortuga Mascot](mascot.png)  

The name comes from the [West Indian island "Tortuga"](https://en.wikipedia.org/wiki/Tortuga_(Haiti)) (turtle island), which was a major center and haven of Caribbean piracy, hence the mascot.

---

## Features

*   **Parallel Operations**:\
     Process multiple repositories concurrently for maximum speed.
     Five by default, controllable via flag.

*   **Real-time Progress**:\
    Live updates showing the status of each repository as it gathers them.

*   **Smart Sync Options**:
    Choose between full sync or incoming-only updates.

*   **Colors**:
    Color-coded status with clear visual indicators.
    Can be disabled, and the tool respect `NO_COLOR`.

*   **Thread-safe**:
    Modern Go concurrency patterns with channels and errgroup

*   **Best-erffort**:
    Continue processing even if some repositories fail.

---

## Installation

### macOS (Homebrew)

```bash
brew install benweidig/homebrew-tap/tortuga
```

**From Source:**

```bash
go install github.com/benweidig/tortuga/v3/cmd/tt@latest
```

### Linux

**Pre-built Binaries:**

Download from [releases](https://github.com/benweidig/tortuga/releases) or use the provided `.deb` packages for Debian/Ubuntu.

**Arch Linux:**

Not available on AUR (yet).

Install directly from the latest release:

```bash
# CREATE TEMPORARY DIRECTORY
tortuga_tmp="$(mktemp -d)" \
&& pushd "${tortuga_tmp}"

# DOWNLOAD AND INSTALL
curl -fsSL https://github.com/benweidig/tortuga/releases/latest/download/PKGBUILD -O \
&& makepkg -si

# GO BACK TO PREVIOUS LOCATION AND CLEAN UP
popd
rm -rf -- "${tortuga_tmp}"
```

### Nix

Run it without installing:

```bash
nix run github:benweidig/tortuga
```

In a NixOS flake, add the input:

```nix
inputs.tortuga = {
  url = "github:benweidig/tortuga";
  inputs.nixpkgs.follows = "nixpkgs";
};
```

Then add the package, for example to `environment.systemPackages`:

```nix
inputs.tortuga.packages.${pkgs.stdenv.hostPlatform.system}.default
```

`nix flake update tortuga` installs the latest commit.
To stay on a release, add its tag to the URL, such as `github:benweidig/tortuga/<tag>`.
Linux and Macs with Apple silicon are supported.

---

## How to Use

```bash
# Check all repositories in current directory
tt

# Check repositories in specific path
tt /path/to/my/projects

# Auto-sync all changes without prompting
tt --yes
```

---

## How It Works

1.  **Discovery**:\
    Tortuga scans the target directory according to a specific order:
    *   Root is itself a git repo
    *   Direct children of root are git repos, including links to repos
    *   Walk upward from root to find a parent repo

2.  **Fetch**:\
    Parallel fetch from the upstream and push remotes of the current branch

3.  **Status Display**:
    Real-time status showing incoming/outgoing commits and local changes

4.  **Interactive Sync**: Choose your sync strategy:
    *   `y`: Full sync (stash, pull+rebase, push, unstash)
    *   `i`: Incoming only (stash, pull+rebase, unstash)
    *   `n`: No sync (just show status)

Tortuga skips repositories with an unfinished merge, rebase, cherry-pick or revert.
If a rebase hits a conflict, Tortuga aborts it and restores your local changes.
A rebase keeps local merge commits.

A feature branch that tracks `main` but is already pushed under its own name is not rebased.
A rebase would rewrite the pushed commits.
New local commits are still pushed.

With the row note `no push target`, Git cannot tell where to push the branch.
Tortuga still rebases it, but never pushes it.

Tortuga reads each repository again before it syncs it.
If its branch or latest commit changed since the fetch, the repository is skipped.

Press `Ctrl-C` to stop a run.
Stashed changes are restored before Tortuga exits.
A second `Ctrl-C` exits at once and can leave changes in `git stash`.

---

## Configuration

### Command Line Options

| Flag              | Short | Description                                     |
| ----------------- | ----- | ----------------------------------------------- |
| `--monochrome`    | `-m`  | Disable ANSI colors                             |
| `--yes`           | `-y`  | Automatically accept sync prompts               |
| `--incoming-only` | `-i`  | Skip prompt, pull+rebase only (no push)         |
| `--no`            | `-n`  | Fetch only (default if stdout is not a TTY)     |
| `--jobs`          | `-j`  | Max. concurrent Git operations (default: 5)     |
| `--no-ignores`    |       | Include repos that have a `.tortugaignore` file |
| `--help`          | `-h`  | Display help                                    |
| `--version`       |       | Show version                                    |

### Ignoring Repositories

Place a `.tortugaignore` file in any repository to exclude it from discovery:

```bash
touch /path/to/repo/.tortugaignore
```

This works for all three discovery strategies (root repo, child repos, ancestor repo).
Use `--no-ignores` to override all ignore files in a single run.

### Git Credentials

Tortuga performs operations asynchronously across multiple repositories, so it _cannot_ prompt for credentials interactively.
A repository that needs a prompt fails with an error.
A single fetch or push stops after 10 minutes.

Ensure your Git credentials are configured via:

*   **SSH Keys**:\
    Recommended for seamless authentication

*   **Git Credential Helper**:\
    `git config credential.helper store`

*   **Git Credential Cache**:\
    `git config credential.helper cache`

### Color Support

Colors are automatically detected and disabled when:

*   Terminal doesn't support ANSI colors
*   `NO_COLOR` environment variable is set
*   `--monochrome` flag is used

---

## Building from Source

### Requirements

- Go 1.26.1 or newer
- [just](https://just.systems) to run the recipes

### Build

```bash
git clone https://github.com/benweidig/tortuga.git
cd tortuga
just build
```

### Development

```bash
just               # List all recipes
just all           # Clean, format, vet, test, staticcheck, build
just test          # Run tests, takes flags such as -race
just fmt           # Format code
just vet           # Run go vet
just staticcheck   # Run staticcheck (if installed)
```

### Updating the Nix Flake

`vendorHash` in `packaging/package.nix` is a checksum of the Go modules.
It usually changes when `go.mod` changes, also in a Dependabot pull request.
The CI job "Build the flake" then fails with a hash mismatch:

1. Copy the hash after `got:` from the log. Without CI, `nix build` prints it too.
2. Set it as `vendorHash` in `packaging/package.nix`.
3. Commit it to the same branch, and merge when the job passes.

`nix flake update` updates nixpkgs, and with it the Go version of the Nix build.
Run `nix build` afterwards, which also runs the tests.

### Release

1. Set `Version` in `version/version.go` and describe the changes in `CHANGELOG.md`.
2. Commit, then push a tag with the same version, such as `v3.1.0`.
3. GitHub Actions runs the tests, builds all packages and creates a draft release.
4. Check the draft and publish it.
5. Copy `tortuga.rb` from the release into the Homebrew tap.

`just release` builds the same packages locally. It needs `dpkg-deb`.

---

## AI Disclosure

This project originated as a 100% human project, as AI wasn't prevalent at the time.
I'm not a Go developer by trade, so I use AI as a _co-developer_ for assistance.

It's still human architecture decisions, with AI filling the gaps I'm not well versed in.
Brainstorming, proof-of-concepts, lending a hand with writing unit tests, or code review are areas where AI can effectively help.
But nothing beats a final human review to refine, and most importantly, to verify.

---

## License

MIT. See [LICENSE](LICENSE).

---

## Acknowledgments

*   Mascot design [based on Gopherize.me](https://gopherize.me/gopher/79e06dc4b7a8669c8aa0d6381af7f02f5474e3b7)

*   Git logo by [Jason Long](https://git-scm.com/downloads/logos) under CC BY 3.0

*   Original UI inspiration from [gosuri/uilive](https://github.com/gosuri/uilive) (MIT License)

---

## Contributing

Contributions are welcome!

Please feel free to submit a Pull Request.
For major changes, please open an issue first to discuss what you would like to change.
