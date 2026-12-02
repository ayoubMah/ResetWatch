package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"resetwatch/internal/codex"
	"resetwatch/internal/dashboard"
	"resetwatch/internal/desktop"
	"resetwatch/internal/local"
	"resetwatch/internal/report"
	"resetwatch/internal/reset"
	"resetwatch/internal/watch"
)

const usage = `Usage
  resetwatch                                Open the dashboard
  resetwatch check                          Check enabled providers read-only
  resetwatch run [--dry-run] [--notify] [--auto-redeem-codex]
  resetwatch watch install|status|uninstall  Manage the sign-in watcher
  resetwatch notify test                    Send a desktop test notification
  resetwatch configure [--codex=true|false] [--claude=true|false] [--auto-redeem-codex=true|false]
  resetwatch claude --expires <RFC3339>
  resetwatch claude --clear
  resetwatch --version
`

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := execute(ctx, os.Args[1:], os.Stdout, codex.Open); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func execute(ctx context.Context, args []string, out io.Writer, open reset.Open) error {
	store, err := local.Open()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return dashboard.Run(ctx, store, open)
	}
	switch args[0] {
	case "check":
		if len(args) != 1 {
			return errors.New("usage: resetwatch check")
		}
		return check(ctx, out, store, open)
	case "run":
		return run(ctx, out, store, open, args[1:])
	case "watch":
		return desktopWatch(ctx, out, store, args[1:])
	case "notify":
		return desktopNotify(ctx, out, args[1:])
	case "configure":
		return configure(out, store, args[1:])
	case "claude":
		return claude(out, store, args[1:])
	case "--help", "-h", "help":
		fmt.Fprint(out, usage)
		return nil
	case "--version":
		fmt.Fprintln(out, "ResetWatch "+version)
		return nil
	default:
		return fmt.Errorf("unknown command %q. Run resetwatch --help", args[0])
	}
}

func run(ctx context.Context, out io.Writer, store local.Store, open reset.Open, args []string) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	flags.SetOutput(out)
	dry := flags.Bool("dry-run", false, "show planned Codex redemption without sending it")
	auto := flags.Bool("auto-redeem-codex", false, "override the saved Codex auto-redemption setting for this run")
	notify := flags.Bool("notify", false, "show desktop deadline reminders on Windows")
	background := flags.Bool("background", false, "run the installed sign-in watcher")
	home := flags.String("home", "", "data directory for the installed watcher")
	codexBin := flags.String("codex-bin", "", "Codex executable for the installed watcher")
	if err := parse(flags, args); err != nil {
		return flagResult(err)
	}
	opts := watch.Options{DryRun: *dry, AutoCodex: *auto, UseSavedAutoCodex: true}
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "auto-redeem-codex" {
			opts.UseSavedAutoCodex = false
		}
	})
	if *notify {
		if !desktop.Supported() {
			return desktop.ErrUnsupported
		}
		opts.Notify = desktop.Notify
	}
	if *background {
		if !desktop.WatcherSupported() {
			return desktop.ErrWatcherUnsupported
		}
		if *dry || !opts.UseSavedAutoCodex || !filepath.IsAbs(*home) || (*codexBin != "" && !filepath.IsAbs(*codexBin)) {
			return errors.New("background mode requires saved settings and absolute paths for --home and --codex-bin")
		}
		if runtime.GOOS == "windows" && !*notify {
			return errors.New("Windows background mode requires --notify")
		}
		store = local.Store(filepath.Clean(*home))
		if *codexBin != "" {
			open = func(ctx context.Context) (reset.Session, error) { return codex.OpenPath(ctx, *codexBin) }
		}
		if runtime.GOOS == "windows" {
			desktop.DetachConsole()
			out = io.Discard
		}
	} else if *home != "" || *codexBin != "" {
		return errors.New("--home and --codex-bin are for the background watcher")
	}
	mode := "using saved settings"
	if *dry {
		mode = "dry run"
	} else if *auto {
		mode = "Codex auto-redemption enabled for this run"
	} else if !opts.UseSavedAutoCodex {
		mode = "reminders only"
	}
	if *background {
		fmt.Fprintf(out, "ResetWatch watcher started (%s).\n", mode)
	} else {
		fmt.Fprintf(out, "ResetWatch is watching (%s). Press Ctrl+C to stop.\n", mode)
	}
	return watch.Run(ctx, store, open, out, opts)
}

func desktopWatch(ctx context.Context, out io.Writer, store local.Store, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: resetwatch watch install|status|uninstall")
	}
	action := args[0]
	if action != "install" && action != "status" && action != "uninstall" {
		return errors.New("usage: resetwatch watch install|status|uninstall")
	}
	task, err := desktop.Watch(ctx, action, string(store))
	if err != nil {
		return err
	}
	watcher := "Sign-in watcher"
	if runtime.GOOS == "windows" {
		watcher = "Windows sign-in watcher"
	}
	if action == "uninstall" {
		fmt.Fprintln(out, watcher+" removed.")
		return nil
	}
	fmt.Fprintln(out, watcher+". "+task.String())
	switch runtime.GOOS {
	case "windows":
		fmt.Fprintln(out, report.Reminders(store))
	case "linux":
		if task.State != "" {
			fmt.Fprintln(out, "View logs with journalctl --user -u 'resetwatch-*.service'")
		}
	case "darwin":
		if task.State != "" {
			fmt.Fprintln(out, "Watcher log:", filepath.Join(string(store), desktop.LaunchAgentLogName))
		}
	}
	return nil
}

func desktopNotify(ctx context.Context, out io.Writer, args []string) error {
	if len(args) != 1 || args[0] != "test" {
		return errors.New("usage: resetwatch notify test")
	}
	if err := desktop.TestNotification(ctx); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		fmt.Fprintln(out, "Test notification sent to Windows. Check your desktop or Notification Center.")
	} else {
		fmt.Fprintln(out, "Test notification sent. Check your desktop notifications.")
	}
	return nil
}

func configure(out io.Writer, store local.Store, args []string) error {
	flags := flag.NewFlagSet("configure", flag.ContinueOnError)
	flags.SetOutput(out)
	codexEnabled := flags.Bool("codex", true, "enable Codex")
	claudeEnabled := flags.Bool("claude", false, "enable Claude reminders")
	auto := flags.Bool("auto-redeem-codex", false, "save whether to automatically redeem free Codex resets in the final minute")
	if err := parse(flags, args); err != nil {
		return flagResult(err)
	}
	if flags.NFlag() > 0 {
		if err := store.Configure(func(cfg *local.Config) {
			flags.Visit(func(f *flag.Flag) {
				switch f.Name {
				case "codex":
					cfg.Codex = *codexEnabled
				case "claude":
					cfg.Claude = *claudeEnabled
				case "auto-redeem-codex":
					cfg.AutoRedeemCodex = *auto
				}
			})
		}); err != nil {
			return err
		}
	}
	cfg, err := store.Config()
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Codex enabled: %t\nClaude enabled: %t\nLocal data: %s\n", cfg.Codex, cfg.Claude, store)
	fmt.Fprintf(out, "Codex auto-redemption selected: %t (final minute)\n", cfg.AutoRedeemCodex)
	return nil
}

func claude(out io.Writer, store local.Store, args []string) error {
	flags := flag.NewFlagSet("claude", flag.ContinueOnError)
	flags.SetOutput(out)
	expires := flags.String("expires", "", "reset deadline as RFC3339 with a timezone offset")
	clear := flags.Bool("clear", false, "clear the manual deadline")
	if err := parse(flags, args); err != nil {
		return flagResult(err)
	}
	if *clear == (*expires != "") {
		return errors.New("provide either --expires <RFC3339> or --clear")
	}
	var deadline time.Time
	if !*clear {
		var err error
		deadline, err = local.ParseExpiry(*expires)
		if err != nil {
			return err
		}
	}
	if err := store.Configure(func(cfg *local.Config) {
		cfg.ClaudeExpiry = deadline
		if !*clear {
			cfg.Claude = true
		}
	}); err != nil {
		return err
	}
	if *clear {
		fmt.Fprintln(out, "Claude reminder cleared.")
	} else {
		fmt.Fprintln(out, report.Claude(local.Config{ClaudeExpiry: deadline}, time.Now()))
	}
	return nil
}

func parse(flags *flag.FlagSet, args []string) error {
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	return nil
}

func flagResult(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

func check(ctx context.Context, out io.Writer, store local.Store, open reset.Open) error {
	cfg, err := store.Config()
	if err != nil {
		return err
	}
	fmt.Fprintln(out, report.Reminders(store))
	if cfg.Claude {
		fmt.Fprintln(out, report.Claude(cfg, time.Now()))
	}
	if cfg.Codex {
		snapshot, err := report.Read(ctx, open)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, strings.Join(report.Codex(snapshot), "\n"))
	}
	if !cfg.Codex && !cfg.Claude {
		fmt.Fprintln(out, "No providers enabled.")
	}
	return nil
}
