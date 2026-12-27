package main

// ดันเจียน: สร้างแมพชั่วคราวต่อรอบ สุ่มทางเดินบนตาราง 4x3 เล่นได้ 1-4 คนต่อปาร์ตี้
// รองรับหลายล็อบบี้/หลายปาร์ตี้พร้อมกัน (หลายกลุ่มเข้าดันแยกกันได้)
// ทุกฟังก์ชันในไฟล์นี้ต้องถือ gameMu อยู่ตอนเรียก การส่งข้อมูลออกให้ใส่คิวผ่าน later()
import (
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
)

const (
	gateX, gateY = 1788.0, 1615.0 // หน้าบ้านหลังคาแดงฝั่งขวาล่าง (พิกัดเท้า)
	gateR        = 60.0
	dgCols       = 4
	dgRows       = 3
	dgCell       = 600
	dgPath       = 200 // ความกว้างทางเดิน
	dgCountdown  = 5.0
	bossBaseHP   = 1800
)

type DungeonInfo struct {
	Floor  int     `json:"floor"`
	Color  string  `json:"color"`
	HPMult float64 `json:"hp_mult"`
	BossHP int     `json:"boss_hp"`
	ChestX float64 `json:"chest_x"`
	ChestY float64 `json:"chest_y"`
}

type Card struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Desc   string `json:"desc"`
	Rarity int    `json:"rarity"` // 0 ธรรมดา, 1 ดี, 2 แรร์
	value  int
}

type cardKind struct {
	id, name, text string
	values         [3]int // ค่าตามระดับความหายาก
}

var cardKinds = []cardKind{
	{"atk", "ดาบคม", "โจมตีกายภาพ +%d%%", [3]int{10, 20, 35}},
	{"magic", "ดวงจิตเวท", "พลังเวท +%d%%", [3]int{10, 20, 35}},
	{"def", "เกราะหิน", "ป้องกัน +%d", [3]int{4, 8, 14}},
	{"hp", "หัวใจยักษ์", "เลือดสูงสุด +%d", [3]int{20, 40, 70}},
	{"speed", "รองเท้าลม", "ความเร็ว +%d", [3]int{6, 12, 20}},
	{"cast", "นาฬิกาทราย", "ร่ายสกิลเร็วขึ้น +%d", [3]int{8, 15, 25}},
}

// 3 ใบไม่ซ้ำชนิด โอกาสแรร์ 10% ในชั้นแรก เพิ่มชั้นละ 3% สูงสุด 25%
func drawCards(floor int) []Card {
	rare := min(25, 7+3*floor)
	out := []Card{}
	for _, i := range rand.Perm(len(cardKinds))[:3] {
		k, tier := cardKinds[i], 0
		if roll := rand.Intn(100); roll < rare {
			tier = 2
		} else if roll < rare+30 {
			tier = 1
		}
		out = append(out, Card{ID: k.id, Name: k.name, Desc: fmt.Sprintf(k.text, k.values[tier]), Rarity: tier, value: k.values[tier]})
	}
	return out
}

// สรุปพลังรวมที่สะสมมา สำหรับปุ่มดูโบนัส
func (r *Run) summary() []string {
	out := []string{}
	for _, k := range cardKinds {
		if v := r.buffs[k.id]; v > 0 {
			out = append(out, fmt.Sprintf(k.text, v))
		}
	}
	return out
}

func floorExp(floor int) int { return 300 + 200*(floor-1) }

// พลังที่ได้ในดันรอบนี้ ออกจากดันแล้วหาย
type Run struct {
	floor  int
	buffs  map[string]int
	cards  []Card // การ์ด 3 ใบที่รอเลือก
	picked bool
	paid   bool // ได้ EXP ของชั้นนี้แล้ว
	party  *Party
}

var (
	outbox      []func()
	nextDungeon int
)

func later(f func()) { outbox = append(outbox, f) }
func tell(c *Client, msg map[string]any) {
	later(func() { _ = c.sendJSON(msg) })
}

func isDungeon(mapID string) bool { return strings.HasPrefix(mapID, "dg_") }

func (f *Fighter) buffed(st Stats) Stats {
	if f.run == nil {
		return st
	}
	b := f.run.buffs
	st.ATK += st.ATK * b["atk"] / 100
	st.Magic += st.Magic * b["magic"] / 100
	st.DEF += b["def"]
	st.MDEF += b["def"]
	st.Speed += b["speed"]
	st.Cast += b["cast"]
	return st
}

func (f *Fighter) bonusHP() int {
	if f.run == nil {
		return 0
	}
	return f.run.buffs["hp"]
}

func generateDungeon(floor, color, players int) *MapData {
	nextDungeon++
	type cell struct{ x, y int }
	start := cell{rand.Intn(dgCols), rand.Intn(dgRows)}
	want := min(dgCols*dgRows, 5+floor)
	depth := map[cell]int{start: 0}
	links := [][2]cell{}
	// ต่อห้องใหม่จากห้องที่มีอยู่ทีละห้อง ได้ทั้งทางตรง หัวมุม สามแยก สี่แยก และทางตัน
	stack := []cell{start}
	for len(depth) < want {
		cur := stack[len(stack)-1]
		if rand.Intn(4) == 0 {
			cur = stack[rand.Intn(len(stack))]
		}
		free := []cell{}
		for _, d := range []cell{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			n := cell{cur.x + d.x, cur.y + d.y}
			if _, used := depth[n]; !used && n.x >= 0 && n.y >= 0 && n.x < dgCols && n.y < dgRows {
				free = append(free, n)
			}
		}
		if len(free) == 0 {
			i := rand.Intn(len(stack))
			stack[i], stack[len(stack)-1] = stack[len(stack)-1], stack[i]
			continue
		}
		n := free[rand.Intn(len(free))]
		depth[n] = depth[cur] + 1
		links = append(links, [2]cell{cur, n})
		stack = append(stack, n)
	}
	boss := start
	for c, d := range depth {
		if d > depth[boss] {
			boss = c
		}
	}

	w, h := dgCols*dgCell, dgRows*dgCell
	grid := make([][]byte, h/10)
	for i := range grid {
		grid[i] = []byte(strings.Repeat("1", w/10))
	}
	carve := func(x1, y1, x2, y2 int) {
		for y := y1 / 10; y < y2/10; y++ {
			for x := x1 / 10; x < x2/10; x++ {
				grid[y][x] = '0'
			}
		}
	}
	mid := func(c cell) (int, int) { return c.x*dgCell + dgCell/2, c.y*dgCell + dgCell/2 }
	room := func(c cell, size int) {
		x, y := mid(c)
		carve(x-size/2, y-size/2, x+size/2, y+size/2)
	}
	for c := range depth {
		room(c, dgPath)
	}
	for _, l := range links {
		ax, ay := mid(l[0])
		bx, by := mid(l[1])
		carve(min(ax, bx)-dgPath/2, min(ay, by)-dgPath/2, max(ax, bx)+dgPath/2, max(ay, by)+dgPath/2)
	}
	room(start, 300)
	room(boss, 480)

	sx, sy := mid(start)
	bx, by := mid(boss)
	// เลือดมอนเพิ่มตามชั้น และเพิ่ม 50% ต่อผู้เล่นที่เพิ่มมาแต่ละคน
	hpMult := (1 + 0.35*float64(floor-1)) * (1 + 0.5*float64(players-1))
	colors := []string{"stone", "ice", "lava", "forest"}
	m := &MapData{
		ID: fmt.Sprintf("dg_%d", nextDungeon), Name: fmt.Sprintf("ดันเจียน ชั้น %d", floor),
		Theme: "dungeon", Width: w, Height: h, TileSize: 40,
		SpawnX: float64(sx) - drawSize/2, SpawnY: float64(sy) - drawSize + 8,
		Dungeon: &DungeonInfo{Floor: floor, Color: colors[color], HPMult: hpMult, BossHP: int(float64(bossBaseHP) * hpMult), ChestX: float64(bx), ChestY: float64(by)},
	}
	for _, row := range grid {
		m.Collision = append(m.Collision, string(row))
	}
	putMap(m)

	// มอนสเตอร์: ห้องละ 2-3 ตัว ยกเว้นห้องเริ่มและห้องบอส
	kinds := []string{"slime", "slime_green"}
	if floor >= 2 {
		kinds = []string{"slime_green", "shroom_cube"}
	}
	if floor >= 4 {
		kinds = []string{"shroom_cube", "slime_lava"}
	}
	add := func(id string, x, y int, isBoss bool) {
		for _, d := range GetMonsters() {
			if d.ID != id {
				continue
			}
			if isBoss { // ค่าบอสในดันเบากว่าลานบอส ให้เลเวลต้นชนะได้
				d.MaxHP, d.ATK, d.DEF, d.MDEF, d.Exp = bossBaseHP, 18, 3, 3, 150
			}
			d.MaxHP = int(float64(d.MaxHP) * hpMult)
			d.ATK = int(float64(d.ATK) * (1 + 0.2*float64(floor-1)))
			s := float64(d.Size)
			mobs = append(mobs, &Monster{Map: m.ID, UID: nextUID, ID: d.ID, HP: d.MaxHP, X: float64(x) - s/2, Y: float64(y) - s + 10, State: "wander", def: d, boss: isBoss})
			nextUID++
		}
	}
	for c := range depth {
		if c == start || c == boss {
			continue
		}
		x, y := mid(c)
		for i := 2 + rand.Intn(2); i > 0; i-- {
			add(kinds[rand.Intn(len(kinds))], x-70+rand.Intn(140), y-70+rand.Intn(140), false)
		}
	}
	add("king_slime", bx, by-80, true)
	return m
}

// คิวรอหน้าประตู (ทีละกลุ่ม) members[0] คือหัวหน้า คนแรกออก คนถัดไปเป็นแทน
type Lobby struct {
	size      int
	members   []*Client
	countdown float64
}

// กลุ่มที่อยู่ในดัน members[0] คือหัวหน้าดัน
type Party struct {
	members      []*Client
	floor, color int
	mapID        string
	pickIn       float64 // นับถอยหลังเลือกการ์ดหลังฆ่าบอส (20 วิ)
	nextIn       float64 // นับถอยหลังไปชั้นถัดไปเมื่อทุกคนเลือกแล้ว (5 วิ)
}

var (
	lobbies []*Lobby
	parties []*Party
)

const (
	maxParty   = 4
	lobbyR     = 150.0 // คนในคิวขยับได้ในรัศมีนี้
	pickCardS  = 20.0  // เวลาเลือกการ์ดหลังเคลียร์บอส
	allPickedS = 5.0   // ทุกคนเลือกครบแล้ว รออีกกี่วิก่อนไปชั้นถัดไป
)

func floorGold(floor int) int { return 200 + 150*(floor-1) }

// ย้ายทั้งกลุ่มเข้าชั้นใหม่
func enterFloor(p *Party) {
	m := generateDungeon(p.floor, p.color, len(p.members))
	p.mapID, p.pickIn, p.nextIn = m.ID, 0, 0
	for i, c := range p.members {
		r := c.f.run
		dx := (float64(i) - float64(len(p.members)-1)/2) * 50 // ไม่ให้ยืนทับกัน
		r.floor, r.cards, r.picked, r.paid = p.floor, nil, false, false
		later(relocate(c, Warp{To: m.ID, TX: m.SpawnX + dx, TY: m.SpawnY}))
		c.f.MaxHP = 100 + (c.userLevel()-1)*20 + c.f.bonusHP()
		c.f.HP = c.f.MaxHP
		c.sig = ""
	}
}

func startParty(members []*Client) {
	p := &Party{members: members, floor: 1, color: rand.Intn(4)}
	for _, c := range members {
		c.f.run = &Run{party: p, buffs: map[string]int{}}
	}
	parties = append(parties, p)
	enterFloor(p)
}

func pickCard(c *Client, i int) {
	r := c.f.run
	if r == nil || r.picked || i < 0 || i >= len(r.cards) {
		return
	}
	r.picked = true
	r.buffs[r.cards[i].ID] += r.cards[i].value
	c.f.MaxHP = 100 + (c.userLevel()-1)*20 + c.f.bonusHP()
	c.f.HP = c.f.MaxHP
	tell(c, map[string]any{"type": "dungeon_picked", "card": r.cards[i], "totals": r.summary()})
}

// ไปชั้นถัดไป ใครยังไม่เลือกการ์ดจะได้ใบสุ่ม
func advance(p *Party) {
	for _, c := range p.members {
		if r := c.f.run; !r.picked {
			if r.cards == nil {
				r.cards = drawCards(p.floor)
			}
			pickCard(c, rand.Intn(len(r.cards)))
		}
	}
	p.floor++
	enterFloor(p)
}

func leaveDungeon(c *Client, reason string) {
	town, ok := GetMap("town")
	if !ok || !isDungeon(c.state.MapID) {
		return
	}
	later(relocate(c, Warp{To: town.ID, TX: town.SpawnX, TY: town.SpawnY}))
	if reason != "" {
		tell(c, map[string]any{"type": "dungeon_notice", "text": reason})
	}
}

func findLobby(c *Client) *Lobby {
	for _, l := range lobbies {
		if slices.Contains(l.members, c) {
			return l
		}
	}
	return nil
}

func inLobby(c *Client) bool { return findLobby(c) != nil }

// หาล็อบบี้ที่ยังรับคนได้ (คนแรกที่เจอ) สำหรับผู้เล่นที่ยังไม่เข้าคิว
func openLobby() *Lobby {
	for _, l := range lobbies {
		if len(l.members) < l.size {
			return l
		}
	}
	return nil
}

func atGate(c *Client, r float64) bool {
	return c.state.MapID == "town" && math.Hypot(c.state.X+drawSize/2-gateX, c.state.Y+drawSize-8-gateY) <= r
}

func handleDungeonMsg(c *Client, kind string, pick int) {
	switch kind {
	case "dungeon_create": // pick = จำนวนคน — สร้างล็อบบี้ใหม่ได้แม้มีกลุ่มอื่นอยู่แล้ว
		if !inLobby(c) && atGate(c, gateR) && pick >= 1 && pick <= maxParty {
			lobbies = append(lobbies, &Lobby{size: pick, members: []*Client{c}})
		}
	case "dungeon_join":
		if !inLobby(c) && atGate(c, gateR) {
			if l := openLobby(); l != nil {
				l.members = append(l.members, c)
			}
		}
	case "dungeon_leave":
		if l := findLobby(c); l != nil {
			l.members = slices.DeleteFunc(l.members, func(o *Client) bool { return o == c })
		}
	case "dungeon_begin": // หัวหน้าเริ่มเลยโดยไม่รอครบ
		if l := findLobby(c); l != nil && len(l.members) > 0 && l.members[0] == c {
			l.size = len(l.members)
		}
	case "dungeon_exit":
		leaveDungeon(c, "")
	case "dungeon_pick":
		pickCard(c, pick)
	case "dungeon_next":
		// หัวหน้าเร่งไปชั้นถัดไปได้ถ้าตัวเองเลือกแล้ว — คนที่ยังไม่เลือกจะถูกสุ่มให้
		r := c.f.run
		if r == nil || !r.picked || r.party.members[0] != c {
			return
		}
		p := r.party
		if p.pickIn > 0 || p.nextIn > 0 {
			// กำลังนับอยู่ — เร่งเหลือ 1 วิ
			if p.nextIn > 0 {
				p.nextIn = min(p.nextIn, 1)
			} else {
				p.pickIn = min(p.pickIn, 1)
			}
		}
	}
}

func (c *Client) userLevel() int {
	usersMu.RLock()
	defer usersMu.RUnlock()
	return users[c.handle].Level
}

func names(list []*Client) []string {
	out := []string{}
	for _, c := range list {
		out = append(out, c.state.Handle)
	}
	return out
}

// ส่งสถานะเฉพาะตอนที่เปลี่ยน
func pushState(c *Client, msg map[string]any) {
	if sig := fmt.Sprint(msg); sig != c.sig {
		c.sig = sig
		tell(c, msg)
	}
}

func tickLobby(dt float64, list []*Client) {
	// อัปเดตทุกล็อบบี้: ตัดคนที่หลุด/เดินออก แล้วนับถอยหลังเมื่อครบ
	for i := 0; i < len(lobbies); i++ {
		l := lobbies[i]
		l.members = slices.DeleteFunc(l.members, func(c *Client) bool {
			return !slices.Contains(list, c) || !atGate(c, lobbyR)
		})
		if len(l.members) == 0 {
			lobbies = append(lobbies[:i], lobbies[i+1:]...)
			i--
			continue
		}
		switch {
		case len(l.members) < l.size:
			l.countdown = 0
		case l.countdown == 0:
			l.countdown = dgCountdown
		default:
			if l.countdown -= dt; l.countdown <= 0 {
				members := l.members
				lobbies = append(lobbies[:i], lobbies[i+1:]...)
				i--
				startParty(members)
			}
		}
	}

	for _, c := range list {
		if c.state.MapID != "town" {
			continue
		}
		near := atGate(c, gateR) || inLobby(c)
		msg := map[string]any{"type": "dungeon_gate", "near": near}
		if near {
			// ถ้าอยู่ในล็อบบี้แล้ว แสดงของตัวเอง — ถ้ายังไม่เข้า แสดงล็อบบี้ที่รับคนได้ตัวแรก (ถ้ามี)
			var show *Lobby
			if mine := findLobby(c); mine != nil {
				show = mine
			} else {
				show = openLobby()
			}
			if show != nil {
				msg["size"] = show.size
				msg["members"] = names(show.members)
				msg["in"] = findLobby(c) == show
				msg["lead"] = len(show.members) > 0 && show.members[0] == c
				msg["countdown"] = int(math.Ceil(show.countdown))
			}
		}
		if !near && c.sig == "" {
			continue
		}
		pushState(c, msg)
		if !near {
			c.sig = ""
		}
	}
}

func tickParty(dt float64, p *Party, list []*Client) {
	// คนที่หลุดหรือออกจากดันแล้ว ตัดออก หัวหน้าจึงเลื่อนไปคนถัดไปเอง
	p.members = slices.DeleteFunc(p.members, func(c *Client) bool {
		return !slices.Contains(list, c) || c.state.MapID != p.mapID || c.f.run == nil
	})
	if _, ok := GetMap(p.mapID); !ok || len(p.members) == 0 {
		return
	}
	bossAlive := slices.ContainsFunc(mobsOn(p.mapID), func(mob *Monster) bool { return mob.boss })

	for _, c := range p.members {
		r := c.f.run
		if c.f.dead {
			c.f.dead = false
			leaveDungeon(c, fmt.Sprintf("คุณแพ้ที่ชั้น %d พลังจากการ์ดหายไปแล้ว", p.floor))
			continue
		}
		if bossAlive {
			continue
		}
		// ฆ่าบอสแล้ว: ให้รางวัล + เด้งการ์ดให้ทุกคนทันที (ไม่ต้องเดินไปหีบ)
		if !r.paid {
			r.paid = true
			usersMu.Lock()
			u := users[c.handle]
			u.Gold += floorGold(p.floor)
			grantExp(c, u, floorExp(p.floor))
			usersMu.Unlock()
			tell(c, map[string]any{"type": "dungeon_clear", "floor": p.floor, "exp": floorExp(p.floor), "gold": floorGold(p.floor)})
		}
		if r.cards == nil {
			r.cards = drawCards(p.floor)
			tell(c, map[string]any{"type": "dungeon_cards", "cards": r.cards, "seconds": int(pickCardS)})
		}
	}
	p.members = slices.DeleteFunc(p.members, func(c *Client) bool { return c.f.run == nil })
	if len(p.members) == 0 {
		return
	}
	if bossAlive {
		return
	}

	// เริ่มนับเวลาเลือกการ์ดครั้งแรกที่บอสตาย
	if p.pickIn == 0 && p.nextIn == 0 {
		allHaveCards := true
		for _, c := range p.members {
			if c.f.run.cards == nil {
				allHaveCards = false
				break
			}
		}
		if allHaveCards {
			p.pickIn = pickCardS
		}
	}

	allPicked := !slices.ContainsFunc(p.members, func(c *Client) bool { return !c.f.run.picked })

	// ทุกคนเลือกครบ → รอ 5 วิแล้วไปชั้นถัดไป
	if allPicked && p.pickIn > 0 {
		p.pickIn = 0
		p.nextIn = allPickedS
	}

	if p.pickIn > 0 {
		p.pickIn -= dt
		if p.pickIn <= 0 {
			p.pickIn = 0
			// หมดเวลา: สุ่มใบจาก 3 ใบที่ขึ้นมาให้คนที่ยังไม่เลือก
			for _, c := range p.members {
				r := c.f.run
				if !r.picked {
					if r.cards == nil {
						r.cards = drawCards(p.floor)
					}
					pickCard(c, rand.Intn(len(r.cards)))
				}
			}
			advance(p)
			return
		}
	}

	if p.nextIn > 0 {
		if p.nextIn -= dt; p.nextIn <= 0 {
			advance(p)
			return
		}
	}

	waiting := []*Client{}
	for _, c := range p.members {
		if !c.f.run.picked {
			waiting = append(waiting, c)
		}
	}
	for _, c := range p.members {
		pushState(c, map[string]any{
			"type": "dungeon_party", "members": names(p.members), "leader": p.members[0].state.Handle,
			"lead": p.members[0] == c, "waiting": names(waiting),
			"pick_in": int(math.Ceil(max(0, p.pickIn))),
			"next_in": int(math.Ceil(max(0, p.nextIn))),
		})
	}
}

func tickDungeons(dt float64, list []*Client) {
	tickLobby(dt, list)
	used := map[string]bool{}
	for _, p := range parties {
		tickParty(dt, p, list)
	}
	parties = slices.DeleteFunc(parties, func(p *Party) bool { return len(p.members) == 0 })
	for _, c := range list {
		if !isDungeon(c.state.MapID) {
			c.f.run = nil
		}
	}
	// ลบดันที่ไม่มีคนอยู่แล้ว (เช็กจากตำแหน่งล่าสุดของทุกคน)
	for _, c := range list {
		used[c.state.MapID] = true
	}
	for _, id := range dungeonIDs() {
		if used[id] {
			continue
		}
		alive := mobs[:0]
		for _, mob := range mobs {
			if mob.Map != id {
				alive = append(alive, mob)
			}
		}
		mobs = alive
		delMap(id)
	}
}

func flushOutbox() []func() {
	q := outbox
	outbox = nil
	return q
}

