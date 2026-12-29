package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

func isValidEyeStyle(style string) bool {
	switch style {
	case "", "normal", "teary", "excited", "joyful", "calm", "eyepatch", "serene", "smug", "starry", "crimson", "bored", "deadpan":
		return true
	}
	return false
}

func isValidHairColor(c string) bool {
	if c == "" {
		return true
	}
	if len(c) != 7 || c[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		ch := c[i]
		isHex := (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

const runLockMsg = "อยู่ในดัน เปลี่ยนของไม่ได้ ต้องออกจากดันก่อน"

// ผู้เล่นกำลังอยู่ในดันเจียนหรือ Survivor อยู่หรือไม่
func inRun(key string) bool {
	clientsMu.RLock()
	defer clientsMu.RUnlock()
	c := clients[key]
	return c != nil && isDungeon(c.state.MapID)
}

func rejectInRun(w http.ResponseWriter, key string) bool {
	if !inRun(key) {
		return false
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": runLockMsg})
	return true
}

func handleEquip(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req struct {
		Token  string `json:"token"`
		Slot   string `json:"slot"`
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
	if req.Slot != "hair" && req.Slot != "hair_color" && req.Slot != "clothes" && req.Slot != "weapon" && req.Slot != "eye_style" && req.Slot != "eye_color" && req.Slot != "skin_color" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "slot ไม่ถูกต้อง"})
		return
	}

	usersMu.Lock()
	u, uOk := users[key]
	if !uOk {
		usersMu.Unlock()
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "ไม่พบบัญชี"})
		return
	}

	switch req.Slot {
	case "hair_color":
		color := strings.ToLower(strings.TrimSpace(req.ItemID))
		if !isValidHairColor(color) {
			usersMu.Unlock()
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "รูปแบบสีผมไม่ถูกต้อง"})
			return
		}
		u.Equipped.HairColor = color
	case "eye_style":
		style := strings.ToLower(strings.TrimSpace(req.ItemID))
		if !isValidEyeStyle(style) {
			usersMu.Unlock()
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "รูปแบบตาไม่ถูกต้อง"})
			return
		}
		if style == "" {
			style = "normal"
		}
		u.Equipped.EyeStyle = style
	case "eye_color":
		color := strings.ToLower(strings.TrimSpace(req.ItemID))
		if !isValidHairColor(color) {
			usersMu.Unlock()
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "รูปแบบสีตาไม่ถูกต้อง"})
			return
		}
		u.Equipped.EyeColor = color
	case "skin_color":
		color := strings.ToLower(strings.TrimSpace(req.ItemID))
		if !isValidHairColor(color) {
			usersMu.Unlock()
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "รูปแบบสีผิวไม่ถูกต้อง"})
			return
		}
		u.Equipped.SkinColor = color
	case "weapon":
		if req.ItemID != "" {
			wp, exists := GetWeapon(req.ItemID)
			if !exists {
				usersMu.Unlock()
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ไม่พบอาวุธนี้"})
				return
			}
			if !isWeaponUnlocked(u, wp.ID, wp) {
				usersMu.Unlock()
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "ยังไม่ได้ปลดล็อกอาวุธนี้"})
				return
			}
		}
		u.Equipped.Weapon = req.ItemID
	default:
		if req.ItemID != "" {
			item, exists := GetItem(req.ItemID)
			if !exists || item.Slot != req.Slot {
				usersMu.Unlock()
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ไอเทมไม่ตรงช่องสวมใส่"})
				return
			}
			if !isUnlocked(u, item.ID, item) {
				usersMu.Unlock()
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "ยังไม่ได้ปลดล็อกไอเทมนี้"})
				return
			}
		}
		if req.Slot == "hair" {
			u.Equipped.Hair = req.ItemID
		} else {
			u.Equipped.Clothes = req.ItemID
		}
	}

	eqCopy := u.Equipped
	eff := ComputeEffectiveStats(u)
	handleCopy := u.Handle
	usersMu.Unlock()

	clientsMu.Lock()
	if c, online := clients[key]; online {
		c.state.Equipped = eqCopy
	}
	clientsMu.Unlock()
	broadcast(WSMessage{Type: "equip", Handle: handleCopy, Equipped: &eqCopy}, key)

	writeJSON(w, http.StatusOK, map[string]interface{}{"equipped": eqCopy, "effective_stats": eff, "total_atk": eff.ATK})
}

func handleEquipSkills(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req struct {
		Token string   `json:"token"`
		Slots []string `json:"slots"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Slots) != 3 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "รูปแบบช่องสกิลไม่ถูกต้อง"})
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

	usersMu.Lock()
	defer usersMu.Unlock()
	u, uOk := users[key]
	if !uOk {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "ไม่พบบัญชี"})
		return
	}

	defSlots := DefaultEquippedSkills()
	newSlots := []string{defSlots[0], req.Slots[1], req.Slots[2]}
	for i := 1; i < 3; i++ {
		sid := newSlots[i]
		if sid == "" {
			continue
		}
		sk, exists := GetSkill(sid)
		if !exists {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ไม่พบสกิลที่เลือก"})
			return
		}
		if !isSkillUnlocked(u, sk.ID, sk) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "ยังไม่ได้ปลดล็อกสกิลนี้"})
			return
		}
	}
	if newSlots[1] != "" && newSlots[1] == newSlots[2] {
		newSlots[2] = ""
	}
	u.EquippedSkills = newSlots
	writeJSON(w, http.StatusOK, map[string]interface{}{"equipped_skills": u.EquippedSkills})
}