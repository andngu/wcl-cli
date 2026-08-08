// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Hand-authored absorbed commands: guild reports / guild attendance.
// wcl:data-source live

package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func newGuildCmd(flags *rootFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "guild",
		Short:       "Guild views: recent reports and raid attendance",
		Annotations: map[string]string{"mcp:read-only": "true"},
		RunE:        parentNoSubcommandRunE(flags),
	}
	cmd.AddCommand(newGuildReportsCmd(flags))
	cmd.AddCommand(newGuildAttendanceCmd(flags))
	return cmd
}

type guildLocator struct {
	server string
	region string
}

func (g *guildLocator) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&g.server, "server", "", "Server slug, lowercase-hyphenated (e.g. illidan, area-52)")
	cmd.Flags().StringVar(&g.region, "region", "us", "Server region: us, eu, kr, tw, cn")
}

func newGuildReportsCmd(flags *rootFlags) *cobra.Command {
	loc := &guildLocator{}
	var limit int
	cmd := &cobra.Command{
		Use:   "reports <name>",
		Short: "Recent public reports uploaded by a guild",
		Example: strings.Trim(`
  wcl-cli guild reports "Liquid" --server illidan --region us
  wcl-cli guild reports "Echo" --server tarren-mill --region eu --limit 5 --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only": "true",
			"wcl:happy-args": "name=Liquid;--server=illidan;--region=us",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch guild reports")
				return nil
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("guild <name> is required"))
			}
			if loc.server == "" {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("--server is required (lowercase slug, e.g. illidan)"))
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			query := `query($name: String!, $server: String!, $region: String!, $limit: Int!) {
				reportData { reports(guildName: $name, guildServerSlug: $server, guildServerRegion: $region, limit: $limit) {
					data { code title startTime endTime zone { id name } owner { name } }
				} }` + gqlRateLimitField + `}`
			data, err := gqlQuery(ctx, flags, "guild reports", query, map[string]any{
				"name": args[0], "server": loc.server, "region": loc.region, "limit": limit,
			})
			if err != nil {
				return err
			}
			var reports struct {
				Data []json.RawMessage `json:"data"`
			}
			if err := gqlUnwrap(data, &reports, "reportData", "reports"); err != nil {
				return err
			}
			return printJSONFiltered(cmd.OutOrStdout(), reports.Data, flags)
		},
	}
	loc.register(cmd)
	cmd.Flags().IntVar(&limit, "limit", 10, "Maximum reports to return")
	return cmd
}

func newGuildAttendanceCmd(flags *rootFlags) *cobra.Command {
	loc := &guildLocator{}
	var limit int
	var zoneID int
	cmd := &cobra.Command{
		Use:   "attendance <name>",
		Short: "Raid attendance table for a guild's recent reports",
		Example: strings.Trim(`
  wcl-cli guild attendance "Liquid" --server illidan --region us
  wcl-cli guild attendance "Liquid" --server illidan --zone 42 --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only": "true",
			"wcl:happy-args": "name=Liquid;--server=illidan;--region=us",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch guild attendance")
				return nil
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("guild <name> is required"))
			}
			if loc.server == "" {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("--server is required (lowercase slug, e.g. illidan)"))
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			vars := map[string]any{
				"name": args[0], "server": loc.server, "region": loc.region, "limit": limit,
			}
			varDecl := "$name: String!, $server: String!, $region: String!, $limit: Int!"
			attArgs := "limit: $limit"
			if zoneID > 0 {
				varDecl += ", $zone: Int"
				attArgs += ", zoneID: $zone"
				vars["zone"] = zoneID
			}
			query := fmt.Sprintf(`query(%s) { guildData {
				guild(name: $name, serverSlug: $server, serverRegion: $region) {
					id name
					attendance(%s) { data { code startTime zone { name } players { name presence type } } }
				}
			}%s}`, varDecl, attArgs, gqlRateLimitField)
			data, err := gqlQuery(ctx, flags, "guild attendance", query, vars)
			if err != nil {
				return err
			}
			var guild json.RawMessage
			if err := gqlUnwrap(data, &guild, "guildData", "guild"); err != nil {
				return err
			}
			return printOutputWithFlagsMeta(cmd.OutOrStdout(), guild, flags, map[string]any{"source": "live"})
		},
	}
	loc.register(cmd)
	cmd.Flags().IntVar(&limit, "limit", 16, "Maximum attendance pages/raid nights to include")
	cmd.Flags().IntVar(&zoneID, "zone", 0, "Restrict attendance to one zone ID")
	return cmd
}
