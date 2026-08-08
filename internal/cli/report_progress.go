// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Novel feature: wipe-progression view — one fights query reshaped into a
// pull-by-pull progression curve per encounter.
// wcl:data-source live

package cli

import (
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

func newNovelReportProgressCmd(flags *rootFlags) *cobra.Command {
	var encounterID int
	cmd := &cobra.Command{
		Use:   "progress <code>",
		Short: "Pull-by-pull wipe progression for a raid report",
		Long: strings.Trim(`
Turn one report into an ordered progression curve: pull number, duration, boss HP remaining, kill flag, and best-pull marker per encounter.
Use this for pull-by-pull wipe progression on one encounter. Do NOT use it for the raw fight list; use 'report fights' instead.`, "\n"),
		Example: strings.Trim(`
  wcl-cli report progress AbCdEf1234567890
  wcl-cli report progress AbCdEf1234567890 --encounter 3009 --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only": "true",
			"wcl:happy-args": "code=AbCdEf1234567890",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would compute wipe progression from report fights")
				return nil
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("report <code> is required"))
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			query := `query($code: String!) { reportData { report(code: $code) {
				title
				fights(killType: Encounters) { id name difficulty kill bossPercentage fightPercentage startTime endTime encounterID size }
			} }` + gqlRateLimitField + `}`
			data, err := gqlQuery(ctx, flags, "report progress", query, map[string]any{"code": args[0]})
			if err != nil {
				return err
			}
			var report struct {
				Title  string     `json:"title"`
				Fights []wclFight `json:"fights"`
			}
			if err := gqlUnwrap(data, &report, "reportData", "report"); err != nil {
				return err
			}

			type pull struct {
				Pull           int     `json:"pull"`
				FightID        int     `json:"fight_id"`
				DurationSec    float64 `json:"duration_sec"`
				BossPctRemain  float64 `json:"boss_pct_remaining"`
				PhasePctRemain float64 `json:"fight_pct_remaining"`
				Kill           bool    `json:"kill"`
				BestPull       bool    `json:"best_pull"`
			}
			type encounterProgress struct {
				Encounter   string  `json:"encounter"`
				EncounterID int     `json:"encounter_id"`
				Difficulty  int     `json:"difficulty"`
				Killed      bool    `json:"killed"`
				BestPct     float64 `json:"best_pct_remaining"`
				Pulls       []pull  `json:"pulls"`
			}

			grouped := map[string]*encounterProgress{}
			var order []string
			for _, f := range report.Fights {
				if encounterID > 0 && f.EncounterID != encounterID {
					continue
				}
				key := fmt.Sprintf("%d-%d", f.EncounterID, f.Difficulty)
				g, ok := grouped[key]
				if !ok {
					g = &encounterProgress{Encounter: f.Name, EncounterID: f.EncounterID, Difficulty: f.Difficulty, BestPct: 100}
					grouped[key] = g
					order = append(order, key)
				}
				p := pull{
					Pull:           len(g.Pulls) + 1,
					FightID:        f.ID,
					DurationSec:    fightDurationSeconds(f),
					BossPctRemain:  f.BossPercentage,
					PhasePctRemain: f.FightPercentage,
					Kill:           f.Kill,
				}
				if f.Kill {
					g.Killed = true
					g.BestPct = 0
				} else if f.BossPercentage < g.BestPct {
					g.BestPct = f.BossPercentage
				}
				g.Pulls = append(g.Pulls, p)
			}
			result := make([]encounterProgress, 0, len(order))
			for _, key := range order {
				g := grouped[key]
				bestIdx, bestVal := -1, 101.0
				for i, p := range g.Pulls {
					if p.Kill {
						bestIdx = i
						break
					}
					if p.BossPctRemain < bestVal {
						bestVal, bestIdx = p.BossPctRemain, i
					}
				}
				if bestIdx >= 0 {
					g.Pulls[bestIdx].BestPull = true
				}
				result = append(result, *g)
			}
			sort.SliceStable(result, func(i, j int) bool { return result[i].EncounterID < result[j].EncounterID })
			if len(result) == 0 {
				fmt.Fprintln(cmd.ErrOrStderr(), "no encounter pulls in this report (trash-only log, or --encounter did not match)")
			}
			out := map[string]any{"title": report.Title, "encounters": result}
			return printJSONFiltered(cmd.OutOrStdout(), out, flags)
		},
	}
	cmd.Flags().IntVar(&encounterID, "encounter", 0, "Only this encounter ID (resolve via 'world search')")
	return cmd
}
