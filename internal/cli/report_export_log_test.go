// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andngu/wcl-cli/internal/cliutil"
)

// runExportLog runs export-log against a fake API holding a two-fight report
// whose events arrive in two pages. failEvents makes the second page error.
func runExportLog(t *testing.T, failEvents bool, args ...string) (stdout string, err error) {
	t.Helper()
	points := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		points += 2
		var data string
		switch {
		case strings.Contains(body.Query, "masterData"):
			data = `"reportData":{"report":{"startTime":0,"region":{"id":1,"compactName":"US"},
				"fights":[{"id":3,"name":"A","startTime":100,"endTime":900,"gameZone":{"id":1,"name":"Z"}},{"id":4,"name":"B","startTime":1000,"endTime":1900,"gameZone":{"id":1,"name":"Z"}}],
				"masterData":{"actors":[{"id":1,"gameID":255,"name":"P","server":"R","type":"Player"}],"abilities":[{"gameID":5,"name":"S","type":"1"}]}}}`
		case strings.Contains(body.Query, "servers"):
			data = `"worldData":{"region":{"servers":{"has_more_pages":false,"data":[{"normalizedName":"R","connectedRealmID":73}]}}}`
		default:
			start := body.Variables["start"].(float64)
			next := "null"
			if start == 100 || start == 1000 {
				next = fmt.Sprint(start + 50)
			} else if failEvents {
				_, _ = w.Write([]byte(`{"errors":[{"message":"boom"}]}`))
				return
			}
			data = fmt.Sprintf(`"reportData":{"report":{"events":{"nextPageTimestamp":%s,"data":[{"timestamp":%.0f,"type":"begincast","sourceID":1,"targetID":-1,"abilityGameID":5}]}}}`, next, start)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":{%s,"rateLimitData":{"limitPerHour":3600,"pointsSpentThisHour":%d,"pointsResetIn":60}}}`, data, points)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("WARCRAFT_LOGS_HOME", t.TempDir())
	t.Setenv("WARCRAFT_LOGS_CONFIG", t.TempDir()+"/config.toml")
	t.Setenv("WARCRAFT_LOGS_BASE_URL", srv.URL)
	t.Setenv(cliutil.VerifyEnvVar, "1")
	t.Setenv(cliutil.VerifyLiveHTTPEnvVar, "1")

	cmd := RootCmd()
	cmd.SetArgs(append([]string{"report", "export-log", "abc123", "--no-learn", "--no-cache"}, args...))
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	err = cmd.Execute()
	return out.String(), err
}

func TestExportLogWritesEveryFightAndPage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.txt")
	out, err := runExportLog(t, false, "--output", path, "--utc-offset", "0", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var result exportLogResult
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, out)
	}
	log, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(log), `SPELL_CAST_START,Player-73-000000FF,"P-R-US"`); got != 4 {
		t.Errorf("got %d casts, want 2 pages for each of 2 fights:\n%s", got, log)
	}
	// Six requests at 2 points each; the first one's cost is not observable.
	if result.Lines != 6 || result.Fights != 2 || result.PointsSpent != 10 || result.Bytes != int64(len(log)) {
		t.Errorf("result = %+v", result)
	}
}

func TestExportLogFightSelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.txt")
	if _, err := runExportLog(t, false, "--output", path, "--fight", "4", "--utc-offset", "0"); err != nil {
		t.Fatal(err)
	}
	log, _ := os.ReadFile(path)
	if got := strings.Count(string(log), "SPELL_CAST_START"); got != 2 {
		t.Errorf("got %d casts, want only fight 4's 2", got)
	}
	_, err := runExportLog(t, false, "--output", path, "--force", "--fight", "4,99")
	if err == nil || ExitCode(err) != 3 {
		t.Errorf("unknown fight: err = %v, want exit code 3", err)
	}
}

func TestExportLogKeepsExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "log.txt")
	if err := os.WriteFile(path, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runExportLog(t, false, "--output", path); err == nil || ExitCode(err) != 2 {
		t.Errorf("existing file: err = %v, want exit code 2", err)
	}
	if _, err := runExportLog(t, true, "--output", path, "--force"); err == nil {
		t.Error("a failed page should fail the export")
	}
	if got, _ := os.ReadFile(path); string(got) != "mine" {
		t.Errorf("file = %q, want it untouched", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("failed export left %d files behind, want only the original", len(entries))
	}
}
