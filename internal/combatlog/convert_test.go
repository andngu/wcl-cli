// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

package combatlog

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const testReport = `{
	"startTime": 1792024359971,
	"region": {"id": 1, "compactName": "US"},
	"masterData": {
		"actors": [
			{"id": 1, "gameID": 180150001, "name": "Tank", "server": "BleedingHollow", "type": "Player"},
			{"id": 2, "gameID": 267, "name": "Evoker", "server": "Area52", "type": "Player"},
			{"id": 3, "gameID": 19114957, "name": "Felguard", "type": "Pet", "petOwner": 1},
			{"id": 4, "gameID": 55659, "name": "Wild Imp (Hand of Gul'dan)", "type": "Pet", "petOwner": 1},
			{"id": 9, "gameID": 267861, "name": "Boss", "type": "NPC"}
		],
		"abilities": [
			{"gameID": 1, "name": "Melee", "type": "1"},
			{"gameID": 116, "name": "Frostbolt", "type": "16"},
			{"gameID": 395152, "name": "Ebon Might", "type": "12"},
			{"gameID": 202497, "name": "Shooting Stars", "type": "72"},
			{"gameID": 77535, "name": "Blood Shield", "type": "1"}
		]
	}
}`

const (
	tank = `Player-73-0ABCDEF1,"Tank-BleedingHollow-US",0x514,0x80000000`
	boss = `Creature-0-8-3095-0-267861-0000009000,"Boss",0xa48,0x80000000`
	// Position, facing and resources as the API sends them for the target.
	targetState = `"resourceActor":2,"classResources":[{"amount":49,"max":100,"type":3}],"hitPoints":900,"maxHitPoints":1000,"attackPower":0,"spellPower":0,"armor":1470,"absorb":0,"x":-400,"y":187350,"facing":-489,"mapID":2669,"versatility":0,"avoidance":0,"itemLevel":93`
	bossState   = `Creature-0-8-3095-0-267861-0000009000,0000000000000000,900,1000,0,0,1470,0,0,0,3,49,100,0,1873.50,4.00,2669,3.3142,93`
)

func testFight(t *testing.T) Fight {
	t.Helper()
	var f Fight
	if err := json.Unmarshal([]byte(`{"id":8,"name":"Boss","encounterID":3513,"difficulty":4,"kill":true,"startTime":1000,"endTime":9000,
		"keystoneLevel":12,"keystoneTime":7000,"gameZone":{"id":3095,"name":"Room"},"enemyNPCs":[{"id":9}]}`), &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// convert returns the body of each log line written for events, without the
// two header lines.
func convert(t *testing.T, events ...string) ([]string, Stats) {
	t.Helper()
	var r Report
	if err := json.Unmarshal([]byte(testReport), &r); err != nil {
		t.Fatal(err)
	}
	raw := make([]json.RawMessage, len(events))
	for i, e := range events {
		raw[i] = json.RawMessage(e)
	}
	var out bytes.Buffer
	c := New(&out, &r, map[string]int{"BleedingHollow": 73}, time.FixedZone("", -5*3600))
	if err := c.WriteFight(testFight(t), raw); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\r\n"), "\r\n")
	if len(lines) != c.Stats().Lines {
		t.Fatalf("Stats().Lines = %d, wrote %d", c.Stats().Lines, len(lines))
	}
	var bodies []string
	for _, l := range lines[2:] {
		_, body, ok := strings.Cut(l, "  ")
		if !ok {
			t.Fatalf("line has no timestamp separator: %q", l)
		}
		bodies = append(bodies, body)
	}
	return bodies, c.Stats()
}

func TestEventLines(t *testing.T) {
	cases := map[string]struct {
		events []string
		want   []string
	}{
		"floor markers count from 0 and use the log's axes": {
			events: []string{
				`{"timestamp":1000,"type":"worldmarkerremoved","icon":8}`,
				`{"timestamp":1000,"type":"worldmarkerplaced","mapID":3095,"x":-1339,"y":181305,"icon":8}`,
			},
			want: []string{`WORLD_MARKER_REMOVED,7`, `WORLD_MARKER_PLACED,3095,7,1813.05,13.39`},
		},
		"overkill is added back to the amount": {
			events: []string{`{"timestamp":1000,"type":"damage","sourceID":1,"targetID":9,"abilityGameID":116,"hitType":2,"amount":100,"overkill":50,"unmitigatedAmount":70,"isAoE":false,` + targetState + `}`},
			want:   []string{`SPELL_DAMAGE,` + tank + `,` + boss + `,116,"Frostbolt",0x10,` + bossState + `,150,70,50,16,0,0,0,1,nil,nil,ST`},
		},
		"a melee hit is logged from both sides": {
			events: []string{
				`{"timestamp":1000,"type":"cast","melee":true,"sourceID":1,"targetID":9,"abilityGameID":1,"resourceActor":1,"hitPoints":7}`,
				`{"timestamp":1008,"type":"damage","sourceID":1,"targetID":9,"abilityGameID":1,"hitType":1,"amount":100,"unmitigatedAmount":120,` + targetState + `}`,
			},
			want: []string{
				`SWING_DAMAGE,` + tank + `,` + boss + `,Player-73-0ABCDEF1,0000000000000000,7,0,0,0,0,0,0,0,-1,0,0,0,0.00,0.00,0,4.7074,0,100,120,-1,1,0,0,0,nil,nil,nil`,
				`SWING_DAMAGE_LANDED,` + tank + `,` + boss + `,` + bossState + `,100,120,-1,1,0,0,0,nil,nil,nil`,
			},
		},
		"a swing absorbed to 0 is still a hit when the attacker's state is known": {
			events: []string{
				`{"timestamp":1000,"type":"cast","melee":true,"sourceID":9,"targetID":1,"abilityGameID":1,"resourceActor":1,"hitPoints":7}`,
				`{"timestamp":1001,"type":"damage","sourceID":9,"targetID":1,"abilityGameID":1,"hitType":1,"amount":0,"absorbed":40,"unmitigatedAmount":90,"hitPoints":5,"resourceActor":2}`,
			},
			want: []string{
				`SWING_DAMAGE,` + boss + `,` + tank + `,Creature-0-8-3095-0-267861-0000009000,0000000000000000,7,0,0,0,0,0,0,0,-1,0,0,0,0.00,0.00,0,4.7074,0,0,90,-1,1,0,0,40,nil,nil,nil`,
				`SWING_DAMAGE_LANDED,` + boss + `,` + tank + `,Player-73-0ABCDEF1,0000000000000000,5,0,0,0,0,0,0,0,-1,0,0,0,0.00,0.00,0,4.7074,0,0,90,-1,1,0,0,40,nil,nil,nil`,
			},
		},
		"an absorbed swing without attacker state is a miss": {
			events: []string{
				`{"timestamp":1000,"type":"cast","melee":true,"sourceID":9,"targetID":1,"abilityGameID":1}`,
				`{"timestamp":1001,"type":"damage","sourceID":9,"targetID":1,"abilityGameID":1,"hitType":1,"amount":0,"absorbed":255748,"unmitigatedAmount":876162,"hitPoints":5,"resourceActor":2}`,
			},
			want: []string{
				`SWING_MISSED,` + boss + `,` + tank + `,ABSORB,nil,255748,876162,nil`,
				`SWING_DAMAGE_LANDED,` + boss + `,` + tank + `,Player-73-0ABCDEF1,0000000000000000,5,0,0,0,0,0,0,0,-1,0,0,0,0.00,0.00,0,4.7074,0,0,876162,-1,1,0,0,255748,nil,nil,nil`,
			},
		},
		"a dodged swing is written once": {
			events: []string{
				`{"timestamp":1000,"type":"cast","melee":true,"sourceID":9,"targetID":1,"abilityGameID":1}`,
				`{"timestamp":1000,"type":"damage","sourceID":9,"targetID":1,"abilityGameID":1,"hitType":7,"amount":0}`,
			},
			want: []string{`SWING_MISSED,` + boss + `,` + tank + `,DODGE,nil`},
		},
		"support damage names the ally and inherits the hit it copies": {
			events: []string{
				`{"timestamp":1000,"type":"damage","tick":true,"sourceID":1,"targetID":9,"abilityGameID":116,"hitType":1,"amount":100,"unmitigatedAmount":100,` + targetState + `}`,
				`{"timestamp":1000,"type":"damage","sourceID":2,"supportID":1,"targetID":9,"abilityGameID":395152,"hitType":1,"amount":5,"unmitigatedAmount":5,` + targetState + `}`,
			},
			want: []string{
				`SPELL_PERIODIC_DAMAGE,` + tank + `,` + boss + `,116,"Frostbolt",0x10,` + bossState + `,100,100,-1,16,0,0,0,nil,nil,nil,ST`,
				`SPELL_PERIODIC_DAMAGE_SUPPORT,` + tank + `,` + boss + `,395152,"Ebon Might",0xc,` + bossState + `,5,5,-1,16,0,0,0,nil,nil,nil,Player-0-0000010B`,
			},
		},
		"heals log the total before absorption": {
			events: []string{`{"timestamp":1000,"type":"heal","sourceID":1,"targetID":9,"abilityGameID":116,"hitType":2,"amount":20,"overheal":30,"absorbed":5,` + targetState + `}`},
			want:   []string{`SPELL_HEAL,` + tank + `,` + boss + `,116,"Frostbolt",0x10,` + bossState + `,50,55,30,5,1`},
		},
		"energize splits waste out and knows periodic spells": {
			events: []string{`{"timestamp":1000,"type":"resourcechange","sourceID":1,"targetID":9,"abilityGameID":202497,"resourceChange":7,"waste":2,"resourceChangeType":8,"maxResourceAmount":100,` + targetState + `}`},
			want:   []string{`SPELL_PERIODIC_ENERGIZE,` + tank + `,` + boss + `,202497,"Shooting Stars",0x48,` + bossState + `,5.0000,2.0000,8,100`},
		},
		"an absorb carries the size of the hit": {
			events: []string{
				`{"timestamp":1000,"type":"absorbed","sourceID":1,"targetID":1,"abilityGameID":77535,"attackerID":9,"extraAbilityGameID":116,"amount":40}`,
				`{"timestamp":1001,"type":"damage","sourceID":9,"targetID":1,"abilityGameID":116,"hitType":2,"amount":0,"absorbed":40,"unmitigatedAmount":90,"isAoE":true}`,
			},
			want: []string{
				`SPELL_ABSORBED,` + boss + `,` + tank + `,116,"Frostbolt",0x10,` + tank + `,77535,"Blood Shield",0x1,40,90,1`,
				`SPELL_MISSED,` + boss + `,` + tank + `,116,"Frostbolt",0x10,ABSORB,nil,40,90,1,AOE`,
			},
		},
		"raid markers, pets and guardians": {
			events: []string{
				`{"timestamp":1000,"type":"applybuff","sourceID":3,"targetID":1,"targetMarker":1,"abilityGameID":116,"absorb":12}`,
				`{"timestamp":1000,"type":"begincast","sourceID":4,"sourceInstance":2,"targetID":-1,"abilityGameID":116}`,
			},
			want: []string{
				`SPELL_AURA_APPLIED,Pet-0-0-3095-0-0-000123ABCD,"Felguard",0x1114,0x80000000,Player-73-0ABCDEF1,"Tank-BleedingHollow-US",0x514,0x80000001,116,"Frostbolt",0x10,BUFF,12`,
				`SPELL_CAST_START,Creature-0-8-3095-0-55659-0000004002,"Wild Imp",0x2114,0x80000000,0000000000000000,nil,0x80000000,0x80000000,116,"Frostbolt",0x10`,
			},
		},
		"a feigned death is marked": {
			events: []string{
				`{"timestamp":1000,"type":"death","sourceID":-1,"targetID":1,"feign":true}`,
				`{"timestamp":2000,"type":"death","sourceID":-1,"targetID":1}`,
			},
			want: []string{
				`UNIT_DIED,0000000000000000,nil,0x80000000,0x80000000,` + tank + `,1`,
				`UNIT_DIED,0000000000000000,nil,0x80000000,0x80000000,` + tank + `,0`,
			},
		},
		"mythic+ boundaries use game difficulty and per-boss durations": {
			events: []string{
				`{"timestamp":1000,"type":"dungeonstart","name":"Altar","level":12,"affixes":[10,9]}`,
				`{"timestamp":2000,"type":"encounterstart","encounterID":7,"name":"Rav'i","difficulty":10,"size":5}`,
				`{"timestamp":5000,"type":"encounterend","encounterID":7,"name":"Rav'i","difficulty":10,"size":5,"kill":true}`,
				`{"timestamp":8000,"type":"dungeonend"}`,
			},
			want: []string{
				`CHALLENGE_MODE_START,"Altar",3095,0,12,[10,9]`,
				`ENCOUNTER_START,7,"Rav'i",8,5,3095`,
				`ENCOUNTER_END,7,"Rav'i",8,5,1,3000`,
				`CHALLENGE_MODE_END,3095,1,12,7000,0.000000,0.000000`,
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, _ := convert(t, tc.events...)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d lines, want %d:\n%s", len(got), len(tc.want), strings.Join(got, "\n"))
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("line %d\n got %s\nwant %s", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestStatsReportWhatWasLost(t *testing.T) {
	lines, stats := convert(t,
		`{"timestamp":1000,"type":"somethingnew"}`,
		`{"timestamp":1000,"type":"begincast","sourceID":2,"targetID":-1,"abilityGameID":116}`)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want only the cast", len(lines))
	}
	if stats.Unmapped["somethingnew"] != 1 {
		t.Errorf("Unmapped = %v, want somethingnew counted", stats.Unmapped)
	}
	if len(stats.UnknownRealms) != 1 || stats.UnknownRealms[0] != "Area52" {
		t.Errorf("UnknownRealms = %v, want [Area52]", stats.UnknownRealms)
	}
}

func TestHeaderAndTimestamps(t *testing.T) {
	var r Report
	if err := json.Unmarshal([]byte(testReport), &r); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		hours float64
		want  string
	}{
		{-5, "10/14/2026 19:32:40.971-5  "},
		{1, "10/15/2026 01:32:40.971+1  "},
		{5.5, "10/15/2026 06:02:40.971+5.5  "},
	} {
		var out bytes.Buffer
		c := New(&out, &r, nil, time.FixedZone("", int(tc.hours*3600)))
		fight := testFight(t)
		for range 2 {
			if err := c.WriteFight(fight, nil); err != nil {
				t.Fatal(err)
			}
		}
		want := tc.want + "COMBAT_LOG_VERSION,22,ADVANCED_LOG_ENABLED,1,BUILD_VERSION,0.0.0,PROJECT_ID,1\r\n" +
			tc.want + "ZONE_CHANGE,3095,\"Room\",15\r\n"
		if out.String() != want {
			t.Errorf("offset %v: two fights in one zone should share one header\n got %q\nwant %q", tc.hours, out.String(), want)
		}
	}
}
