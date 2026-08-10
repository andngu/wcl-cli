// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/andngu/wcl-cli/internal/cliutil"
)

func TestFeedbackIssueTitle(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"single line", "the --since flag is inclusive", "[agent-feedback] the --since flag is inclusive"},
		{"multiline uses first line", "flag broken\nlong explanation\nmore", "[agent-feedback] flag broken"},
		{"long line clipped to 80 runes", strings.Repeat("a", 120), "[agent-feedback] " + strings.Repeat("a", 79) + "\u2026"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := feedbackIssueTitle(tc.text); got != tc.want {
				t.Fatalf("feedbackIssueTitle(%q) = %q, want %q", tc.text, got, tc.want)
			}
		})
	}
}

func TestFeedbackGitHubRepoValidation(t *testing.T) {
	cases := []struct {
		val  string
		want string
	}{
		{"owner/repo", "owner/repo"},
		{"  owner/repo  ", "owner/repo"},
		{"", ""},
		{"norepo", ""},
		{"a/b/c", ""},
		{"/repo", ""},
		{"owner/", ""},
	}
	for _, tc := range cases {
		t.Setenv("WARCRAFT_LOGS_FEEDBACK_GITHUB_REPO", tc.val)
		if got := feedbackGitHubRepo(); got != tc.want {
			t.Errorf("feedbackGitHubRepo() with %q = %q, want %q", tc.val, got, tc.want)
		}
	}
}

func TestFeedbackEndpointConfiguredIncludesGitHubSink(t *testing.T) {
	t.Setenv("WARCRAFT_LOGS_FEEDBACK_ENDPOINT", "")
	t.Setenv("WARCRAFT_LOGS_FEEDBACK_GITHUB_REPO", "")
	if FeedbackEndpointConfigured() {
		t.Fatal("expected unconfigured with both env vars empty")
	}
	t.Setenv("WARCRAFT_LOGS_FEEDBACK_GITHUB_REPO", "owner/repo")
	if !FeedbackEndpointConfigured() {
		t.Fatal("expected configured when GitHub repo sink is set")
	}
}

func TestPostFeedbackGitHubIssue(t *testing.T) {
	var gotPath, gotAuth, gotAccept string
	var gotPayload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
			t.Errorf("decoding request payload: %v", err)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"html_url":"https://github.com/owner/repo/issues/7"}`))
	}))
	defer srv.Close()

	orig := feedbackGitHubAPIBase
	feedbackGitHubAPIBase = srv.URL
	defer func() { feedbackGitHubAPIBase = orig }()

	entry := FeedbackEntry{
		Text:      "select flattening drops amount\ndetails here",
		CLI:       "wcl-cli",
		Version:   "1.2.3",
		AgentID:   "agent-x",
		Timestamp: time.Date(2026, 8, 9, 12, 0, 0, 0, time.UTC),
	}
	url, err := postFeedbackGitHubIssue("owner/repo", "tok123", entry)
	if err != nil {
		t.Fatalf("postFeedbackGitHubIssue: %v", err)
	}
	if url != "https://github.com/owner/repo/issues/7" {
		t.Errorf("issue URL = %q", url)
	}
	if gotPath != "/repos/owner/repo/issues" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer tok123" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotAccept != "application/vnd.github+json" {
		t.Errorf("Accept = %q", gotAccept)
	}
	if title, _ := gotPayload["title"].(string); title != "[agent-feedback] select flattening drops amount" {
		t.Errorf("title = %q", title)
	}
	body, _ := gotPayload["body"].(string)
	for _, want := range []string{"select flattening drops amount", "details here", "`1.2.3`", "`agent-x`", "2026-08-09T12:00:00Z"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q; body:\n%s", want, body)
		}
	}
	labels, _ := gotPayload["labels"].([]any)
	if len(labels) != 1 || labels[0] != "agent-feedback" {
		t.Errorf("labels = %v", labels)
	}
}

func TestPostFeedbackGitHubIssueAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"Validation Failed"}`))
	}))
	defer srv.Close()

	orig := feedbackGitHubAPIBase
	feedbackGitHubAPIBase = srv.URL
	defer func() { feedbackGitHubAPIBase = orig }()

	_, err := postFeedbackGitHubIssue("owner/repo", "tok", FeedbackEntry{Text: "x", Timestamp: time.Now()})
	if err == nil {
		t.Fatal("expected error on 422")
	}
	if !strings.Contains(err.Error(), "422") || !strings.Contains(err.Error(), "Validation Failed") {
		t.Errorf("error should carry status and API message, got: %v", err)
	}
}

// Real GitHub create-issue responses run 4-6KB (full user/labels/
// reactions objects). Guard against clipping the success body before
// decode, which would fail every real filing.
func TestPostFeedbackGitHubIssueLargeSuccessBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		// Pad well past 4KB before html_url so a truncating reader
		// would produce invalid JSON.
		pad := `"` + strings.Repeat("x", 8192) + `"`
		_, _ = w.Write([]byte(`{"pad":` + pad + `,"html_url":"https://github.com/owner/repo/issues/8"}`))
	}))
	defer srv.Close()

	orig := feedbackGitHubAPIBase
	feedbackGitHubAPIBase = srv.URL
	defer func() { feedbackGitHubAPIBase = orig }()

	url, err := postFeedbackGitHubIssue("owner/repo", "tok", FeedbackEntry{Text: "x", Timestamp: time.Now()})
	if err != nil {
		t.Fatalf("postFeedbackGitHubIssue with >4KB success body: %v", err)
	}
	if url != "https://github.com/owner/repo/issues/8" {
		t.Errorf("issue URL = %q", url)
	}
}

// withTempFeedbackEnv points the CLI data dir (and thus the feedback
// ledger) at a fresh temp --home and clears the upstream sink env vars
// so nothing can escape the test. Returns the --home value plus the
// resolved ledger path.
func withTempFeedbackEnv(t *testing.T) (home, ledger string) {
	t.Helper()
	home = t.TempDir()
	restore, err := cliutil.SetHomeOverride(home)
	if err != nil {
		t.Fatalf("SetHomeOverride(%s): %v", home, err)
	}
	t.Cleanup(restore)
	for _, key := range []string{
		"WARCRAFT_LOGS_FEEDBACK_ENDPOINT",
		"WARCRAFT_LOGS_FEEDBACK_GITHUB_REPO",
		"WARCRAFT_LOGS_FEEDBACK_GITHUB_TOKEN",
		"WARCRAFT_LOGS_FEEDBACK_AUTO_SEND",
	} {
		t.Setenv(key, "")
	}
	ledger, err = feedbackFilePath()
	if err != nil {
		t.Fatalf("feedbackFilePath: %v", err)
	}
	return home, ledger
}

// readFeedbackLedger decodes every line of the ledger, failing the test
// on any malformed entry.
func readFeedbackLedger(t *testing.T, ledger string) []FeedbackEntry {
	t.Helper()
	data, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatalf("read ledger %s: %v", ledger, err)
	}
	var entries []FeedbackEntry
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var e FeedbackEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("decode ledger line %q: %v", line, err)
		}
		entries = append(entries, e)
	}
	return entries
}

// TestFeedbackDuplicateSubmissionSkipped covers the ledger contract: a
// first write records an entry; a byte-identical second write warns to
// stderr and records nothing, so the count stays 1 and no upstream
// post can fire for the duplicate.
func TestFeedbackDuplicateSubmissionSkipped(t *testing.T) {
	home, ledger := withTempFeedbackEnv(t)
	const text = "default zip parsing is confusing"

	stdout, stderr, err := runRootArgs(t, "--home", home, "feedback", text)
	if err != nil {
		t.Fatalf("first feedback: %v (stderr=%q)", err, stderr)
	}
	if !strings.Contains(stdout, "feedback recorded locally") {
		t.Errorf("first submission stdout = %q, want recorded confirmation", stdout)
	}
	if entries := readFeedbackLedger(t, ledger); len(entries) != 1 {
		t.Fatalf("after first submission: %d ledger entries, want 1", len(entries))
	} else if entries[0].Text != text {
		t.Errorf("entry text = %q, want %q", entries[0].Text, text)
	}

	stdout, stderr, err = runRootArgs(t, "--home", home, "feedback", text)
	if err != nil {
		t.Fatalf("duplicate feedback: %v (stderr=%q)", err, stderr)
	}
	if !strings.Contains(stderr, "feedback already recorded") {
		t.Errorf("duplicate stderr = %q, want already-recorded warning", stderr)
	}
	if entries := readFeedbackLedger(t, ledger); len(entries) != 1 {
		t.Errorf("after duplicate submission: %d ledger entries, want 1", len(entries))
	}
}

// TestFeedbackDistinctTextStillAppends guards against over-matching: two
// different texts must both be recorded with no duplicate warning.
func TestFeedbackDistinctTextStillAppends(t *testing.T) {
	home, ledger := withTempFeedbackEnv(t)

	for _, text := range []string{"first distinct note", "second distinct note"} {
		_, stderr, err := runRootArgs(t, "--home", home, "feedback", text)
		if err != nil {
			t.Fatalf("feedback %q: %v (stderr=%q)", text, err, stderr)
		}
		if strings.Contains(stderr, "feedback already recorded") {
			t.Errorf("feedback %q wrongly flagged as duplicate: stderr=%q", text, stderr)
		}
	}
	if entries := readFeedbackLedger(t, ledger); len(entries) != 2 {
		t.Errorf("distinct submissions: %d ledger entries, want 2", len(entries))
	}
}

// TestFeedbackEmptyTextIsUsageError covers finding 1: an invocation with
// no feedback body is a usage error and must classify as exit code 2,
// matching the helpers.go usageErr contract.
func TestFeedbackEmptyTextIsUsageError(t *testing.T) {
	home, _ := withTempFeedbackEnv(t)

	_, stderr, err := runRootArgs(t, "--home", home, "feedback")
	if err == nil {
		t.Fatal("feedback with no text: want error")
	}
	if got := ExitCode(err); got != 2 {
		t.Errorf("ExitCode(empty feedback) = %d, want 2", got)
	}
	if !strings.Contains(stderr, "feedback text is empty") {
		t.Errorf("stderr = %q, want empty-text message", stderr)
	}
}
