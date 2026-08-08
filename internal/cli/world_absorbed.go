// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Hand-authored absorbed commands: world zones / world encounters / world sync,
// plus game classes and root-level ratelimit.
// world zones|encounters, game classes, ratelimit: wcl:data-source live
// world sync: wcl:data-source live (writes the local reference cache)

package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

type wclZone struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Frozen    bool   `json:"frozen"`
	Expansion struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"expansion"`
	Encounters []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"encounters"`
}

func fetchZones(cmd *cobra.Command, flags *rootFlags, commandName string) ([]wclZone, error) {
	ctx, cancel := boundCtx(cmd.Context(), flags)
	defer cancel()
	query := `{ worldData { zones { id name frozen expansion { id name } encounters { id name } } }` + gqlRateLimitField + `}`
	data, err := gqlQuery(ctx, flags, commandName, query, nil)
	if err != nil {
		return nil, err
	}
	var zones []wclZone
	if err := gqlUnwrap(data, &zones, "worldData", "zones"); err != nil {
		return nil, err
	}
	return zones, nil
}

func newWorldZonesCmd(flags *rootFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "zones",
		Short: "List all raid/dungeon zones with their encounters (live API)",
		Long: strings.Trim(`
List every Warcraft Logs zone with its encounters from the live API.
Use this for the full live reference table. Do NOT use it for quick ID lookups; use 'world search' (free, local) instead.`, "\n"),
		Example: strings.Trim(`
  wcl-cli world zones
  wcl-cli world zones --json --select name,encounters.name`, "\n"),
		Annotations: map[string]string{"mcp:read-only": "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch world zones")
				return nil
			}
			zones, err := fetchZones(cmd, flags, "world zones")
			if err != nil {
				return err
			}
			return printJSONFiltered(cmd.OutOrStdout(), zones, flags)
		},
	}
	return cmd
}

func newWorldEncountersCmd(flags *rootFlags) *cobra.Command {
	var zoneID int
	cmd := &cobra.Command{
		Use:   "encounters",
		Short: "List encounters (bosses) with IDs, optionally for one zone (live API)",
		Long: strings.Trim(`
Flatten zone encounter lists into one boss table with IDs.
Use this for the full live reference table. Do NOT use it for quick ID lookups; use 'world search' (free, local) instead.`, "\n"),
		Example: strings.Trim(`
  wcl-cli world encounters --zone 42
  wcl-cli world encounters --json`, "\n"),
		Annotations: map[string]string{"mcp:read-only": "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch world encounters")
				return nil
			}
			zones, err := fetchZones(cmd, flags, "world encounters")
			if err != nil {
				return err
			}
			type row struct {
				EncounterID int    `json:"encounter_id"`
				Name        string `json:"name"`
				ZoneID      int    `json:"zone_id"`
				Zone        string `json:"zone"`
			}
			rows := make([]row, 0)
			for _, z := range zones {
				if zoneID > 0 && z.ID != zoneID {
					continue
				}
				for _, e := range z.Encounters {
					rows = append(rows, row{EncounterID: e.ID, Name: e.Name, ZoneID: z.ID, Zone: z.Name})
				}
			}
			return printJSONFiltered(cmd.OutOrStdout(), rows, flags)
		},
	}
	cmd.Flags().IntVar(&zoneID, "zone", 0, "Only encounters in this zone ID")
	return cmd
}

func newWorldSyncCmd(flags *rootFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Cache zones, encounters, and classes locally so lookups cost zero API points",
		Long:  "Fetch worldData zones/encounters and gameData classes once and store them in the local SQLite reference cache. 'world search' reads this cache for free afterwards.",
		Example: strings.Trim(`
  wcl-cli world sync`, "\n"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would sync world/game reference data into the local cache")
				return nil
			}
			zones, err := fetchZones(cmd, flags, "world sync")
			if err != nil {
				return err
			}
			classes, err := fetchClasses(cmd, flags, "world sync")
			if err != nil {
				return err
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			db, dbPath, err := openWCLStore(ctx)
			if err != nil {
				return err
			}
			defer db.Close()
			now := time.Now().Unix()
			type refRow struct {
				kind string
				id   int
				name string
				meta any
			}
			var refs []refRow
			for _, z := range zones {
				refs = append(refs, refRow{"zone", z.ID, z.Name, map[string]any{"expansion": z.Expansion.Name, "frozen": z.Frozen}})
				for _, e := range z.Encounters {
					refs = append(refs, refRow{"encounter", e.ID, e.Name, map[string]any{"zone": z.Name, "zone_id": z.ID}})
				}
			}
			for _, c := range classes {
				refs = append(refs, refRow{"class", c.ID, c.Name, map[string]any{"slug": c.Slug, "specs": c.Specs}})
				for _, s := range c.Specs {
					refs = append(refs, refRow{"spec", c.ID*1000 + s.ID, c.Name + " " + s.Name, map[string]any{"class": c.Name, "spec_id": s.ID}})
				}
			}
			tx, err := db.DB().BeginTx(ctx, nil)
			if err != nil {
				return configErr(fmt.Errorf("beginning transaction: %w", err))
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM wcl_reference`); err != nil {
				_ = tx.Rollback()
				return configErr(fmt.Errorf("clearing reference cache: %w", err))
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM wcl_reference_fts`); err != nil {
				_ = tx.Rollback()
				return configErr(fmt.Errorf("clearing reference index: %w", err))
			}
			for _, r := range refs {
				meta, _ := json.Marshal(r.meta)
				if _, err := tx.ExecContext(ctx,
					`INSERT INTO wcl_reference (kind, ref_id, name, meta, synced_at) VALUES (?, ?, ?, ?, ?)`,
					r.kind, r.id, r.name, string(meta), now); err != nil {
					_ = tx.Rollback()
					return configErr(fmt.Errorf("writing reference row: %w", err))
				}
				if _, err := tx.ExecContext(ctx,
					`INSERT INTO wcl_reference_fts (kind, ref_id, name) VALUES (?, ?, ?)`,
					r.kind, fmt.Sprint(r.id), r.name); err != nil {
					_ = tx.Rollback()
					return configErr(fmt.Errorf("indexing reference row: %w", err))
				}
			}
			if err := tx.Commit(); err != nil {
				return configErr(fmt.Errorf("committing reference cache: %w", err))
			}
			summary := map[string]any{"synced": len(refs), "zones": len(zones), "classes": len(classes), "db": dbPath}
			return printJSONFiltered(cmd.OutOrStdout(), summary, flags)
		},
	}
	return cmd
}

type wclClass struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Slug  string `json:"slug"`
	Specs []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"specs"`
}

func fetchClasses(cmd *cobra.Command, flags *rootFlags, commandName string) ([]wclClass, error) {
	ctx, cancel := boundCtx(cmd.Context(), flags)
	defer cancel()
	query := `{ gameData { classes { id name slug specs { id name } } }` + gqlRateLimitField + `}`
	data, err := gqlQuery(ctx, flags, commandName, query, nil)
	if err != nil {
		return nil, err
	}
	var classes []wclClass
	if err := gqlUnwrap(data, &classes, "gameData", "classes"); err != nil {
		return nil, err
	}
	return classes, nil
}

func newGameCmd(flags *rootFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "game",
		Short:       "Game reference data: classes and specs",
		Annotations: map[string]string{"mcp:read-only": "true"},
		RunE:        parentNoSubcommandRunE(flags),
	}
	cmd.AddCommand(newGameClassesCmd(flags))
	return cmd
}

func newGameClassesCmd(flags *rootFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "classes",
		Short: "List playable classes and their specs with IDs",
		Example: strings.Trim(`
  wcl-cli game classes
  wcl-cli game classes --json --select name,specs.name`, "\n"),
		Annotations: map[string]string{"mcp:read-only": "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch game classes")
				return nil
			}
			classes, err := fetchClasses(cmd, flags, "game classes")
			if err != nil {
				return err
			}
			return printJSONFiltered(cmd.OutOrStdout(), classes, flags)
		},
	}
	return cmd
}

func newRatelimitCmd(flags *rootFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ratelimit",
		Short: "Show the live API points budget: limit, spent this hour, seconds to reset",
		Long: strings.Trim(`
Query the live rateLimitData counter.
Use this for the raw API counter. Do NOT use it for per-command spend attribution; use 'points ledger' instead.`, "\n"),
		Example: strings.Trim(`
  wcl-cli ratelimit
  wcl-cli ratelimit --json`, "\n"),
		Annotations: map[string]string{"mcp:read-only": "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch rate limit data")
				return nil
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			query := `{` + gqlRateLimitField + ` }`
			data, err := gqlQuery(ctx, flags, "ratelimit", query, nil)
			if err != nil {
				return err
			}
			var rl wclRateLimit
			if err := gqlUnwrap(data, &rl, "rateLimitData"); err != nil {
				return err
			}
			out := map[string]any{
				"limit_per_hour":         rl.LimitPerHour,
				"points_spent_this_hour": rl.PointsSpentThisHour,
				"points_remaining":       rl.LimitPerHour - rl.PointsSpentThisHour,
				"points_reset_in_sec":    rl.PointsResetIn,
			}
			return printJSONFiltered(cmd.OutOrStdout(), out, flags)
		},
	}
	return cmd
}
