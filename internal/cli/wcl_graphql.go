// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Hand-authored shared GraphQL helper for the Warcraft Logs v2 client API.
// Every typed command routes through gqlQuery so the points ledger records a
// rateLimitData sample per call (the query documents each embed the
// rateLimitData root field, so sampling costs no extra API points).

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/andngu/wcl-cli/internal/store"
)

const wclGraphQLPath = "/api/v2/client"

// wclRateLimit mirrors the rateLimitData root field.
type wclRateLimit struct {
	LimitPerHour        float64 `json:"limitPerHour"`
	PointsSpentThisHour float64 `json:"pointsSpentThisHour"`
	PointsResetIn       int64   `json:"pointsResetIn"`
}

// gqlRateLimitField is appended as an extra root field to every typed query so
// the ledger can sample spend without a second API call.
const gqlRateLimitField = ` rateLimitData { limitPerHour pointsSpentThisHour pointsResetIn }`

type gqlError struct {
	Message string `json:"message"`
}

// gqlQuery executes a GraphQL document against /api/v2/client, unwraps the
// {data, errors} envelope, records a points-ledger sample when the document
// included rateLimitData, and returns the raw data object.
func gqlQuery(ctx context.Context, flags *rootFlags, commandName, query string, vars map[string]any) (json.RawMessage, error) {
	c, err := flags.newClient()
	if err != nil {
		return nil, err
	}
	body := map[string]any{"query": query}
	if len(vars) > 0 {
		body["variables"] = vars
	}
	raw, _, err := c.Post(ctx, wclGraphQLPath, body)
	if err != nil {
		return nil, classifyAPIError(err, flags)
	}
	var envelope struct {
		Data   json.RawMessage `json:"data"`
		Errors []gqlError      `json:"errors"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, apiErr(fmt.Errorf("parsing GraphQL response: %w", err))
	}
	if len(envelope.Errors) > 0 {
		return nil, apiErr(fmt.Errorf("GraphQL error: %s", envelope.Errors[0].Message))
	}
	if len(envelope.Data) == 0 {
		return nil, apiErr(fmt.Errorf("GraphQL response had no data"))
	}
	recordPointsSample(ctx, flags, commandName, envelope.Data)
	if msg := embeddedScalarError(envelope.Data); msg != "" {
		return nil, apiErr(fmt.Errorf("API error: %s", msg))
	}
	flags.fetchedLive = true
	return envelope.Data, nil
}

// embeddedScalarError finds an error the API reports inside a JSON scalar
// field (characterRankings, zoneRankings, table, ...) as {"error": "..."},
// which arrives with HTTP 200 and no GraphQL errors entry.
func embeddedScalarError(data json.RawMessage) string {
	var v any
	if json.Unmarshal(data, &v) != nil {
		return ""
	}
	var walk func(any) string
	walk = func(v any) string {
		switch t := v.(type) {
		case map[string]any:
			if msg, ok := t["error"].(string); ok && len(t) == 1 {
				return msg
			}
			for _, child := range t {
				if msg := walk(child); msg != "" {
					return msg
				}
			}
		case []any:
			for _, child := range t {
				if msg := walk(child); msg != "" {
					return msg
				}
			}
		}
		return ""
	}
	return walk(v)
}

// openWCLStore opens the local SQLite store and ensures the hand-authored
// Warcraft Logs tables exist. Callers must Close() the returned store.
func openWCLStore(ctx context.Context) (*store.Store, string, error) {
	dbPath := defaultDBPath("wcl-cli")
	db, err := store.OpenWithContext(ctx, dbPath)
	if err != nil {
		return nil, dbPath, configErr(fmt.Errorf("opening database: %w", err))
	}
	if err := store.EnsureWCLTables(ctx, db.DB()); err != nil {
		_ = db.Close()
		return nil, dbPath, configErr(fmt.Errorf("ensuring warcraft-logs tables: %w", err))
	}
	return db, dbPath, nil
}

// emptyLocalResult prints the no-local-data hint to stderr and, for machine
// output modes, a valid empty JSON array to stdout. Missing local data is an
// empty-cache state, not a usage or API failure.
func emptyLocalResult(cmd *cobra.Command, flags *rootFlags, hint string) error {
	fmt.Fprintln(cmd.ErrOrStderr(), hint)
	if flags.asJSON || flags.agent {
		fmt.Fprintln(cmd.OutOrStdout(), "[]")
	}
	return nil
}

// recordPointsSample stores the rateLimitData sample embedded in a query
// response. Best-effort: ledger bookkeeping must never fail a user command.
func recordPointsSample(ctx context.Context, flags *rootFlags, commandName string, data json.RawMessage) {
	var probe struct {
		RateLimitData *wclRateLimit `json:"rateLimitData"`
	}
	if json.Unmarshal(data, &probe) != nil || probe.RateLimitData == nil {
		return
	}
	rl := probe.RateLimitData
	db, _, err := openWCLStore(ctx)
	if err != nil {
		return
	}
	defer db.Close()
	_, _ = db.DB().ExecContext(ctx,
		`INSERT INTO wcl_points_samples (ts, command, points_spent_this_hour, limit_per_hour, points_reset_in)
		 VALUES (?, ?, ?, ?, ?)`,
		time.Now().Unix(), commandName, rl.PointsSpentThisHour, rl.LimitPerHour, rl.PointsResetIn)
}

// gqlUnwrap unmarshals a sub-path of the GraphQL data object into dst.
// path elements descend nested objects, e.g. gqlUnwrap(data, &r, "reportData", "report").
func gqlUnwrap(data json.RawMessage, dst any, path ...string) error {
	current := data
	for _, key := range path {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(current, &m); err != nil {
			return fmt.Errorf("descending %q: %w", key, err)
		}
		next, ok := m[key]
		if !ok || len(next) == 0 || string(next) == "null" {
			return notFoundErr(fmt.Errorf("no %q in response (not found or not visible to this API client)", key))
		}
		current = next
	}
	return json.Unmarshal(current, dst)
}
