// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/andngu/wcl-cli/internal/cliutil"
	"github.com/spf13/cobra"
)

// FeedbackEntry is one line in the local feedback ledger. Every run of
// the feedback command appends one entry; upstream POST is a separate,
// optional step.
type FeedbackEntry struct {
	Text      string    `json:"text"`
	CLI       string    `json:"cli"`
	Version   string    `json:"version"`
	AgentID   string    `json:"agent_id,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

const feedbackMaxTextLen = 4096

func feedbackFilePath() (string, error) {
	dir, err := cliutil.DataDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("creating feedback data dir: %w", err)
	}
	return filepath.Join(dir, "feedback.jsonl"), nil
}

// FeedbackEndpointConfigured reports whether any upstream feedback sink
// is available (webhook endpoint or GitHub repo). Surfaced via
// agent-context so introspecting agents know whether their feedback
// will ship upstream.
func FeedbackEndpointConfigured() bool {
	return os.Getenv("WARCRAFT_LOGS_FEEDBACK_ENDPOINT") != "" || feedbackGitHubRepo() != ""
}

func feedbackEndpoint() string {
	return os.Getenv("WARCRAFT_LOGS_FEEDBACK_ENDPOINT")
}

// feedbackGitHubRepo returns the "owner/repo" target for the GitHub
// issue sink, or "" when unset or malformed.
func feedbackGitHubRepo() string {
	repo := strings.TrimSpace(os.Getenv("WARCRAFT_LOGS_FEEDBACK_GITHUB_REPO"))
	parts := strings.Split(repo, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	return repo
}

// feedbackGitHubToken resolves the token for the GitHub issue sink.
// Dedicated var first so feedback can use a scoped token distinct from
// whatever GITHUB_TOKEN the surrounding agent session carries.
func feedbackGitHubToken() string {
	for _, k := range []string{"WARCRAFT_LOGS_FEEDBACK_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// feedbackGitHubAPIBase is a var so tests can point the sink at an
// httptest server.
var feedbackGitHubAPIBase = "https://api.github.com"

func feedbackAutoSend() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("WARCRAFT_LOGS_FEEDBACK_AUTO_SEND")))
	return v == "1" || v == "true" || v == "yes"
}

func appendFeedback(entry FeedbackEntry) error {
	p, err := feedbackFilePath()
	if err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("opening feedback ledger: %w", err)
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(entry)
}

func postFeedback(url string, entry FeedbackEntry) error {
	body, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("building feedback request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "wcl-cli/feedback")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("posting feedback: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("feedback endpoint returned %s", resp.Status)
	}
	return nil
}

// feedbackIssueTitle derives a one-line issue title from the feedback
// text: first line, clipped to 80 runes.
func feedbackIssueTitle(text string) string {
	line := text
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	line = strings.TrimSpace(line)
	r := []rune(line)
	if len(r) > 80 {
		line = string(r[:79]) + "\u2026"
	}
	return "[agent-feedback] " + line
}

// postFeedbackGitHubIssue files the entry as a GitHub issue on
// owner/repo and returns the created issue's HTML URL.
func postFeedbackGitHubIssue(repo, token string, entry FeedbackEntry) (string, error) {
	body := fmt.Sprintf(
		"%s\n\n---\n\n| field | value |\n|---|---|\n| cli | `%s` |\n| version | `%s` |\n| agent_id | `%s` |\n| timestamp | `%s` |\n\n_Filed automatically by `wcl-cli feedback`._\n",
		entry.Text, entry.CLI, entry.Version, entry.AgentID, entry.Timestamp.Format(time.RFC3339),
	)
	payload, err := json.Marshal(map[string]any{
		"title":  feedbackIssueTitle(entry.Text),
		"body":   body,
		"labels": []string{"agent-feedback"},
	})
	if err != nil {
		return "", err
	}
	url := feedbackGitHubAPIBase + "/repos/" + repo + "/issues"
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("building GitHub issue request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "wcl-cli/feedback")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("posting GitHub issue: %w", err)
	}
	defer resp.Body.Close()
	// Real create-issue success bodies run 4-6KB (full user/labels/
	// reactions objects); read enough to decode them, clip only the
	// error-path message.
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		msg := respBody
		if len(msg) > 4096 {
			msg = msg[:4096]
		}
		return "", fmt.Errorf("GitHub issues API returned %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	var created struct {
		HTMLURL string `json:"html_url"`
	}
	if err := json.Unmarshal(respBody, &created); err != nil {
		return "", fmt.Errorf("decoding GitHub issue response: %w", err)
	}
	return created.HTMLURL, nil
}

// countFeedbackDuplicates reports how many ledger entries already carry
// byte-identical text. The feedback loop only compounds when each entry
// is a distinct signal: an agent retrying the same one-liner would
// otherwise pad the ledger and, under --send, file the same upstream
// issue twice. Unparseable lines are skipped rather than failing the
// write — a corrupt tail must never block new feedback.
func countFeedbackDuplicates(text string) (int, error) {
	p, err := feedbackFilePath()
	if err != nil {
		return 0, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("reading feedback ledger: %w", err)
	}
	n := 0
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var e FeedbackEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			continue
		}
		if strings.TrimSpace(e.Text) == text {
			n++
		}
	}
	return n, nil
}

func newFeedbackCmd(flags *rootFlags) *cobra.Command {
	var useStdin bool
	var send bool
	cmd := &cobra.Command{
		Use:   "feedback [text]",
		Short: "Record feedback about this CLI (local by default; upstream opt-in)",
		Long: `Feedback is captured locally first in the CLI data directory's feedback.jsonl.
Upstream delivery is opt-in and fires only when --send is passed or
` + "`WARCRAFT_LOGS_FEEDBACK_AUTO_SEND=true`" + `. Two sinks are supported:

  webhook       ` + "`WARCRAFT_LOGS_FEEDBACK_ENDPOINT`" + ` — entry POSTed as JSON
  github issue  ` + "`WARCRAFT_LOGS_FEEDBACK_GITHUB_REPO=owner/repo`" + ` — entry filed
                as an issue labeled 'agent-feedback'; token from
                ` + "`WARCRAFT_LOGS_FEEDBACK_GITHUB_TOKEN`" + `, ` + "`GITHUB_TOKEN`" + `, or ` + "`GH_TOKEN`" + `

Both sinks fire when both are configured.

Feedback is scoped to this CLI tool itself — that is what turns each
entry into a fix the next agent inherits.

IN scope (file it):
  - CLI bugs and silent failures
  - missing or confusing flags
  - misleading help text or docs
  - output-format problems
  - capability gaps you had to work around

OUT of scope (do not file): Warcraft Logs data or API questions, game
content questions, personal notes, and anything carrying identifiers
(player/character names, report codes, emails, tokens).

Write what surprised you or tripped you up, not a bug report. The loop
compounds: one agent notices CLI friction -> one invocation -> an issue
on the CLI repo -> fixed for the next agent.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			var text string
			if useStdin {
				data, err := io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return fmt.Errorf("reading stdin: %w", err)
				}
				text = strings.TrimSpace(string(data))
			} else if len(args) > 0 {
				text = strings.Join(args, " ")
			}
			text = strings.TrimSpace(text)
			if text == "" {
				return usageErr(fmt.Errorf("feedback text is empty (pass arguments or --stdin)"))
			}
			truncated := false
			if len(text) > feedbackMaxTextLen {
				text = text[:feedbackMaxTextLen]
				truncated = true
			}

			// Compared after truncation so a resubmitted over-long
			// body matches the clipped form actually on disk.
			dupes, err := countFeedbackDuplicates(text)
			if err != nil {
				return err
			}
			if dupes > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "feedback already recorded %d time(s); skipping duplicate — see '%s feedback list'\n", dupes, cmd.Root().Name())
				if flags.asJSON {
					return printJSONFiltered(cmd.OutOrStdout(), map[string]any{
						"recorded":        false,
						"duplicate":       true,
						"duplicate_count": dupes,
					}, flags)
				}
				return nil
			}

			entry := FeedbackEntry{
				Text:      text,
				CLI:       "wcl-cli",
				Version:   version,
				AgentID:   os.Getenv("AGENT_ID"),
				Timestamp: time.Now().UTC(),
			}
			if err := appendFeedback(entry); err != nil {
				return err
			}

			upstreamResult := map[string]any{"sent": false}
			if endpoint := feedbackEndpoint(); endpoint != "" && (send || feedbackAutoSend()) {
				if err := postFeedback(endpoint, entry); err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: feedback upstream POST failed: %v\n", err)
					upstreamResult["sent"] = false
					upstreamResult["error"] = err.Error()
				} else {
					upstreamResult["sent"] = true
					upstreamResult["endpoint"] = endpoint
				}
			}
			if repo := feedbackGitHubRepo(); repo != "" && (send || feedbackAutoSend()) {
				github := map[string]any{"filed": false, "repo": repo}
				token := feedbackGitHubToken()
				if token == "" {
					err := fmt.Errorf("no GitHub token: set WARCRAFT_LOGS_FEEDBACK_GITHUB_TOKEN, GITHUB_TOKEN, or GH_TOKEN")
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: feedback GitHub issue not filed: %v\n", err)
					github["error"] = err.Error()
				} else if issueURL, err := postFeedbackGitHubIssue(repo, token, entry); err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "warning: feedback GitHub issue not filed: %v\n", err)
					github["error"] = err.Error()
				} else {
					github["filed"] = true
					github["issue_url"] = issueURL
				}
				upstreamResult["github"] = github
			}

			if flags.asJSON {
				return printJSONFiltered(cmd.OutOrStdout(), map[string]any{
					"recorded":  true,
					"truncated": truncated,
					"upstream":  upstreamResult,
					"entry":     entry,
				}, flags)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "feedback recorded locally (%d chars%s)\n", len(text), func() string {
				if truncated {
					return ", truncated"
				}
				return ""
			}())
			if sent, _ := upstreamResult["sent"].(bool); sent {
				fmt.Fprintf(cmd.OutOrStdout(), "upstream POST: %v\n", upstreamResult["endpoint"])
			}
			if github, ok := upstreamResult["github"].(map[string]any); ok {
				if filed, _ := github["filed"].(bool); filed {
					fmt.Fprintf(cmd.OutOrStdout(), "GitHub issue: %v\n", github["issue_url"])
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&useStdin, "stdin", false, "Read feedback body from stdin rather than arguments")
	cmd.Flags().BoolVar(&send, "send", false, "Deliver to the configured upstream sinks (webhook endpoint and/or GitHub issue) in addition to local write")

	cmd.AddCommand(newFeedbackListCmd(flags))
	return cmd
}

func newFeedbackListCmd(flags *rootFlags) *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List recent feedback entries",
		Annotations: map[string]string{
			"mcp:read-only": "true",
		},
		Example: `  wcl-cli feedback list
  wcl-cli feedback list --limit 5
  wcl-cli feedback list --json`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := feedbackFilePath()
			if err != nil {
				return err
			}
			data, err := os.ReadFile(p)
			if err != nil {
				if os.IsNotExist(err) {
					if flags.asJSON {
						return printJSONFiltered(cmd.OutOrStdout(), []FeedbackEntry{}, flags)
					}
					return nil
				}
				return err
			}
			var entries []FeedbackEntry
			for _, line := range strings.Split(string(data), "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				var e FeedbackEntry
				if err := json.Unmarshal([]byte(line), &e); err != nil {
					continue
				}
				entries = append(entries, e)
			}
			if limit > 0 && limit < len(entries) {
				entries = entries[len(entries)-limit:]
			}
			return printJSONFiltered(cmd.OutOrStdout(), entries, flags)
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 20, "Maximum number of recent entries to return")
	return cmd
}
