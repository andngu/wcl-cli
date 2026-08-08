// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// Hand-authored absorbed commands: report fights / actors / table / events.
// wcl:data-source live

package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

type wclFight struct {
	ID              int     `json:"id"`
	Name            string  `json:"name"`
	Difficulty      int     `json:"difficulty"`
	Kill            bool    `json:"kill"`
	BossPercentage  float64 `json:"bossPercentage"`
	FightPercentage float64 `json:"fightPercentage"`
	StartTime       float64 `json:"startTime"`
	EndTime         float64 `json:"endTime"`
	EncounterID     int     `json:"encounterID"`
	Size            int     `json:"size"`
}

func fightDurationSeconds(f wclFight) float64 {
	return (f.EndTime - f.StartTime) / 1000.0
}

func newReportFightsCmd(flags *rootFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "fights <code>",
		Short: "List all fights (pulls) in a report",
		Long:  "List every fight in a Warcraft Logs report: encounter, difficulty, kill flag, boss HP percentage, and duration.",
		Example: strings.Trim(`
  wcl-cli report fights AbCdEf1234567890
  wcl-cli report fights AbCdEf1234567890 --json --select fights.name,fights.kill`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only": "true",
			"wcl:happy-args": "code=AbCdEf1234567890",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch report fights")
				return nil
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("report <code> is required"))
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			query := `query($code: String!) { reportData { report(code: $code) {
				title startTime endTime
				zone { id name }
				fights { id name difficulty kill bossPercentage fightPercentage startTime endTime encounterID size }
			} }` + gqlRateLimitField + `}`
			data, err := gqlQuery(ctx, flags, "report fights", query, map[string]any{"code": args[0]})
			if err != nil {
				return err
			}
			var report struct {
				Title string `json:"title"`
				Zone  struct {
					ID   int    `json:"id"`
					Name string `json:"name"`
				} `json:"zone"`
				Fights []wclFight `json:"fights"`
			}
			if err := gqlUnwrap(data, &report, "reportData", "report"); err != nil {
				return err
			}
			return printJSONFiltered(cmd.OutOrStdout(), report, flags)
		},
	}
	return cmd
}

func newReportActorsCmd(flags *rootFlags) *cobra.Command {
	var actorType string
	cmd := &cobra.Command{
		Use:   "actors <code>",
		Short: "List the actor roster (players, pets, NPCs) of a report",
		Long:  "List a report's master-data actors with class/spec sub-type resolved. Defaults to players only.",
		Example: strings.Trim(`
  wcl-cli report actors AbCdEf1234567890
  wcl-cli report actors AbCdEf1234567890 --type NPC --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only": "true",
			"wcl:happy-args": "code=AbCdEf1234567890",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch report actors")
				return nil
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("report <code> is required"))
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			query := `query($code: String!) { reportData { report(code: $code) {
				masterData { actors { id name type subType server } }
			} }` + gqlRateLimitField + `}`
			data, err := gqlQuery(ctx, flags, "report actors", query, map[string]any{"code": args[0]})
			if err != nil {
				return err
			}
			var master struct {
				Actors []struct {
					ID      int    `json:"id"`
					Name    string `json:"name"`
					Type    string `json:"type"`
					SubType string `json:"subType"`
					Server  string `json:"server"`
				} `json:"actors"`
			}
			if err := gqlUnwrap(data, &master, "reportData", "report", "masterData"); err != nil {
				return err
			}
			filter := actorType
			if filter == "" {
				filter = "Player"
			}
			out := master.Actors[:0:0]
			for _, a := range master.Actors {
				if strings.EqualFold(filter, "all") || strings.EqualFold(a.Type, filter) {
					out = append(out, a)
				}
			}
			return printJSONFiltered(cmd.OutOrStdout(), out, flags)
		},
	}
	cmd.Flags().StringVar(&actorType, "type", "Player", "Actor type filter: Player, Pet, NPC, or all")
	return cmd
}

var wclTableViews = map[string]string{
	"damage":  "DamageDone",
	"healing": "Healing",
	"casts":   "Casts",
	"deaths":  "Deaths",
	"summary": "Summary",
	"buffs":   "Buffs",
	"debuffs": "Debuffs",
}

func newReportTableCmd(flags *rootFlags) *cobra.Command {
	var fightID int
	var view string
	cmd := &cobra.Command{
		Use:   "table <code>",
		Short: "Pull an analysis table (damage, healing, casts, deaths...) for a fight",
		Long:  "Fetch a report analysis table for one fight. Views: damage, healing, casts, deaths, summary, buffs, debuffs.",
		Example: strings.Trim(`
  wcl-cli report table AbCdEf1234567890 --fight 3 --view damage
  wcl-cli report table AbCdEf1234567890 --fight 3 --view deaths --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only": "true",
			"wcl:happy-args": "code=AbCdEf1234567890;--fight=1;--view=damage",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch report table")
				return nil
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("report <code> is required"))
			}
			dataType, ok := wclTableViews[strings.ToLower(view)]
			if !ok {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("--view must be one of: damage, healing, casts, deaths, summary, buffs, debuffs"))
			}
			if fightID <= 0 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("--fight <id> is required (find IDs via 'report fights')"))
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			query := fmt.Sprintf(`query($code: String!, $fights: [Int]!) { reportData { report(code: $code) {
				table(fightIDs: $fights, dataType: %s)
			} }%s}`, dataType, gqlRateLimitField)
			data, err := gqlQuery(ctx, flags, "report table", query, map[string]any{"code": args[0], "fights": []int{fightID}})
			if err != nil {
				return err
			}
			var table json.RawMessage
			if err := gqlUnwrap(data, &table, "reportData", "report", "table"); err != nil {
				return err
			}
			return printOutputWithFlagsMeta(cmd.OutOrStdout(), table, flags, map[string]any{"source": "live"})
		},
	}
	cmd.Flags().IntVar(&fightID, "fight", 0, "Fight ID within the report (see 'report fights')")
	cmd.Flags().StringVar(&view, "view", "damage", "Table view: damage, healing, casts, deaths, summary, buffs, debuffs")
	return cmd
}

func newReportEventsCmd(flags *rootFlags) *cobra.Command {
	var fightID int
	var view string
	var limit int
	var startTime float64
	cmd := &cobra.Command{
		Use:   "events <code>",
		Short: "Stream raw combat events for a fight",
		Long:  "Fetch raw event data for one fight. Views map to event data types (damage, healing, casts, deaths, buffs, debuffs). Paginate with --start using the returned nextPageTimestamp.",
		Example: strings.Trim(`
  wcl-cli report events AbCdEf1234567890 --fight 3 --view deaths
  wcl-cli report events AbCdEf1234567890 --fight 3 --view damage --limit 500 --json`, "\n"),
		Annotations: map[string]string{
			"mcp:read-only": "true",
			"wcl:happy-args": "code=AbCdEf1234567890;--fight=1;--view=deaths",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			if dryRunOK(flags) {
				fmt.Fprintln(cmd.OutOrStdout(), "would fetch report events")
				return nil
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("report <code> is required"))
			}
			dataType, ok := wclTableViews[strings.ToLower(view)]
			if !ok || dataType == "Summary" {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("--view must be one of: damage, healing, casts, deaths, buffs, debuffs"))
			}
			if fightID <= 0 {
				_ = cmd.Usage()
				return usageErr(fmt.Errorf("--fight <id> is required (find IDs via 'report fights')"))
			}
			ctx, cancel := boundCtx(cmd.Context(), flags)
			defer cancel()
			vars := map[string]any{"code": args[0], "fights": []int{fightID}, "limit": limit}
			startClause := ""
			if startTime > 0 {
				startClause = ", startTime: $start"
				vars["start"] = startTime
			}
			varDecl := "$code: String!, $fights: [Int]!, $limit: Int!"
			if startTime > 0 {
				varDecl += ", $start: Float!"
			}
			query := fmt.Sprintf(`query(%s) { reportData { report(code: $code) {
				events(fightIDs: $fights, dataType: %s, limit: $limit%s) { data nextPageTimestamp }
			} }%s}`, varDecl, dataType, startClause, gqlRateLimitField)
			data, err := gqlQuery(ctx, flags, "report events", query, vars)
			if err != nil {
				return err
			}
			var events json.RawMessage
			if err := gqlUnwrap(data, &events, "reportData", "report", "events"); err != nil {
				return err
			}
			return printOutputWithFlagsMeta(cmd.OutOrStdout(), events, flags, map[string]any{"source": "live"})
		},
	}
	cmd.Flags().IntVar(&fightID, "fight", 0, "Fight ID within the report (see 'report fights')")
	cmd.Flags().StringVar(&view, "view", "deaths", "Event view: damage, healing, casts, deaths, buffs, debuffs")
	cmd.Flags().IntVar(&limit, "limit", 300, "Maximum events to return per page")
	cmd.Flags().Float64Var(&startTime, "start", 0, "Start timestamp for pagination (use nextPageTimestamp from the previous page)")
	return cmd
}
