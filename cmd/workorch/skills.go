package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/muidea/workorch/internal/config"
)

const maxCLISkillDisplayBytes = 32 * 1024

func newSkillsCmd(f *cliFlags) *cobra.Command {
	root := &cobra.Command{
		Use:   "skills",
		Short: "Inspect discovered skills and bridge skill-hub management commands",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runSkillsList(cmd, f)
		},
	}

	root.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List discovered project and global skills",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runSkillsList(cmd, f)
		},
	})

	root.AddCommand(&cobra.Command{
		Use:   "show <name>",
		Short: "Show metadata and SKILL.md content for a discovered skill",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			absCWD, cfg, err := loadCLIConfig(f)
			if err != nil {
				return err
			}
			skills := config.DiscoverSkillsWithRoots(absCWD, cfg.AllowedRoots, cfg.DeniedPaths)
			target := strings.TrimSpace(args[0])
			var found *config.Skill
			for i := range skills {
				if skills[i].Name == target {
					found = &skills[i]
					break
				}
			}
			if found == nil {
				return fmt.Errorf("skill %q not found (run 'workorch skills list' to inspect discovered skills)", target)
			}
			data, err := os.ReadFile(found.Path)
			if err != nil {
				return fmt.Errorf("read %s: %w", found.Path, err)
			}
			truncated := false
			if len(data) > maxCLISkillDisplayBytes {
				data = data[:maxCLISkillDisplayBytes]
				truncated = true
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Name: %s\n", found.Name)
			if found.Scope != "" {
				fmt.Fprintf(out, "Scope: %s\n", found.Scope)
			}
			if found.Version != "" {
				fmt.Fprintf(out, "Version: %s\n", found.Version)
			}
			fmt.Fprintf(out, "Path: %s\n", found.Path)
			if found.Description != "" {
				fmt.Fprintf(out, "Description: %s\n", found.Description)
			}
			fmt.Fprintf(out, "\n%s", string(data))
			if len(data) > 0 && data[len(data)-1] != '\n' {
				fmt.Fprintln(out)
			}
			if truncated {
				fmt.Fprintln(out, "... [truncated at 32KB]")
			}
			return nil
		},
	})

	var statusGlobal bool
	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Check skill-hub status for project or global skills",
		RunE: func(cmd *cobra.Command, _ []string) error {
			absCWD, _, err := loadCLIConfig(f)
			if err != nil {
				return err
			}
			res, err := config.NewSkillHubClient(absCWD).Status(cmd.Context(), statusGlobal)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), res)
			return nil
		},
	}
	statusCmd.Flags().BoolVar(&statusGlobal, "global", false, "Inspect global skill-hub status")
	root.AddCommand(statusCmd)

	availCmd := &cobra.Command{
		Use:   "avail [pattern]",
		Short: "List available skills in skill-hub repositories",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			absCWD, _, err := loadCLIConfig(f)
			if err != nil {
				return err
			}
			pattern := ""
			if len(args) > 0 {
				pattern = args[0]
			}
			res, err := config.NewSkillHubClient(absCWD).ListAvailable(cmd.Context(), pattern)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), res)
			return nil
		},
	}
	root.AddCommand(availCmd)

	var useGlobal bool
	useCmd := &cobra.Command{
		Use:   "use <id>",
		Short: "Enable and apply a skill via skill-hub",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			absCWD, _, err := loadCLIConfig(f)
			if err != nil {
				return err
			}
			res, err := config.NewSkillHubClient(absCWD).UseAndApply(cmd.Context(), args[0], useGlobal)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), res)
			return nil
		},
	}
	useCmd.Flags().BoolVar(&useGlobal, "global", false, "Enable and apply globally")
	root.AddCommand(useCmd)

	var removeGlobal bool
	removeCmd := &cobra.Command{
		Use:   "remove <id>",
		Short: "Remove a skill-hub-managed skill",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			absCWD, _, err := loadCLIConfig(f)
			if err != nil {
				return err
			}
			res, err := config.NewSkillHubClient(absCWD).Remove(cmd.Context(), args[0], removeGlobal)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), res)
			return nil
		},
	}
	removeCmd.Flags().BoolVar(&removeGlobal, "global", false, "Remove from global skill-hub state")
	root.AddCommand(removeCmd)

	var syncGlobal bool
	syncCmd := &cobra.Command{
		Use:   "sync",
		Short: "Sync skill-hub repositories and refresh applied skills (never pushes)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			absCWD, _, err := loadCLIConfig(f)
			if err != nil {
				return err
			}
			res, err := config.NewSkillHubClient(absCWD).Sync(cmd.Context(), syncGlobal)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), res)
			return nil
		},
	}
	syncCmd.Flags().BoolVar(&syncGlobal, "global", false, "Refresh global skill-hub copies after sync")
	root.AddCommand(syncCmd)

	return root
}

func runSkillsList(cmd *cobra.Command, f *cliFlags) error {
	absCWD, cfg, err := loadCLIConfig(f)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	skills := config.DiscoverSkillsWithRoots(absCWD, cfg.AllowedRoots, cfg.DeniedPaths)
	if len(skills) == 0 {
		fmt.Fprintln(out, "No skills discovered.")
	} else {
		fmt.Fprintf(out, "Skills (%d):\n", len(skills))
		for _, sk := range skills {
			var tags []string
			if sk.Scope != "" {
				tags = append(tags, string(sk.Scope))
			}
			if sk.Version != "" {
				tags = append(tags, "v"+sk.Version)
			}
			meta := ""
			if len(tags) > 0 {
				meta = " [" + strings.Join(tags, ", ") + "]"
			}
			if sk.Description != "" {
				fmt.Fprintf(out, "  - %s%s (%s): %s\n", sk.Name, meta, sk.Path, sk.Description)
			} else {
				fmt.Fprintf(out, "  - %s%s (%s)\n", sk.Name, meta, sk.Path)
			}
		}
	}
	sh := config.NewSkillHubClient(absCWD)
	if sh.Available() {
		fmt.Fprintf(out, "skill-hub: %s\n", sh.BinaryPath)
	} else {
		fmt.Fprintf(out, "skill-hub: not found (install via %s)\n", config.SkillHubRepoURL)
	}
	return nil
}
