// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

package cli

import "testing"

func TestParseTier(t *testing.T) {
	cases := []struct {
		pct  float64
		want string
	}{
		{100, "gold"},
		{99.2, "pink"},
		{97, "orange"},
		{80, "purple"},
		{60, "blue"},
		{30, "green"},
		{10, "grey"},
		{0, "grey"},
	}
	for _, c := range cases {
		if got := parseTier(c.pct); got != c.want {
			t.Errorf("parseTier(%v) = %q, want %q", c.pct, got, c.want)
		}
	}
}

func TestQuoteFTSTerm(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"ansurek", `"ansurek"`},
		{`nerub"ar`, `"nerub""ar"`},
		{"two words", `"two words"`},
	}
	for _, c := range cases {
		if got := quoteFTSTerm(c.in); got != c.want {
			t.Errorf("quoteFTSTerm(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFightDurationSeconds(t *testing.T) {
	cases := []struct {
		start, end float64
		want       float64
	}{
		{0, 1000, 1},
		{5000, 65000, 60},
		{1000, 1000, 0},
	}
	for _, c := range cases {
		f := wclFight{StartTime: c.start, EndTime: c.end}
		if got := fightDurationSeconds(f); got != c.want {
			t.Errorf("fightDurationSeconds(%v..%v) = %v, want %v", c.start, c.end, got, c.want)
		}
	}
}
