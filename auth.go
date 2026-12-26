package main

import (
	"crypto/rand"
	"encoding/json"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var (
	handleRegex = regexp.MustCompile(`^@[a-zA-Z0-9._-]{3,30}$`)
	pinRegex    = regexp.MustCompile(`^[0-9]{4}$`)
)

func generateToken() string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, 32)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		b[i] = chars[n.Int64()]
	}
	return string(b)
}

func lookupToken(token string) (string, bool) {
	if token == "" {
		return "", false
	}
	tokensMu.Lock()
	key, ok := tokens[token]
	tokensMu.Unlock()
	return key, ok
}

func handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req struct {
		Handle     string `json:"handle"`
		Pin        string `json:"pin"`
		PinConfirm string `json:"pin_confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "รูปแบบข้อมูลไม่ถูกต้อง"})
		return
	}
	rawHandle := strings.TrimSpace(req.Handle)
	if !handleRegex.MatchString(rawHandle) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "กรุณาใส่ @handle ที่ขึ้นต้นด้วย @ และยาว 3-30 ตัว"})
		return
	}
	if !pinRegex.MatchString(req.Pin) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "PIN ต้องเป็นตัวเลข 4 หลัก"})
		return
	}
	if req.Pin != req.PinConfirm {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "PIN ทั้งสองครั้งไม่ตรงกัน"})
		return
	}
	key := strings.ToLower(rawHandle)

	usersMu.Lock()
	defer usersMu.Unlock()
	if _, exists := users[key]; exists || key == gmHandle {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Handle นี้ถูกสมัครไปแล้ว"})
		return
	}

	u := &User{
		Handle: rawHandle, Pin: req.Pin, Level: 1, Exp: 0, WeaponATK: 0, Stats: defaultStats(),
		Gold: 0, Cash: starterCash, Unlocked: DefaultUnlockedIDs(), Equipped: DefaultEquipped(),
		UnlockedWeapons: DefaultUnlockedWeaponIDs(), UnlockedSkills: DefaultUnlockedSkillIDs(),
		EquippedSkills: DefaultEquippedSkills(), MapID: DefaultMapID(), X: 1238, Y: 780, Dir: "south",
		CreatedAt: time.Now().Format(time.RFC3339),
	}
	users[key] = u
	writeJSON(w, http.StatusCreated, map[string]interface{}{"handle": u.Handle, "gold": u.Gold, "cash": u.Cash})
}

func handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req struct {
		Handle string `json:"handle"`
		Pin    string `json:"pin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "รูปแบบข้อมูลไม่ถูกต้อง"})
		return
	}

	key := strings.ToLower(strings.TrimSpace(req.Handle))
	pin := strings.TrimSpace(req.Pin)

	usersMu.RLock()
	u, exists := users[key]
	usersMu.RUnlock()
	if !exists || u.Pin != pin {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Handle หรือรหัส 4 หลักไม่ถูกต้อง"})
		return
	}

	clientsMu.RLock()
	_, isOnline := clients[key]
	clientsMu.RUnlock()
	if isOnline {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "บัญชีนี้กำลังออนไลน์อยู่แล้ว"})
		return
	}

	token := generateToken()
	tokensMu.Lock()
	for t, h := range tokens {
		if h == key {
			delete(tokens, t)
		}
	}
	tokens[token] = key
	tokensMu.Unlock()

	eff := ComputeEffectiveStats(u)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"token": token, "handle": u.Handle, "level": u.Level, "exp": u.Exp,
		"max_hp": 100 + (u.Level-1)*20, "weapon_atk": u.WeaponATK, "stats": u.Stats,
		"effective_stats": eff, "total_atk": eff.ATK, "gold": u.Gold, "cash": u.Cash,
		"unlocked": u.Unlocked, "equipped": u.Equipped, "unlocked_weapons": u.UnlockedWeapons,
		"unlocked_skills": u.UnlockedSkills, "equipped_skills": u.EquippedSkills,
		"map_id": u.MapID, "x": u.X, "y": u.Y, "dir": u.Dir,
	})
}

func handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Token != "" {
		tokensMu.Lock()
		delete(tokens, req.Token)
		tokensMu.Unlock()
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}