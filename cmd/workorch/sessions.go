package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/muidea/workorch/internal/session"
)

func newSessionsCmd(f *cliFlags) *cobra.Command {
	listFn := func(cmd *cobra.Command) error {
		absCWD, cfg, err := loadCLIConfig(f)
		if err != nil {
			return err
		}
		store := session.NewStore(cfg.SessionDir)
		list, err := store.List(absCWD)
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if len(list) == 0 {
			fmt.Fprintf(out, "No saved sessions for %s.\n", absCWD)
			return nil
		}
		for _, it := range list {
			title := it.Title
			if title == "" {
				title = "(untitled)"
			}
			fmt.Fprintf(out, "%s  %s  %s\n", it.SessionID, it.UpdatedAt.Local().Format("2006-01-02 15:04"), title)
		}
		return nil
	}

	root := &cobra.Command{
		Use:   "sessions",
		Short: "List or delete saved sessions for the workspace",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listFn(cmd)
		},
	}
	root.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List saved sessions for the workspace",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listFn(cmd)
		},
	})
	root.AddCommand(&cobra.Command{
		Use:   "delete <session_id>",
		Short: "Delete a saved session by ID",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			absCWD, cfg, err := loadCLIConfig(f)
			if err != nil {
				return err
			}
			store := session.NewStore(cfg.SessionDir)
			if err := store.Delete(absCWD, args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Deleted session %s.\n", args[0])
			return nil
		},
	})
	return root
}
