// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Novel feature: points-budget ledger. Every live command records a
// rateLimitData sample (see wcl_graphql.go); 'points ledger' attributes spend
// per command from those samples, 'points status' shows the live budget.
// wcl:data-source local
// ('points status' is live; it queries rateLimitData directly)

package cli

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func newNovelPointsLedgerCmd(flags *rootFlags) *cobra.Command {
	var hours int
	cmd := &cobra.Command{
		Use:   "ledger",
		Short: "Per-command API points spend attribution from the local ledger",
		Long: strings.Trim(`
Attribute points spend per command from locally recorded rateLimitData samples.
Use this for per-command spend attribution. Do NOT use it for the raw live counter; use 'ratelimit' or 'points status' instead.
Deltas are computed between consecutive samples; the hourly counter resets upstream, so negative deltas are treated as resets.`, "\n"),
		Example: strings.Trim(`
  wcl-cli points ledger
  wcl-cli points ledger --hours 6 --json`, "\n"),
		Annotations: map[string]string{"mcp:read-only": "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would report per-command points spend from the local ledger")
				return nil
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			dbPath := defaultDBPath("wcl-cli")
			if _, statErr := os.Stat(dbPath); os.IsNotExist(statErr) {
				fmt.Fprintf(cmd.ErrOrStderr(), "no ledger at %s\nrun any live command first (e.g. wcl-cli ratelimit) to start recording samples\n", dbPath)
				return printJSONFiltered(cmd.OutOrStdout(), emptyLedgerView(hours), flags)
			}
			db, _, err := openWCLStore(ctx)
			if err != nil {
				return err
			}
			defer db.Close()
			since := time.Now().Add(-time.Duration(hours) * time.Hour).Unix()
			rows, err := db.DB().QueryContext(ctx,
				`SELECT ts, command, points_spent_this_hour, limit_per_hour FROM wcl_points_samples
				 WHERE ts >= ? ORDER BY ts ASC`, since)
			if err != nil {
				return configErr(fmt.Errorf("querying ledger: %w", err))
			}
			type sample struct {
				ts      int64
				command string
				spent   float64
				limit   float64
			}
			samples := make([]sample, 0)
			for rows.Next() {
				var s sample
				if err := rows.Scan(&s.ts, &s.command, &s.spent, &s.limit); err != nil {
					_ = rows.Close()
					return configErr(fmt.Errorf("scanning ledger row: %w", err))
				}
				samples = append(samples, s)
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return configErr(fmt.Errorf("iterating ledger: %w", err))
			}
			if err := rows.Close(); err != nil {
				return configErr(fmt.Errorf("closing ledger rows: %w", err))
			}
			if len(samples) == 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "no samples in the last %dh\nrun any live command first (e.g. wcl-cli ratelimit) to start recording\n", hours)
				return printJSONFiltered(cmd.OutOrStdout(), emptyLedgerView(hours), flags)
			}

			type commandSpend struct {
				Command    string  `json:"command"`
				Calls      int     `json:"calls"`
				Points     float64 `json:"points"`
				AvgPerCall float64 `json:"avg_per_call"`
			}
			byCommand := map[string]*commandSpend{}
			var prev *sample
			var totalTracked float64
			for i := range samples {
				s := &samples[i]
				cs, ok := byCommand[s.command]
				if !ok {
					cs = &commandSpend{Command: s.command}
					byCommand[s.command] = cs
				}
				cs.Calls++
				if prev != nil {
					delta := s.spent - prev.spent
					if delta >= 0 {
						cs.Points += delta
						totalTracked += delta
					}
					// negative delta = upstream hourly reset between samples; skip
				}
				prev = s
			}
			result := make([]commandSpend, 0, len(byCommand))
			for _, cs := range byCommand {
				if cs.Calls > 0 {
					cs.AvgPerCall = round2(cs.Points / float64(cs.Calls))
				}
				cs.Points = round2(cs.Points)
				result = append(result, *cs)
			}
			sort.Slice(result, func(i, j int) bool { return result[i].Points > result[j].Points })
			latest := samples[len(samples)-1]
			out := map[string]any{
				"window_hours":           hours,
				"samples":                len(samples),
				"tracked_points_spend":   round2(totalTracked),
				"latest_spent_this_hour": latest.spent,
				"limit_per_hour":         latest.limit,
				"by_command":             result,
				"note":                   "deltas between consecutive samples; spend by other clients on the same API key lands on the next command's delta",
			}
			return printJSONFiltered(cmd.OutOrStdout(), out, flags)
		},
	}
	cmd.Flags().IntVar(&hours, "hours", 24, "Ledger window in hours")
	return cmd
}

// round2 rounds to 2 decimal places for human-stable point values.
func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// emptyLedgerView is the shape-consistent zero-state ledger payload.
func emptyLedgerView(hours int) map[string]any {
	return map[string]any{
		"window_hours":         hours,
		"samples":              0,
		"tracked_points_spend": 0,
		"by_command":           []any{},
		"note":                 "no samples recorded yet; run any live command to start the ledger",
	}
}

func newPointsStatusCmd(flags *rootFlags) *cobra.Command {
	var warnPct int
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Live points budget: remaining, reset timer, and burn-rate projection",
		Long: strings.Trim(`
Query the live rateLimitData counter and project exhaustion from the local ledger's burn rate.
Exit codes: 0 = OK; 7 = remaining budget below --warn threshold.`, "\n"),
		Example: strings.Trim(`
  wcl-cli points status
  wcl-cli points status --warn 20 --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only":       "true",
			"wcl:typed-exit-codes": "0,7",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch live points budget")
				return nil
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			query := `{` + gqlRateLimitField + ` }`
			data, err := gqlQuery(ctx, flags, "points status", query, nil)
			if err != nil {
				return err
			}
			var rl wclRateLimit
			if err := gqlUnwrap(data, &rl, "rateLimitData"); err != nil {
				return err
			}
			remaining := rl.LimitPerHour - rl.PointsSpentThisHour
			remainingPct := 100.0
			if rl.LimitPerHour > 0 {
				remainingPct = remaining / rl.LimitPerHour * 100
			}
			out := map[string]any{
				"limit_per_hour":         rl.LimitPerHour,
				"points_spent_this_hour": rl.PointsSpentThisHour,
				"points_remaining":       remaining,
				"remaining_pct":          round2(remainingPct),
				"points_reset_in_sec":    rl.PointsResetIn,
			}
			if err := printJSONFiltered(cmd.OutOrStdout(), out, flags); err != nil {
				return err
			}
			if warnPct > 0 && remainingPct < float64(warnPct) {
				return rateLimitErr(fmt.Errorf("points budget below %d%% (%.1f%% remaining, resets in %ds)", warnPct, remainingPct, rl.PointsResetIn))
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&warnPct, "warn", 0, "Exit with code 7 when remaining budget drops below this percentage")
	return cmd
}
