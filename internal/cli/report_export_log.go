// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Novel feature: rebuild a WoWCombatLog text file from a report's events.
// wcl:data-source live

package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/andngu/wcl-cli/internal/combatlog"
)

const exportLogCommand = "report export-log"

type exportLogResult struct {
	Path          string         `json:"path"`
	Lines         int            `json:"lines"`
	Bytes         int64          `json:"bytes"`
	Fights        int            `json:"fights"`
	PointsSpent   float64        `json:"points_spent"`
	Unmapped      map[string]int `json:"unmapped_events,omitempty"`
	UnknownRealms []string       `json:"unknown_realms,omitempty"`
}

func newNovelReportExportLogCmd(flags *rootFlags) *cobra.Command {
	var fightIDs []int
	var output string
	var utcOffset float64
	var force bool
	cmd := &cobra.Command{
		Use:   "export-log <code>",
		Short: "Rebuild a WoWCombatLog text file from a report",
		Long: strings.Trim(`
Rebuild a WoWCombatLog text file from a report, for tools that read raw combat logs.

The file covers every fight in the report, or only those passed with --fight. Expect roughly 10 to 20 API points per raid pull and 35 per Mythic+ run; check 'points status' before exporting a whole night.

The result is a close reconstruction, not the original file. Warcraft Logs does not keep failed casts, the recording player's party and target flags, real creature GUIDs, the client build, or anything that happened between fights. Do not upload the file to Warcraft Logs.`, "\n"),
		Example: strings.Trim(`
  wcl-cli report export-log AbCdEf1234567890
  wcl-cli report export-log AbCdEf1234567890 --fight 3 --output pull3.txt
  wcl-cli report export-log AbCdEf1234567890 --fight 3,4 --utc-offset -5 --json`, "\n"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would rebuild a combat log from report events")
				return nil
			}
			if len(args) != 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("exactly one report <code> is required"))
			}
			code := args[0]
			if output == "" {
				output = "WoWCombatLog-" + filepath.Base(code) + ".txt"
			}
			loc := time.Local
			if cmd.Flags().Changed("utc-offset") {
				if utcOffset < -12 || utcOffset > 14 {
					return usageErr(fmt.Errorf("--utc-offset must be between -12 and 14"))
				}
				loc = time.FixedZone("", int(utcOffset*3600))
			}
			if !force {
				if _, err := os.Stat(output); err == nil {
					return usageErr(fmt.Errorf("%s already exists; pass --force to replace it", output))
				} else if !errors.Is(err, fs.ErrNotExist) {
					return err
				}
			}

			x := logExporter{ctx: cmd.Context(), flags: flags, progress: cmd.ErrOrStderr()}
			result, err := x.export(code, fightIDs, output, loc)
			if err != nil {
				return err
			}
			if flags.asJSON || flags.agent || flags.selectFields != "" {
				return printJSONFiltered(cmd.OutOrStdout(), result, flags)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Wrote %s: %d lines, %d fights, %.1f points\n", result.Path, result.Lines, result.Fights, result.PointsSpent)
			if len(result.Unmapped) > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "skipped event types with no known log line: %v\n", result.Unmapped)
			}
			if len(result.UnknownRealms) > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "no realm ID found for %s; those players have realm 0 in their GUIDs\n", strings.Join(result.UnknownRealms, ", "))
			}
			return nil
		},
	}
	cmd.Flags().IntSliceVar(&fightIDs, "fight", nil, "Fight IDs to export, comma-separated or repeated (default: all; see 'report fights')")
	cmd.Flags().StringVarP(&output, "output", "o", "", "File to write (default: WoWCombatLog-<code>.txt)")
	cmd.Flags().Float64Var(&utcOffset, "utc-offset", 0, "UTC offset in hours for the timestamps (default: this machine's time zone)")
	cmd.Flags().BoolVar(&force, "force", false, "Replace the output file if it exists")
	return cmd
}

// logExporter fetches a report and feeds it to a combatlog.Converter.
type logExporter struct {
	ctx      context.Context
	flags    *rootFlags
	progress io.Writer

	lastPoints, spent float64
	sampled           bool
}

// query runs one request under the --timeout limit, so a long export is not
// bound by it as a whole, and adds up the points spent.
func (x *logExporter) query(query string, vars map[string]any) (json.RawMessage, error) {
	ctx, cancel := boundCtx(x.ctx, x.flags)
	defer cancel()
	data, err := gqlQuery(ctx, x.flags, exportLogCommand, query, vars)
	if err != nil {
		return nil, err
	}
	var limit wclRateLimit
	if gqlUnwrap(data, &limit, "rateLimitData") == nil {
		// The counter falls when the hour rolls over.
		if x.sampled && limit.PointsSpentThisHour > x.lastPoints {
			x.spent += limit.PointsSpentThisHour - x.lastPoints
		}
		x.lastPoints, x.sampled = limit.PointsSpentThisHour, true
	}
	return data, nil
}

func (x *logExporter) export(code string, fightIDs []int, output string, loc *time.Location) (*exportLogResult, error) {
	report, err := x.report(code)
	if err != nil {
		return nil, err
	}
	fights, err := selectFights(report.Fights, fightIDs)
	if err != nil {
		return nil, err
	}
	realms, err := x.realms(report.Region.ID)
	if err != nil {
		return nil, err
	}

	// Write beside the target and rename, so a failed export leaves no
	// half-written log behind.
	tmp, err := os.CreateTemp(filepath.Dir(output), ".export-log-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	w := bufio.NewWriterSize(tmp, 1<<20)
	conv := combatlog.New(w, report, realms, loc)
	for i, fight := range fights {
		events, err := x.events(code, fight)
		if err != nil {
			return nil, fmt.Errorf("fight %d: %w", fight.ID, err)
		}
		if err := conv.WriteFight(fight, events); err != nil {
			return nil, err
		}
		fmt.Fprintf(x.progress, "[%d/%d] fight %d %s: %d events\n", i+1, len(fights), fight.ID, fight.Name, len(events))
	}
	if err := w.Flush(); err != nil {
		return nil, err
	}
	info, err := tmp.Stat()
	if err != nil {
		return nil, err
	}
	if err := tmp.Chmod(0o644); err != nil {
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp.Name(), output); err != nil {
		return nil, err
	}
	stats := conv.Stats()
	return &exportLogResult{
		Path: output, Lines: stats.Lines, Bytes: info.Size(), Fights: len(fights),
		PointsSpent: x.spent, Unmapped: stats.Unmapped, UnknownRealms: stats.UnknownRealms,
	}, nil
}

func (x *logExporter) report(code string) (*combatlog.Report, error) {
	data, err := x.query(`query($code: String!) { reportData { report(code: $code) {
		startTime
		region { id compactName }
		fights { id name encounterID difficulty kill startTime endTime keystoneLevel keystoneTime gameZone { id name } enemyNPCs { id } enemyPets { id } }
		masterData { actors { id gameID name server type petOwner } abilities { gameID name type } }
	} }`+gqlRateLimitField+`}`, map[string]any{"code": code})
	if err != nil {
		return nil, err
	}
	var report combatlog.Report
	if err := gqlUnwrap(data, &report, "reportData", "report"); err != nil {
		return nil, err
	}
	return &report, nil
}

// selectFights returns the wanted fights in report order, or all of them.
func selectFights(all []combatlog.Fight, wanted []int) ([]combatlog.Fight, error) {
	if len(all) == 0 {
		return nil, notFoundErr(fmt.Errorf("this report has no fights"))
	}
	if len(wanted) == 0 {
		return all, nil
	}
	var picked []combatlog.Fight
	for _, f := range all {
		if slices.Contains(wanted, f.ID) {
			picked = append(picked, f)
		}
	}
	for _, id := range wanted {
		if !slices.ContainsFunc(picked, func(f combatlog.Fight) bool { return f.ID == id }) {
			return nil, notFoundErr(fmt.Errorf("no fight %d in this report (find IDs via 'report fights')", id))
		}
	}
	return picked, nil
}

// realms maps each server name in the region, without spaces as player actors
// spell it, to the connected realm ID that player GUIDs contain.
func (x *logExporter) realms(regionID int) (map[string]int, error) {
	realms := map[string]int{}
	for page := 1; ; page++ {
		data, err := x.query(`query($region: Int!, $page: Int!) { worldData { region(id: $region) {
			servers(limit: 100, page: $page) { has_more_pages data { normalizedName connectedRealmID } }
		} }`+gqlRateLimitField+`}`, map[string]any{"region": regionID, "page": page})
		if err != nil {
			return nil, err
		}
		var servers struct {
			HasMore bool `json:"has_more_pages"`
			Data    []struct {
				Name string `json:"normalizedName"`
				ID   int    `json:"connectedRealmID"`
			} `json:"data"`
		}
		if err := gqlUnwrap(data, &servers, "worldData", "region", "servers"); err != nil {
			return nil, err
		}
		for _, s := range servers.Data {
			realms[s.Name] = s.ID
		}
		if !servers.HasMore {
			return realms, nil
		}
	}
}

func (x *logExporter) events(code string, fight combatlog.Fight) ([]json.RawMessage, error) {
	var all []json.RawMessage
	start := float64(fight.StartTime)
	for {
		data, err := x.query(`query($code: String!, $fights: [Int]!, $start: Float!, $end: Float!) { reportData { report(code: $code) {
			events(fightIDs: $fights, dataType: All, includeResources: true, limit: 10000, startTime: $start, endTime: $end) { data nextPageTimestamp }
		} }`+gqlRateLimitField+`}`, map[string]any{"code": code, "fights": []int{fight.ID}, "start": start, "end": float64(fight.EndTime)})
		if err != nil {
			return nil, err
		}
		var page struct {
			Data []json.RawMessage `json:"data"`
			Next *float64          `json:"nextPageTimestamp"`
		}
		if err := gqlUnwrap(data, &page, "reportData", "report", "events"); err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		if page.Next == nil {
			return all, nil
		}
		if *page.Next <= start {
			return nil, apiErr(fmt.Errorf("event paging stopped advancing at %.0f", start))
		}
		start = *page.Next
	}
}
