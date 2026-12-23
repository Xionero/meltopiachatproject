package main

import (
	"encoding/json"
	"github.com/gorilla/websocket"
	"log"
	"net/http"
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
	u.MapID = "online_field"
	eqCopy := u.Equipped
	startX, startY, startDir, handleCopy := spawnX, spawnY, u.Dir, u.Handle
	level := u.Level
	usersMu.Unlock()

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Println("WS upgrade error:", err)
		return
	}

	client := &Client{
		handle: key, conn: conn, f: newFighter(level),
		state: PlayerState{Handle: handleCopy, MapID: "online_field", X: startX, Y: startY, Dir: startDir, IsMoving: false, Equipped: eqCopy},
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
	snapshot := make([]PlayerState, 0, len(clients))
	for _, c := range clients {
		snapshot = append(snapshot, c.state)
	}
	clientsMu.Unlock()

	_ = client.sendJSON(WSMessage{Type: "snapshot", Players: snapshot})
	broadcast(WSMessage{Type: "join", Player: &client.state}, key)

	defer func() {
		clientsMu.Lock()
		delete(clients, key)
		clientsMu.Unlock()

		broadcast(WSMessage{Type: "leave", Handle: handleCopy}, key)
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
			hits := doAttack(client, msg.Skill, msg.Angle, msg.TX, msg.TY, fieldClients())
			reap(client)
			gameMu.Unlock()
			_ = client.sendJSON(map[string]any{"type": "hits", "hits": hits})
			if hits != nil { // nil = เซิร์ฟเวอร์ไม่รับการโจมตีนี้
				act := map[string]any{"type": "act", "pid": client.state.PID, "skill": msg.Skill, "angle": msg.Angle, "tx": msg.TX, "ty": msg.TY}
				for _, o := range fieldClients() {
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
