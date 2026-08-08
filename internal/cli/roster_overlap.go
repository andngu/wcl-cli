// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Novel feature: cross-report roster analytics — fetch-or-cache each report's
// actor roster, then join locally for attendance/newcomers/missing across nights.
// wcl:data-source auto

package cli

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/andngu/wcl-cli/internal/store"
)

type rosterActor struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	SubType string `json:"subType"`
	Server  string `json:"server"`
}

// loadReportRoster returns the player roster for a report, reading the local
// cache first and fetching + caching on miss. Cached rosters cost zero points.
func loadReportRoster(ctx context.Context, flags *rootFlags, db *store.Store, code string) ([]rosterActor, bool, error) {
	rows, err := db.DB().QueryContext(ctx,
		`SELECT actor_id, name, sub_type, server FROM wcl_report_actors WHERE report_code = ? AND type = 'Player'`, code)
	if err != nil {
		return nil, false, fmt.Errorf("querying roster cache: %w", err)
	}
	cached := make([]rosterActor, 0)
	for rows.Next() {
		var a rosterActor
		var server sql.NullString
		if err := rows.Scan(&a.ID, &a.Name, &a.SubType, &server); err != nil {
			_ = rows.Close()
			return nil, false, fmt.Errorf("scanning roster cache: %w", err)
		}
		a.Type = "Player"
		a.Server = server.String
		cached = append(cached, a)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, false, fmt.Errorf("iterating roster cache: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, false, fmt.Errorf("closing roster cache rows: %w", err)
	}
	if len(cached) > 0 && flags.dataSource != "live" {
		return cached, true, nil
	}
	if flags.dataSource == "local" {
		if len(cached) == 0 {
			return nil, true, fmt.Errorf("no cached roster (run without --data-source local first)")
		}
		return cached, true, nil
	}

	query := `query($code: String!) { reportData { report(code: $code) {
		masterData { actors { id name type subType server } }
	} }` + gqlRateLimitField + `}`
	data, err := gqlQuery(ctx, flags, "roster overlap", query, map[string]any{"code": code})
	if err != nil {
		return nil, false, err
	}
	var master struct {
		Actors []rosterActor `json:"actors"`
	}
	if err := gqlUnwrap(data, &master, "reportData", "report", "masterData"); err != nil {
		return nil, false, err
	}
	players := make([]rosterActor, 0, len(master.Actors))
	now := time.Now().Unix()
	for _, a := range master.Actors {
		if !strings.EqualFold(a.Type, "Player") {
			continue
		}
		players = append(players, a)
		if _, err := db.DB().ExecContext(ctx,
			`INSERT OR REPLACE INTO wcl_report_actors (report_code, actor_id, name, type, sub_type, server, fetched_at)
			 VALUES (?, ?, ?, 'Player', ?, ?, ?)`,
			code, a.ID, a.Name, a.SubType, a.Server, now); err != nil {
			return nil, false, fmt.Errorf("caching roster row: %w", err)
		}
	}
	return players, false, nil
}

func newNovelRosterOverlapCmd(flags *rootFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "overlap <code> <code> [code...]",
		Short: "Attendance, newcomers, and missing players across raid-night reports",
		Long: strings.Trim(`
Join the player rosters of two or more reports locally: per-player attendance counts, newcomers (only in the latest report), and missing players (in earlier reports but not the latest).
Rosters are cached in SQLite, so repeat runs cost zero API points per already-seen report.`, "\n"),
		Example: strings.Trim(`
  wcl-cli roster overlap AbCdEf1234567890 GhIjKl0987654321
  wcl-cli roster overlap AbCdEf1234567890 GhIjKl0987654321 --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only": "true",
			"wcl:happy-args": "code=AbCdEf1234567890;code2=GhIjKl0987654321",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if len(args) < 2 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("at least two report codes are required"))
			}
			if dryRunOK(flags) {
				fmt.Fprintf(cmd.OutOrStdout(), "would join rosters across %d reports\n", len(args))
				return nil
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			db, _, err := openWCLStore(ctx)
			if err != nil {
				return err
			}
			defer db.Close()

			type reportRoster struct {
				code    string
				players map[string]rosterActor
				cached  bool
			}
			rosters := make([]reportRoster, 0, len(args))
			for _, code := range args {
				players, cached, err := loadReportRoster(ctx, flags, db, code)
				if err != nil {
					return fmt.Errorf("report %s: %w", code, err)
				}
				m := map[string]rosterActor{}
				for _, p := range players {
					m[strings.ToLower(p.Name)] = p
				}
				rosters = append(rosters, reportRoster{code: code, players: m, cached: cached})
			}

			type playerRow struct {
				Player   string   `json:"player"`
				Class    string   `json:"class"`
				Attended int      `json:"attended"`
				OutOf    int      `json:"out_of"`
				Reports  []string `json:"reports"`
			}
			all := map[string]*playerRow{}
			for _, r := range rosters {
				for key, p := range r.players {
					row, ok := all[key]
					if !ok {
						row = &playerRow{Player: p.Name, Class: p.SubType, OutOf: len(rosters)}
						all[key] = row
					}
					row.Attended++
					row.Reports = append(row.Reports, r.code)
				}
			}
			last := rosters[len(rosters)-1]
			newcomers := make([]string, 0)
			missing := make([]string, 0)
			for key, row := range all {
				_, inLast := last.players[key]
				if inLast && row.Attended == 1 && len(rosters) > 1 {
					newcomers = append(newcomers, row.Player)
				}
				if !inLast {
					missing = append(missing, row.Player)
				}
			}
			attendance := make([]playerRow, 0, len(all))
			for _, row := range all {
				attendance = append(attendance, *row)
			}
			sort.Slice(attendance, func(i, j int) bool {
				if attendance[i].Attended != attendance[j].Attended {
					return attendance[i].Attended > attendance[j].Attended
				}
				return attendance[i].Player < attendance[j].Player
			})
			sort.Strings(newcomers)
			sort.Strings(missing)
			cachedCount := 0
			for _, r := range rosters {
				if r.cached {
					cachedCount++
				}
			}
			out := map[string]any{
				"reports":             args,
				"players":             attendance,
				"newcomers_latest":    newcomers,
				"missing_from_latest": missing,
				"rosters_from_cache":  cachedCount,
			}
			return printJSONFiltered(cmd.OutOrStdout(), out, flags)
		},
	}
	return cmd
}
