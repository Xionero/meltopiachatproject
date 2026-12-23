package main

import (
	"encoding/json"
	"math"
	"net/http"
)

// อัปเดตความก้าวหน้าลง RAM ทันทีทุกครั้งที่ผู้เล่นได้ EXP/Cash, เดิน, หรือสลับแมพ!
func handleSyncProgress(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req struct {
		Token string   `json:"token"`
		MapID string   `json:"map_id"`
		X     *float64 `json:"x"`
		Y     *float64 `json:"y"`
		Dir   string   `json:"dir"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "รูปแบบข้อมูลไม่ถูกต้อง"})
		return
	}
	key, ok := lookupToken(req.Token)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "เซสชันหมดอายุ"})
		return
	}

	usersMu.Lock()
	u, uOk := users[key]
	if !uOk {
		usersMu.Unlock()
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "ไม่พบบัญชี"})
		return
	}

	if req.MapID == "town" || req.MapID == "online_field" {
		u.MapID = req.MapID
	}
	if req.X != nil && req.Y != nil && u.MapID == "town" && CanStand(u.MapID, *req.X, *req.Y) {
		u.X, u.Y = math.Round(*req.X), math.Round(*req.Y)
	}
	if req.Dir != "" {
		u.Dir = req.Dir
	}

	eff := ComputeEffectiveStats(u)
	resp := map[string]interface{}{
		"level":           u.Level,
		"exp":             u.Exp,
		"cash":            u.Cash,
		"max_hp":          100 + (u.Level-1)*20,
		"effective_stats": eff,
		"map_id":          u.MapID,
		"x":               u.X,
		"y":               u.Y,
	}
	markUsersDirtyLocked()
	usersMu.Unlock()

	writeJSON(w, http.StatusOK, resp)
}
