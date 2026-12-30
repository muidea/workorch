package main

import (
	"fmt"
	"os"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/tui"
)

func newSetupCmd(f *cliFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Interactive wizard to configure an LLM provider",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
				return fmt.Errorf("interactive setup requires a TTY; configure %s or set WORKORCH_API_KEY / provider env var (e.g. OPENAI_API_KEY, ANTHROPIC_API_KEY, DEEPSEEK_API_KEY, GEMINI_API_KEY)",
					config.DefaultConfigPath(f.configPath))
			}
			res, err := tui.RunSetupWizard(tui.SetupWizardOptions{
				ConfigPath: config.DefaultConfigPath(f.configPath),
			})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if res.Saved {
				connInfo := ""
				if res.ProbeDuration > 0 {
					connInfo = fmt.Sprintf(" (connected in %dms)", res.ProbeDuration.Round(time.Millisecond).Milliseconds())
				}
				fmt.Fprintf(out, "Saved provider %q (model=%s, key=%s) to %s%s\n", res.ProviderName, res.Model, res.MaskedKey, res.ConfigPath, connInfo)
			} else {
				fmt.Fprintf(out, "Setup cancelled.\n")
			}
			return nil
		},
	}
}
