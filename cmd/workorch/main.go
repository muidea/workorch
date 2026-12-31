package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/muidea/workorch/internal/acp"
	"github.com/muidea/workorch/internal/agent"
	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/llm"
	"github.com/muidea/workorch/internal/permission"
	"github.com/muidea/workorch/internal/session"
	"github.com/muidea/workorch/internal/tui"
)

var (
	version   = "0.5.0"
	commit    = "none"
	buildDate = "unknown"
)

func formatVersionString() string {
	if commit == "" || commit == "none" {
		return fmt.Sprintf("workorch %s", version)
	}
	return fmt.Sprintf("workorch %s (%s, %s)", version, commit, buildDate)
}

type cliFlags struct {
	prompt       string
	acpMode      bool
	cwd          string
	configPath   string
	provider     string
	baseURL      string
	model        string
	permMode     string
	planMode     bool
	resume       string
	maxLoops     int
	noCheckpoint bool
	noSetup      bool
	showVer      bool
}

func main() {
	cleanupOldWindowsBinary()
	if err := newRootCmd().Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	var f cliFlags
	cmd := &cobra.Command{
		Use:           "workorch",
		Short:         "WorkOrch pure-Go ReAct coding agent (TUI, -p headless, --acp v1 stdio)",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if f.showVer {
				fmt.Fprintf(cmd.OutOrStdout(), "%s\n", formatVersionString())
				return nil
			}
			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()

			cwd := f.cwd
			if cwd == "" {
				var err error
				cwd, err = os.Getwd()
				if err != nil {
					return err
				}
			}
			mode := ""
			if f.planMode {
				mode = "plan"
			}
			cfg, err := config.Load(cwd, config.Overrides{
				ConfigPath:           f.configPath,
				Provider:             f.provider,
				BaseURL:              f.baseURL,
				Model:                f.model,
				PermissionMode:       f.permMode,
				Mode:                 mode,
				MaxLoopCount:         f.maxLoops,
				DisableGitCheckpoint: f.noCheckpoint,
			})
			if err != nil {
				return err
			}

			switch {
			case f.acpMode:
				return runACP(ctx, cfg, os.Stdin, os.Stdout, os.Stderr, nil)
			case f.prompt != "":
				return runHeadless(ctx, cwd, cfg, f.prompt, f.resume, os.Stdout, os.Stderr, nil)
			default:
				return runTUI(ctx, cwd, f.configPath, cfg, f.resume, f.noSetup, os.Stderr)
			}
		},
	}

	cmd.Flags().StringVarP(&f.prompt, "prompt", "p", "", "Run a single headless prompt and exit")
	cmd.Flags().BoolVar(&f.acpMode, "acp", false, "Run as an ACP v1 stdio JSON-RPC 2.0 server")
	cmd.PersistentFlags().StringVar(&f.cwd, "cwd", "", "Workspace directory (defaults to current working directory)")
	cmd.PersistentFlags().StringVar(&f.configPath, "config", "", "Path to config.toml")
	cmd.Flags().StringVar(&f.provider, "provider", "", "LLM provider name (openai, openai-responses, deepseek, ai-proxy, anthropic, gemini)")
	cmd.Flags().StringVar(&f.baseURL, "base-url", "", "LLM provider base URL override")
	cmd.Flags().StringVar(&f.model, "model", "", "Model ID override")
	cmd.Flags().StringVar(&f.permMode, "mode", "", "Permission mode: read_only, ask, or full_auto")
	cmd.Flags().BoolVar(&f.planMode, "plan", false, "Start in read-only PLAN mode")
	cmd.Flags().StringVar(&f.resume, "resume", "", "Resume a session ID (or 'latest')")
	cmd.Flags().Lookup("resume").NoOptDefVal = "latest"
	cmd.Flags().IntVar(&f.maxLoops, "max-loops", 0, "Maximum ReAct loop steps per turn (default 40)")
	cmd.Flags().BoolVar(&f.noCheckpoint, "no-checkpoint", false, "Disable built-in git write-tree checkpointing")
	cmd.Flags().BoolVar(&f.noSetup, "no-setup", false, "Skip interactive setup wizard when no LLM provider is configured")
	cmd.Flags().BoolVar(&f.showVer, "version", false, "Print version and exit")
	cmd.AddCommand(newSetupCmd(&f))
	cmd.AddCommand(newDoctorCmd(&f))
	cmd.AddCommand(newSkillsCmd(&f))
	cmd.AddCommand(newSessionsCmd(&f))
	cmd.AddCommand(newUpgradeCmd())
	return cmd
}

func runHeadless(
	ctx context.Context,
	cwd string,
	cfg config.Config,
	prompt string,
	resumeID string,
	stdout, stderr io.Writer,
	providerOverride llm.Provider,
) error {
	if providerOverride == nil {
		if rd := cfg.CheckProviderReadiness(); !rd.Ready {
			return fmt.Errorf("%s Run 'workorch setup' or set WORKORCH_API_KEY / provider env var (e.g. OPENAI_API_KEY, ANTHROPIC_API_KEY, DEEPSEEK_API_KEY, GEMINI_API_KEY), or pass --base-url for a custom endpoint", rd.Message)
		}
	}
	denyReason := "headless mode requires --mode full_auto for mutating operations"
	if permission.Mode(cfg.PermissionMode) == permission.ModeFullAuto {
		denyReason = "headless mode denies out-of-workspace access even in full_auto"
	}
	approver := permission.DenyApprover{Reason: denyReason}
	sink := agent.FuncEventSink(func(_ context.Context, ev agent.Event) error {
		switch ev.Type {
		case agent.EventTextDelta:
			_, _ = io.WriteString(stdout, ev.Text)
		case agent.EventToolCall:
			fmt.Fprintf(stderr, "[tool] %s: %s\n", ev.ToolName, ev.Summary)
		case agent.EventToolResult:
			status := "ok"
			if ev.IsError {
				status = "error"
			}
			fmt.Fprintf(stderr, "[tool:%s] %s\n", status, ev.ToolName)
		case agent.EventTurnEnd:
			if ev.StopReason != "end_turn" && ev.StopReason != "" {
				fmt.Fprintf(stderr, "\n[stop] %s (steps=%d)\n", ev.StopReason, ev.Step)
			}
		}
		return nil
	})
	rt, err := wireRuntime(ctx, cwd, cfg, resumeID, approver, sink, providerOverride, stderr)
	if err != nil {
		return err
	}
	defer rt.Close()

	res, err := rt.engine.RunTurn(ctx, prompt)
	_, _ = io.WriteString(stdout, "\n")
	if err != nil {
		return err
	}
	if res.StopReason == "paused_max_loop" {
		fmt.Fprintf(stderr, "[workorch] session %s paused at max loops; resume with --resume %s\n", rt.sess.ID, rt.sess.ID)
	}
	return nil
}

func runACP(
	ctx context.Context,
	cfg config.Config,
	stdin io.Reader,
	stdout, stderr io.Writer,
	providerOverride llm.Provider,
) error {
	prov := providerOverride
	if prov == nil {
		prov = llm.NewProvider(cfg.Provider)
	}
	srv := acp.NewServer(acp.ServerConfig{
		Version:      version,
		Config:       cfg,
		Provider:     prov,
		SessionStore: session.NewStore(cfg.SessionDir),
		LogWriter:    stderr,
	}, stdin, stdout)
	return srv.Serve(ctx)
}

func runTUI(ctx context.Context, cwd, configPath string, cfg config.Config, resumeID string, noSetup bool, stderr io.Writer) error {
	rd := cfg.CheckProviderReadiness()
	openSetup := false
	setupReason := ""
	if !rd.Ready {
		if !noSetup && term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()) {
			openSetup = true
			setupReason = rd.Message
		} else {
			fmt.Fprintf(stderr, "[workorch] warning: %s Run 'workorch setup' or set WORKORCH_API_KEY / ~/.workorch/config.toml\n", rd.Message)
		}
	}
	approver := tui.NewTerminalApprover(nil)
	sink := tui.NewProgramSink()
	rt, err := wireRuntime(ctx, cwd, cfg, resumeID, approver, sink, nil, stderr)
	if err != nil {
		return err
	}
	rt.configPath = configPath
	return tui.Run(tui.RunOptions{
		Engine:           rt.engine,
		CWD:              rt.cwd,
		Store:            rt.store,
		Approver:         approver,
		Sink:             sink,
		Config:           &rt.cfg,
		ConfigPath:       cfg.ConfigFile,
		ReloadMCP:        rt.ReloadMCP,
		ReloadSkills:     rt.ReloadSkills,
		Cleanup:          rt.Close,
		OpenSetupOnStart: openSetup,
		SetupReason:      setupReason,
	})
}
