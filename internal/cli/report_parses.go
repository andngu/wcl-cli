// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Novel feature: report-wide parse review — every player's parse percentile
// per kill in one report, colored by Warcraft Logs tier.
// wcl:data-source live

package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// parseTier maps a parse percentile to the Warcraft Logs color tier.
func parseTier(pct float64) string {
	switch {
	case pct >= 100:
		return "gold"
	case pct >= 99:
		return "pink"
	case pct >= 95:
		return "orange"
	case pct >= 75:
		return "purple"
	case pct >= 50:
		return "blue"
	case pct >= 25:
		return "green"
	default:
		return "grey"
	}
}

func newNovelReportParsesCmd(flags *rootFlags) *cobra.Command {
	var metric string
	cmd := &cobra.Command{
		Use:   "parses <code>",
		Short: "Every player's parse percentile per kill in one report",
		Long: strings.Trim(`
Print all players' parse percentiles for each killed encounter in a report, tagged with the Warcraft Logs color tier (grey/green/blue/purple/orange/pink/gold).
Use this for all players' parse percentiles in one report. Do NOT use it for one character's historical bests across reports; use 'character parses' instead.`, "\n"),
		Example: strings.Trim(`
  wcl-cli report parses AbCdEf1234567890
  wcl-cli report parses AbCdEf1234567890 --metric hps --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only": "true",
			"wcl:happy-args": "code=AbCdEf1234567890",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch report-wide parse rankings")
				return nil
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("report <code> is required"))
			}
			m := strings.ToLower(metric)
			if m != "dps" && m != "hps" && m != "playerscore" {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("--metric must be dps, hps, or playerscore"))
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			query := fmt.Sprintf(`query($code: String!) { reportData { report(code: $code) {
				title
				rankings(playerMetric: %s)
			} }%s}`, m, gqlRateLimitField)
			data, err := gqlQuery(ctx, flags, "report parses", query, map[string]any{"code": args[0]})
			if err != nil {
				return err
			}
			var report struct {
				Title    string          `json:"title"`
				Rankings json.RawMessage `json:"rankings"`
			}
			if err := gqlUnwrap(data, &report, "reportData", "report"); err != nil {
				return err
			}

			// rankings is a JSON scalar: {data: [{encounter, fightID, roles: {tanks|healers|dps: {characters: [...]}}}]}
			type rankedChar struct {
				Name           string  `json:"name"`
				Class          string  `json:"class"`
				Spec           string  `json:"spec"`
				Amount         float64 `json:"amount"`
				RankPercent    float64 `json:"rankPercent"`
				BracketPercent float64 `json:"bracketPercent"`
			}
			var rankings struct {
				Data []struct {
					Encounter struct {
						ID   int    `json:"id"`
						Name string `json:"name"`
					} `json:"encounter"`
					FightID int `json:"fightID"`
					Roles   map[string]struct {
						Characters []rankedChar `json:"characters"`
					} `json:"roles"`
				} `json:"data"`
			}
			if err := json.Unmarshal(report.Rankings, &rankings); err != nil {
				// Shape drifted — fall back to the raw payload so nothing is hidden.
				fmt.Fprintln(cmd.ErrOrStderr(), "warning: unexpected rankings shape; emitting raw payload")
				return printOutputWithFlagsMeta(cmd.OutOrStdout(), report.Rankings, flags, map[string]any{"source": "live"})
			}

			type row struct {
				Encounter string  `json:"encounter"`
				FightID   int     `json:"fight_id"`
				Player    string  `json:"player"`
				Class     string  `json:"class"`
				Spec      string  `json:"spec"`
				Role      string  `json:"role"`
				Amount    float64 `json:"amount"`
				ParsePct  float64 `json:"parse_pct"`
				Tier      string  `json:"tier"`
			}
			rows := make([]row, 0)
			for _, kill := range rankings.Data {
				for role, group := range kill.Roles {
					for _, ch := range group.Characters {
						rows = append(rows, row{
							Encounter: kill.Encounter.Name,
							FightID:   kill.FightID,
							Player:    ch.Name,
							Class:     ch.Class,
							Spec:      ch.Spec,
							Role:      role,
							Amount:    ch.Amount,
							ParsePct:  ch.RankPercent,
							Tier:      parseTier(ch.RankPercent),
						})
					}
				}
			}
			if len(rows) == 0 {
				fmt.Fprintln(cmd.ErrOrStderr(), "no ranked kills in this report (wipes-only logs have no parses)")
			}
			out := map[string]any{"title": report.Title, "metric": m, "parses": rows}
			return printJSONFiltered(cmd.OutOrStdout(), out, flags)
		},
	}
	cmd.Flags().StringVar(&metric, "metric", "dps", "Parse metric: dps, hps, or playerscore")
	return cmd
}
