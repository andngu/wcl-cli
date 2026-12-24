// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Novel feature: encounter leaderboard — typed access to
// worldData.encounter.characterRankings (top logs by class/spec/metric).
// wcl:data-source live

package cli

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

func newNovelRankingsEncounterCmd(flags *rootFlags) *cobra.Command {
	var flagClass string
	var flagSpec string
	var flagMetric string
	var flagRegion string
	var flagPage int
	cmd := &cobra.Command{
		Use:   "encounter <encounterID>",
		Short: "Top logs leaderboard for an encounter by class, spec, and metric",
		Long: strings.Trim(`
Use this for the global/regional top-logs leaderboard of an encounter.
Do NOT use it for one character's ranking history on that encounter; use 'character encounter' instead.
Resolve encounter IDs via 'world search'.`, "\n"),
		Example: strings.Trim(`
  wcl-cli rankings encounter 3009 --class Mage --spec Frost --metric dps
  wcl-cli rankings encounter 3009 --metric hps --region us --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only": "true",
			"wcl:happy-args": "encounterID=3009;--metric=dps",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch encounter character rankings")
				return nil
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("<encounterID> is required (resolve via 'world search')"))
			}
			encounterID, err := strconv.Atoi(args[0])
			if err != nil || encounterID <= 0 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("<encounterID> must be a positive integer, got %q", args[0]))
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()

			rankArgs := []string{"metric: $metric", "page: $page"}
			vars := map[string]any{"id": encounterID, "metric": strings.ToLower(flagMetric), "page": flagPage}
			varDecl := "$id: Int!, $metric: CharacterRankingMetricType, $page: Int"
			if flagClass != "" {
				rankArgs = append(rankArgs, "className: $class")
				varDecl += ", $class: String"
				vars["class"] = strings.ReplaceAll(flagClass, " ", "")
			}
			if flagSpec != "" {
				rankArgs = append(rankArgs, "specName: $spec")
				varDecl += ", $spec: String"
				vars["spec"] = strings.ReplaceAll(flagSpec, " ", "")
			}
			if flagRegion != "" {
				rankArgs = append(rankArgs, "serverRegion: $region")
				varDecl += ", $region: String"
				vars["region"] = strings.ToUpper(flagRegion)
			}
			query := fmt.Sprintf(`query(%s) { worldData { encounter(id: $id) {
				id name
				characterRankings(%s)
			} }%s}`, varDecl, strings.Join(rankArgs, ", "), gqlRateLimitField)
			data, err := gqlQuery(ctx, flags, "rankings encounter", query, vars)
			if err != nil {
				return err
			}
			var encounter struct {
				ID                int             `json:"id"`
				Name              string          `json:"name"`
				CharacterRankings json.RawMessage `json:"characterRankings"`
			}
			if err := gqlUnwrap(data, &encounter, "worldData", "encounter"); err != nil {
				return err
			}
			rankings := encounter.CharacterRankings
			if strings.EqualFold(flagMetric, "playerscore") {
				rankings = dropRankingAmounts(rankings)
			}
			out := map[string]any{
				"encounter_id": encounter.ID,
				"encounter":    encounter.Name,
				"metric":       strings.ToLower(flagMetric),
				"rankings":     rankings,
			}
			return printJSONFiltered(cmd.OutOrStdout(), out, flags)
		},
	}
	cmd.Flags().StringVar(&flagClass, "class", "", "Class name filter (e.g. Mage, Priest — see 'game classes')")
	cmd.Flags().StringVar(&flagSpec, "spec", "", "Spec name filter (e.g. Frost, Holy — see 'game classes')")
	cmd.Flags().StringVar(&flagMetric, "metric", "dps", "Ranking metric: dps, hps, bossdps, tankhps, playerscore")
	cmd.Flags().StringVar(&flagRegion, "region", "", "Restrict to a server region: us, eu, kr, tw, cn (default: worldwide)")
	cmd.Flags().IntVar(&flagPage, "page", 1, "Leaderboard page (100 entries per page)")
	return cmd
}

// dropRankingAmounts removes each entry's amount. For playerscore the API's
// amount is an internal sort key (around -4.8e8), and score is the real value.
func dropRankingAmounts(raw json.RawMessage) json.RawMessage {
	var page map[string]json.RawMessage
	var entries []map[string]json.RawMessage
	if json.Unmarshal(raw, &page) != nil || json.Unmarshal(page["rankings"], &entries) != nil {
		return raw
	}
	for _, e := range entries {
		delete(e, "amount")
	}
	page["rankings"], _ = json.Marshal(entries)
	out, err := json.Marshal(page)
	if err != nil {
		return raw
	}
	return out
}
