package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/netproxy"
	"github.com/muidea/workorch/internal/session"
)

func loadCLIConfig(f *cliFlags) (string, config.Config, error) {
	cwd := f.cwd
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return "", config.Config{}, err
		}
	}
	absCWD, err := filepath.Abs(cwd)
	if err != nil {
		return "", config.Config{}, err
	}
	cfg, err := config.Load(absCWD, config.Overrides{ConfigPath: f.configPath})
	if err != nil {
		return "", config.Config{}, err
	}
	return absCWD, cfg, nil
}

func newDoctorCmd(f *cliFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose configuration, workspace, rules, MCP, and clipboard environment",
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()
			absCWD, cfg, err := loadCLIConfig(f)
			if err != nil {
				fmt.Fprintf(out, "[FAIL] config: %v\n", err)
				return err
			}

			// 1. Config files & permissions.
			if len(cfg.LoadedFrom) == 0 {
				fmt.Fprintf(out, "[OK]   config: defaults (no config.toml found)\n")
			} else {
				fmt.Fprintf(out, "[OK]   config: %s\n", strings.Join(cfg.LoadedFrom, ", "))
				if runtime.GOOS != "windows" {
					for _, p := range cfg.LoadedFrom {
						if st, serr := os.Stat(p); serr == nil && st.Mode().Perm()&0o077 != 0 {
							fmt.Fprintf(out, "[WARN] config permissions: %s is %04o (recommend 0600)\n", p, st.Mode().Perm())
						}
					}
				}
			}

			// 2. Provider (strictly redact API keys).
			rd := cfg.CheckProviderReadiness()
			keyTag := "[OK]  "
			if !rd.Ready {
				keyTag = "[WARN]"
			}
			reasoning := cfg.Provider.ReasoningEffort
			if reasoning == "" {
				reasoning = "default"
			}
			extra := ""
			if !rd.Ready {
				extra = " (run 'workorch setup' to configure)"
			} else if !cfg.Provider.HasAPIKey() && cfg.Provider.HasCustomBaseURL() {
				extra = " (custom endpoint)"
			}
			fmt.Fprintf(out, "%s provider: name=%s type=%s model=%s baseURL=%s reasoning=%s apiKey=%s%s\n",
				keyTag, cfg.Provider.Name, cfg.Provider.EffectiveType(), cfg.Provider.Model, cfg.Provider.BaseURL, reasoning, cfg.Provider.MaskedAPIKey(), extra)
			if names := cfg.ProviderNames(); len(names) > 0 {
				var summary []string
				for _, n := range names {
					p := cfg.Providers[n]
					tag := n
					if n == cfg.DefaultProvider {
						tag += "*"
					}
					summary = append(summary, fmt.Sprintf("%s(%s/%s, key=%s)", tag, p.EffectiveType(), p.Model, p.MaskedAPIKey()))
				}
				fmt.Fprintf(out, "[OK]   providers: %s\n", strings.Join(summary, ", "))
			}
			pCtx, pCancel := context.WithTimeout(cmd.Context(), 3*time.Second)
			proxyDesc, proxyWarn := netproxy.Describe(pCtx, cfg.Provider.BaseURL)
			pCancel()
			proxyTag := "[OK]  "
			if proxyWarn {
				proxyTag = "[WARN]"
			}
			fmt.Fprintf(out, "%s proxy: %s\n", proxyTag, proxyDesc)

			// 3. Workspace & git.
			gitInfo := "not a git repository"
			if gOut, gErr := exec.Command("git", "-C", absCWD, "rev-parse", "--abbrev-ref", "HEAD").Output(); gErr == nil {
				gitInfo = "git branch " + strings.TrimSpace(string(gOut))
			}
			fmt.Fprintf(out, "[OK]   workspace: %s (%s)\n", absCWD, gitInfo)

			// 4. Rules & Skills.
			rules := config.DiscoverRules(absCWD)
			if len(rules) == 0 {
				fmt.Fprintf(out, "[OK]   rules: none found\n")
			} else {
				paths := make([]string, 0, len(rules))
				for _, r := range rules {
					paths = append(paths, r.Path)
				}
				fmt.Fprintf(out, "[OK]   rules: %d (%s)\n", len(rules), strings.Join(paths, ", "))
			}
			skills := config.DiscoverSkillsWithRoots(absCWD, cfg.AllowedRoots, cfg.DeniedPaths)
			if len(skills) == 0 {
				fmt.Fprintf(out, "[OK]   skills: none found\n")
			} else {
				names := make([]string, 0, len(skills))
				for _, sk := range skills {
					if sk.Scope != "" {
						names = append(names, fmt.Sprintf("%s[%s]", sk.Name, sk.Scope))
					} else {
						names = append(names, sk.Name)
					}
				}
				fmt.Fprintf(out, "[OK]   skills: %d (%s)\n", len(skills), strings.Join(names, ", "))
			}
			sh := config.NewSkillHubClient(absCWD)
			if !sh.Available() {
				fmt.Fprintf(out, "[WARN] skill-hub: not found (install via %s)\n", config.SkillHubRepoURL)
			} else {
				shCtx, cancel := context.WithTimeout(cmd.Context(), 3*time.Second)
				ver, verr := sh.Version(shCtx)
				cancel()
				if verr != nil {
					fmt.Fprintf(out, "[WARN] skill-hub: found at %s (version check failed: %v)\n", sh.BinaryPath, verr)
				} else {
					fmt.Fprintf(out, "[OK]   skill-hub: %s (%s)\n", ver, sh.BinaryPath)
				}
			}

			// 5. Sessions.
			store := session.NewStore(cfg.SessionDir)
			sessList, sErr := store.List(absCWD)
			if sErr != nil {
				fmt.Fprintf(out, "[WARN] sessions: dir=%s err=%v\n", cfg.SessionDir, sErr)
			} else {
				fmt.Fprintf(out, "[OK]   sessions: dir=%s count=%d\n", cfg.SessionDir, len(sessList))
			}

			// 6. MCP servers.
			if len(cfg.MCPServers) == 0 {
				fmt.Fprintf(out, "[OK]   mcp: none configured\n")
			} else {
				items := make([]string, 0, len(cfg.MCPServers))
				for _, s := range cfg.MCPServers {
					items = append(items, fmt.Sprintf("%s(%s)", s.Name, s.Transport))
				}
				fmt.Fprintf(out, "[OK]   mcp: %d (%s)\n", len(cfg.MCPServers), strings.Join(items, ", "))
			}

			// 7. Clipboard environment.
			display := os.Getenv("DISPLAY")
			wayland := os.Getenv("WAYLAND_DISPLAY")
			var foundTools []string
			probeTools := []string{"wl-copy", "wl-paste", "xclip", "xsel", "pbcopy", "pbpaste"}
			if runtime.GOOS == "windows" {
				probeTools = []string{"pwsh", "powershell"}
			}
			for _, bin := range probeTools {
				if _, lErr := exec.LookPath(bin); lErr == nil {
					foundTools = append(foundTools, bin)
				}
			}
			gtkOK := false
			if runtime.GOOS != "windows" && (display != "" || wayland != "") {
				py := "/usr/bin/python3"
				if _, sErr := os.Stat(py); sErr != nil {
					py, _ = exec.LookPath("python3")
				}
				if py != "" {
					pctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
					err := exec.CommandContext(pctx, py, "-c", "import gi; gi.require_version('Gtk','3.0'); from gi.repository import Gtk, Gdk; assert Gdk.Display.get_default() is not None").Run()
					cancel()
					if err == nil {
						gtkOK = true
					}
				}
			}
			clipTag := "[OK]  "
			var clipDetail string
			if runtime.GOOS == "windows" {
				clipDetail = fmt.Sprintf("tools=[%s] osc52=enabled", strings.Join(foundTools, ","))
			} else {
				clipDetail = fmt.Sprintf("tools=[%s] DISPLAY=%q WAYLAND_DISPLAY=%q gtk3Fallback=%v osc52=enabled",
					strings.Join(foundTools, ","), display, wayland, gtkOK)
			}
			if len(foundTools) == 0 && !gtkOK {
				clipTag = "[WARN]"
				if runtime.GOOS == "windows" {
					clipDetail += " (PowerShell not found in PATH)"
				} else {
					clipDetail += " (install wl-clipboard/xclip/xsel for local paste)"
				}
			}
			fmt.Fprintf(out, "%s clipboard: %s\n", clipTag, clipDetail)
			return nil
		},
	}
}
