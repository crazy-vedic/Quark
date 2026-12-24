// Command quark is the TUI HTTP client.
// This file is the only place where concrete types are constructed and wired.
// All other consumers receive narrow interfaces.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/crazy-vedic/quark/internal/cli"
	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/curl"
	"github.com/crazy-vedic/quark/internal/exec"
	"github.com/crazy-vedic/quark/internal/keybindings"
	"github.com/crazy-vedic/quark/internal/openapiimport"
	"github.com/crazy-vedic/quark/internal/postmanimport"
	"github.com/crazy-vedic/quark/internal/search"
	"github.com/crazy-vedic/quark/internal/store"
	"github.com/crazy-vedic/quark/internal/theme"
	"github.com/crazy-vedic/quark/internal/timing"
	"github.com/crazy-vedic/quark/internal/transport"
	"github.com/crazy-vedic/quark/internal/tui"
)

var (
	// These values are replaced at build time by the Makefile and release
	// workflows. Keep useful defaults for `go run` and plain `go build`.
	Version   = "dev"
	Commit    = "unknown"
	BuildTime = "unknown"

	debugMode  bool
	timingMode string
	configDir  string
	dimFlag    string
	themeFlag  string

	// configWarnings holds unknown-key warnings from config.toml. They are
	// printed by runtimeOnce and shown in the TUI status bar.
	configWarnings []string
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "quark: %v\n", err)
		os.Exit(1)
	}
}

func run() error { return runWithArgs(os.Args[1:]) }

func runWithArgs(args []string) error {
	// Signal-aware root context: Ctrl+C or SIGTERM cancels in-flight operations.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defaultConfigDir, err := defaultConfigDir()
	if err != nil {
		return err
	}
	root := &cobra.Command{
		Use:   "quark",
		Short: "A keyboard-driven TUI HTTP client",
		Long:  "Quark — local-first, keyboard-driven HTTP client. No cloud dependencies.",
	}
	root.Version = Version
	root.SetVersionTemplate(versionTemplate())
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetContext(ctx)
	root.PersistentFlags().
		BoolVar(&debugMode, "debug", false, "Log keystrokes and diagnostics to /tmp/quark_debug_logs/debug.log")
	root.PersistentFlags().
		StringVar(&timingMode, "timing", "tree", "Timing report format with --debug: tree|flat|off")
	root.PersistentFlags().
		StringVar(&configDir, "config", defaultConfigDir, "Directory for config and db")
	root.PersistentFlags().
		StringVar(&dimFlag, "dim", "", "Force TUI density: wide|narrow|tiny|absurd (default: auto from terminal size)")
	root.PersistentFlags().
		StringVar(&themeFlag, "theme", "", "Theme for this session (overrides QUARK_THEME and config.toml)")

	var debugLog *os.File
	defer func() {
		if debugLog != nil {
			_ = debugLog.Close()
		}
	}()

	logger := cli.NewDebugLogger(nil)

	// main() prints the returned error once; cobra must not print it too.
	root.SilenceErrors = true
	root.PersistentPreRun = func(cmd *cobra.Command, args []string) {
		// Reaching here means flags and arguments parsed. Any later failure is
		// a runtime error, for which the usage text is noise.
		cmd.SilenceUsage = true
		if debugMode && debugLog == nil {
			debugLog = debugLogFactory()
			logger.SetFile(debugLog)
		}
	}

	// Lazy store & config — initialised on first use so the --config flag is honoured.
	var rt *runtime
	defer func() {
		if rt != nil && rt.st != nil {
			_ = rt.st.Close()
		}
	}()
	runtimeOnce := func() (*runtime, error) {
		if rt != nil {
			return rt, nil
		}
		// A missing config file means defaults. A config that exists but does
		// not parse is an error: continuing would hide the user's settings.
		cfg, warnings, err := config.LoadWithWarnings(configDir)
		if err != nil {
			return nil, fmt.Errorf("load config: %w", err)
		}
		configWarnings = warnings
		config.WriteWarnings(os.Stderr, warnings)
		if selected := os.Getenv("QUARK_THEME"); selected != "" {
			cfg.UI.Theme = selected
		}
		if themeFlag != "" {
			cfg.UI.Theme = themeFlag
		}

		// 0700: only the owner can read the directory. It contains the SQLite DB
		// (which stores Authorization headers and cookies) and backup copies.
		if err := os.MkdirAll(configDir, 0o700); err != nil {
			return nil, fmt.Errorf("create config dir: %w", err)
		}

		dbPath := filepath.Join(configDir, "quark.db")
		backupDir := cfg.BackupDir(configDir)

		storeOpts := []store.Option{store.WithHistoryKeepLast(cfg.History.KeepLast)}
		if cfg.Backup.AutoBackup {
			storeOpts = append(storeOpts, store.WithBackup(backupDir, cfg.Backup.KeepLast))
		}
		st, err := store.New(dbPath, storeOpts...)
		if err != nil {
			return nil, fmt.Errorf("open store: %w", err)
		}

		httpTransport, err := transport.New(cfg)
		if err != nil {
			return nil, fmt.Errorf("configure HTTP transport: %w", err)
		}
		scripts := exec.NewScriptHook(st)
		executorOpts := []exec.Option{
			exec.WithTimeout(cfg.Timeout()),
			exec.WithRedirects(cfg.HTTP.FollowRedirects, cfg.HTTP.MaxRedirects),
			exec.WithMaxDownload(cfg.MaxDownload()),
			exec.WithExecutionWriter(st),
			exec.WithPreRequestHooks([]exec.PreRequestHook{scripts}),
			exec.WithPostResponseHooks([]exec.PostResponseHook{
				exec.NewExtractionHook(st),
				exec.NewAssertionHook(),
				scripts,
			}),
		}
		if cfg.HTTP.CookieJar {
			executorOpts = append(executorOpts, exec.WithCookieJar(exec.NewSessionJar()))
		}
		executor := exec.New(httpTransport, executorOpts...)
		importer := curl.NewImporter()
		searcher := search.New(st)

		rt = &runtime{
			st:        st,
			cfg:       cfg,
			executor:  executor,
			transport: httpTransport,
			importer:  importer,
			searcher:  searcher,
		}
		return rt, nil
	}

	// Subcommands that need the store are registered here.
	// Each command lazily initialises the runtime on the first invocation.
	root.AddCommand(cli.NewWarpCompletionPluginCmd())
	root.AddCommand(lazyCollectionCmd(runtimeOnce))
	root.AddCommand(lazyRequestCmd(runtimeOnce))
	root.AddCommand(lazyRunCmd(runtimeOnce))
	root.AddCommand(lazyHistoryCmd(runtimeOnce))
	root.AddCommand(lazyTestCmd(runtimeOnce))
	root.AddCommand(lazySearchCmd(runtimeOnce))
	root.AddCommand(lazyScheduleCmd(runtimeOnce))
	root.AddCommand(lazyImportCmd(runtimeOnce))
	root.AddCommand(lazyImportPostmanCmd(runtimeOnce))
	root.AddCommand(lazyExportCmd(runtimeOnce))
	root.AddCommand(lazyExportPostmanCmd(runtimeOnce))
	root.AddCommand(lazyExportHARCmd(runtimeOnce))
	root.AddCommand(lazyImportOpenAPICmd(runtimeOnce))
	root.AddCommand(lazyImportBrunoCmd(runtimeOnce))
	root.AddCommand(lazyImportInsomniaCmd(runtimeOnce))
	root.AddCommand(lazyEnvCmd(runtimeOnce))
	root.AddCommand(lazyClientCertCmd())
	root.AddCommand(lazyKeybindingsCmd())
	root.AddCommand(newThemeCmd())
	root.AddCommand(newVersionCmd())
	root.AddCommand(newUpdateCmd())
	root.AddCommand(cli.NewCompletionCmd(root))

	var external exec.ExternalSources
	tuiCmd := &cobra.Command{
		Use:   "tui",
		Short: "Launch the interactive TUI",
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt, err := runtimeOnce()
			if err != nil {
				return err
			}
			return launchTUI(ctx, rt.st, rt.executor, rt.transport, rt.searcher,
				rt.importer, rt.cfg, external, debugLog, configDir)
		},
	}
	cli.AddExternalSourceFlags(tuiCmd, &external)
	cli.AddExternalSourceFlags(root, &external)
	root.AddCommand(tuiCmd)

	// Default: launch TUI when no subcommand is given.
	// cobra.NoArgs ensures unknown positional arguments produce an error
	// instead of silently succeeding.
	root.Args = cobra.NoArgs
	root.RunE = func(cmd *cobra.Command, args []string) error {
		rt, err := runtimeOnce()
		if err != nil {
			return err
		}
		return launchTUI(
			ctx,
			rt.st,
			rt.executor,
			rt.transport,
			rt.searcher,
			rt.importer,
			rt.cfg,
			external,
			debugLog,
			configDir,
		)
	}

	root.SetArgs(args)
	return root.Execute()
}

func versionTemplate() string {
	return fmt.Sprintf("quark version %s\ncommit %s\nbuilt %s\n", Version, Commit, BuildTime)
}

// runtime holds lazily-initialised dependencies that depend on the --config flag.
type runtime struct {
	st        *store.Store
	cfg       config.Config
	executor  *exec.Executor
	transport *transport.Manager
	importer  *curl.Importer
	searcher  *search.Searcher
}

// tuiPostmanImporter adapts the Postman import service to the TUI. The TUI
// never prompts, so name conflicts always import a suffixed duplicate.
type tuiPostmanImporter struct {
	st postmanimport.Store
}

func (i tuiPostmanImporter) ImportPostman(
	ctx context.Context,
	path string,
) (postmanimport.Result, error) {
	return postmanimport.New(i.st, nil).Import(ctx, path, postmanimport.Options{
		OnDuplicate: postmanimport.ActionDuplicate,
	})
}

func saveRuntimeImportedCertificate(r *runtime, spec *curl.CertificateSpec, rawURL string) error {
	parsedURL, err := url.Parse(rawURL)
	if err != nil || parsedURL.Hostname() == "" {
		return fmt.Errorf("cannot determine request hostname")
	}
	certType := strings.ToUpper(strings.TrimSpace(spec.Type))
	if certType != "" && certType != "P12" && certType != "PEM" {
		return fmt.Errorf("unsupported certificate type %q", certType)
	}
	entry := config.ClientCertificate{
		Host: strings.ToLower(parsedURL.Hostname()), File: spec.File, Type: certType,
		KeyFile: spec.KeyFile, CAFile: spec.CAFile, Password: spec.Password,
	}
	next := append([]config.ClientCertificate(nil), r.cfg.HTTP.ClientCertificates...)
	replaced := false
	for index := range next {
		if strings.EqualFold(next[index].Host, entry.Host) {
			next[index] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		next = append(next, entry)
	}
	nextConfig := r.cfg
	nextConfig.HTTP.ClientCertificates = next
	if err := r.transport.Reload(nextConfig); err != nil {
		return err
	}
	if err := config.SaveClientCertificates(configDir, next); err != nil {
		_ = r.transport.Reload(r.cfg)
		return err
	}
	r.cfg = nextConfig
	return nil
}

// openDebugLog opens /tmp/quark_debug_logs/debug.log, archiving any existing file.
// The first line of the new log is the current epoch time.
// Returns nil on error (debug logging is best-effort).
var debugLogDirectory = filepath.Join("/tmp", "quark_debug_logs")

func openDebugLog() *os.File { return openDebugLogAt(debugLogDirectory) }

func openDebugLogAt(debugDir string) *os.File {
	if err := os.MkdirAll(debugDir, 0o700); err != nil {
		return nil
	}
	latestPath := filepath.Join(debugDir, "debug.log")
	if info, err := os.Stat(latestPath); err == nil && !info.IsDir() {
		epoch := strconv.FormatInt(info.ModTime().Unix(), 10)
		archivePath := filepath.Join(debugDir, fmt.Sprintf("debug_%s.log", epoch))
		_ = os.Rename(latestPath, archivePath)
	}
	f, err := os.OpenFile(latestPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil
	}
	_, _ = fmt.Fprintf(f, "epoch: %d\n", time.Now().Unix())
	return f
}

type teaProgramRunner interface {
	Run() (tea.Model, error)
	Send(tea.Msg)
}

var newTeaProgram = func(model tea.Model, opts ...tea.ProgramOption) teaProgramRunner {
	return tea.NewProgram(model, opts...)
}

var debugLogFactory = openDebugLog

// launchTUI constructs the TUI model and runs the bubbletea program.
// bubbletea v1.3.10 catches panics by default and restores the terminal
// before returning — no explicit panic recovery is needed here.
func launchTUI(
	ctx context.Context,
	st *store.Store,
	executor *exec.Executor,
	httpTransport *transport.Manager,
	searcher *search.Searcher,
	importer *curl.Importer,
	cfg config.Config,
	external exec.ExternalSources,
	debugLog *os.File,
	configDir string,
) error {
	// Report a wrong --env-file now, not when the first request is sent.
	if err := external.Load(&exec.Variables{}); err != nil {
		return err
	}
	if _, err := theme.Resolve(configDir, cfg.UI.Theme, lipgloss.HasDarkBackground()); err != nil {
		return err
	}
	forceDim := tui.DimAuto
	if dimFlag != "" {
		parsed, err := tui.ParseDimMode(dimFlag)
		if err != nil {
			return err
		}
		forceDim = parsed
	}
	timingFormat, err := timing.ParseReportFormat(timingMode)
	if err != nil {
		return err
	}
	timingEnabled := debugMode && timingFormat != timing.ReportFormatOff
	timingCollector := timing.New(timingEnabled)
	model := tui.New(tui.Deps{
		Lister:             st,
		Reader:             st,
		Writer:             st,
		ColWriter:          st,
		CollectionDefaults: st,
		ExecutionReader:    st,
		Executor:           executor,
		Searcher:           searcher,
		Importer:           importer,
		PostmanImporter:    tuiPostmanImporter{st: st},
		OpenAPIImporter:    openapiimport.New(st),
		EnvReader:          st,
		External:           external,
		EnvWriter:          st,
		ActiveEnvStore:     st,
		Scheduler:          st,
		Config:             cfg,
		ConfigWarnings:     configWarnings,
		Resolver:           keybindings.NewResolver(cfg.Keybindings),
		Ctx:                ctx, // signal-aware context: TUI goroutines cancel on SIGINT/SIGTERM
		DebugLog:           debugLog,
		Timing:             timingCollector,
		CertificateManager: httpTransport,
		ConfigDir:          configDir,
		ForceDim:           forceDim,
		Version:            Version,
	})

	// Coalesce WindowSizeMsg bursts: Bubble Tea's renderer force-repaints the
	// entire screen on every resize event, which flickers under rapid SIGWINCH.
	resize := tui.NewResizeCoalescer()
	motion := tui.NewMotionCoalescer()
	p := newTeaProgram(
		model,
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
		tea.WithFilter(func(m tea.Model, msg tea.Msg) tea.Msg {
			return motion.Filter(m, resize.Filter(m, msg))
		}),
	)
	resize.Bind(p.Send)
	motion.Bind(p.Send)
	final, err := p.Run()
	if m, ok := final.(tui.Model); ok {
		m.ReleaseResponses()
		if saveErr := m.FlushPaneSizes(); saveErr != nil {
			fmt.Fprintf(os.Stderr, "quark: warning: save pane sizes: %v\n", saveErr)
		}
	}
	if saveErr := model.SaveKeyUsage(); saveErr != nil {
		fmt.Fprintf(os.Stderr, "quark: warning: %v\n", saveErr)
	}

	if timingEnabled {
		// Print the opt-in timing summary after the alternate screen is closed.
		switch timingFormat {
		case timing.ReportFormatFlat:
			timingCollector.ReportFlat(os.Stderr, 30)
		default:
			timingCollector.ReportTree(os.Stderr, 30)
		}
	}
	if err != nil && !errors.Is(err, tea.ErrProgramKilled) {
		return fmt.Errorf("tui: %w", err)
	}
	return nil
}

func defaultConfigDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".quark"), nil
}

// The store-backed commands are declared in internal/cli and mirrored lazily by
// lazyCommand (lazy.go), so their names and flags live in one place.

func lazyKeybindingsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "keybindings",
		Short: "Manage keybindings",
	}
	// list
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "Show current keybindings",
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, c := range cli.NewKeybindingsCmd(configDir).Commands() {
				if c.Name() == "list" {
					return c.RunE(cmd, args)
				}
			}
			return fmt.Errorf("list subcommand not found")
		},
	})
	// set
	cmd.AddCommand(&cobra.Command{
		Use:   "set <action> <key>",
		Short: "Set a keybinding",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			// cobra.Command.Commands() returns subcommands in alphabetical order,
			// not insertion order. Look up the set command by name explicitly.
			for _, c := range cli.NewKeybindingsCmd(configDir).Commands() {
				if c.Name() == "set" {
					return c.RunE(cmd, args)
				}
			}
			return fmt.Errorf("set subcommand not found")
		},
	})
	// reset
	cmd.AddCommand(&cobra.Command{
		Use:   "reset",
		Short: "Reset all keybindings to defaults",
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, c := range cli.NewKeybindingsCmd(configDir).Commands() {
				if c.Name() == "reset" {
					return c.RunE(cmd, args)
				}
			}
			return fmt.Errorf("reset subcommand not found")
		},
	})
	return cmd
}

func lazyClientCertCmd() *cobra.Command {
	// Pass a getter, not the value: this runs while the command tree is built,
	// before --config has been parsed.
	getConfigDir := func() string { return configDir }
	return cli.NewClientCertificatesCmd(getConfigDir, func(cfg config.Config) error {
		_, err := transport.New(cfg)
		return err
	})
}
