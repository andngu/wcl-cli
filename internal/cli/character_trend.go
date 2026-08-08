// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Novel feature: parse-history snapshots + trends. 'character snapshot' stores
// a timestamped zoneRankings row; 'character trend' charts parse movement per
// encounter from local history the Warcraft Logs API cannot return.
// wcl:data-source local
// ('character snapshot' is the live writer that builds this local history)

package cli

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// zoneRankingsPayload is the defensive subset of the zoneRankings JSON scalar.
type zoneRankingsPayload struct {
	BestPerformanceAverage   float64 `json:"bestPerformanceAverage"`
	MedianPerformanceAverage float64 `json:"medianPerformanceAverage"`
	Rankings                 []struct {
		Encounter struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"encounter"`
		RankPercent   float64 `json:"rankPercent"`
		MedianPercent float64 `json:"medianPercent"`
		TotalKills    int     `json:"totalKills"`
	} `json:"rankings"`
}

func newCharacterSnapshotCmd(flags *rootFlags) *cobra.Command {
	cq := &characterQueryFlags{}
	var zoneID int
	var difficulty int
	cmd := &cobra.Command{
		Use:   "snapshot <name>",
		Short: "Store a timestamped parse snapshot for later trend analysis",
		Long: strings.Trim(`
Fetch the character's current zone rankings and store them as a timestamped row in the local history.
Run this regularly (e.g. after each raid night); 'character trend' charts the movement.`, "\n"),
		Example: strings.Trim(`
  wcl-cli character snapshot Zeepwn --server illidan --region us
  wcl-cli character snapshot Zeepwn --server illidan --metric hps`, "\n"),
		Annotations: map[string]string{
			"wcl:happy-args": "name=Zeepwn;--server=illidan;--region=us",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would snapshot character zone rankings into local history")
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
			character, err := fetchZoneRankings(ctx, flags, "character snapshot", args[0], cq, zoneID, difficulty)
			if err != nil {
				return err
			}
			var parsed struct {
				ZoneRankings json.RawMessage `json:"zoneRankings"`
			}
			if err := json.Unmarshal(character, &parsed); err != nil || len(parsed.ZoneRankings) == 0 || string(parsed.ZoneRankings) == "null" {
				return apiErr(fmt.Errorf("no zoneRankings in response for %s", args[0]))
			}
			db, _, err := openWCLStore(ctx)
			if err != nil {
				return err
			}
			defer db.Close()
			ts := time.Now().Unix()
			if _, err := db.DB().ExecContext(ctx,
				`INSERT INTO wcl_parse_snapshots (ts, character_name, server_slug, server_region, zone_id, difficulty, metric, payload)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				ts, strings.ToLower(args[0]), cq.server, cq.region, zoneID, difficulty, strings.ToLower(cq.metric), string(parsed.ZoneRankings)); err != nil {
				return configErr(fmt.Errorf("writing snapshot: %w", err))
			}
			var payload zoneRankingsPayload
			_ = json.Unmarshal(parsed.ZoneRankings, &payload)
			out := map[string]any{
				"snapshotted_at":           time.Unix(ts, 0).Format(time.RFC3339),
				"character":                args[0],
				"metric":                   cq.metric,
				"best_performance_average": payload.BestPerformanceAverage,
				"encounters_ranked":        len(payload.Rankings),
			}
			return printJSONFiltered(cmd.OutOrStdout(), out, flags)
		},
	}
	cq.register(cmd)
	cmd.Flags().IntVar(&zoneID, "zone", 0, "Zone ID to snapshot (defaults to the current tier)")
	cmd.Flags().IntVar(&difficulty, "difficulty", 0, "Difficulty filter (3=normal, 4=heroic, 5=mythic for raids)")
	return cmd
}

// emptyTrendView is the shape-consistent zero-state trend payload.
func emptyTrendView(character, metric string) map[string]any {
	return map[string]any{
		"character": character,
		"metric":    strings.ToLower(metric),
		"snapshots": 0,
		"overall":   []any{},
		"trends":    []any{},
		"note":      "no snapshots yet; run 'character snapshot' to build history",
	}
}

func newNovelCharacterTrendCmd(flags *rootFlags) *cobra.Command {
	var flagServer string
	var flagRegion string
	var metric string
	var difficulty int
	cmd := &cobra.Command{
		Use:   "trend <name>",
		Short: "Chart parse-percentile movement per encounter from local snapshots",
		Long: strings.Trim(`
Use 'character trend' to see how parses changed over time from locally stored snapshots.
Do NOT use it for current best parses; use 'character parses' instead.
Run 'character snapshot' regularly to build history.`, "\n"),
		Example: strings.Trim(`
  wcl-cli character trend Zeepwn --server illidan --region us
  wcl-cli character trend Zeepwn --server illidan --metric hps --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only":          "true",
			"wcl:happy-args":          "name=Zeepwn;--server=illidan;--region=us",
			"wcl:no-error-path-probe": "true",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would chart parse trend from local snapshots")
				return nil
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("character <name> is required"))
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			dbPath := defaultDBPath("wcl-cli")
			if _, statErr := os.Stat(dbPath); os.IsNotExist(statErr) {
				fmt.Fprintf(cmd.ErrOrStderr(), "no local history at %s\nrun: wcl-cli character snapshot %s --server <slug> --region <region>\n", dbPath, args[0])
				return printJSONFiltered(cmd.OutOrStdout(), emptyTrendView(args[0], metric), flags)
			}
			db, _, err := openWCLStore(ctx)
			if err != nil {
				return err
			}
			defer db.Close()
			where := `character_name = ? AND metric = ? AND difficulty = ?`
			queryArgs := []any{strings.ToLower(args[0]), strings.ToLower(metric), difficulty}
			if flagServer != "" {
				where += ` AND server_slug = ?`
				queryArgs = append(queryArgs, flagServer)
			}
			if flagRegion != "" {
				where += ` AND server_region = ?`
				queryArgs = append(queryArgs, flagRegion)
			}
			rows, err := db.DB().QueryContext(ctx,
				`SELECT ts, payload FROM wcl_parse_snapshots WHERE `+where+` ORDER BY ts ASC`, queryArgs...)
			if err != nil {
				return configErr(fmt.Errorf("querying snapshots: %w", err))
			}
			type rawSnap struct {
				ts      int64
				payload string
			}
			raws := make([]rawSnap, 0)
			for rows.Next() {
				var r rawSnap
				var payload sql.NullString
				if err := rows.Scan(&r.ts, &payload); err != nil {
					_ = rows.Close()
					return configErr(fmt.Errorf("scanning snapshot: %w", err))
				}
				r.payload = payload.String
				raws = append(raws, r)
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return configErr(fmt.Errorf("iterating snapshots: %w", err))
			}
			if err := rows.Close(); err != nil {
				return configErr(fmt.Errorf("closing snapshot rows: %w", err))
			}
			if len(raws) == 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "no snapshots for %s at difficulty %d yet\nrun: wcl-cli character snapshot %s --server <slug> --region <region>\n", args[0], difficulty, args[0])
				return printJSONFiltered(cmd.OutOrStdout(), emptyTrendView(args[0], metric), flags)
			}

			type point struct {
				At       string  `json:"at"`
				ParsePct float64 `json:"parse_pct"`
				Tier     string  `json:"tier"`
			}
			type encounterTrend struct {
				Encounter string  `json:"encounter"`
				Points    []point `json:"points"`
				Delta     float64 `json:"delta"`
			}
			trends := map[string]*encounterTrend{}
			overall := make([]map[string]any, 0, len(raws))
			for _, r := range raws {
				var payload zoneRankingsPayload
				if json.Unmarshal([]byte(r.payload), &payload) != nil {
					continue
				}
				at := time.Unix(r.ts, 0).Format("2006-01-02 15:04")
				overall = append(overall, map[string]any{
					"at": at, "best_performance_average": payload.BestPerformanceAverage,
				})
				for _, rank := range payload.Rankings {
					t, ok := trends[rank.Encounter.Name]
					if !ok {
						t = &encounterTrend{Encounter: rank.Encounter.Name}
						trends[rank.Encounter.Name] = t
					}
					t.Points = append(t.Points, point{At: at, ParsePct: rank.RankPercent, Tier: parseTier(rank.RankPercent)})
				}
			}
			result := make([]encounterTrend, 0, len(trends))
			for _, t := range trends {
				if n := len(t.Points); n >= 2 {
					t.Delta = t.Points[n-1].ParsePct - t.Points[0].ParsePct
				}
				result = append(result, *t)
			}
			sort.Slice(result, func(i, j int) bool { return result[i].Encounter < result[j].Encounter })
			out := map[string]any{
				"character": args[0],
				"metric":    strings.ToLower(metric),
				"snapshots": len(raws),
				"overall":   overall,
				"trends":    result,
			}
			return printJSONFiltered(cmd.OutOrStdout(), out, flags)
		},
	}
	cmd.Flags().StringVar(&flagServer, "server", "", "Server slug filter (matches snapshots stored with this slug)")
	cmd.Flags().StringVar(&flagRegion, "region", "", "Server region filter (us, eu, kr, tw, cn)")
	cmd.Flags().StringVar(&metric, "metric", "dps", "Metric the snapshots were taken with: dps, hps, bossdps, tankhps, playerscore")
	cmd.Flags().IntVar(&difficulty, "difficulty", 0, "Difficulty the snapshots were taken with (0 = default tier snapshot)")
	return cmd
}
