// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Novel feature: offline reference search — FTS over the synced
// zones/encounters/classes/specs cache; lookups cost zero API points.
// wcl:data-source local

package cli

import (
	"database/sql"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

func newNovelWorldSearchCmd(flags *rootFlags) *cobra.Command {
	var kind string
	var limit int
	cmd := &cobra.Command{
		Use:   "search <name>",
		Short: "Find zone, encounter, class, and spec IDs by fuzzy name — zero API points",
		Long: strings.Trim(`
Use this to find a zone/encounter/class/spec ID by fuzzy name from the local cache.
Do NOT use it to list full reference tables from the live API; use 'world zones' or 'world encounters' instead.
Run 'world sync' once to populate the cache.`, "\n"),
		Example: strings.Trim(`
  wcl-cli world search ansurek
  wcl-cli world search "nerub" --kind zone --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only":          "true",
			"wcl:happy-args":          "name=raid",
			"wcl:no-error-path-probe": "true",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would search the local reference cache")
				return nil
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("search <name> is required"))
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			dbPath := defaultDBPath("wcl-cli")
			if _, statErr := os.Stat(dbPath); os.IsNotExist(statErr) {
				return emptyLocalResult(cmd, flags, fmt.Sprintf("no local reference cache at %s\nrun: wcl-cli world sync", dbPath))
			}
			db, _, err := openWCLStore(ctx)
			if err != nil {
				return err
			}
			defer db.Close()

			type hit struct {
				Kind string `json:"kind"`
				ID   int    `json:"id"`
				Name string `json:"name"`
				Meta string `json:"meta"`
			}
			runQuery := func(sqlText string, sqlArgs ...any) ([]hit, error) {
				rows, err := db.DB().QueryContext(ctx, sqlText, sqlArgs...)
				if err != nil {
					return nil, err
				}
				hits := make([]hit, 0)
				for rows.Next() {
					var h hit
					var meta sql.NullString
					if err := rows.Scan(&h.Kind, &h.ID, &h.Name, &meta); err != nil {
						_ = rows.Close()
						return nil, err
					}
					h.Meta = meta.String
					hits = append(hits, h)
				}
				if err := rows.Err(); err != nil {
					_ = rows.Close()
					return nil, err
				}
				if err := rows.Close(); err != nil {
					return nil, err
				}
				return hits, nil
			}

			term := strings.TrimSpace(args[0])
			kindFilter := ""
			var ftsArgs []any
			// FTS5 prefix query on the name column.
			ftsQuery := `name:` + quoteFTSTerm(term) + `*`
			ftsSQL := `SELECT r.kind, r.ref_id, r.name, r.meta
				FROM wcl_reference_fts f JOIN wcl_reference r ON r.kind = f.kind AND r.ref_id = CAST(f.ref_id AS INTEGER)
				WHERE wcl_reference_fts MATCH ?`
			ftsArgs = append(ftsArgs, ftsQuery)
			if kind != "" {
				kindFilter = ` AND r.kind = ?`
				ftsArgs = append(ftsArgs, strings.ToLower(kind))
			}
			ftsSQL += kindFilter + ` LIMIT ?`
			ftsArgs = append(ftsArgs, limit)

			hits, err := runQuery(ftsSQL, ftsArgs...)
			if err != nil || len(hits) == 0 {
				// LIKE fallback: substring match anywhere in the name.
				likeSQL := `SELECT kind, ref_id, name, meta FROM wcl_reference WHERE name LIKE ?`
				likeArgs := []any{"%" + term + "%"}
				if kind != "" {
					likeSQL += ` AND kind = ?`
					likeArgs = append(likeArgs, strings.ToLower(kind))
				}
				likeSQL += ` LIMIT ?`
				likeArgs = append(likeArgs, limit)
				hits, err = runQuery(likeSQL, likeArgs...)
				if err != nil {
					return configErr(fmt.Errorf("searching reference cache: %w", err))
				}
			}
			if len(hits) == 0 {
				var total int
				_ = db.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM wcl_reference`).Scan(&total)
				if total == 0 {
					fmt.Fprintln(cmd.ErrOrStderr(), "reference cache is empty\nrun: wcl-cli world sync")
				} else {
					fmt.Fprintf(cmd.ErrOrStderr(), "no matches for %q in %d cached entries (try a shorter fragment)\n", term, total)
				}
			}
			return printJSONFiltered(cmd.OutOrStdout(), hits, flags)
		},
	}
	cmd.Flags().StringVar(&kind, "kind", "", "Filter by kind: zone, encounter, class, spec")
	cmd.Flags().IntVar(&limit, "limit", 20, "Maximum matches to return")
	return cmd
}

// quoteFTSTerm escapes a user term for an FTS5 MATCH expression.
func quoteFTSTerm(term string) string {
	return `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
}
