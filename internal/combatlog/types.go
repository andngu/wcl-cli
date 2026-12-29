// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

// Package combatlog rebuilds World of Warcraft combat log text from Warcraft
// Logs v2 report events. It does no I/O beyond the io.Writer it is given.
package combatlog

import "encoding/json"

// Report is the report-wide data the converter needs to resolve the numeric
// IDs in events. JSON tags follow the WCL v2 schema.
type Report struct {
	StartTime int64 `json:"startTime"`
	Region    struct {
		ID          int    `json:"id"`
		CompactName string `json:"compactName"`
	} `json:"region"`
	Fights     []Fight `json:"fights"`
	MasterData struct {
		Actors    []Actor   `json:"actors"`
		Abilities []Ability `json:"abilities"`
	} `json:"masterData"`
}

type Fight struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	EncounterID int    `json:"encounterID"`
	Difficulty  int    `json:"difficulty"`
	Kill        bool   `json:"kill"`
	StartTime   int64  `json:"startTime"`
	EndTime     int64  `json:"endTime"`
	GameZone    *struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"gameZone"`
	KeystoneLevel int        `json:"keystoneLevel"`
	KeystoneTime  int64      `json:"keystoneTime"`
	EnemyNPCs     []FightNPC `json:"enemyNPCs"`
	EnemyPets     []FightNPC `json:"enemyPets"`
}

type FightNPC struct {
	ID int `json:"id"`
}

type Actor struct {
	ID       int    `json:"id"`
	GameID   int64  `json:"gameID"`
	Name     string `json:"name"`
	Server   string `json:"server"`
	Type     string `json:"type"`
	PetOwner int    `json:"petOwner"`
}

type Ability struct {
	GameID int64  `json:"gameID"`
	Name   string `json:"name"`
	Type   string `json:"type"` // school bitmask, as a decimal string
}

type resource struct {
	Amount float64 `json:"amount"`
	Max    float64 `json:"max"`
	Type   int     `json:"type"`
	Cost   float64 `json:"cost"`
}

// event is one entry of report.events(dataType: All, includeResources: true).
// The API sends a different subset of fields per type; pointers mark the ones
// whose absence carries meaning.
type event struct {
	Timestamp      int64  `json:"timestamp"`
	Type           string `json:"type"`
	SourceID       int    `json:"sourceID"`
	SourceInstance int    `json:"sourceInstance"`
	SourceMarker   int    `json:"sourceMarker"`
	TargetID       int    `json:"targetID"`
	TargetInstance int    `json:"targetInstance"`
	TargetMarker   int    `json:"targetMarker"`
	Ability        int64  `json:"abilityGameID"`
	ExtraAbility   int64  `json:"extraAbilityGameID"`
	StaggerAbility int64  `json:"abilityID"` // staggerprevented only

	HitType     int      `json:"hitType"`
	Amount      float64  `json:"amount"`
	Unmitigated *float64 `json:"unmitigatedAmount"`
	Overkill    float64  `json:"overkill"`
	Overheal    float64  `json:"overheal"`
	Absorbed    float64  `json:"absorbed"`
	Blocked     float64  `json:"blocked"`
	Resisted    float64  `json:"resisted"`
	Tick        bool     `json:"tick"`
	Melee       bool     `json:"melee"`
	AoE         bool     `json:"isAoE"`
	Buff        bool     `json:"isBuff"`
	Stack       int      `json:"stack"`

	SupportID        int `json:"supportID"`
	SupportInstance  int `json:"supportInstance"`
	AttackerID       int `json:"attackerID"`
	AttackerInstance int `json:"attackerInstance"`
	AttackerMarker   int `json:"attackerMarker"`
	HealerID         int `json:"healerID"`

	ResourceActor  int        `json:"resourceActor"` // 1 = source, 2 = target
	ClassResources []resource `json:"classResources"`
	HitPoints      *float64   `json:"hitPoints"`
	MaxHitPoints   float64    `json:"maxHitPoints"`
	AttackPower    float64    `json:"attackPower"`
	SpellPower     float64    `json:"spellPower"`
	Armor          float64    `json:"armor"`
	Versatility    float64    `json:"versatility"`
	Avoidance      float64    `json:"avoidance"`
	Absorb         *float64   `json:"absorb"`
	X              float64    `json:"x"`
	Y              float64    `json:"y"`
	Facing         float64    `json:"facing"`
	MapID          int        `json:"mapID"`
	ItemLevel      float64    `json:"itemLevel"`

	ResourceChange     float64 `json:"resourceChange"`
	ResourceChangeType int     `json:"resourceChangeType"`
	Waste              float64 `json:"waste"`
	MaxResourceAmount  float64 `json:"maxResourceAmount"`

	Feign            bool `json:"feign"`
	EmpowermentLevel int  `json:"empowermentLevel"`
	ExtraAttacks     int  `json:"extraAttacks"`
	Icon             int  `json:"icon"` // worldmarker* only, 1-8

	EncounterID int    `json:"encounterID"`
	Name        string `json:"name"`
	Difficulty  int    `json:"difficulty"`
	Size        int    `json:"size"`
	Kill        bool   `json:"kill"`
	Level       int    `json:"level"`
	Affixes     []int  `json:"affixes"`

	info *combatantInfo
}

type combatantInfo struct {
	Faction         int     `json:"faction"`
	Strength        float64 `json:"strength"`
	Agility         float64 `json:"agility"`
	Stamina         float64 `json:"stamina"`
	Intellect       float64 `json:"intellect"`
	Dodge           float64 `json:"dodge"`
	Parry           float64 `json:"parry"`
	Block           float64 `json:"block"`
	CritMelee       float64 `json:"critMelee"`
	CritRanged      float64 `json:"critRanged"`
	CritSpell       float64 `json:"critSpell"`
	Speed           float64 `json:"speed"`
	Leech           float64 `json:"leech"`
	HasteMelee      float64 `json:"hasteMelee"`
	HasteRanged     float64 `json:"hasteRanged"`
	HasteSpell      float64 `json:"hasteSpell"`
	Avoidance       float64 `json:"avoidance"`
	Mastery         float64 `json:"mastery"`
	VersDamage      float64 `json:"versatilityDamageDone"`
	VersHealing     float64 `json:"versatilityHealingDone"`
	VersDamageTaken float64 `json:"versatilityDamageReduction"`
	Armor           float64 `json:"armor"`
	SpecID          int     `json:"specID"`
	Talents         []struct {
		ID   int `json:"id"`
		Rank int `json:"rank"`
		Node int `json:"nodeID"`
	} `json:"talentTree"`
	PvPTalents []struct {
		ID int `json:"id"`
	} `json:"pvpTalents"`
	Gear []struct {
		ID               int   `json:"id"`
		ItemLevel        int   `json:"itemLevel"`
		PermanentEnchant int   `json:"permanentEnchant"`
		TemporaryEnchant int   `json:"temporaryEnchant"`
		OnUseEnchant     int   `json:"onUseEnchant"`
		BonusIDs         []int `json:"bonusIDs"`
		Gems             []struct {
			ID        int `json:"id"`
			ItemLevel int `json:"itemLevel"`
		} `json:"gems"`
	} `json:"gear"`
	Auras []struct {
		Source  int `json:"source"`
		Ability int `json:"ability"`
		Stacks  int `json:"stacks"`
	} `json:"auras"`
}

func decodeEvents(raw []json.RawMessage) ([]event, error) {
	events := make([]event, len(raw))
	for i, r := range raw {
		if err := json.Unmarshal(r, &events[i]); err != nil {
			return nil, err
		}
		if events[i].Type == "combatantinfo" {
			events[i].info = new(combatantInfo)
			if err := json.Unmarshal(r, events[i].info); err != nil {
				return nil, err
			}
		}
	}
	return events, nil
}
