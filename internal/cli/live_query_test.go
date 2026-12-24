// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/andngu/wcl-cli/internal/cliutil"
)

// runAgainstFakeAPI runs one CLI invocation against an in-process GraphQL
// server that answers every query with data and records the variables sent.
func runAgainstFakeAPI(t *testing.T, data string, args ...string) (stdout string, vars map[string]any, err error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		vars = body.Variables
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":` + data + `}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("WARCRAFT_LOGS_HOME", t.TempDir())
	t.Setenv("WARCRAFT_LOGS_CONFIG", t.TempDir()+"/config.toml")
	t.Setenv("WARCRAFT_LOGS_BASE_URL", srv.URL)
	t.Setenv(cliutil.VerifyEnvVar, "1")
	t.Setenv(cliutil.VerifyLiveHTTPEnvVar, "1")

	cmd := RootCmd()
	cmd.SetArgs(append(args, "--no-learn", "--no-cache"))
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	err = cmd.Execute()
	return out.String(), vars, err
}

func encounterData(rankings string) string {
	return `{"worldData":{"encounter":{"id":3470,"name":"Boss","characterRankings":` + rankings + `}}}`
}

func TestRankingsEncounterAcceptsSpacedClassAndSpec(t *testing.T) {
	_, vars, err := runAgainstFakeAPI(t, encounterData(`{"rankings":[]}`),
		"rankings", "encounter", "3470", "--class", "Death Knight", "--spec", "Beast Mastery", "--json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if vars["class"] != "DeathKnight" || vars["spec"] != "BeastMastery" {
		t.Fatalf("class/spec sent to API = %v/%v, want DeathKnight/BeastMastery", vars["class"], vars["spec"])
	}
}

func TestEmbeddedScalarErrorFailsWithAPIExitCode(t *testing.T) {
	const msg = "Tank HPS ranks not supported for this zone."
	cases := map[string]struct {
		data string
		args []string
	}{
		"rankings encounter": {
			data: encounterData(`{"error":"` + msg + `"}`),
			args: []string{"rankings", "encounter", "3470", "--metric", "tankhps", "--json"},
		},
		"report table": {
			data: `{"reportData":{"report":{"table":{"error":"` + msg + `"}}}}`,
			args: []string{"report", "table", "abc123", "--fight", "1", "--json"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			out, _, err := runAgainstFakeAPI(t, tc.data, tc.args...)
			if err == nil {
				t.Fatalf("want error, got success with output:\n%s", out)
			}
			if code := ExitCode(err); code != 5 {
				t.Fatalf("exit code = %d, want 5 (API error); err = %v", code, err)
			}
			if !strings.Contains(err.Error(), msg) {
				t.Fatalf("error %q does not carry the API message", err)
			}
		})
	}
}

func agentSource(t *testing.T, out string) string {
	t.Helper()
	var env struct {
		Meta struct {
			Source string `json:"source"`
		} `json:"meta"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("output is not an agent envelope: %v\n%s", err, out)
	}
	return env.Meta.Source
}

func TestLiveFetchIsLabeledLive(t *testing.T) {
	out, _, err := runAgainstFakeAPI(t, encounterData(`{"rankings":[]}`),
		"rankings", "encounter", "3470", "--agent", "--data-source", "live")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := agentSource(t, out); got != "live" {
		t.Fatalf("meta.source = %q, want live", got)
	}
}

func TestLocalReadStaysLabeledLocal(t *testing.T) {
	out, _, err := runAgainstFakeAPI(t, `{}`, "character", "trend", "Someone", "--agent")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := agentSource(t, out); got != "local" {
		t.Fatalf("meta.source = %q, want local", got)
	}
}

func TestPlayerScoreRankingsDropJunkAmount(t *testing.T) {
	rankings := `{"rankings":[{"name":"Andymuerte","amount":-479999451.01,"score":548.98}]}`
	out, _, err := runAgainstFakeAPI(t, encounterData(rankings),
		"rankings", "encounter", "12993", "--metric", "playerscore", "--json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(out, "479999451") || strings.Contains(out, `"amount"`) {
		t.Fatalf("playerscore output still carries the junk amount:\n%s", out)
	}
	if !strings.Contains(out, "548.98") {
		t.Fatalf("playerscore output lost the score:\n%s", out)
	}

	out, _, err = runAgainstFakeAPI(t, encounterData(`{"rankings":[{"name":"X","amount":123.5}]}`),
		"rankings", "encounter", "3470", "--metric", "dps", "--json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, `"amount": 123.5`) {
		t.Fatalf("dps output must keep amount:\n%s", out)
	}
}
