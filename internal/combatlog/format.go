// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

package combatlog

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const (
	noGUID = "0000000000000000"
	noUnit = noGUID + ",nil,0x80000000,0x80000000"

	meleeAbility = 1

	// Unit flags. The real log also encodes the recording player's party, raid
	// and target, which WCL does not keep; every player is written as a raid
	// member.
	flagsPlayer   = "0x514"
	flagsPet      = "0x1114"
	flagsGuardian = "0x2114"
	flagsEnemy    = "0xa48"
	flagsNeutral  = "0xa28"
	flagsFriendly = "0xa18"
	flagsObject   = "0x4228"
)

// WCL suffixes imps with the spell that summoned them; the game does not.
var impSuffix = regexp.MustCompile(`^(Wild Imp) \(.*\)$`)

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func flag(b bool) string {
	if b {
		return "1"
	}
	return "nil"
}

func deref(f *float64) float64 {
	if f == nil {
		return 0
	}
	return *f
}

func joinInts(v []int) string {
	s := make([]string, len(v))
	for i, n := range v {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ",")
}

// permanentPet reports whether a is a hunter/warlock-style pet, whose gameID
// is the low part of its GUID, rather than a guardian, whose gameID is its NPC
// ID.
func permanentPet(a Actor) bool { return a.Type == "Pet" && a.GameID > 1_000_000 }

func (f *fightWriter) guid(id, instance int) string {
	a, ok := f.actors[id]
	if id <= 0 || !ok {
		return noGUID
	}
	switch {
	case a.Type == "Player":
		realm, known := f.realms[a.Server]
		if !known {
			f.unknownRealms[a.Server] = true
		}
		return fmt.Sprintf("Player-%d-%08X", realm, a.GameID)
	case permanentPet(a):
		return fmt.Sprintf("Pet-0-0-%d-0-0-%010X", f.zoneID, a.GameID)
	default:
		// The fight ID sits in the instance slot because WCL numbers NPC
		// instances per fight.
		return fmt.Sprintf("Creature-0-%d-%d-0-%d-%010X", f.fight.ID, f.zoneID, a.GameID, id*4096+instance)
	}
}

func (f *fightWriter) flags(id int) string {
	a := f.actors[id]
	switch {
	case a.Type == "Player":
		return flagsPlayer
	case f.enemies[id]:
		return flagsEnemy
	case permanentPet(a):
		return flagsPet
	case a.Type == "Pet":
		return flagsGuardian
	default:
		return flagsFriendly
	}
}

func (f *fightWriter) unitWithFlags(id, instance, marker int, flags string) string {
	a, ok := f.actors[id]
	if id <= 0 || !ok {
		return noUnit
	}
	name := impSuffix.ReplaceAllString(a.Name, "$1")
	if a.Type == "Player" {
		name = a.Name + "-" + a.Server + "-" + f.region
	}
	raidMarker := uint32(0x80000000)
	if marker > 0 {
		raidMarker |= 1 << (marker - 1)
	}
	return fmt.Sprintf(`%s,"%s",%s,0x%x`, f.guid(id, instance), name, flags, raidMarker)
}

func (f *fightWriter) unit(id, instance, marker int) string {
	return f.unitWithFlags(id, instance, marker, f.flags(id))
}

func (f *fightWriter) source(e *event) string {
	return f.unit(e.SourceID, e.SourceInstance, e.SourceMarker)
}

func (f *fightWriter) target(e *event) string {
	return f.unit(e.TargetID, e.TargetInstance, e.TargetMarker)
}

func (c *Converter) school(id int64) int {
	switch {
	case id == meleeAbility:
		return 1
	case id < 0: // melee swing of that school
		return int(-id)
	}
	if n, err := strconv.Atoi(c.abilities[id].Type); err == nil {
		return n
	}
	return 1
}

func (c *Converter) spell(id int64) string {
	name := c.abilities[id].Name
	if name == "" {
		name = "Unknown"
	}
	return fmt.Sprintf(`%d,"%s",0x%x`, id, name, c.school(id))
}

// spellPrefix is the source, target and spell fields most events share.
func (f *fightWriter) spellPrefix(e *event) string {
	return f.source(e) + "," + f.target(e) + "," + f.spell(e.Ability)
}

// advanced renders the 19 advanced-logging fields.
func (f *fightWriter) advanced(e *event) string {
	if e.HitPoints == nil {
		return noGUID + "," + noGUID + ",0,0,0,0,0,0,0,0,-1,0,0,0,0.00,0.00,0,0.0000,0"
	}
	id, instance := e.TargetID, e.TargetInstance
	if e.ResourceActor == 1 {
		id, instance = e.SourceID, e.SourceInstance
	}
	owner := noGUID
	if o := f.actors[id].PetOwner; o > 0 {
		owner = f.guid(o, 0)
	}
	resources := e.ClassResources
	if len(resources) == 0 {
		resources = []resource{{Type: -1}}
	}
	join := func(get func(resource) float64) string {
		s := make([]string, len(resources))
		for i, r := range resources {
			s[i] = num(get(r))
		}
		return strings.Join(s, "|")
	}
	// WCL stores centiyards and centiradians with the axes turned by a quarter
	// turn, and floors the facing; add half a unit back to centre the error.
	facing := math.Mod(-(e.Facing+0.5)/100-math.Pi/2, 2*math.Pi)
	if facing < 0 {
		facing += 2 * math.Pi
	}
	return strings.Join([]string{
		f.guid(id, instance), owner,
		num(*e.HitPoints), num(e.MaxHitPoints), num(e.AttackPower), num(e.SpellPower),
		num(e.Armor), num(e.Versatility), num(e.Avoidance), num(deref(e.Absorb)),
		join(func(r resource) float64 { return float64(r.Type) }),
		join(func(r resource) float64 { return r.Amount }),
		join(func(r resource) float64 { return r.Max }),
		join(func(r resource) float64 { return r.Cost }),
		fmt.Sprintf("%.2f,%.2f,%d,%.4f", e.Y/100, 0-e.X/100, e.MapID, facing),
		num(e.ItemLevel),
	}, ",")
}

// damage renders the damage suffix. WCL reports the amount without overkill.
func (c *Converter) damage(e *event, schoolOf int64) string {
	overkill := "-1"
	if e.Overkill > 0 {
		overkill = num(e.Overkill)
	}
	return fmt.Sprintf("%s,%s,%s,%d,%s,%s,%s,%s,nil,nil",
		num(e.Amount+e.Overkill), num(deref(e.Unmitigated)), overkill, c.school(schoolOf),
		num(e.Resisted), num(e.Blocked), num(e.Absorbed), flag(e.HitType == hitCrit))
}

func healTotal(e *event) float64 { return e.Amount + e.Overheal + e.Absorbed }

func (f *fightWriter) combatant(e *event) string {
	i := e.info
	stats := []float64{
		float64(i.Faction), i.Strength, i.Agility, i.Stamina, i.Intellect,
		i.Dodge, 0, i.Parry, i.Block, i.CritMelee, i.CritRanged, i.CritSpell,
		i.Speed, i.Leech, i.HasteMelee, i.HasteRanged, i.HasteSpell, i.Avoidance,
		i.Mastery, i.VersDamage, i.VersHealing, i.VersDamageTaken, i.Armor, float64(i.SpecID),
	}
	var statList, talents, pvp, gear, auras []string
	for _, s := range stats {
		statList = append(statList, num(s))
	}
	for _, t := range i.Talents {
		talents = append(talents, fmt.Sprintf("(%d,%d,%d)", t.Node, t.ID, t.Rank))
	}
	for _, t := range i.PvPTalents {
		pvp = append(pvp, strconv.Itoa(t.ID))
	}
	for _, g := range i.Gear {
		enchants := ""
		if g.PermanentEnchant != 0 || g.TemporaryEnchant != 0 || g.OnUseEnchant != 0 {
			enchants = joinInts([]int{g.PermanentEnchant, g.TemporaryEnchant, g.OnUseEnchant})
		}
		var gems []int
		for _, gem := range g.Gems {
			gems = append(gems, gem.ID, gem.ItemLevel)
		}
		gear = append(gear, fmt.Sprintf("(%d,%d,(%s),(%s),(%s))", g.ID, g.ItemLevel, enchants, joinInts(g.BonusIDs), joinInts(gems)))
	}
	for _, a := range i.Auras {
		auras = append(auras, fmt.Sprintf("%s,%d,%d", f.guid(a.Source, 0), a.Ability, max(a.Stacks, 1)))
	}
	// Trailing fields: honor level, season, rating, tier. WCL keeps none of them.
	return fmt.Sprintf("COMBATANT_INFO,%s,%s,[%s],(%s),[%s],[%s],0,0,0,0",
		f.guid(e.SourceID, 0), strings.Join(statList, ","), strings.Join(talents, ","),
		strings.Join(pvp, ","), strings.Join(gear, ","), strings.Join(auras, ","))
}
