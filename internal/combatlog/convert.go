// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

package combatlog

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

const hitCrit = 2

var missTypes = map[int]string{
	0: "MISS", 4: "BLOCK", 7: "DODGE", 8: "PARRY", 9: "DEFLECT", 10: "IMMUNE",
	11: "MISFIRE", 12: "REFLECT", 13: "EVADE", 14: "RESIST", 16: "RESIST",
}

// WCL difficulty to in-game difficulty ID.
var difficulties = map[int]int{1: 17, 2: 7, 3: 14, 4: 15, 5: 16, 10: 8}

func difficulty(d int) int {
	if v, ok := difficulties[d]; ok {
		return v
	}
	return d
}

var rangedAbilities = map[int64]bool{75: true, 5019: true} // Auto Shot, Shoot

// WCL drops the difference between SPELL_ENERGIZE and SPELL_PERIODIC_ENERGIZE.
// These spells logged only the periodic form in a survey of raw logs from
// patches 12.0 and 12.1; a spell missing here is written as SPELL_ENERGIZE.
var periodicEnergize = map[int64]bool{
	15407: true, 29166: true, 115294: true, 196980: true, 202430: true, 202497: true,
	202770: true, 246152: true, 271896: true, 289577: true, 389890: true, 391403: true,
	394108: true, 457578: true, 1239479: true, 1243113: true, 1243114: true, 1269918: true,
	1269919: true, 1272339: true, 1277461: true, 1291791: true, 1292687: true, 1303338: true,
}

// auraEvents maps WCL aura types to the log event name and aura kind.
var auraEvents = map[string][2]string{
	"applybuff":         {"SPELL_AURA_APPLIED", "BUFF"},
	"applydebuff":       {"SPELL_AURA_APPLIED", "DEBUFF"},
	"applybuffstack":    {"SPELL_AURA_APPLIED_DOSE", "BUFF"},
	"applydebuffstack":  {"SPELL_AURA_APPLIED_DOSE", "DEBUFF"},
	"refreshbuff":       {"SPELL_AURA_REFRESH", "BUFF"},
	"refreshdebuff":     {"SPELL_AURA_REFRESH", "DEBUFF"},
	"removebuff":        {"SPELL_AURA_REMOVED", "BUFF"},
	"removedebuff":      {"SPELL_AURA_REMOVED", "DEBUFF"},
	"removebuffstack":   {"SPELL_AURA_REMOVED_DOSE", "BUFF"},
	"removedebuffstack": {"SPELL_AURA_REMOVED_DOSE", "DEBUFF"},
}

// Converter writes the fights of one report as combat log lines.
type Converter struct {
	w         io.Writer
	loc       *time.Location
	start     int64
	region    string
	actors    map[int]Actor
	abilities map[int64]Ability
	realms    map[string]int

	lastZone      int
	wroteHeader   bool
	lines         int
	unmapped      map[string]int
	unknownRealms map[string]bool
}

// Stats describes everything written so far.
type Stats struct {
	Lines         int
	Unmapped      map[string]int // WCL event types with no log equivalent here
	UnknownRealms []string       // written with realm ID 0
}

// New returns a Converter that writes to w. realms maps a player's server name
// as WCL spells it in masterData to the realm ID used in player GUIDs. loc sets
// the wall clock of the timestamps.
func New(w io.Writer, r *Report, realms map[string]int, loc *time.Location) *Converter {
	c := &Converter{
		w: w, loc: loc, start: r.StartTime, region: r.Region.CompactName, realms: realms,
		actors: map[int]Actor{}, abilities: map[int64]Ability{}, lastZone: -1,
		unmapped: map[string]int{}, unknownRealms: map[string]bool{},
	}
	for _, a := range r.MasterData.Actors {
		c.actors[a.ID] = a
	}
	for _, a := range r.MasterData.Abilities {
		c.abilities[a.GameID] = a
	}
	return c
}

func (c *Converter) Stats() Stats {
	s := Stats{Lines: c.lines, Unmapped: c.unmapped}
	for realm := range c.unknownRealms {
		s.UnknownRealms = append(s.UnknownRealms, realm)
	}
	sort.Strings(s.UnknownRealms)
	return s
}

func (c *Converter) writeLine(ts int64, line string) error {
	t := time.UnixMilli(c.start + ts).In(c.loc)
	_, err := fmt.Fprintf(c.w, "%s%s  %s\r\n", t.Format("1/2/2006 15:04:05.000"), offsetSuffix(t), line)
	c.lines++
	return err
}

// offsetSuffix renders the UTC offset the way the game does: whole hours, with
// the fraction only where the zone has one.
func offsetSuffix(t time.Time) string {
	_, seconds := t.Zone()
	s := num(float64(seconds) / 3600)
	if seconds >= 0 {
		return "+" + s
	}
	return s
}

type unitKey struct{ source, sourceInstance, target, targetInstance int }

// fightWriter holds the state that must not leak from one fight to the next.
type fightWriter struct {
	*Converter
	fight   Fight
	zoneID  int
	enemies map[int]bool

	events []event
	byTime map[int64][]*event
	swings map[*event]*event // melee cast -> the hit it became

	// The most recent direct hit or heal per source and target. Augmentation
	// support events copy one of these and carry no melee, ranged, periodic or
	// school marker of their own.
	lastHit, lastHeal map[unitKey]*event
}

// WriteFight converts all events of one fight. raw is the complete, ordered
// event list from report.events(dataType: All, includeResources: true).
func (c *Converter) WriteFight(fight Fight, raw []json.RawMessage) error {
	events, err := decodeEvents(raw)
	if err != nil {
		return fmt.Errorf("decoding events of fight %d: %w", fight.ID, err)
	}
	f := &fightWriter{
		Converter: c, fight: fight, events: events, enemies: map[int]bool{},
		byTime: map[int64][]*event{}, lastHit: map[unitKey]*event{}, lastHeal: map[unitKey]*event{},
	}
	for _, n := range append(append([]FightNPC{}, fight.EnemyNPCs...), fight.EnemyPets...) {
		f.enemies[n.ID] = true
	}
	for i := range events {
		f.byTime[events[i].Timestamp] = append(f.byTime[events[i].Timestamp], &events[i])
	}
	f.swings = pairSwings(events)

	if !c.wroteHeader {
		// WCL does not keep the client build; 0.0.0 marks it as unknown.
		if err := c.writeLine(fight.StartTime, "COMBAT_LOG_VERSION,22,ADVANCED_LOG_ENABLED,1,BUILD_VERSION,0.0.0,PROJECT_ID,1"); err != nil {
			return err
		}
		c.wroteHeader = true
	}
	if z := fight.GameZone; z != nil {
		f.zoneID = z.ID
		if z.ID != c.lastZone {
			if err := c.writeLine(fight.StartTime, fmt.Sprintf(`ZONE_CHANGE,%d,"%s",%d`, z.ID, z.Name, difficulty(fight.Difficulty))); err != nil {
				return err
			}
			c.lastZone = z.ID
		}
	}
	for i := range events {
		line, known := f.line(&events[i])
		if !known {
			c.unmapped[events[i].Type]++
			continue
		}
		if line == "" {
			continue
		}
		if err := c.writeLine(events[i].Timestamp, line); err != nil {
			return err
		}
	}
	return nil
}

func isMelee(ability int64) bool { return ability == meleeAbility || ability < 0 }

// pairSwings matches each melee cast, which carries the attacker's state, to
// the damage event it produced, which carries the victim's.
func pairSwings(events []event) map[*event]*event {
	const maxTravelMs, sameInstantMs = 1500, 30
	pairs := map[*event]*event{}
	pending := map[unitKey][]*event{}
	for i := range events {
		e := &events[i]
		key := unitKey{e.SourceID, e.SourceInstance, e.TargetID, e.TargetInstance}
		if e.Type == "cast" && e.Melee {
			pending[key] = append(pending[key], e)
			continue
		}
		if e.Type != "damage" || !isMelee(e.Ability) || e.SupportID != 0 {
			continue
		}
		queue := pending[key]
		for len(queue) > 0 && e.Timestamp-queue[0].Timestamp > maxTravelMs {
			queue = queue[1:]
		}
		if len(queue) > 0 {
			pick := 0
			for j, swing := range queue {
				if e.Timestamp-swing.Timestamp <= sameInstantMs {
					pick = j
					break
				}
			}
			pairs[queue[pick]] = e
			queue = append(queue[:pick:pick], queue[pick+1:]...)
		}
		pending[key] = queue
	}
	return pairs
}

// near finds the event closest in time to e that satisfies match.
func (f *fightWriter) near(e *event, match func(*event) bool) *event {
	for _, d := range []int64{0, 1, -1, 2, -2, 3} {
		for _, other := range f.byTime[e.Timestamp+d] {
			if match(other) {
				return other
			}
		}
	}
	return nil
}

// line renders one event. known is false for a type the converter does not
// handle; an empty line means the event has no log line of its own.
func (f *fightWriter) line(e *event) (line string, known bool) {
	if aura, ok := auraEvents[e.Type]; ok {
		suffix := ""
		if e.Stack > 0 {
			suffix = fmt.Sprintf(",%d", e.Stack)
		} else if e.Absorb != nil {
			suffix = "," + num(*e.Absorb)
		}
		return aura[0] + "," + f.spellPrefix(e) + "," + aura[1] + suffix, true
	}
	switch e.Type {
	case "encounterstart", "dungeonencounterstart":
		return fmt.Sprintf(`ENCOUNTER_START,%d,"%s",%d,%d,%d`, e.EncounterID, e.Name, difficulty(e.Difficulty), e.Size, f.zoneID), true
	case "encounterend", "dungeonencounterend":
		return fmt.Sprintf(`ENCOUNTER_END,%d,"%s",%d,%d,%d,%d`, e.EncounterID, e.Name, difficulty(e.Difficulty), e.Size, b2i(e.Kill), f.encounterDuration(e)), true
	case "dungeonstart":
		// WCL does not keep the challenge mode ID (the fourth field).
		return fmt.Sprintf(`CHALLENGE_MODE_START,"%s",%d,0,%d,[%s]`, e.Name, f.zoneID, e.Level, joinInts(e.Affixes)), true
	case "dungeonend":
		return fmt.Sprintf("CHALLENGE_MODE_END,%d,%d,%d,%d,0.000000,0.000000", f.zoneID, b2i(f.fight.Kill), f.fight.KeystoneLevel, f.fight.KeystoneTime), true
	case "combatantinfo":
		return f.combatant(e), true
	case "begincast":
		return "SPELL_CAST_START," + f.spellPrefix(e), true
	case "cast":
		if e.Melee {
			return f.swing(e), true
		}
		return "SPELL_CAST_SUCCESS," + f.spellPrefix(e) + "," + f.advanced(e), true
	case "empowerstart":
		return "SPELL_EMPOWER_START," + f.spellPrefix(e), true
	case "empowerend":
		return fmt.Sprintf("SPELL_EMPOWER_END,%s,%d", f.spellPrefix(e), e.EmpowermentLevel), true
	case "damage":
		if e.SupportID != 0 {
			return f.supportDamage(e), true
		}
		return f.hit(e), true
	case "heal":
		return f.heal(e), true
	case "absorbed":
		return f.absorbed(e), true
	case "healabsorbed":
		total := e.Amount
		if h := f.near(e, func(o *event) bool {
			return o.Type == "heal" && o.SupportID == 0 && o.TargetID == e.TargetID && o.SourceID == e.HealerID && o.Ability == e.ExtraAbility
		}); h != nil {
			total = healTotal(h)
		}
		return fmt.Sprintf("SPELL_HEAL_ABSORBED,%s,%s,%s,%s,%s", f.spellPrefix(e), f.unit(e.HealerID, 0, 0), f.spell(e.ExtraAbility), num(e.Amount), num(total)), true
	case "resourcechange":
		name := "SPELL_ENERGIZE"
		if periodicEnergize[e.Ability] {
			name = "SPELL_PERIODIC_ENERGIZE"
		}
		return fmt.Sprintf("%s,%s,%s,%.4f,%.4f,%d,%s", name, f.spellPrefix(e), f.advanced(e), e.ResourceChange-e.Waste, e.Waste, e.ResourceChangeType, num(e.MaxResourceAmount)), true
	case "summon":
		flags := f.flags(e.TargetID)
		if flags == flagsGuardian {
			flags = flagsNeutral // ownership is not assigned until after the summon
		}
		return "SPELL_SUMMON," + f.source(e) + "," + f.unitWithFlags(e.TargetID, e.TargetInstance, e.TargetMarker, flags) + "," + f.spell(e.Ability), true
	case "create":
		object := f.unitWithFlags(e.TargetID, e.TargetInstance, e.TargetMarker, flagsObject)
		if rest, ok := strings.CutPrefix(object, "Creature-"); ok {
			object = "GameObject-" + rest
		}
		return "SPELL_CREATE," + f.source(e) + "," + object + "," + f.spell(e.Ability), true
	case "resurrect":
		return "SPELL_RESURRECT," + f.spellPrefix(e), true
	case "extraattacks":
		return fmt.Sprintf("SPELL_EXTRA_ATTACKS,%s,%d", f.spellPrefix(e), e.ExtraAttacks), true
	case "instakill":
		return "SPELL_INSTAKILL," + f.spellPrefix(e) + ",0", true
	case "worldmarkerplaced":
		return fmt.Sprintf("WORLD_MARKER_PLACED,%d,%d,%.2f,%.2f", e.MapID, e.Icon-1, e.Y/100, 0-e.X/100), true
	case "worldmarkerremoved":
		return fmt.Sprintf("WORLD_MARKER_REMOVED,%d", e.Icon-1), true
	case "death":
		return fmt.Sprintf("UNIT_DIED,%s,%s,%d", noUnit, f.target(e), b2i(e.Feign)), true
	case "staggerclear":
		return fmt.Sprintf("STAGGER_CLEAR,%s,%.6f", f.guid(e.SourceID, 0), e.Amount), true
	case "staggerprevented":
		return fmt.Sprintf("STAGGER_PREVENTED,%s,%d,%.6f", f.guid(e.SourceID, 0), e.StaggerAbility, e.Amount), true
	case "interrupt":
		return "SPELL_INTERRUPT," + f.extraSpell(e), true
	case "dispel":
		return "SPELL_DISPEL," + f.extraSpell(e) + "," + auraKind(e), true
	case "stolen":
		return "SPELL_STOLEN," + f.extraSpell(e) + "," + auraKind(e), true
	case "aurabroken":
		if e.ExtraAbility == 0 {
			return "SPELL_AURA_BROKEN," + f.spellPrefix(e) + "," + auraKind(e), true
		}
		return "SPELL_AURA_BROKEN_SPELL," + f.extraSpell(e) + "," + auraKind(e), true
	case "zonechange", "mapchange":
		return "", true // WriteFight writes ZONE_CHANGE from the fight itself
	}
	return "", false
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func auraKind(e *event) string {
	if e.Buff {
		return "BUFF"
	}
	return "DEBUFF"
}

func (f *fightWriter) extraSpell(e *event) string {
	return fmt.Sprintf(`%s,%d,"%s",%d`, f.spellPrefix(e), e.ExtraAbility, f.abilities[e.ExtraAbility].Name, f.school(e.ExtraAbility))
}

// encounterDuration measures from the matching start, which in a dungeon is
// not the start of the fight.
func (f *fightWriter) encounterDuration(end *event) int64 {
	start := f.fight.StartTime
	for i := range f.events {
		e := &f.events[i]
		if e.Timestamp > end.Timestamp {
			break
		}
		if e.EncounterID == end.EncounterID && (e.Type == "encounterstart" || e.Type == "dungeonencounterstart") {
			start = e.Timestamp
		}
	}
	return end.Timestamp - start
}

// swing renders the attacker's half of a melee attack. A plain miss is written
// from its damage event instead.
func (f *fightWriter) swing(e *event) string {
	hit := f.swings[e]
	switch {
	case hit == nil || hit.HitPoints == nil:
		return ""
	case e.HitPoints == nil && hit.Absorbed > 0:
		// The game logs a fully absorbed swing either as a miss or as a hit for
		// 0. Only a miss leaves the attacker's state out.
		return fmt.Sprintf("SWING_MISSED,%s,%s,%s", f.source(e), f.target(e), absorbedMiss(hit))
	default:
		return fmt.Sprintf("SWING_DAMAGE,%s,%s,%s,%s", f.source(e), f.target(e), f.advanced(e), f.damage(hit, hit.Ability))
	}
}

func absorbedMiss(e *event) string {
	return fmt.Sprintf("ABSORB,nil,%s,%s,%s", num(e.Absorbed), num(deref(e.Unmitigated)), flag(e.HitType == hitCrit))
}

// hitPrefix is the event name up to _DAMAGE or _MISSED.
func hitPrefix(e *event) string {
	switch {
	case isMelee(e.Ability):
		return "SWING"
	case rangedAbilities[e.Ability]:
		return "RANGE"
	case e.Tick:
		return "SPELL_PERIODIC"
	default:
		return "SPELL"
	}
}

func (f *fightWriter) hit(e *event) string {
	f.lastHit[unitKey{e.SourceID, 0, e.TargetID, e.TargetInstance}] = e
	units, area := f.source(e)+","+f.target(e), ""
	if !isMelee(e.Ability) {
		units += "," + f.spell(e.Ability)
		area = ",ST"
		if e.AoE {
			area = ",AOE"
		}
	}
	switch {
	case e.HitPoints == nil:
		miss, ok := missTypes[e.HitType]
		if !ok {
			miss = "MISS"
		}
		miss += ",nil"
		if e.Absorbed > 0 && e.Amount == 0 {
			miss = absorbedMiss(e)
		}
		return hitPrefix(e) + "_MISSED," + units + "," + miss + area
	case e.Unmitigated == nil:
		return "DAMAGE_SPLIT," + units + "," + f.advanced(e) + "," + f.damage(e, e.Ability) + area
	case isMelee(e.Ability):
		return "SWING_DAMAGE_LANDED," + units + "," + f.advanced(e) + "," + f.damage(e, e.Ability)
	default:
		return hitPrefix(e) + "_DAMAGE," + units + "," + f.advanced(e) + "," + f.damage(e, e.Ability) + area
	}
}

// supportDamage renders an Augmentation Evoker's share of an ally's hit. WCL
// names the evoker as the source; the log names the ally and appends the evoker.
func (f *fightWriter) supportDamage(e *event) string {
	name, schoolOf := "SPELL_DAMAGE", e.Ability
	if parent := f.lastHit[unitKey{e.SupportID, 0, e.TargetID, e.TargetInstance}]; parent != nil {
		schoolOf = parent.Ability
		name = hitPrefix(parent) + "_DAMAGE"
		if isMelee(parent.Ability) {
			name += "_LANDED"
		}
	}
	return fmt.Sprintf("%s_SUPPORT,%s,%s,%s,%s,%s,%s", name, f.unit(e.SupportID, e.SupportInstance, 0), f.target(e),
		f.spell(e.Ability), f.advanced(e), f.damage(e, schoolOf), f.guid(e.SourceID, e.SourceInstance))
}

func (f *fightWriter) heal(e *event) string {
	total := healTotal(e)
	suffix := fmt.Sprintf("%s,%s,%s,%s,%s", num(total-e.Absorbed), num(total), num(e.Overheal), num(e.Absorbed), flag(e.HitType == hitCrit))
	if e.SupportID == 0 {
		f.lastHeal[unitKey{e.SourceID, 0, e.TargetID, e.TargetInstance}] = e
		return healName(e) + "," + f.spellPrefix(e) + "," + f.advanced(e) + "," + suffix
	}
	name := "SPELL_HEAL"
	if parent := f.lastHeal[unitKey{e.SupportID, 0, e.TargetID, e.TargetInstance}]; parent != nil {
		name = healName(parent)
	}
	return fmt.Sprintf("%s_SUPPORT,%s,%s,%s,%s,%s,%s", name, f.unit(e.SupportID, e.SupportInstance, 0), f.target(e),
		f.spell(e.Ability), f.advanced(e), suffix, f.guid(e.SourceID, e.SourceInstance))
}

func healName(e *event) string {
	if e.Tick {
		return "SPELL_PERIODIC_HEAL"
	}
	return "SPELL_HEAL"
}

func (f *fightWriter) absorbed(e *event) string {
	hit := f.near(e, func(o *event) bool {
		return o.Type == "damage" && o.SupportID == 0 && o.TargetID == e.TargetID && o.TargetInstance == e.TargetInstance &&
			o.SourceID == e.AttackerID && o.Ability == e.ExtraAbility
	})
	spell := ""
	if e.ExtraAbility != 0 && !isMelee(e.ExtraAbility) {
		spell = "," + f.spell(e.ExtraAbility)
	}
	total, crit := e.Amount, false
	if hit != nil {
		crit = hit.HitType == hitCrit
	}
	name, shielder, suffix := "SPELL_ABSORBED", f.source(e), ""
	if e.SupportID != 0 {
		name, shielder, suffix = "SPELL_ABSORBED_SUPPORT", f.unit(e.SupportID, e.SupportInstance, 0), ","+f.guid(e.SourceID, e.SourceInstance)
	} else if hit != nil {
		total = deref(hit.Unmitigated)
	}
	return fmt.Sprintf("%s,%s,%s%s,%s,%s,%s,%s,%s%s", name, f.unit(e.AttackerID, e.AttackerInstance, e.AttackerMarker), f.target(e),
		spell, shielder, f.spell(e.Ability), num(e.Amount), num(total), flag(crit), suffix)
}
