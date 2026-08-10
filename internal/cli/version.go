// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

// version is the printed CLI's version, overridable at build time via ldflags.
var version = "0.0.0-dev"

// newVersionCmd prints the CLI name and version. Shared by the HTTP and device
// generators so both printed-CLI shapes carry an identical version command.
// Under machine output (--json/--agent) the version flows through the standard
// JSON path so agents get a parseable {"version": ...} result instead of a
// human line on stdout.
func newVersionCmd(flags *rootFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version",
		RunE: func(cmd *cobra.Command, args []string) error {
			if flags != nil && (flags.asJSON || flags.agent) {
				return printJSONFiltered(cmd.OutOrStdout(), map[string]any{
					"version": version,
				}, flags)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s %s\n", cmd.Root().Name(), version)
			return nil
		},
	}
}
