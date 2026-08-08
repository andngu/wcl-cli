// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Hand-authored absorbed commands: character parses / character encounter.
// wcl:data-source live

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// characterQueryFlags are shared by every character subcommand.
type characterQueryFlags struct {
	server string
	region string
	metric string
}

func (c *characterQueryFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&c.server, "server", "", "Server slug, lowercase-hyphenated (e.g. illidan, area-52)")
	cmd.Flags().StringVar(&c.region, "region", "us", "Server region: us, eu, kr, tw, cn")
	cmd.Flags().StringVar(&c.metric, "metric", "dps", "Ranking metric: dps, hps, bossdps, tankhps, playerscore")
}

func (c *characterQueryFlags) validate() error {
	if c.server == "" {
		return fmt.Errorf("--server is required (lowercase slug, e.g. illidan)")
	}
	return nil
}

func newCharacterParsesCmd(flags *rootFlags) *cobra.Command {
	cq := &characterQueryFlags{}
	var zoneID int
	var difficulty int
	cmd := &cobra.Command{
		Use:   "parses <name>",
		Short: "Best parse percentiles for a character across a raid zone",
		Long: strings.Trim(`
Fetch a character's current zone rankings ("parses") — best percentile per encounter for the chosen metric.
Use this for current best parses. Do NOT use it for historical trends; use 'character trend' instead.`, "\n"),
		Example: strings.Trim(`
  wcl-cli character parses Zeepwn --server illidan --region us
  wcl-cli character parses Zeepwn --server illidan --metric hps --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only": "true",
			"wcl:happy-args": "name=Zeepwn;--server=illidan;--region=us",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch character zone rankings")
				return nil
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("character <name> is required"))
			}
			if err := cq.validate(); err != nil {
				_ = cmd.Usage()
				return usageErr(err)
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			data, err := fetchZoneRankings(ctx, flags, "character parses", args[0], cq, zoneID, difficulty)
			if err != nil {
				return err
			}
			return printOutputWithFlagsMeta(cmd.OutOrStdout(), data, flags, map[string]any{"source": "live"})
		},
	}
	cq.register(cmd)
	cmd.Flags().IntVar(&zoneID, "zone", 0, "Zone ID to rank against (defaults to the current tier; resolve IDs via 'world search')")
	cmd.Flags().IntVar(&difficulty, "difficulty", 0, "Difficulty filter (3=normal, 4=heroic, 5=mythic for raids)")
	return cmd
}

// fetchZoneRankings is shared by 'character parses' and 'character snapshot'.
// Returns the character object (name, classID, zoneRankings) as raw JSON.
func fetchZoneRankings(ctx context.Context, flags *rootFlags, commandName, name string, cq *characterQueryFlags, zoneID, difficulty int) (json.RawMessage, error) {
	vars := map[string]any{
		"name": name, "server": cq.server, "region": cq.region, "metric": cq.metric,
	}
	varDecl := "$name: String!, $server: String!, $region: String!, $metric: CharacterPageRankingMetricType"
	rankArgs := "metric: $metric"
	if zoneID > 0 {
		varDecl += ", $zone: Int"
		rankArgs += ", zoneID: $zone"
		vars["zone"] = zoneID
	}
	if difficulty > 0 {
		varDecl += ", $difficulty: Int"
		rankArgs += ", difficulty: $difficulty"
		vars["difficulty"] = difficulty
	}
	query := fmt.Sprintf(`query(%s) { characterData {
		character(name: $name, serverSlug: $server, serverRegion: $region) {
			name classID
			zoneRankings(%s)
		}
	}%s}`, varDecl, rankArgs, gqlRateLimitField)
	data, err := gqlQuery(ctx, flags, commandName, query, vars)
	if err != nil {
		return nil, err
	}
	var character json.RawMessage
	if err := gqlUnwrap(data, &character, "characterData", "character"); err != nil {
		return nil, err
	}
	return character, nil
}

func newCharacterEncounterCmd(flags *rootFlags) *cobra.Command {
	cq := &characterQueryFlags{}
	var encounterID int
	var difficulty int
	cmd := &cobra.Command{
		Use:   "encounter <name>",
		Short: "A character's ranking history on one encounter",
		Long: strings.Trim(`
Fetch a character's encounter rankings (all ranked kills for one boss, with parse percentiles).
Use this for one character's history on one encounter. Do NOT use it for the global leaderboard; use 'rankings encounter' instead.`, "\n"),
		Example: strings.Trim(`
  wcl-cli character encounter Zeepwn --server illidan --encounter 3009
  wcl-cli character encounter Zeepwn --server illidan --encounter 3009 --metric hps --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only": "true",
			"wcl:happy-args": "name=Zeepwn;--server=illidan;--encounter=3009",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch character encounter rankings")
				return nil
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("character <name> is required"))
			}
			if err := cq.validate(); err != nil {
				_ = cmd.Usage()
				return usageErr(err)
			}
			if encounterID <= 0 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("--encounter <id> is required (resolve IDs via 'world search')"))
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			diffClause := ""
			vars := map[string]any{
				"name": args[0], "server": cq.server, "region": cq.region,
				"encounter": encounterID, "metric": cq.metric,
			}
			varDecl := "$name: String!, $server: String!, $region: String!, $encounter: Int!, $metric: CharacterRankingMetricType"
			if difficulty > 0 {
				diffClause = ", difficulty: $difficulty"
				varDecl += ", $difficulty: Int"
				vars["difficulty"] = difficulty
			}
			query := fmt.Sprintf(`query(%s) { characterData {
				character(name: $name, serverSlug: $server, serverRegion: $region) {
					name classID
					encounterRankings(encounterID: $encounter, metric: $metric%s)
				}
			}%s}`, varDecl, diffClause, gqlRateLimitField)
			data, err := gqlQuery(ctx, flags, "character encounter", query, vars)
			if err != nil {
				return err
			}
			var character json.RawMessage
			if err := gqlUnwrap(data, &character, "characterData", "character"); err != nil {
				return err
			}
			return printOutputWithFlagsMeta(cmd.OutOrStdout(), character, flags, map[string]any{"source": "live"})
		},
	}
	cq.register(cmd)
	cmd.Flags().IntVar(&encounterID, "encounter", 0, "Encounter ID (resolve via 'world search')")
	cmd.Flags().IntVar(&difficulty, "difficulty", 0, "Difficulty filter (3=normal, 4=heroic, 5=mythic for raids)")
	return cmd
}
