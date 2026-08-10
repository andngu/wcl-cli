// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andngu/wcl-cli/internal/learn"
	"github.com/andngu/wcl-cli/internal/store"
)

// TestLearningsList_ShowsFreshTeachUnderSameHome is the --home
// regression guard for the teach -> learnings list -> forget loop: a
// row taught in a relocated home must be immediately visible to
// `learnings list --agent` (and to nothing else after
// `learnings forget --all`), resolved through the same --home data
// directory and never a second, silently-empty store.
func TestLearningsList_ShowsFreshTeachUnderSameHome(t *testing.T) {
	const query = "home relocation probe alpha"
	home := withTempLearnHome(t)

	stdout, _, err := runRootArgs(t,
		"teach",
		"--home", home,
		"--query", query,
		"--resource-type", "zone",
		"--resource", "54",
		"--agent",
	)
	if err != nil {
		t.Fatalf("teach: %v", err)
	}
	var taught struct {
		Recorded bool `json:"recorded"`
	}
	unmarshalAgentResults(t, stdout, &taught)
	if !taught.Recorded {
		t.Fatalf("teach did not record: %q", stdout)
	}

	stdout, _, err = runRootArgs(t,
		"learnings", "list",
		"--home", home,
		"--agent",
	)
	if err != nil {
		t.Fatalf("learnings list: %v", err)
	}
	var listed []learningRow
	unmarshalAgentResults(t, stdout, &listed)
	if len(listed) == 0 {
		t.Fatalf("fresh teach invisible to learnings list under --home; stdout=%q", stdout)
	}
	if !strings.Contains(listed[0].QueryPattern, "probe") {
		t.Errorf("listed row %+v does not look like the taught probe", listed[0])
	}

	stdout, _, err = runRootArgs(t,
		"learnings", "forget", query,
		"--all",
		"--home", home,
		"--agent",
	)
	if err != nil {
		t.Fatalf("learnings forget: %v", err)
	}
	var forgot struct {
		Deleted int64 `json:"deleted"`
	}
	unmarshalAgentResults(t, stdout, &forgot)
	if forgot.Deleted != 1 {
		t.Errorf("learnings forget deleted = %d, want 1 (stdout=%q)", forgot.Deleted, stdout)
	}

	stdout, _, err = runRootArgs(t,
		"learnings", "list",
		"--home", home,
		"--agent",
	)
	if err != nil {
		t.Fatalf("learnings list after forget: %v", err)
	}
	var after []learningRow
	unmarshalAgentResults(t, stdout, &after)
	if len(after) != 0 {
		t.Errorf("forgotten row still listed: %+v (stdout=%q)", after, stdout)
	}

	// Both commands must have read the same database file: the one
	// --home relocates the data dir into.
	if _, statErr := os.Stat(filepath.Join(home, "data", "data.db")); statErr != nil {
		t.Errorf("--home data db missing at %s: %v", filepath.Join(home, "data", "data.db"), statErr)
	}
}

// TestNewLearnConfig_BuildsConfig pins that the emitted init shim
// returns a usable *entities.Config. Whether the spec declared
// patterns/stopwords or not, the config must be non-nil so call sites
// don't need a nil-check.
func TestNewLearnConfig_BuildsConfig(t *testing.T) {
	cfg := newLearnConfig()
	if cfg == nil {
		t.Fatal("newLearnConfig returned nil")
	}
}

// TestInitLearn_IdempotentSeed pins that initLearn can be called
// twice without changing DB state. The lookups.SeedFromConfig insert
// path uses INSERT OR IGNORE so the second call must be a no-op on
// row count.
func TestInitLearn_IdempotentSeed(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "init.db")
	s, err := store.OpenWithContext(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer s.Close()

	if err := initLearn(context.Background(), s.DB()); err != nil {
		t.Fatalf("first initLearn: %v", err)
	}
	firstCount := countLookupRows(t, s)

	if err := initLearn(context.Background(), s.DB()); err != nil {
		t.Fatalf("second initLearn: %v", err)
	}
	secondCount := countLookupRows(t, s)

	if firstCount != secondCount {
		t.Errorf("initLearn is not idempotent: first=%d second=%d", firstCount, secondCount)
	}
}

// TestInitLearn_NilDB pins that passing a nil *sql.DB to a spec with
// declared seeds surfaces as an error from SeedFromConfig instead of
// a nil-pointer panic. Specs without seeds short-circuit before the
// nil-db reaches the lookups package and return nil.
func TestInitLearn_NilDB(t *testing.T) {
	// Call with nil db. Behavior depends on whether the spec has
	// declared any EntityLookupSeeds; both branches must not panic.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("initLearn panicked on nil db: %v", r)
		}
	}()
	_ = initLearn(context.Background(), nil)
}

// countLookupRows returns the number of rows in entity_lookups.
// Returns 0 (with no test failure) when the table doesn't exist —
// some test specs may not include the learn migration if the spec
// gate is off, though this file only emits when learn is on.
func countLookupRows(t *testing.T, s *store.Store) int {
	t.Helper()
	var n int
	row := s.DB().QueryRow("SELECT COUNT(*) FROM entity_lookups")
	if err := row.Scan(&n); err != nil {
		t.Fatalf("count entity_lookups: %v", err)
	}
	return n
}

// TestLearnNormalizers_SynonymFoldSymmetry pins the two-normalizer
// contract: the learn package's family normalization (read side) and
// the store package's query-pattern normalization (write side) must
// both fold same-referent phrasings to one key, so a learning taught
// with phrasing A is always reachable from phrasing B.
func TestLearnNormalizers_SynonymFoldSymmetry(t *testing.T) {
	cfg := newLearnConfig()
	pairs := [][2]string{
		{"why did Alpha win yesterday", "why did Alpha win last night"},
		{"report for today", "report for to-day"},
		{"plans for tonight", "plans for tonite"},
	}
	for _, p := range pairs {
		famA := learn.QueryFamily(learn.Normalize(p[0], cfg))
		famB := learn.QueryFamily(learn.Normalize(p[1], cfg))
		if famA == "" || famA != famB {
			t.Errorf("read-side family mismatch for %q vs %q: %q vs %q", p[0], p[1], famA, famB)
		}
		patA := store.NormalizeQuery(p[0])
		patB := store.NormalizeQuery(p[1])
		if patA == "" || patA != patB {
			t.Errorf("write-side pattern mismatch for %q vs %q: %q vs %q", p[0], p[1], patA, patB)
		}
	}

	// Negative control: different referents must stay distinct on BOTH
	// sides ("tonight" is not "yesterday").
	if learn.QueryFamily(learn.Normalize("who wins tonight", cfg)) ==
		learn.QueryFamily(learn.Normalize("who wins yesterday", cfg)) {
		t.Error("read side folded tonight into yesterday")
	}
	if store.NormalizeQuery("who wins tonight") == store.NormalizeQuery("who wins yesterday") {
		t.Error("write side folded tonight into yesterday")
	}
}

// TestLearnConfig_SpecSynonymsRegisteredBothSides pins that every
// spec-declared synonym pair is stamped through both normalizers: the
// entities.Config fold (read side) and the store query-pattern fold
// (write side).
func TestLearnConfig_SpecSynonymsRegisteredBothSides(t *testing.T) {
	cfg := newLearnConfig()
	pairs := map[string]string{
		"damage per second":  "dps",
		"healing per second": "hps",
		"parses":             "rankings",
	}
	for variant, canonical := range pairs {
		famV := learn.QueryFamily(learn.Normalize(variant, cfg))
		famC := learn.QueryFamily(learn.Normalize(canonical, cfg))
		if famV != famC {
			t.Errorf("read side: spec synonym %q -> %q not folded (%q vs %q)", variant, canonical, famV, famC)
		}
		patV := store.NormalizeQuery(variant)
		patC := store.NormalizeQuery(canonical)
		if patV != patC {
			t.Errorf("write side: spec synonym %q -> %q not folded (%q vs %q)", variant, canonical, patV, patC)
		}
	}
}
