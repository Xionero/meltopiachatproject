package main

import (
	"encoding/json"
	"fmt"
	"net/http"
)

func isUnlocked(u *User, itemID string, item ItemDef) bool {
	if item.Price <= 0 {
		return true
	}
	for _, id := range u.Unlocked {
		if id == itemID {
			return true
		}
	}
	return false
}

func isWeaponUnlocked(u *User, weaponID string, w WeaponDef) bool {
	if w.Price <= 0 {
		return true
	}
	for _, id := range u.UnlockedWeapons {
		if id == weaponID {
			return true
		}
	}
	return false
}

func isSkillUnlocked(u *User, skillID string, sk Skill) bool {
	if sk.Price <= 0 {
		return true
	}
	for _, id := range u.UnlockedSkills {
		if id == skillID {
			return true
		}
	}
	return false
}

func tryPay(u *User, price int, currency string) (bool, string) {
	if currency == "gold" {
		if u.Gold < price {
			return false, fmt.Sprintf("เงิน Gold ไม่พอ (ต้องการ %d Gold, มี %d)", price, u.Gold)
		}
		u.Gold -= price
		return true, ""
	}
	if u.Cash < price {
		return false, fmt.Sprintf("เงิน Cash ไม่พอ (ต้องการ %d Cash, มี %d)", price, u.Cash)
	}
	u.Cash -= price
	return true, ""
}

func handleUnlock(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req struct {
		Token  string `json:"token"`
		ItemID string `json:"item_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "รูปแบบข้อมูลไม่ถูกต้อง"})
		return
	}
	key, ok := lookupToken(req.Token)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "เซสชันหมดอายุ กรุณาล็อกอินใหม่"})
		return
	}
	if rejectInRun(w, key) {
		return
	}
	item, exists := GetItem(req.ItemID)
	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "ไม่พบไอเทมนี้"})
		return
	}

	usersMu.Lock()
	defer usersMu.Unlock()
	u, uOk := users[key]
	if !uOk {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "ไม่พบบัญชี"})
		return
	}
	if isUnlocked(u, item.ID, item) {
		writeJSON(w, http.StatusOK, map[string]interface{}{"gold": u.Gold, "cash": u.Cash, "unlocked": u.Unlocked, "equipped": u.Equipped, "item": item, "already": true})
		return
	}
	if paid, errMsg := tryPay(u, item.Price, item.Currency); !paid {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": errMsg})
		return
	}
	u.Unlocked = append(u.Unlocked, item.ID)
	writeJSON(w, http.StatusOK, map[string]interface{}{"gold": u.Gold, "cash": u.Cash, "unlocked": u.Unlocked, "equipped": u.Equipped, "item": item})
}

func handleUnlockWeapon(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req struct {
		Token    string `json:"token"`
		WeaponID string `json:"weapon_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "รูปแบบข้อมูลไม่ถูกต้อง"})
		return
	}
	key, ok := lookupToken(req.Token)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "เซสชันหมดอายุ กรุณาล็อกอินใหม่"})
		return
	}
	if rejectInRun(w, key) {
		return
	}
	wp, exists := GetWeapon(req.WeaponID)
	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "ไม่พบอาวุธนี้"})
		return
	}

	usersMu.Lock()
	defer usersMu.Unlock()
	u, uOk := users[key]
	if !uOk {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "ไม่พบบัญชี"})
		return
	}
	if isWeaponUnlocked(u, wp.ID, wp) {
		writeJSON(w, http.StatusOK, map[string]interface{}{"gold": u.Gold, "cash": u.Cash, "unlocked_weapons": u.UnlockedWeapons, "weapon": wp, "already": true})
		return
	}
	if paid, errMsg := tryPay(u, wp.Price, wp.Currency); !paid {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": errMsg})
		return
	}
	u.UnlockedWeapons = append(u.UnlockedWeapons, wp.ID)
	writeJSON(w, http.StatusOK, map[string]interface{}{"gold": u.Gold, "cash": u.Cash, "unlocked_weapons": u.UnlockedWeapons, "weapon": wp})
}

func handleUnlockSkill(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req struct {
		Token   string `json:"token"`
		SkillID string `json:"skill_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "รูปแบบข้อมูลไม่ถูกต้อง"})
		return
	}
	key, ok := lookupToken(req.Token)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "เซสชันหมดอายุ กรุณาล็อกอินใหม่"})
		return
	}
	if rejectInRun(w, key) {
		return
	}
	sk, exists := GetSkill(req.SkillID)
	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "ไม่พบสกิลนี้"})
		return
	}

	usersMu.Lock()
	defer usersMu.Unlock()
	u, uOk := users[key]
	if !uOk {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "ไม่พบบัญชี"})
		return
	}
	if isSkillUnlocked(u, sk.ID, sk) {
		writeJSON(w, http.StatusOK, map[string]interface{}{"gold": u.Gold, "cash": u.Cash, "unlocked_skills": u.UnlockedSkills, "equipped_skills": u.EquippedSkills, "skill": sk, "already": true})
		return
	}
	if paid, errMsg := tryPay(u, sk.Price, sk.Currency); !paid {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": errMsg})
		return
	}
	u.UnlockedSkills = append(u.UnlockedSkills, sk.ID)
	writeJSON(w, http.StatusOK, map[string]interface{}{"gold": u.Gold, "cash": u.Cash, "unlocked_skills": u.UnlockedSkills, "equipped_skills": u.EquippedSkills, "skill": sk})
}