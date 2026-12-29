package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"
)

const renameCooldown = 24 * time.Hour // ผู้เล่นเปลี่ยนเองได้วันละครั้ง

// ย้ายข้อมูลไปชื่อใหม่ (pin ว่าง = GM สั่ง ไม่ติดคูลดาวน์)
func renameUser(oldKey, name, pin string) (kicked bool, status int, msg string) {
	newKey := strings.ToLower(name)
	if !handleRegex.MatchString(name) {
		return false, http.StatusBadRequest, "ชื่อต้องขึ้นต้นด้วย @ ตามด้วย a-z 0-9 . _ - จำนวน 3-30 ตัว"
	}
	if oldKey == gmHandle || newKey == gmHandle {
		return false, http.StatusBadRequest, "ใช้ชื่อหรือแก้ชื่อไอดี GM ไม่ได้"
	}
	gameMu.Lock()
	defer gameMu.Unlock()
	clientsMu.RLock()
	c := clients[oldKey]
	clientsMu.RUnlock()
	if c != nil && !c.noSave {
		savePosition(c.state) // เก็บตำแหน่งล่าสุดก่อนย้ายชื่อ
	}
	usersMu.Lock()
	defer usersMu.Unlock()
	u := users[oldKey]
	if u == nil {
		return false, http.StatusNotFound, "ไม่พบผู้เล่น"
	}
	if newKey != oldKey && users[newKey] != nil {
		return false, http.StatusConflict, "ชื่อนี้มีคนใช้แล้ว"
	}
	if pin != "" {
		if u.Pin != pin {
			return false, http.StatusUnauthorized, "PIN ไม่ถูกต้อง"
		}
		if t, err := time.Parse(time.RFC3339, u.RenamedAt); err == nil && time.Since(t) < renameCooldown {
			return false, http.StatusTooManyRequests, "เปลี่ยนชื่อได้วันละ 1 ครั้ง"
		}
		u.RenamedAt = time.Now().Format(time.RFC3339)
	}
	if c != nil {
		payRun(c, u) // จ่ายรางวัลดันที่ค้างก่อนย้ายชื่อ
	}
	kicked = gmKick(oldKey)
	log.Printf("เปลี่ยนชื่อ %s เป็น %s", u.Handle, name)
	u.Handle = name
	delete(users, oldKey)
	users[newKey] = u
	go syncSheets()
	return kicked, http.StatusOK, ""
}

func handleRename(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token     string `json:"token"`
		NewHandle string `json:"new_handle"`
		Pin       string `json:"pin"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "คำขอไม่ถูกต้อง"})
		return
	}
	key, ok := lookupToken(req.Token)
	if !ok || !pinRegex.MatchString(req.Pin) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "PIN ไม่ถูกต้อง หรือต้องล็อกอินใหม่"})
		return
	}
	name := strings.TrimSpace(req.NewHandle)
	if _, status, msg := renameUser(key, name, req.Pin); status != http.StatusOK {
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"handle": name})
}
