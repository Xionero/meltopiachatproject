package main

import (
	"crypto/subtle"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// ไอดี GM ฝังในระบบ (รหัสผ่านอยู่ใน .env เท่านั้น)
const gmHandle = "@gm_admin"


var (
	gmMu      sync.Mutex
	gmToken   string
	gmExpires time.Time
	gmFails   int
	gmLocked  time.Time
)

// เรียกหลังโหลดข้อมูลผู้เล่นแล้ว: สร้างตัวละคร GM และเปิดหน้า /gm
func initGM() {
	if pin := os.Getenv("GM_PIN"); pinRegex.MatchString(pin) {
		usersMu.Lock()
		u := users[gmHandle]
		if u == nil {
			u = &User{Handle: gmHandle, Level: 99, Gold: 999999, Cash: 999999, CreatedAt: time.Now().Format(time.RFC3339)}
			ensureDefaults(u)
			u.X, u.Y = 1238, 780
			users[gmHandle] = u
		}
		u.Pin = pin
		usersMu.Unlock()
	}
	if os.Getenv("GM_PASSWORD") == "" {
		log.Println("ปิดระบบ GM: ยังไม่ได้ตั้ง GM_PASSWORD ใน .env")
		return
	}
	http.HandleFunc("/api/gm/login", gmCORS(handleGMLogin))
	http.HandleFunc("/api/gm/players", gmCORS(gmOnly(handleGMPlayers)))
	http.HandleFunc("/api/gm/options", gmCORS(gmOnly(handleGMOptions)))
	http.HandleFunc("/api/gm/rename", gmCORS(gmOnly(handleGMRename)))
	http.HandleFunc("/api/gm/save", gmCORS(gmOnly(handleGMSave)))
}

func gmError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func handleGMLogin(w http.ResponseWriter, r *http.Request) {
	var req struct{ ID, Password string }
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
		gmError(w, http.StatusBadRequest, "คำขอไม่ถูกต้อง")
		return
	}
	gmMu.Lock()
	defer gmMu.Unlock()
	if time.Now().Before(gmLocked) {
		gmError(w, http.StatusTooManyRequests, "ใส่ผิดหลายครั้ง รอ 1 นาที")
		return
	}
	if req.ID != gmHandle || subtle.ConstantTimeCompare([]byte(req.Password), []byte(os.Getenv("GM_PASSWORD"))) != 1 {
		if gmFails++; gmFails >= 5 {
			gmFails, gmLocked = 0, time.Now().Add(time.Minute)
		}
		gmError(w, http.StatusUnauthorized, "ไอดีหรือรหัสผ่านไม่ถูกต้อง")
		return
	}
	gmFails, gmToken, gmExpires = 0, generateToken(), time.Now().Add(2*time.Hour)
	writeJSON(w, http.StatusOK, map[string]string{"token": gmToken})
}

func gmOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		gmMu.Lock()
		ok := gmToken != "" && time.Now().Before(gmExpires) &&
			subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(gmToken)) == 1
		gmMu.Unlock()
		if !ok {
			gmError(w, http.StatusUnauthorized, "กรุณาเข้าสู่ระบบ GM ใหม่")
			return
		}
		next(w, r)
	}
}

func handleGMPlayers(w http.ResponseWriter, r *http.Request) {
	online := map[string]bool{}
	clientsMu.RLock()
	for k := range clients {
		online[k] = true
	}
	clientsMu.RUnlock()

	type row struct {
		User
		Online bool `json:"online"`
	}
	usersMu.RLock()
	defer usersMu.RUnlock()
	out := []row{}
	for k, u := range users {
		c := *u
		c.Pin = ""
		out = append(out, row{c, online[k]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Handle < out[j].Handle })
	writeJSON(w, http.StatusOK, out)
}

// รับเฉพาะช่องที่แก้ แล้วเขียนลง RAM ทันที
func handleGMSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Handle string          `json:"handle"`
		Patch  json.RawMessage `json:"patch"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&req) != nil {
		gmError(w, http.StatusBadRequest, "คำขอไม่ถูกต้อง")
		return
	}
	key := strings.ToLower(req.Handle)

	gameMu.Lock() // กันการบันทึกตำแหน่งตอนผู้เล่นหลุดมาเขียนทับ
	defer gameMu.Unlock()
	usersMu.Lock()
	defer usersMu.Unlock()
	u := users[key]
	if u == nil {
		gmError(w, http.StatusNotFound, "ไม่พบผู้เล่น")
		return
	}
	clientsMu.RLock()
	c := clients[key]
	clientsMu.RUnlock()
	if c != nil {
		payRun(c, u) // จ่ายรางวัลดันที่ค้างก่อน แล้วค่าที่ GM แก้จึงทับ
	}
	var next User
	raw, _ := json.Marshal(u)
	if json.Unmarshal(raw, &next) != nil || json.Unmarshal(req.Patch, &next) != nil {
		gmError(w, http.StatusBadRequest, "ชนิดข้อมูลไม่ถูกต้อง")
		return
	}
	next.Handle, next.CreatedAt = u.Handle, u.CreatedAt
	s := next.Stats
	for _, n := range []int{next.Exp, next.Gold, next.Cash, s.ATK, s.Magic, s.DEF, s.MDEF, s.Speed, s.Cast} {
		if n < 0 || n > 1_000_000_000 {
			gmError(w, http.StatusBadRequest, "ตัวเลขต้องอยู่ระหว่าง 0 ถึง 1,000,000,000")
			return
		}
	}
	if _, ok := GetMap(next.MapID); !ok || next.Level < 1 || next.Level > 999 || !pinRegex.MatchString(next.Pin) {
		gmError(w, http.StatusBadRequest, "แมพ เลเวล (1-999) หรือ PIN ไม่ถูกต้อง")
		return
	}
	ensureDefaults(&next)
	*u = next

	kicked := gmKick(key) // ให้ล็อกอินใหม่เพื่อรับค่าล่าสุด
	log.Printf("GM แก้ข้อมูล %s: %d ไบต์", u.Handle, len(req.Patch))
	go syncSheets()
	writeJSON(w, http.StatusOK, map[string]bool{"kicked": kicked})
}

// รายการตัวเลือกสำหรับหน้า GM
func handleGMOptions(w http.ResponseWriter, r *http.Request) {
	type mapOpt struct {
		ID   string  `json:"id"`
		Name string  `json:"name"`
		X    float64 `json:"x"`
		Y    float64 `json:"y"`
	}
	list := []mapOpt{}
	mapsMu.RLock()
	defer mapsMu.RUnlock()
	for id, m := range maps {
		list = append(list, mapOpt{id, id, float64(m.SpawnX), float64(m.SpawnY)})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	writeJSON(w, http.StatusOK, map[string]any{"maps": list, "items": GetItems(), "weapons": GetWeapons(), "skills": GetSkills()})
}

// อนุญาตให้เปิด gm.html จากโฮสต์อื่น (ยังต้องมีรหัส/โทเคน GM)
func gmCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next(w, r)
	}
}

// ตัดการเชื่อมต่อให้ล็อกอินใหม่ (ต้องถือ gameMu อยู่)
func gmKick(key string) bool {
	tokensMu.Lock()
	for t, h := range tokens {
		if h == key {
			delete(tokens, t)
		}
	}
	tokensMu.Unlock()
	clientsMu.RLock()
	c := clients[key]
	clientsMu.RUnlock()
	if c == nil {
		return false
	}
	c.noSave = true
	_ = c.conn.Close()
	return true
}

// เปลี่ยน @handle ข้อมูลและ PIN เดิมอยู่ครบ
func handleGMRename(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Handle    string `json:"handle"`
		NewHandle string `json:"new_handle"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
		gmError(w, http.StatusBadRequest, "คำขอไม่ถูกต้อง")
		return
	}
	name := strings.TrimSpace(req.NewHandle)
	kicked, status, msg := renameUser(strings.ToLower(req.Handle), name, "")
	if status != http.StatusOK {
		gmError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"handle": name, "kicked": kicked})
}
