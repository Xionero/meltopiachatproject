package main

import (
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
)

type PlayerState struct {
	Aim      uint8    `json:"aim"` // 0-255 = 0-360 องศา
	PID      uint16   `json:"pid"`
	Handle   string   `json:"handle"`
	MapID    string   `json:"map_id"`
	X        float64  `json:"x"`
	Y        float64  `json:"y"`
	Dir      string   `json:"dir"`
	IsMoving bool     `json:"is_moving"`
	Equipped Equipped `json:"equipped"`
}

type NPCWarpOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Cost int    `json:"cost"`
}

type NPCDef struct {
	ID        string          `json:"id"`
	MapID     string          `json:"-"`
	Name      string          `json:"name"`
	Badge     string          `json:"badge"`
	X         float64         `json:"x"`
	FootY     float64         `json:"footY"`
	Hair      string          `json:"hair"`
	HairColor string          `json:"hair_color"`
	Clothes   string          `json:"clothes"`
	Weapon    string          `json:"weapon"`
	EyeStyle  string          `json:"eye_style"`
	EyeColor  string          `json:"eye_color"`
	Warps     []NPCWarpOption `json:"warps"`
}

type Client struct {
	handle  string
	conn    *websocket.Conn
	writeMu sync.Mutex
	state   PlayerState
	f       *Fighter

	lastChat time.Time
	noSave   bool // GM แก้ข้อมูลแล้ว ห้ามเขียนตำแหน่งเก่าทับ

	sig  string // สถานะดันล่าสุดที่ส่งให้ผู้เล่นคนนี้
	sig2 string // สถานะ Survivor ล่าสุด
}

func (c *Client) sendJSON(v interface{}) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(time.Second))
	return c.conn.WriteJSON(v)
}

type WSMessage struct {
	Type     string        `json:"type"`
	Handle   string        `json:"handle,omitempty"`
	MapID    string        `json:"map_id,omitempty"`
	Player   *PlayerState  `json:"player,omitempty"`
	Players  []PlayerState `json:"players,omitempty"`
	Equipped *Equipped     `json:"equipped,omitempty"`
	Skill    string        `json:"skill,omitempty"`
	Angle    float64       `json:"angle,omitempty"`
	TX       float64       `json:"tx,omitempty"`
	TY       float64       `json:"ty,omitempty"`
	Text     string        `json:"text,omitempty"`
	Pick     int           `json:"pick,omitempty"`
}

const returnTownCooldown = 5 * time.Minute

var (
	tokensMu      sync.Mutex
	tokens        = make(map[string]string)
	clientsMu     sync.RWMutex
	clients       = make(map[string]*Client)
	townCDMu      sync.Mutex
	townCooldowns = make(map[string]time.Time)
	nextPID       uint16 // ใช้ภายใต้ clientsMu
	upgrader      = websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
)

// Server เป็นเจ้าของตำแหน่ง หน้าตา และราคาวาร์ปของ NPC ทั้งหมด
var worldNPCs = []NPCDef{
	{
		ID:        "warp_keeper",
		MapID:     "town",
		Name:      "ไกด์มิลิน",
		Badge:     "วาร์ปไปแมพอื่น",
		X:         442 * 3,
		FootY:     414 * 3,
		Hair:      "ribbon_pony",
		HairColor: "#f5e1a4",
		Clothes:   "outfit_seifuku",
		Weapon:    "",
		EyeStyle:  "starry",
		EyeColor:  "#38bdf8",
		Warps: []NPCWarpOption{
			{ID: "online_field", Name: "ทุ่งหญ้า", Cost: 0},
			{ID: "forest", Name: "ป่า", Cost: 50},
			{ID: "volcano", Name: "ภูเขาไฟ", Cost: 100},
			{ID: "snowfield", Name: "ทุ่งหิมะ", Cost: 120},
			{ID: "glacier", Name: "ยอดเขาน้ำแข็ง", Cost: 200},
			{ID: "floating_market", Name: "ตลาดน้ำ", Cost: 50},
			{ID: "ayutthaya", Name: "กรุงเก่าอยุธยา", Cost: 150},
			{ID: "boss_arena", Name: "ลานบอส", Cost: 100},
		},
	},
}

func npcsOnMap(mapID string) []NPCDef {
	out := []NPCDef{}
	for _, n := range worldNPCs {
		if n.MapID == mapID {
			out = append(out, n)
		}
	}
	return out
}

func townCooldownRemaining(key string) float64 {
	townCDMu.Lock()
	defer townCDMu.Unlock()
	rem := time.Until(townCooldowns[key]).Seconds()
	if rem < 0 {
		return 0
	}
	return rem
}

func broadcast(msg WSMessage, excludeHandle string) {
	clientsMu.RLock()
	list := make([]*Client, 0, len(clients))
	for h, c := range clients {
		if h != excludeHandle {
			list = append(list, c)
		}
	}
	clientsMu.RUnlock()
	for _, c := range list {
		_ = c.sendJSON(msg)
	}
}

// เฉพาะผู้เล่นที่อยู่แมพเดียวกัน
func mapClients(mapID string) []*Client {
	clientsMu.RLock()
	defer clientsMu.RUnlock()
	list := []*Client{}
	for _, c := range clients {
		if c.state.MapID == mapID {
			list = append(list, c)
		}
	}
	return list
}

func warpAt(s PlayerState) *Warp {
	m, ok := GetMap(s.MapID)
	if !ok {
		return nil
	}
	for i, w := range m.Warps {
		if math.Hypot(s.X+drawSize/2-w.X, s.Y+drawSize-8-w.Y) <= w.R {
			return &m.Warps[i]
		}
	}
	return nil
}

func savePosition(s PlayerState) {
	usersMu.Lock()
	defer usersMu.Unlock()
	if u, ok := users[strings.ToLower(s.Handle)]; ok {
		if isDungeon(s.MapID) { // ดันเป็นแมพชั่วคราว บันทึกเป็นเมืองแทน
			if town, found := GetMap("town"); found {
				s.MapID, s.X, s.Y = town.ID, town.SpawnX, town.SpawnY
			}
		}
		u.MapID, u.X, u.Y, u.Dir = s.MapID, math.Round(s.X), math.Round(s.Y), s.Dir
	}
}

func sendToMap(mapID string, except *Client, msg any) {
	for _, o := range mapClients(mapID) {
		if o != except {
			_ = o.sendJSON(msg)
		}
	}
}

// ส่งข้อมูลแมพ + NPC + คูลดาวน์กลับเมือง + ผู้เล่นในแมพ
func announceEnter(c *Client, s PlayerState) {
	m, _ := GetMap(s.MapID)
	_ = c.sendJSON(map[string]any{
		"type":    "map",
		"map":     m,
		"x":       s.X,
		"y":       s.Y,
		"dir":     s.Dir,
		"npcs":    npcsOnMap(s.MapID),
		"town_cd": townCooldownRemaining(c.handle),
	})
	snapshot := []PlayerState{}
	for _, o := range mapClients(s.MapID) {
		snapshot = append(snapshot, o.state)
	}
	_ = c.sendJSON(WSMessage{Type: "snapshot", Players: snapshot})
	sendToMap(s.MapID, c, WSMessage{Type: "join", Player: &s})
}

// ต้องถือ gameMu อยู่ตอนเรียก
func changeMap(c *Client, w Warp) {
	send := relocate(c, w)
	gameMu.Unlock()
	send()
}

// ย้ายแมพโดยยังถือ gameMu คืนฟังก์ชันส่งข้อมูลที่ต้องเรียกหลังปลดล็อก
func relocate(c *Client, w Warp) func() {
	old := c.state.MapID
	clientsMu.Lock()
	c.state.MapID, c.state.X, c.state.Y, c.state.IsMoving = w.To, w.TX, w.TY, false
	clientsMu.Unlock()
	c.f.budget, c.f.lastMove, c.f.invuln = 100, time.Now(), 1.5
	if m, _ := GetMap(w.To); m.Safe {
		c.f.HP = c.f.MaxHP
	}
	s := c.state
	savePosition(s)
	if !isDungeon(w.To) {
		settleRun(c) // จ่ายรางวัลดัน/Survivor ก่อนล้างรอบ
		c.f.run = nil
		if m, _ := GetMap(w.To); m.Safe {
			c.f.MaxHP = 100 + (c.userLevel()-1)*20
			c.f.HP = c.f.MaxHP
		}
	}
	return func() {
		sendToMap(old, c, WSMessage{Type: "leave", Handle: s.Handle})
		announceEnter(c, s)
	}
}

const chatMaxRunes = 80

// ตัดอักขระควบคุมและจำกัดความยาวข้อความ
func cleanChat(s string) string {
	r := []rune(strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return -1
		}
		return c
	}, s)))
	return string(r[:min(len(r), chatMaxRunes)])
}

// ผู้เล่นที่เห็นคนพูดอยู่ในจอ (จอกว้างสุด 1600x720 และกล้องหยุดที่ขอบแมพ) รวมตัวเอง
// ต้องถือ gameMu อยู่ตอนเรียก
func chatTargets(c *Client) []*Client {
	const viewW, viewH = 1600.0, 720.0
	m, _ := GetMap(c.state.MapID)
	visible := func(speaker, viewer, view, size float64) bool {
		cam := math.Max(0, math.Min(size-view, viewer+drawSize/2-view/2))
		at := speaker + drawSize/2
		return at >= cam && at <= cam+view
	}
	out := []*Client{}
	for _, o := range mapClients(c.state.MapID) {
		if visible(c.state.X, o.state.X, viewW, float64(m.Width)) && visible(c.state.Y, o.state.Y, viewH, float64(m.Height)) {
			out = append(out, o)
		}
	}
	return out
}

func handleWS(w http.ResponseWriter, r *http.Request) {
	key, ok := lookupToken(r.URL.Query().Get("token"))
	if !ok {
		http.Error(w, "Invalid or expired token", http.StatusUnauthorized)
		return
	}

	usersMu.Lock()
	u, exists := users[key]
	if !exists {
		usersMu.Unlock()
		http.Error(w, "User not found", http.StatusUnauthorized)
		return
	}
	mapID := u.MapID
	m, found := GetMap(mapID)
	if !found {
		mapID = DefaultMapID()
		m, _ = GetMap(mapID)
	}
	startX, startY := u.X, u.Y
	if !CanStand(mapID, startX, startY) {
		startX, startY = m.SpawnX, m.SpawnY
	}
	eqCopy, startDir, handleCopy, level := u.Equipped, u.Dir, u.Handle, u.Level
	usersMu.Unlock()

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Println("WS upgrade error:", err)
		return
	}

	client := &Client{
		handle: key, conn: conn, f: newFighter(level),
		state: PlayerState{Handle: handleCopy, MapID: mapID, X: startX, Y: startY, Dir: startDir, IsMoving: false, Equipped: eqCopy},
	}

	clientsMu.Lock()
	if _, already := clients[key]; already {
		clientsMu.Unlock()
		_ = client.sendJSON(WSMessage{Type: "error", Handle: handleCopy})
		_ = conn.Close()
		return
	}
	nextPID++
	client.state.PID = nextPID
	clients[key] = client
	s := client.state
	clientsMu.Unlock()

	announceEnter(client, s)

	defer func() {
		gameMu.Lock()
		last := client.state
		settleRun(client) // หลุด/ปิดเกมกลางดันก็ยังได้รางวัล
		clientsMu.Lock()
		delete(clients, key)
		clientsMu.Unlock()
		if !client.noSave {
			savePosition(last)
		}
		gameMu.Unlock()

		sendToMap(last.MapID, client, WSMessage{Type: "leave", Handle: handleCopy})
		_ = conn.Close()
	}()

	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			break
		}
		if kind == websocket.BinaryMessage {
			handleMove(client, data)
			continue
		}
		var msg WSMessage
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		gameMu.Lock()
		switch msg.Type {
		case "dash":
			dash(client)
		case "survival_create", "survival_join", "survival_leave", "survival_begin", "survival_map":
			handleSurvivalMsg(client, msg.Type, msg.Pick)
		case "dungeon_create", "dungeon_join", "dungeon_leave", "dungeon_begin", "dungeon_exit", "dungeon_buy", "dungeon_next":
			handleDungeonMsg(client, msg.Type, msg.Pick)
			queued := flushOutbox()
			gameMu.Unlock()
			for _, send := range queued {
				send()
			}
			continue
		case "npc_warp":
			var foundNPC *NPCDef
			var foundOpt *NPCWarpOption
			for i := range worldNPCs {
				n := &worldNPCs[i]
				if n.MapID != client.state.MapID {
					continue
				}
				if math.Hypot(client.state.X+drawSize/2-n.X, client.state.Y+drawSize-8-n.FootY) > 190 {
					continue
				}
				for j := range n.Warps {
					if n.Warps[j].ID == msg.MapID {
						foundNPC = n
						foundOpt = &n.Warps[j]
						break
					}
				}
				if foundOpt != nil {
					break
				}
			}
			if foundNPC == nil || foundOpt == nil {
				_ = client.sendJSON(map[string]any{"type": "npc_error", "error": "ต้องยืนใกล้ไกด์มิลินในเมืองก่อนวาร์ป"})
				break
			}
			targetMap, exists := GetMap(foundOpt.ID)
			if !exists {
				_ = client.sendJSON(map[string]any{"type": "npc_error", "error": "ไม่พบแมพปลายทาง"})
				break
			}
			usersMu.Lock()
			usr := users[client.handle]
			if usr == nil || usr.Gold < foundOpt.Cost {
				usersMu.Unlock()
				_ = client.sendJSON(map[string]any{"type": "npc_error", "error": "เงิน Gold ไม่พอ"})
				break
			}
			usr.Gold -= foundOpt.Cost
			usersMu.Unlock()
			changeMap(client, Warp{To: targetMap.ID, TX: targetMap.SpawnX, TY: targetMap.SpawnY})
			continue
		case "return_town":
			if client.state.MapID == "town" {
				_ = client.sendJSON(map[string]any{"type": "town_cd", "remaining": townCooldownRemaining(client.handle), "error": "คุณอยู่ในเมืองอยู่แล้ว"})
				break
			}
			rem := townCooldownRemaining(client.handle)
			if rem > 0 {
				sec := int(math.Ceil(rem))
				_ = client.sendJSON(map[string]any{"type": "town_cd", "remaining": rem, "error": fmt.Sprintf("รอกลับเมืองอีก %d:%02d", sec/60, sec%60)})
				break
			}
			townMap, exists := GetMap("town")
			if !exists {
				break
			}
			townCDMu.Lock()
			townCooldowns[client.handle] = time.Now().Add(returnTownCooldown)
			townCDMu.Unlock()
			_ = client.sendJSON(map[string]any{"type": "town_cd", "remaining": returnTownCooldown.Seconds()})
			changeMap(client, Warp{To: townMap.ID, TX: townMap.SpawnX, TY: townMap.SpawnY})
			continue
		case "chat":
			text := cleanChat(msg.Text)
			if text == "" || time.Since(client.lastChat) < time.Second {
				break
			}
			client.lastChat = time.Now()
			targets := chatTargets(client)
			out := WSMessage{Type: "chat", Handle: client.state.Handle, Text: text}
			gameMu.Unlock()
			for _, o := range targets {
				_ = o.sendJSON(out)
			}
			continue
		case "attack":
			hits := doAttack(client, msg.Skill, msg.Angle, msg.TX, msg.TY, mapClients(client.state.MapID))
			reap(client)
			gameMu.Unlock()
			_ = client.sendJSON(map[string]any{"type": "hits", "hits": hits})
			if hits != nil { // nil = เซิร์ฟเวอร์ไม่รับการโจมตีนี้
				act := map[string]any{"type": "act", "pid": client.state.PID, "skill": msg.Skill, "angle": msg.Angle, "tx": msg.TX, "ty": msg.TY}
				for _, o := range mapClients(client.state.MapID) {
					if o != client {
						_ = o.sendJSON(act)
					}
				}
			}
			continue
		}
		gameMu.Unlock()
	}
}
