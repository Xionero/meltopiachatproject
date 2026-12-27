package main

import (
	"math"
	"sync"
)

var (
	usersMu sync.RWMutex
	users   = make(map[string]*User)
)

type Stats struct {
	ATK   int `json:"atk"`
	Magic int `json:"magic"`
	DEF   int `json:"def"`
	MDEF  int `json:"mdef"`
	Speed int `json:"speed"`
	Cast  int `json:"cast"`
}

type Equipped struct {
	Hair      string `json:"hair"`
	HairColor string `json:"hair_color"`
	Clothes   string `json:"clothes"`
	Weapon    string `json:"weapon"`
	EyeStyle  string `json:"eye_style"`
	EyeColor  string `json:"eye_color"`
	SkinColor string `json:"skin_color"`
	Pet       string `json:"pet"`
}

func defaultStats() Stats {
	return Stats{ATK: 10, Magic: 10, DEF: 5, MDEF: 5, Speed: 100, Cast: 100}
}

const starterCash = 300

type User struct {
	Handle          string   `json:"handle"`
	Pin             string   `json:"pin"`
	Level           int      `json:"level"`
	Exp             int      `json:"exp"`
	WeaponATK       int      `json:"weapon_atk"`
	Stats           Stats    `json:"stats"`
	Gold            int      `json:"gold"`
	Cash            int      `json:"cash"`
	Unlocked        []string `json:"unlocked"`
	Equipped        Equipped `json:"equipped"`
	UnlockedWeapons []string `json:"unlocked_weapons"`
	UnlockedSkills  []string `json:"unlocked_skills"`
	EquippedSkills  []string `json:"equipped_skills"`
	Pets            []string `json:"pets"`
	MapID           string   `json:"map_id"`
	X               float64  `json:"x"`
	Y               float64  `json:"y"`
	Dir             string   `json:"dir"`
	CreatedAt       string   `json:"created_at"`
	RenamedAt       string   `json:"renamed_at,omitempty"`
}

func ComputeEffectiveStats(u *User) Stats {
	eff := u.Stats
	lv := u.Level
	if lv < 1 {
		lv = 1
	}
	eff.ATK += (lv - 1) * 2
	eff.Magic += (lv - 1) * 2
	if u.Equipped.Weapon != "" {
		if w, ok := GetWeapon(u.Equipped.Weapon); ok {
			eff.ATK += w.ATK
			eff.Magic += w.Magic
			eff.Cast += w.Cast
			eff.Speed += w.Speed
		}
	} else {
		eff.ATK += u.WeaponATK
	}
	pet := findPet(u.Equipped.Pet)
	eff.ATK += (eff.ATK*pet.Atk + 50) / 100
	eff.Magic += (eff.Magic*pet.Atk + 50) / 100
	return eff
}

func ensureDefaults(u *User) bool {
	changed := false
	// ชุดที่ถูกลบไปแล้ว -> ล้างค่า แล้วให้ด้านล่างใส่ชุดเริ่มต้นแทน
	if u.Equipped.Clothes != "" {
		if _, ok := GetItem(u.Equipped.Clothes); !ok {
			u.Equipped.Clothes, changed = "", true
		}
	}
	if u.Gold < 0 {
		u.Gold = 0
		changed = true
	}
	// ทรงที่ถูกลบไปแล้ว -> ล้างค่า แล้วให้ด้านล่างใส่ทรงเริ่มต้นแทน
	if u.Equipped.Hair != "" {
		if _, ok := GetItem(u.Equipped.Hair); !ok {
			u.Equipped.Hair, changed = "", true
		}
	}
	if u.X != math.Round(u.X) || u.Y != math.Round(u.Y) {
		u.X, u.Y = math.Round(u.X), math.Round(u.Y)
		changed = true
	}
	if u.Equipped.EyeStyle == "" || !isValidEyeStyle(u.Equipped.EyeStyle) {
		u.Equipped.EyeStyle = "normal"
		changed = true
	}
	if u.Level <= 0 {
		u.Level = 1
		changed = true
	}
	if u.Exp < 0 {
		u.Exp = 0
		changed = true
	}
	if u.MapID == "" || u.MapID == "test_field" {
		u.MapID = DefaultMapID()
		changed = true
	}
	if u.Dir == "" {
		u.Dir = "south"
		changed = true
	}
	oldDefault := Stats{ATK: 10, Magic: 5, DEF: 5, MDEF: 3, Speed: 100, Cast: 100}
	if u.Stats == (Stats{}) || u.Stats == oldDefault {
		u.Stats = defaultStats()
		changed = true
	}
	if u.Unlocked == nil {
		u.Unlocked = DefaultUnlockedIDs()
		if u.Cash == 0 {
			u.Cash = starterCash
		}
		defEq := DefaultEquipped()
		if u.Equipped.Hair == "" {
			u.Equipped.Hair = defEq.Hair
		}
		if u.Equipped.Clothes == "" {
			u.Equipped.Clothes = defEq.Clothes
		}
		changed = true
	}
	if u.UnlockedWeapons == nil {
		u.UnlockedWeapons = DefaultUnlockedWeaponIDs()
		if u.Equipped.Weapon == "" && u.WeaponATK == 5 {
			u.WeaponATK = 0
		}
		changed = true
	}
	if u.UnlockedSkills == nil {
		u.UnlockedSkills = DefaultUnlockedSkillIDs()
		changed = true
	}
	if len(u.EquippedSkills) != 3 {
		u.EquippedSkills = DefaultEquippedSkills()
		changed = true
	}
	return changed
}