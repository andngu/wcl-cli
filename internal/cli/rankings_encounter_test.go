// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.
// novel-scaffold-test
// Novel command scaffold tests. Keep the wiring smoke test and add behavior cases as needed.

package cli

import (
	"bytes"
	"strings"
	"testing"
)

// TestNovelRankingsEncounterHelpWires smoke-tests that the rankings encounter command
// resolves at runtime and renders useful --help output. Catches wiring
// regressions (missing AddCommand, panicking RunE on --help, etc.) before
// review. Keep this smoke test when adding behavior-specific cases.
func TestNovelRankingsEncounterHelpWires(t *testing.T) {
	cmd := RootCmd()
	cmd.SetArgs([]string{"rankings", "encounter", "--help"})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("rankings encounter --help error = %v (novel command not wired correctly?)", err)
	}
	help := out.String()
	for _, want := range []string{"Usage:", "encounter"} {
		if !strings.Contains(help, want) {
			t.Fatalf("rankings encounter --help missing %q in output:\n%s", want, help)
		}
	}
}
