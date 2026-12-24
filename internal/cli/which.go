// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

package cli

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

// whichEntry is one row of the curated capability index. The index is seeded
// at generation time from the verified NovelFeature list that drives the
// SKILL.md feature section, so the command a `which` query returns is
// guaranteed to exist and to match what the skill advertises.
type whichEntry struct {
	Command      string `json:"command"`
	Description  string `json:"description"`
	Group        string `json:"group,omitempty"`
	WhyItMatters string `json:"why_it_matters,omitempty"`
}

// whichIndex is the curated list of capabilities this CLI advertises as
// its hero features. Endpoint-level commands are discoverable via
// `--help`; `which` exists to resolve a natural-language capability
// query to one of the commands the skill says matter most.
var whichIndex = []whichEntry{
	{Command: "points ledger", Description: "See exactly which commands are eating your hourly API points budget and when you will run out.", Group: "Points-aware by design", WhyItMatters: "Reach for this before a batch of expensive queries so an agent never blows the hourly points budget mid-task."},
	{Command: "character trend", Description: "Track how a character's parse percentiles change across weeks — history Warcraft Logs itself never stores (run 'character snapshot' after each raid night to build it).", Group: "Local state that compounds", WhyItMatters: "Use this when the question is about improvement over time, not the current best parse."},
	{Command: "report progress", Description: "One command turns a raid night's report into a pull-by-pull progression curve with boss HP per wipe.", Group: "Raid-night debrief", WhyItMatters: "Use this for post-raid debriefs on one encounter's progression instead of paging raw fight lists."},
	{Command: "report parses", Description: "Every player's parse percentile per kill in one report, colored by Warcraft Logs tier.", Group: "Raid-night debrief", WhyItMatters: "Use this for whole-raid performance review of a single night, not one character's history."},
	{Command: "report export-log", Description: "Rebuild a WoWCombatLog text file from a report, for tools that read raw combat logs.", Group: "Raid-night debrief", WhyItMatters: "Use this when you need the raw log behind a report and do not have the original file."},
	{Command: "rankings encounter", Description: "Top logs for any encounter filtered by class, spec, and metric — no GraphQL knowledge required.", Group: "Typed GraphQL, zero GraphQL", WhyItMatters: "Use this for global or regional top-log leaderboards when comparing specs or hunting reference logs."},
	{Command: "roster overlap", Description: "Attendance counts, newcomers, and missing players across multiple raid-night reports.", Group: "Local state that compounds", WhyItMatters: "Use this when the question spans multiple reports, like who attended every night this week."},
	{Command: "world search", Description: "Find zone, encounter, class, and spec IDs by fuzzy name from a local cache — zero API points spent (run 'world sync' once to populate it).", Group: "Points-aware by design", WhyItMatters: "Run 'world sync' once, then use this first to resolve encounter or zone IDs before ranking and report queries, for free."},
	// Agent-facing learning-loop commands. These live after the hero
	// capabilities so declaration order still favors the eight features
	// the skill advertises, and their groups are deliberately named to
	// avoid colliding with capability vocabulary.
	{Command: "recall", Description: "Search previous answers to this question in the local learning store before spending API points on discovery.", Group: "Self-learning loop", WhyItMatters: "Run this first when a question looks familiar; a stored hit costs nothing."},
	{Command: "teach", Description: "Record a query -> resource mapping so a later 'recall' returns the answer without repeating discovery.", Group: "Self-learning loop", WhyItMatters: "Call this after a successful discovery so the next agent skips the same work."},
	{Command: "feedback", Description: "Report friction or a bug in this CLI; files a local record and optionally opens a GitHub issue.", Group: "Agent feedback", WhyItMatters: "Use this when the CLI blocks you, so the problem reaches the maintainer instead of dying in a transcript."},
}

// whichMatch pairs an index entry with its ranking score for a query.
// Higher score means stronger match. The ranker is lexical (token
// overlap weighted so command tokens dominate prose) because 20-40
// entries do not need semantic retrieval - a ranker upgrade is a
// future change that would not break this contract.
type whichMatch struct {
	Entry whichEntry `json:"entry"`
	Score int        `json:"score"`
}

// whichStopwords are English function words stripped from a query
// before scoring. Without this filter a token like "a" is a substring
// of nearly every group tag and description, so every entry ties at a
// low score and the winner is decided by declaration order instead of
// relevance.
var whichStopwords = map[string]bool{
	"a": true, "an": true, "the": true, "of": true, "for": true,
	"to": true, "in": true, "on": true, "is": true, "are": true,
	"and": true, "or": true, "how": true, "what": true, "when": true,
	"who": true, "which": true, "do": true, "does": true, "my": true,
	"i": true,
}

// rankWhich returns up to `limit` best matches for `query` against the
// index, sorted by descending score. Scoring is per query token, after
// stopwords are removed:
//
//	+3  the token is exactly one of the command path's tokens
//	+2  the token is a substring of the command path (and not an exact
//	    token match - the two never both apply)
//	+2  the token is a substring of the entry's prose (Description
//	    plus WhyItMatters)
//	+1  the token is a substring of the group tag
//
// Plus +2 once if the whole query is a substring of the command path.
//
// Ties break on declaration order in the index. An empty query - or a
// query that is nothing but stopwords - returns every entry at score 0
// in declaration order: that is the "list all" behavior the skill
// documents for broad agent discovery.
func rankWhich(index []whichEntry, query string, limit int) []whichMatch {
	if limit <= 0 {
		limit = 3
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return rankWhichAll(index)
	}
	qTokens := make([]string, 0, 4)
	for _, t := range strings.Fields(q) {
		if !whichStopwords[t] {
			qTokens = append(qTokens, t)
		}
	}

	scored := make([]whichMatch, 0, len(index))
	for _, e := range index {
		scored = append(scored, whichMatch{Entry: e, Score: whichScoreEntry(e, q, qTokens)})
	}

	sort.SliceStable(scored, func(i, j int) bool {
		return scored[i].Score > scored[j].Score
	})
	// Drop zero-score matches when the query was non-empty; agents
	// branching on exit code rely on "no match" meaning no confidence.
	filtered := scored[:0]
	for _, m := range scored {
		if m.Score > 0 {
			filtered = append(filtered, m)
		}
	}
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered
}

// whichScoreEntry scores one entry against the pre-filtered query
// tokens. Command tokens dominate: a token that names the command
// outright is worth more than the same token buried in prose, so a
// query like "roster overlap" cannot be outranked by an entry that
// merely mentions rosters. Prose covers Description and WhyItMatters
// together because WhyItMatters is written as "use this when the
// question is ..." - it is the field that most often carries the
// user's own phrasing.
func whichScoreEntry(e whichEntry, query string, qTokens []string) int {
	score := 0
	cmd := strings.ToLower(e.Command)
	cmdTokens := strings.Fields(cmd)
	prose := strings.ToLower(e.Description + " " + e.WhyItMatters)
	group := strings.ToLower(e.Group)

	for _, qt := range qTokens {
		// Command path: exact token beats a substring hit, and the two
		// are mutually exclusive so a leaf-name match does not score
		// twice for the same evidence.
		if slices.Contains(cmdTokens, qt) {
			score += 3
		} else if strings.Contains(cmd, qt) {
			score += 2
		}
		if strings.Contains(prose, qt) {
			score += 2
		}
		if group != "" && strings.Contains(group, qt) {
			score++
		}
	}
	// Whole-query substring on the command path: rare, and when it
	// fires the caller has effectively typed the command name.
	if strings.Contains(cmd, query) {
		score += 2
	}
	return score
}

func newWhichCmd(flags *rootFlags) *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "which [query]",
		Short: "Find the command that implements a capability",
		Annotations: map[string]string{
			"mcp:read-only":        "true",
			"wcl:typed-exit-codes": "0,2",
		},
		Long: `which resolves a natural-language capability query (for example, "search messages" or "stale tickets") to the best matching command from this CLI's curated feature index.

Exit codes:
  0  at least one match found
  2  no confident match - the query did not score against any indexed capability; fall back to '--help' or 'search' if this CLI has one

Under --json (or --agent) a query with no match still exits 0 and returns an empty matches array, so scripts can branch on matches.length == 0 instead of parsing a usage error; the typed exit-2 above applies only to terminal output.`,
		Example: `  wcl-cli which "stale tickets"
  wcl-cli which "bottleneck"
  wcl-cli which --limit 1 "send message"
  wcl-cli which                                # list the full capability index`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(whichIndex) == 0 {
				return usageErr(fmt.Errorf("this CLI has no curated capability index; run '--help' to see every command"))
			}
			query := strings.Join(args, " ")
			matches := rankWhich(whichIndex, query, limit)

			// Empty query returns the whole index at score 0 (listing mode).
			if strings.TrimSpace(query) == "" {
				return renderWhich(cmd, flags, rankWhichAll(whichIndex))
			}

			if len(matches) == 0 {
				// Under --json, return an empty matches envelope at exit 0
				// so agents can branch on `matches.length == 0` instead of
				// parsing a usage error message. Non-JSON keeps the typed
				// exit-2 path so terminal users see the help hint.
				if flags.asJSON {
					return printJSONFiltered(cmd.OutOrStdout(), map[string]any{
						"matches": []whichMatch{},
					}, flags)
				}
				return usageErr(fmt.Errorf("no match for %q; try '%s --help' for the full command list", query, cmd.Root().Name()))
			}
			return renderWhich(cmd, flags, matches)
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 3, "Maximum number of matches to return")
	return cmd
}

// rankWhichAll is a narrow helper used by the "empty query lists the
// index" path. It returns every entry in declaration order at score 0
// so the render path treats them uniformly.
func rankWhichAll(index []whichEntry) []whichMatch {
	out := make([]whichMatch, 0, len(index))
	for _, e := range index {
		out = append(out, whichMatch{Entry: e, Score: 0})
	}
	return out
}

func renderWhich(cmd *cobra.Command, flags *rootFlags, matches []whichMatch) error {
	w := cmd.OutOrStdout()
	// Output shape follows the same rule as every other generated
	// command: JSON when the caller asked for it OR when stdout is not
	// a terminal; table when a human is looking.
	asJSON := flags.asJSON
	if !asJSON && !isTerminal(w) {
		asJSON = true
	}
	if asJSON {
		// JSON envelope: {matches: [...]}. The wrap is critical:
		// printJSONFiltered's --compact path uses compactListFields
		// (allowlist) for top-level arrays, which would strip
		// entry/score keys; routing through compactObjectFields
		// (blocklist) via an object envelope preserves them.
		if matches == nil {
			matches = []whichMatch{}
		}
		return printJSONFiltered(w, map[string]any{"matches": matches}, flags)
	}
	fmt.Fprintf(w, "%-24s  %-8s  %s\n", "COMMAND", "SCORE", "DESCRIPTION")
	for _, m := range matches {
		fmt.Fprintf(w, "%-24s  %-8d  %s\n", m.Entry.Command, m.Score, m.Entry.Description)
	}
	return nil
}
