// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Novel command scaffold. Implement the RunE body before shipping.
// generate --force preserves implemented bodies; untouched TODO scaffolds may refresh.

package cli

import (
	"github.com/spf13/cobra"
)

func newNovelReportCmd(flags *rootFlags) *cobra.Command {

	cmd := &cobra.Command{
		Use:         "report",
		Short:       "report subcommands: actors, events, export-log, fights, parses, progress, table",
		Annotations: map[string]string{"mcp:read-only": "true"},
		RunE:        parentNoSubcommandRunE(flags),
	}
	cmd.AddCommand(newReportFightsCmd(flags))
	cmd.AddCommand(newReportActorsCmd(flags))
	cmd.AddCommand(newReportTableCmd(flags))
	cmd.AddCommand(newReportEventsCmd(flags))
	cmd.AddCommand(newNovelReportExportLogCmd(flags))
	cmd.AddCommand(newNovelReportParsesCmd(flags))
	cmd.AddCommand(newNovelReportProgressCmd(flags))
	return cmd
}
