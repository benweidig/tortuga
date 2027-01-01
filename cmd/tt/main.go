package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/term"

	"github.com/benweidig/tortuga/v3/internal/discovery"
	"github.com/benweidig/tortuga/v3/internal/git"
	"github.com/benweidig/tortuga/v3/internal/model"
	"github.com/benweidig/tortuga/v3/internal/ui"
	"github.com/benweidig/tortuga/v3/version"
)

type Config struct {
	Dir          string
	Monochrome   bool
	AutoYes      bool
	AutoIncoming bool
	AutoNo       bool
	Jobs         int
	NoIgnores    bool
}

func parseConfig(args []string) (Config, error) {
	fs := flag.NewFlagSet("tt", flag.ContinueOnError)

	var cfg Config
	fs.BoolVar(&cfg.Monochrome, "m", false, "")
	fs.BoolVar(&cfg.Monochrome, "monochrome", false, "disable colors")
	fs.BoolVar(&cfg.AutoYes, "y", false, "")
	fs.BoolVar(&cfg.AutoYes, "yes", false, "skip prompt and sync")
	fs.BoolVar(&cfg.AutoIncoming, "i", false, "")
	fs.BoolVar(&cfg.AutoIncoming, "incoming-only", false, "skip prompt, pull+rebase only (no push)")
	fs.BoolVar(&cfg.AutoNo, "n", false, "")
	fs.BoolVar(&cfg.AutoNo, "no", false, "fetch only, no changes")
	fs.IntVar(&cfg.Jobs, "j", 5, "")
	fs.IntVar(&cfg.Jobs, "jobs", 5, "max concurrent git operations")
	fs.BoolVar(&cfg.NoIgnores, "no-ignores", false, "include repos that have a .tortugaignore file")

	var showVersion bool
	fs.BoolVar(&showVersion, "version", false, "print version and exit")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "tt %s\n\n", version.BuildVersion())
		fmt.Fprintf(os.Stderr, "Usage: tt [flags] [directory]\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fmt.Fprintf(os.Stderr, "  -m, --monochrome     disable colors\n")
		fmt.Fprintf(os.Stderr, "  -y, --yes            skip prompt and sync\n")
		fmt.Fprintf(os.Stderr, "  -i, --incoming-only  skip prompt, pull+rebase only (no push)\n")
		fmt.Fprintf(os.Stderr, "  -n, --no             fetch only, no changes\n")
		fmt.Fprintf(os.Stderr, "  -j, --jobs N         max concurrent git operations (default 5)\n")
		fmt.Fprintf(os.Stderr, "      --no-ignores     include repos with a .tortugaignore file\n")
		fmt.Fprintf(os.Stderr, "  -h, --help           show this help\n")
		fmt.Fprintf(os.Stderr, "      --version        print version and exit\n")
	}

	dirs, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return cfg, err
		}

		return cfg, fmt.Errorf("flag: %w", err)
	}

	if showVersion {
		fmt.Printf("tt %s\n", version.BuildVersion())
		return cfg, flag.ErrHelp // reuse ErrHelp as "exit cleanly" signal
	}

	autoCount := 0
	if cfg.AutoYes {
		autoCount++
	}
	if cfg.AutoIncoming {
		autoCount++
	}
	if cfg.AutoNo {
		autoCount++
	}
	if autoCount > 1 {
		return cfg, fmt.Errorf("-y/--yes, -i/--incoming-only, and -n/--no are mutually exclusive")
	}

	if cfg.Jobs < 1 {
		return cfg, fmt.Errorf("--jobs must be at least 1")
	}

	if len(dirs) > 1 {
		return cfg, fmt.Errorf("only one directory is allowed, got %q", dirs)
	}

	if len(dirs) == 1 {
		cfg.Dir = dirs[0]
	} else {
		wd, err := os.Getwd()

		if err != nil {
			return cfg, fmt.Errorf("could not determine working directory: %w", err)
		}

		cfg.Dir = wd
	}

	return cfg, nil
}

// parseInterspersed parses flags before and after positional arguments and
// returns the positional ones. The flag package stops at the first of them.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}

		rest := fs.Args()
		if len(rest) == 0 {
			return positional, nil
		}

		// Everything after "--" is positional, even with a leading hyphen.
		if parsed := len(args) - len(rest); parsed > 0 && args[parsed-1] == "--" {
			return append(positional, rest...), nil
		}

		positional = append(positional, rest[0])
		args = rest[1:]
	}
}

func main() {
	cfg, err := parseConfig(os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}

		fmt.Fprintf(os.Stderr, "tt: %s\n", err)
		os.Exit(2)
	}

	if err := git.IsAvailable(); err != nil {
		fmt.Fprintln(os.Stderr, "tt: git not found in PATH")
		os.Exit(2)
	}

	repos, err := discovery.FindRepos(cfg.Dir, cfg.NoIgnores)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tt: %s\n", err)
		os.Exit(2)
	}

	sem := make(chan struct{}, cfg.Jobs)
	writer := ui.NewStdoutWriter()
	renderer := ui.NewRenderer(writer, cfg.Monochrome)

	ctx := interruptContext()

	repos, _ = ui.RunFetchPhase(ctx, repos, sem, renderer)

	if ctx.Err() != nil {
		os.Exit(1)
	}

	action := resolveAction(ctx, cfg, repos)

	if ctx.Err() != nil {
		os.Exit(1)
	}

	if action == ui.ActionNone {
		os.Exit(exitCode(repos))
	}

	filtered := ui.FilterRepos(repos, action)
	if len(filtered) == 0 {
		fmt.Println("Nothing to do.")
		os.Exit(exitCode(repos))
	}

	renderer.StartFresh()

	fmt.Println()

	ui.RunSyncPhase(ctx, filtered, action, sem, renderer)

	if ctx.Err() != nil || anyErrors(repos) || anyErrors(filtered) {
		os.Exit(1)
	}

	os.Exit(0)
}

// resolveAction determines what the user wants to do: honour flags first, then
// check whether stdout is a TTY (piped output implies -n), then prompt.
func resolveAction(ctx context.Context, cfg Config, repos []model.Repo) ui.Action {
	if cfg.AutoNo {
		return ui.ActionNone
	}

	if cfg.AutoYes {
		return ui.ActionSync
	}

	if cfg.AutoIncoming {
		return ui.ActionIncoming
	}

	if !term.IsTerminal(int(os.Stdout.Fd())) {
		return ui.ActionNone
	}

	if len(ui.FilterRepos(repos, ui.ActionSync)) == 0 {
		return ui.ActionNone
	}

	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return ui.ActionNone
	}
	defer tty.Close()

	action, err := ui.AskAction(ctx, tty, repos)
	if err != nil {
		return ui.ActionNone
	}

	return action
}

// interruptContext returns a context that the first SIGINT, SIGTERM or SIGHUP
// cancels. The running phase then stops and restores stashed changes. A second
// signal exits at once.
func interruptContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	sigs := make(chan os.Signal, 2)

	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)

	go func() {
		<-sigs
		cancel()
		<-sigs
		fmt.Fprintln(os.Stderr, "\ntt: stopped - local changes may still be in git stash")
		os.Exit(1)
	}()

	return ctx
}

func anyErrors(repos []model.Repo) bool {
	for _, r := range repos {
		if r.Err != nil {
			return true
		}
	}

	return false
}

func exitCode(repos []model.Repo) int {
	if anyErrors(repos) {
		return 1
	}

	return 0
}
