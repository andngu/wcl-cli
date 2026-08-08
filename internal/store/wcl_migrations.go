// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Hand-authored Warcraft Logs table extensions. Lazy-initialized by the novel
// commands that need them; kept out of the generated migration slice so
// generate --force preserves this file.

package store

import (
	"context"
	"database/sql"
)

// EnsureWCLTables creates the Warcraft Logs novel-feature tables if absent:
// points-ledger samples, character parse snapshots, cached report rosters,
// and the offline reference cache with its FTS index.
func EnsureWCLTables(ctx context.Context, db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS wcl_points_samples (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ts INTEGER NOT NULL,
			command TEXT NOT NULL,
			points_spent_this_hour REAL NOT NULL,
			limit_per_hour REAL NOT NULL,
			points_reset_in INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_wcl_points_ts ON wcl_points_samples(ts)`,
		`CREATE TABLE IF NOT EXISTS wcl_parse_snapshots (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ts INTEGER NOT NULL,
			character_name TEXT NOT NULL,
			server_slug TEXT NOT NULL,
			server_region TEXT NOT NULL,
			zone_id INTEGER NOT NULL,
			difficulty INTEGER NOT NULL DEFAULT 0,
			metric TEXT NOT NULL,
			payload TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_wcl_snapshots_char
			ON wcl_parse_snapshots(character_name, server_slug, server_region)`,
		`CREATE TABLE IF NOT EXISTS wcl_report_actors (
			report_code TEXT NOT NULL,
			actor_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			type TEXT NOT NULL,
			sub_type TEXT NOT NULL,
			server TEXT NOT NULL DEFAULT '',
			fetched_at INTEGER NOT NULL,
			PRIMARY KEY (report_code, actor_id)
		)`,
		`CREATE TABLE IF NOT EXISTS wcl_reference (
			kind TEXT NOT NULL,
			ref_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			meta TEXT NOT NULL DEFAULT '{}',
			synced_at INTEGER NOT NULL,
			PRIMARY KEY (kind, ref_id)
		)`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS wcl_reference_fts
			USING fts5(kind, ref_id, name)`,
	}
	for _, stmt := range stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}
