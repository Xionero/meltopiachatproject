package main

// โหมด Survivor: แมพตายตัว 4 แบบ มอนมาเป็นเวฟ เก่งขึ้นเรื่อยๆ เล่นได้ 1-4 คน
// ใช้ ID ขึ้นต้น dg_ จึงได้กติกาเดียวกับดัน (ไม่เกิดใหม่ ตายแล้วออก แมพว่างถูกลบ)
// ต้องถือ gameMu อยู่ตอนเรียกทุกฟังก์ชัน
import (
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
)

const (
	svGateX, svGateY = 576.0, 1615.0 // หน้าบ้านหลังคาฟ้าฝั่งซ้ายล่าง
	svW, svH         = 2000, 1400
	svMaxMobs        = 70   // จำนวนมอนสูงสุดต่อเวฟ
	svBreak          = 8.0 // พักระหว่างเวฟ
	svSpawnEvery     = 1.0 // ทยอยเกิดทุกกี่วินาที
	svSpawnBatch     = 3   // ครั้งละกี่ตัว
)

type svMap struct {
	Name   string   `json:"name"`
	Color  string   `json:"color"`
	Walls  [][4]int `json:"walls"` // x, y, กว้าง, สูง
	spawnX float64
	spawnY float64
}

var svMaps = []svMap{
	{"ลานทรายสี่เสา", "desert", [][4]int{{400, 300, 200, 160}, {1400, 300, 200, 160}, {400, 940, 200, 160}, {1400, 940, 200, 160}}, 1000, 700},
	{"กากบาทหนองน้ำ", "swamp", [][4]int{{0, 0, 600, 420}, {1400, 0, 600, 420}, {0, 980, 600, 420}, {1400, 980, 600, 420}}, 1000, 700},
	{"วงแหวนโลหิต", "crimson", [][4]int{{700, 480, 600, 440}, {0, 0, 340, 300}, {1660, 0, 340, 300}, {0, 1100, 340, 300}, {1660, 1100, 340, 300}}, 1000, 1150},
	{"ซากหินราตรี", "night", [][4]int{{500, 250, 80, 300}, {1420, 250, 80, 300}, {500, 850, 80, 300}, {1420, 850, 80, 300}, {800, 420, 400, 80}, {800, 900, 400, 80}}, 1000, 700},
}

type Survival struct {
	size, mapIdx int // size = จำนวนคนที่รอในคิว
	members      []*Client
	countdown    float64
	mapID        string
	wave         int
	fighting     bool
	breakIn      float64
	queue        []string // มอนที่รอเกิดในเวฟนี้
	spawnIn      float64
}

var (
	svLobbies []*Survival
	svRuns    []*Survival
)

func atSvGate(c *Client, r float64) bool {
	return c.state.MapID == "town" && math.Hypot(c.state.X+drawSize/2-svGateX, c.state.Y+drawSize-8-svGateY) <= r
}

func findSvLobby(c *Client) *Survival {
	for _, l := range svLobbies {
		if slices.Contains(l.members, c) {
			return l
		}
	}
	return nil
}

func openSvLobby() *Survival {
	for _, l := range svLobbies {
		if len(l.members) < l.size {
			return l
		}
	}
	return nil
}

// pick: สร้าง = แมพ*10 + จำนวนคน, เปลี่ยนแมพ = หมายเลขแมพ
func handleSurvivalMsg(c *Client, kind string, pick int) {
	l := findSvLobby(c)
	free := l == nil && !inLobby(c) && atSvGate(c, gateR)
	switch kind {
	case "survival_create":
		size, idx := pick%10, pick/10
		if free && size >= 1 && size <= maxParty && idx >= 0 && idx < len(svMaps) {
			svLobbies = append(svLobbies, &Survival{size: size, mapIdx: idx, members: []*Client{c}})
		}
	case "survival_join":
		if o := openSvLobby(); free && o != nil {
			o.members = append(o.members, c)
		}
	case "survival_leave":
		if l != nil {
			l.members = slices.DeleteFunc(l.members, func(o *Client) bool { return o == c })
		}
	case "survival_begin":
		if l != nil && l.members[0] == c {
			l.size = len(l.members)
		}
	case "survival_map": // หัวหน้าเปลี่ยนแมพได้ก่อนลง
		if l != nil && l.members[0] == c && pick >= 0 && pick < len(svMaps) {
			l.mapIdx = pick
		}
	}
}

func buildSvMap(idx int) *MapData {
	nextDungeon++
	def := svMaps[idx]
	grid := make([][]byte, svH/10)
	for y := range grid {
		grid[y] = []byte(strings.Repeat("0", svW/10))
		for x := range grid[y] {
			px, py := x*10, y*10
			wall := px < 80 || py < 80 || px >= svW-80 || py >= svH-80
			for _, w := range def.Walls {
				wall = wall || (px >= w[0] && px < w[0]+w[2] && py >= w[1] && py < w[1]+w[3])
			}
			if wall {
				grid[y][x] = '1'
			}
		}
	}
	m := &MapData{
		ID: fmt.Sprintf("dg_sv_%d", nextDungeon), Name: "Survivor: " + def.Name,
		Theme: "dungeon", Width: svW, Height: svH, TileSize: 40,
		SpawnX: def.spawnX - drawSize/2, SpawnY: def.spawnY - drawSize + 8,
		Dungeon: &DungeonInfo{Color: def.Color, HPMult: 1, Survival: true},
	}
	for _, row := range grid {
		m.Collision = append(m.Collision, string(row))
	}
	putMap(m)
	return m
}

func startSurvival(s *Survival) {
	m := buildSvMap(s.mapIdx)
	s.mapID, s.breakIn = m.ID, svBreak
	for i, c := range s.members {
		c.f.run = &Run{}
		dx := (float64(i) - float64(len(s.members)-1)/2) * 50
		later(relocate(c, Warp{To: m.ID, TX: m.SpawnX + dx, TY: m.SpawnY}))
		c.f.MaxHP = 100 + (c.userLevel()-1)*20
		c.f.HP, c.sig2 = c.f.MaxHP, ""
	}
	svRuns = append(svRuns, s)
}

// ตัวคูณความแกร่งของเวฟ
func svScale(wave, players int) (hp, atk, speed float64) {
	n := float64(wave - 1)
	return (1 + 0.25*n) * (1 + 0.5*float64(players-1)), 1 + 0.12*n, math.Min(1.4, 1+0.025*n)
}

// หาจุดเกิดมอนที่ไม่ติดกำแพงและห่างผู้เล่นทุกคน
func svSpot(s *Survival, size float64) (float64, float64, bool) {
	for i := 0; i < 80; i++ {
		x, y := 120+rand.Float64()*(svW-240), 140+rand.Float64()*(svH-260)
		bad := solidAt(s.mapID, x, y) || solidAt(s.mapID, x-30, y) || solidAt(s.mapID, x+30, y)
		for _, c := range s.members {
			bad = bad || math.Hypot(x-(c.state.X+drawSize/2), y-(c.state.Y+drawSize*0.6)) < 380
		}
		if !bad {
			return x - size/2, y - size + 10, true
		}
	}
	return 0, 0, false
}

// จัดคิวมอนของเวฟใหม่ คืนตัวคูณเลือดเพื่อส่งให้ฝั่งเกมวาดหลอดเลือด
func startWave(s *Survival) float64 {
	s.wave++
	s.fighting, s.spawnIn, s.queue = true, 0, nil
	kinds := []string{"slime", "slime_green", "shroom_cube", "slime_lava"}
	top := min(len(kinds), 1+(s.wave+1)/2) // ชนิดใหม่ปลดล็อกตามเวฟ
	low := max(0, top-3)
	for i := min(svMaxMobs-1, 6+3*s.wave+3*len(s.members)); i > 0; i-- {
		s.queue = append(s.queue, kinds[low+rand.Intn(top-low)])
	}
	if s.wave%5 == 0 {
		s.queue = append(s.queue, "king_slime") // บอสออกท้ายสุด
	}
	hp, _, _ := svScale(s.wave, len(s.members))
	return hp
}

// ปล่อยมอนจากคิวทีละชุด
func spawnQueued(s *Survival, dt float64) {
	if s.spawnIn -= dt; s.spawnIn > 0 {
		return
	}
	s.spawnIn = svSpawnEvery
	hp, atk, speed := svScale(s.wave, len(s.members))
	for n := 0; n < svSpawnBatch && len(s.queue) > 0; n++ {
		for _, d := range GetMonsters() {
			if d.ID != s.queue[0] {
				continue
			}
			boss := d.ID == "king_slime"
			if boss {
				d.MaxHP, d.ATK, d.DEF, d.MDEF = bossBaseHP, 18, 3, 3
			}
			d.MaxHP = min(65535, int(float64(d.MaxHP)*hp))
			d.ATK = int(float64(d.ATK) * atk)
			d.Speed = int(math.Min(120, float64(d.Speed)*speed))
			x, y, ok := svSpot(s, float64(d.Size))
			if !ok {
				return // ยังไม่มีที่ว่าง รอบหน้าลองใหม่
			}
			mobs = append(mobs, &Monster{Map: s.mapID, UID: nextUID, ID: d.ID, HP: d.MaxHP, X: x, Y: y, State: "wander", def: d, boss: boss})
			nextUID++
		}
		s.queue = s.queue[1:]
	}
}

func svReward(wave int) (exp, gold int) { return 60 + 40*wave, 40 + 25*wave }

func tickSurvivalGate(dt float64, list []*Client) {
	for i := 0; i < len(svLobbies); i++ {
		l := svLobbies[i]
		l.members = slices.DeleteFunc(l.members, func(c *Client) bool {
			return !slices.Contains(list, c) || !atSvGate(c, lobbyR)
		})
		full := len(l.members) >= l.size
		switch {
		case len(l.members) == 0:
		case !full:
			l.countdown = 0
			continue
		case l.countdown == 0:
			l.countdown = dgCountdown
			continue
		default:
			if l.countdown -= dt; l.countdown > 0 {
				continue
			}
		}
		svLobbies = append(svLobbies[:i], svLobbies[i+1:]...)
		i--
		if len(l.members) > 0 {
			startSurvival(l)
		}
	}
	for _, c := range list {
		if c.state.MapID != "town" {
			continue
		}
		mine := findSvLobby(c)
		if !atSvGate(c, gateR) && mine == nil {
			if c.sig2 != "" {
				tell(c, map[string]any{"type": "survival_gate", "near": false})
				c.sig2 = ""
			}
			continue
		}
		msg := map[string]any{"type": "survival_gate", "near": true, "maps": svMaps}
		show := mine
		if show == nil {
			show = openSvLobby()
		}
		if show != nil {
			msg["size"], msg["map"], msg["members"] = show.size, show.mapIdx, names(show.members)
			msg["in"], msg["lead"] = mine != nil, show.members[0] == c
			msg["countdown"] = int(math.Ceil(show.countdown))
		}
		if sig := fmt.Sprint(msg); sig != c.sig2 {
			c.sig2 = sig
			tell(c, msg)
		}
	}
}

func tickSurvivalRun(dt float64, s *Survival, list []*Client) {
	s.members = slices.DeleteFunc(s.members, func(c *Client) bool {
		return !slices.Contains(list, c) || c.state.MapID != s.mapID || c.f.run == nil
	})
	s.members = slices.DeleteFunc(s.members, func(c *Client) bool {
		if !c.f.dead {
			return false
		}
		c.f.dead = false
		leaveDungeon(c, fmt.Sprintf("คุณแพ้ที่เวฟ %d", s.wave))
		return true
	})
	if len(s.members) == 0 {
		return
	}
	if s.fighting {
		spawnQueued(s, dt)
	}
	left := len(mobsOn(s.mapID)) + len(s.queue)
	switch {
	case s.fighting && left == 0: // เคลียร์เวฟ
		s.fighting, s.breakIn = false, svBreak
		exp, gold := svReward(s.wave)
		for _, c := range s.members {
			usersMu.Lock()
			u := users[c.handle]
			u.Gold += gold
			grantExp(c, u, exp)
			usersMu.Unlock()
			c.f.HP = min(c.f.MaxHP, c.f.HP+c.f.MaxHP*35/100)
			c.f.run.coins += 15 + 5*s.wave
			tell(c, map[string]any{"type": "survival_clear", "wave": s.wave, "exp": exp, "gold": gold})
		}
	case !s.fighting:
		if s.breakIn -= dt; s.breakIn <= 0 {
			hp := startWave(s)
			left = len(s.queue)
			for _, c := range s.members {
				tell(c, map[string]any{"type": "survival_wave", "wave": s.wave, "hp_mult": hp, "boss_hp": min(65535, int(float64(bossBaseHP)*hp))})
			}
		}
	}
	for _, c := range s.members {
		msg := map[string]any{"type": "survival_status", "wave": s.wave, "left": left, "next_in": 0}
		if !s.fighting {
			msg["next_in"] = int(math.Ceil(max(0, s.breakIn)))
		}
		if sig := fmt.Sprint(msg); sig != c.sig2 {
			c.sig2 = sig
			tell(c, msg)
		}
	}
}

func tickSurvival(dt float64, list []*Client) {
	tickSurvivalGate(dt, list)
	for _, s := range svRuns {
		tickSurvivalRun(dt, s, list)
	}
	svRuns = slices.DeleteFunc(svRuns, func(s *Survival) bool { return len(s.members) == 0 })
}

const svCell = 40

// ทิศที่มอนควรเดินเพื่ออ้อมกำแพงไปหาเป้า (เวกเตอร์หนึ่งหน่วย) คืน false ถ้าเดินตรงได้เลย
func svSteer(mapID string, fx, fy, tx, ty float64) (float64, float64, bool) {
	open := func(x, y float64) bool {
		return !solidAt(mapID, x, y) && !solidAt(mapID, x-20, y) && !solidAt(mapID, x+20, y)
	}
	clear := true
	steps := int(math.Hypot(tx-fx, ty-fy)/20) + 1
	for i := 1; i <= steps && clear; i++ {
		t := float64(i) / float64(steps)
		clear = open(fx+(tx-fx)*t, fy+(ty-fy)*t)
	}
	if clear {
		return 0, 0, false
	}
	const cols, rows = svW / svCell, svH / svCell
	index := func(x, y float64) int {
		return min(rows-1, max(0, int(y)/svCell))*cols + min(cols-1, max(0, int(x)/svCell))
	}
	from, goal := index(fx, fy), index(tx, ty)
	// ค้นแบบ BFS จากผู้เล่นย้อนมาหามอน ช่องที่เจอมอนก่อนคือก้าวถัดไป
	var seen [cols * rows]bool
	seen[goal] = true
	queue := []int{goal}
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		cx, cy := cur%cols, cur/cols
		for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			x, y := cx+d[0], cy+d[1]
			if x < 0 || y < 0 || x >= cols || y >= rows || seen[y*cols+x] {
				continue
			}
			if y*cols+x == from {
				dx, dy := float64(cx*svCell+svCell/2)-fx, float64(cy*svCell+svCell/2)-fy
				l := math.Max(1, math.Hypot(dx, dy))
				return dx / l, dy / l, true
			}
			seen[y*cols+x] = true
			if open(float64(x*svCell+svCell/2), float64(y*svCell+svCell/2)) {
				queue = append(queue, y*cols+x)
			}
		}
	}
	return 0, 0, false
}
