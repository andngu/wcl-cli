// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Novel command scaffold. Implement the RunE body before shipping.
// generate --force preserves implemented bodies; untouched TODO scaffolds may refresh.

package cli

import (
	"github.com/spf13/cobra"
)

func newNovelWorldCmd(flags *rootFlags) *cobra.Command {

	cmd := &cobra.Command{
		Use:         "world",
		Short:       "world subcommands: encounters, search, sync, zones",
		Annotations: map[string]string{"mcp:read-only": "true"},
		RunE:        parentNoSubcommandRunE(flags),
	}
	cmd.AddCommand(newWorldZonesCmd(flags))
	cmd.AddCommand(newWorldEncountersCmd(flags))
	cmd.AddCommand(newWorldSyncCmd(flags))
	cmd.AddCommand(newNovelWorldSearchCmd(flags))
	return cmd
}
