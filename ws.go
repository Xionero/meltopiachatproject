package main

import (
	"encoding/json"
	"github.com/gorilla/websocket"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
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

type Client struct {
	handle  string
	conn    *websocket.Conn
	writeMu sync.Mutex
	state   PlayerState
	f       *Fighter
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
	Player   *PlayerState  `json:"player,omitempty"`
	Players  []PlayerState `json:"players,omitempty"`
	Equipped *Equipped     `json:"equipped,omitempty"`
	Skill    string        `json:"skill,omitempty"`
	Angle    float64       `json:"angle,omitempty"`
	TX       float64       `json:"tx,omitempty"`
	TY       float64       `json:"ty,omitempty"`
}

var (
	tokensMu  sync.Mutex
	tokens    = make(map[string]string)
	clientsMu sync.RWMutex
	clients   = make(map[string]*Client)
	nextPID   uint16 // ใช้ภายใต้ clientsMu
	upgrader  = websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
)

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
		u.MapID, u.X, u.Y, u.Dir = s.MapID, math.Round(s.X), math.Round(s.Y), s.Dir
		markUsersDirtyLocked()
	}
}

func sendToMap(mapID string, except *Client, msg any) {
	for _, o := range mapClients(mapID) {
		if o != except {
			_ = o.sendJSON(msg)
		}
	}
}

// ส่งข้อมูลแมพ + ผู้เล่นในแมพให้ตัวเอง แล้วแจ้งคนอื่น
func announceEnter(c *Client, s PlayerState) {
	m, _ := GetMap(s.MapID)
	_ = c.sendJSON(map[string]any{"type": "map", "map": m, "x": s.X, "y": s.Y, "dir": s.Dir})
	snapshot := []PlayerState{}
	for _, o := range mapClients(s.MapID) {
		snapshot = append(snapshot, o.state)
	}
	_ = c.sendJSON(WSMessage{Type: "snapshot", Players: snapshot})
	sendToMap(s.MapID, c, WSMessage{Type: "join", Player: &s})
}

// ต้องถือ gameMu อยู่ตอนเรียก
func changeMap(c *Client, w Warp) {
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
	gameMu.Unlock()
	sendToMap(old, c, WSMessage{Type: "leave", Handle: s.Handle})
	announceEnter(c, s)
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
		clientsMu.Lock()
		delete(clients, key)
		clientsMu.Unlock()
		savePosition(last)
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
