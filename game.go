package main

// การต่อสู้และการย้ายแมพตัดสินที่เซิร์ฟเวอร์
import (
	"math"
	"math/rand"
	"slices"
	"strings"
	"sync"
	"time"
)

const drawSize = 84.0

type Monster struct {
	Map    string  `json:"-"`
	UID    int     `json:"uid"`
	ID     string  `json:"id"`
	HP     int     `json:"hp"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	VX     float64 `json:"vx"`
	VY     float64 `json:"vy"`
	State  string  `json:"state"`
	Timer  float64 `json:"timer"`
	WX     float64 `json:"wx"`
	WY     float64 `json:"wy"`
	Slow   float64 `json:"slow"`
	def    MonsterDef
	attack float64
	boss   bool
}

type Fighter struct {
	HP, MaxHP     int
	cd            map[string]float64
	invuln, dashC float64
	budget        float64
	taken         int // ดาเมจที่โดน รอส่งให้ฝั่งเกมโชว์ตัวเลข
	combo         int
	lastShot      time.Time
	lastMove      time.Time
	run           *Run
	dead          bool
}

type Hit struct {
	UID  int  `json:"uid"`
	Dmg  int  `json:"dmg"`
	Crit bool `json:"crit"`
}

var (
	gameMu   sync.Mutex // ล็อกก่อน usersMu เสมอ
	mobs     []*Monster
	nextUID  = 1
	respawns []respawn
)

type respawn struct {
	t      float64
	mapID  string
	bossID string
}

func mobsOn(mapID string) []*Monster {
	out := []*Monster{}
	for _, m := range mobs {
		if m.Map == mapID {
			out = append(out, m)
		}
	}
	return out
}

func CanStand(mapID string, x, y float64) bool {
	m, ok := GetMap(mapID)
	if !ok || x < 0 || y < 0 || x > float64(m.Width)-drawSize || y > float64(m.Height)-drawSize {
		return false
	}
	for _, dx := range []float64{-10, 0, 10} {
		col, row := int(x+drawSize/2+dx)/10, int(y+drawSize-8)/10
		if row < len(m.Collision) && col < len(m.Collision[row]) && m.Collision[row][col] == '1' {
			return false
		}
	}
	return true
}

func solidAt(mapID string, x, y float64) bool {
	m, _ := GetMap(mapID)
	col, row := int(x)/10, int(y)/10
	return x < 0 || y < 0 || row >= len(m.Collision) || col >= len(m.Collision[row]) || m.Collision[row][col] == '1'
}

func newFighter(level int) *Fighter {
	hp := 100 + (level-1)*20
	return &Fighter{HP: hp, MaxHP: hp, cd: map[string]float64{}, budget: 100, lastMove: time.Now()}
}

func userStats(key string) (Stats, int) {
	usersMu.RLock()
	defer usersMu.RUnlock()
	u := users[key]
	return ComputeEffectiveStats(u), u.Level
}

// ตรวจความเร็วและกำแพง คืน false = ปฏิเสธการเดิน
func applyMove(c *Client, x, y float64) bool {
	st, _ := userStats(c.handle)
	st = c.f.buffed(st)
	now := time.Now()
	speed := 220 * Clamp(float64(st.Speed)/100, 0.5, 2.5)
	c.f.budget = math.Min(250, c.f.budget+now.Sub(c.f.lastMove).Seconds()*speed*1.25)
	c.f.lastMove = now
	d := math.Hypot(x-c.state.X, y-c.state.Y)
	if d > c.f.budget+4 || !CanStand(c.state.MapID, x, y) {
		return false
	}
	c.f.budget = math.Max(0, c.f.budget-d)
	c.state.X, c.state.Y = x, y
	return true
}

func dash(c *Client) {
	if c.f.dashC <= 0 {
		c.f.dashC, c.f.invuln = 1, 0.3
		c.f.budget += 200
	}
}

func hurt(m *Monster, power int, mult, crit float64, magic bool) Hit {
	def := m.def.DEF
	if magic {
		def = m.def.MDEF
	}
	h := Hit{UID: m.UID, Dmg: CalcDamage(power, def, mult), Crit: rand.Float64() < crit}
	if h.Crit {
		h.Dmg = h.Dmg * 3 / 2
	}
	m.HP -= h.Dmg
	if m.State != "windup" || h.Crit {
		m.State = "chase"
	}
	return h
}

func CalcDamage(power, def int, mult float64) int {
	return max(1, int(math.Round(float64(power)*mult))-def)
}

func center(m *Monster) (float64, float64) {
	return m.X + float64(m.def.Size)/2, m.Y + float64(m.def.Size)/2
}

func within(mapID string, x, y, r float64) []*Monster {
	out := []*Monster{}
	for _, m := range mobsOn(mapID) {
		if mx, my := center(m); math.Hypot(mx-x, my-y) <= r+float64(m.def.Size)*0.4 {
			out = append(out, m)
		}
	}
	return out
}

// อยู่ในจอของผู้เล่นไหม (จอ 1280x720, กล้องหยุดที่ขอบแมพเหมือนฝั่งเกม)
func onScreen(c *Client, x, y float64) bool {
	m, _ := GetMap(c.state.MapID)
	left := Clamp(c.state.X+drawSize/2-640, 0, float64(m.Width-1280))
	top := Clamp(c.state.Y+drawSize/2-360, 0, float64(m.Height-720))
	return x >= left && x <= left+1280 && y >= top && y <= top+720
}

func visible(c *Client, list []*Monster) []*Monster {
	out := []*Monster{}
	for _, m := range list {
		if onScreen(c, m.X+float64(m.def.Size)/2, m.Y+float64(m.def.Size)/2) {
			out = append(out, m)
		}
	}
	return out
}

// กระสุนวิ่งตามเวลาจริง เลือดลดเมื่อวิ่งไปถึงตัวมอน
type Shot struct {
	owner              *Client
	mapID              string
	x, y, a, speed     float64
	radius, life, aoe  float64
	mult, crit, slow   float64
	power              int
	magic, pierce, aim bool
	done               map[int]bool
}

var shots []*Shot

func shoot(sh Shot) {
	sh.crit += sh.owner.f.bonusCrit()
	sh.x = sh.owner.state.X + drawSize/2 + math.Cos(sh.a)*40
	sh.y = sh.owner.state.Y + drawSize*0.56 + math.Sin(sh.a)*40
	sh.done = map[int]bool{}
	sh.mapID = sh.owner.state.MapID
	shots = append(shots, &sh)
}

// หมุนเข้าหามอนใกล้สุดในระยะ 220 (ไม้เท้า / fire ลูกกลาง)
func (sh *Shot) steer(dt float64) {
	best, target := 220.0, sh.a
	for _, m := range mobsOn(sh.mapID) {
		mx, my := center(m)
		if d := math.Hypot(mx-sh.x, my-sh.y); d < best && !sh.done[m.UID] {
			best, target = d, math.Atan2(my-sh.y, mx-sh.x)
		}
	}
	sh.a += Clamp(math.Remainder(target-sh.a, 2*math.Pi), -3.6*dt, 3.6*dt)
}

// คืน false เมื่อกระสุนหมด
func (sh *Shot) step(dt float64, hits *[]Hit) bool {
	sh.life -= dt
	if sh.aim {
		sh.steer(dt)
	}
	sh.x += math.Cos(sh.a) * sh.speed * dt
	sh.y += math.Sin(sh.a) * sh.speed * dt
	if sh.life <= 0 || !onScreen(sh.owner, sh.x, sh.y) {
		return false
	}
	// กระสุนลอยสูงกว่าเท้าราว 29px จึงเช็กกำแพงที่ระดับพื้น
	if isDungeon(sh.mapID) && solidAt(sh.mapID, sh.x, sh.y+29) {
		return false
	}
	for _, m := range mobsOn(sh.mapID) {
		mx, my := center(m)
		if m.HP <= 0 || sh.done[m.UID] || math.Hypot(mx-sh.x, my-sh.y) > sh.radius+float64(m.def.Size)*0.44 {
			continue
		}
		sh.done[m.UID] = true
		list := []*Monster{m}
		if sh.aoe > 48 {
			list = within(sh.mapID, sh.x, sh.y, sh.aoe)
		}
		for _, t := range list {
			if t.HP <= 0 {
				continue
			}
			*hits = append(*hits, hurt(t, sh.power, sh.mult, sh.crit, sh.magic))
			t.Slow = math.Max(t.Slow, sh.slow)
		}
		if !sh.pierce {
			return false
		}
	}
	return true
}

func stepShots(dt float64, list []*Client) map[*Client][]Hit {
	online := map[*Client]bool{}
	for _, c := range list {
		online[c] = true
	}
	out := map[*Client][]Hit{}
	alive := shots[:0]
	for _, sh := range shots {
		if !online[sh.owner] || sh.owner.state.MapID != sh.mapID {
			continue
		}
		keep := true
		for i := 0; i < 4 && keep; i++ { // ขยับทีละน้อย กันกระสุนข้ามตัวมอน
			hits := out[sh.owner]
			keep = sh.step(dt/4, &hits)
			out[sh.owner] = hits
			reap(sh.owner)
		}
		if keep {
			alive = append(alive, sh)
		}
	}
	shots = alive
	return out
}

func doAttack(c *Client, skillID string, angle, tx, ty float64, others []*Client) []Hit {
	usersMu.RLock()
	u := users[c.handle]
	st := c.f.buffed(ComputeEffectiveStats(u))
	sk, ok := GetSkill(skillID)
	ok = ok && (skillID == "basic" || (isSkillUnlocked(u, sk.ID, sk) && (u.EquippedSkills[1] == sk.ID || u.EquippedSkills[2] == sk.ID)))
	wp, _ := GetWeapon(u.Equipped.Weapon)
	pet := findPet(u.Equipped.Pet)
	usersMu.RUnlock()
	if !ok || c.f.cd[skillID] > 0 {
		return nil
	}
	bonus := pet.Skill
	if skillID == "basic" {
		bonus = pet.Basic
	}
	st.ATK += (st.ATK*bonus + 50) / 100
	st.Magic += (st.Magic*bonus + 50) / 100
	px, py := c.state.X+drawSize/2, c.state.Y+drawSize*0.56
	hits := []Hit{}
	add := func(list []*Monster, power int, mult, crit float64, magic bool) {
		for _, m := range list {
			hits = append(hits, hurt(m, power, mult, crit+c.f.bonusCrit(), magic))
		}
	}
	if skillID == "basic" {
		switch wp.Type {
		case "wand":
			c.f.cd[skillID] = 0.18
			sh := Shot{owner: c, a: angle, speed: 560, radius: 13, life: 3, aoe: 38, mult: 1.15, crit: 0.12, power: st.Magic, magic: true, aim: false}
			switch wp.ID {
			case "basic_staff":
				sh.speed, sh.aoe = 540, 34
			case "crimson_staff":
				sh.speed, sh.aoe = 580, 62
			case "emerald_staff":
				sh.speed, sh.aoe, sh.pierce = 680, 44, true
			}
			shoot(sh)
		case "bow":
			c.f.cd[skillID] = 0.12
			sh := Shot{owner: c, speed: 780, radius: 10, life: 2, mult: 1.15, crit: 0.22, power: st.ATK}
			switch wp.ID {
			case "hunter_bow":
				sh.speed = 840
			case "star_bow":
				sh.speed, sh.pierce = 900, true
			}
			// นัดที่ 3 ของคอมโบยิง 3 ดอกเหมือนฝั่งเกม
			if time.Since(c.f.lastShot) > 1100*time.Millisecond {
				c.f.combo = 0
			}
			c.f.lastShot = time.Now()
			spread := []float64{0}
			if c.f.combo == 2 {
				spread, sh.mult = []float64{-0.16, 0, 0.16}, 1.05
			}
			c.f.combo = (c.f.combo + 1) % 3
			for _, off := range spread {
				sh.a = angle + off
				shoot(sh)
			}
		default:
			c.f.cd[skillID] = 0.12
			front := []*Monster{}
			for _, m := range within(c.state.MapID, px, py, 100) {
				mx, my := center(m)
				diff := math.Remainder(math.Atan2(my-py, mx-px)-angle, 2*math.Pi)
				if math.Abs(diff) <= 1.4 || math.Hypot(mx-px, my-py) < 44 {
					front = append(front, m)
				}
			}
			add(front, st.ATK, 1.2, 0.15, false)
		}
		return hits
	}
	cds := map[string]float64{"fire_strike": 3.2, "water_ball": 2.4, "thunder_shock": 4.2, "heal": 5.5, "area_heal": 8, "croc_tail": 3.5, "flying_knee": 3}
	c.f.cd[skillID] = cds[skillID] * Clamp(100/math.Max(25, float64(st.Cast)), 0.45, 1.2) * 0.9
	switch sk.Type {
	case "heal", "area_heal":
		amt := int(math.Round(float64(st.Magic)*sk.Multiplier)) + 15
		for _, o := range others {
			if o == c || (sk.Type == "area_heal" && math.Hypot(o.state.X-c.state.X, o.state.Y-c.state.Y) <= 220) {
				o.f.HP = min(o.f.MaxHP, o.f.HP+amt)
			}
		}
	default:
		switch sk.ID {
		case "thunder_shock": // ลำสายฟ้าเส้นตรง ยาว 560 กว้าง 44
			line := []*Monster{}
			for _, m := range within(c.state.MapID, px, py, 640) {
				mx, my := center(m)
				along := (mx-px)*math.Cos(angle) + (my-py)*math.Sin(angle)
				side := math.Abs((my-py)*math.Cos(angle) - (mx-px)*math.Sin(angle))
				if along >= 0 && along <= 560 && side <= 22+float64(m.def.Size)/2 {
					line = append(line, m)
				}
			}
			add(visible(c, line), st.Magic, sk.Multiplier, 0.25, true)
			return hits
		case "croc_tail": // โจมตีรอบตัว
			add(within(c.state.MapID, px, py, 130), st.ATK, sk.Multiplier, 0.2, false)
			return hits
		case "flying_knee": // Halfmoon Slash: ฟันครึ่งวงด้านหน้า
			front := []*Monster{}
			for _, m := range within(c.state.MapID, px, py, 170) {
				mx, my := center(m)
				if math.Abs(math.Remainder(math.Atan2(my-py, mx-px)-angle, 2*math.Pi)) <= math.Pi/2 {
					front = append(front, m)
				}
			}
			add(front, st.ATK, sk.Multiplier, 0.25, false)
			return hits
		}
		sh := Shot{owner: c, a: angle, speed: 520, radius: 16, life: 3, aoe: 50, mult: sk.Multiplier, crit: 0.12, power: st.Magic, magic: true, aim: true}
		switch sk.ID {
		case "fire_strike":
			for i, off := range []float64{-0.2, 0, 0.2} {
				f := sh
				f.a, f.aim, f.radius, f.aoe = angle+off, i == 1, 13, 54
				if i == 1 {
					f.radius, f.aoe = 18, 82
				}
				shoot(f)
			}
		case "water_ball":
			sh.speed, sh.radius, sh.aoe, sh.slow, sh.pierce, sh.aim = 560, 20, 56, 2.2, true, false
			shoot(sh)
		default:
			shoot(sh)
		}
	}
	return hits
}


func spawnMob(mapID string) {
	m, _ := GetMap(mapID)
	defs := []MonsterDef{}
	for _, d := range GetMonsters() {
		if slices.Contains(m.Monsters, d.ID) {
			defs = append(defs, d)
		}
	}
	for i := 0; i < 30 && len(defs) > 0; i++ {
		d := defs[rand.Intn(len(defs))]
		x, y := 100+rand.Float64()*float64(m.Width-220), 120+rand.Float64()*float64(m.Height-240)
		// ห้ามเกิดใกล้จุดวาปและจุดเกิด
		near := math.Hypot(x-m.SpawnX, y-m.SpawnY) < 350
		for _, w := range m.Warps {
			near = near || math.Hypot(x-w.X, y-w.Y) < 350
		}
		if near || solidAt(mapID, x+float64(d.Size)/2, y+float64(d.Size)-10) {
			continue
		}
		mobs = append(mobs, &Monster{Map: mapID, UID: nextUID, ID: d.ID, HP: d.MaxHP, X: x, Y: y, State: "wander", def: d})
		nextUID++
		return
	}
}

func spawnBoss(mapID, bossID string) {
	m, ok := GetMap(mapID)
	if !ok {
		return
	}
	var def MonsterDef
	found := false
	for _, d := range GetMonsters() {
		if d.ID == bossID {
			def = d
			found = true
			break
		}
	}
	if !found {
		return
	}
	x, y := float64(m.Width)/2-float64(def.Size)/2, float64(m.Height)/2-float64(def.Size)/2
	tries := 40
	if m.BossX > 0 && m.BossY > 0 { // แมพที่กำหนดจุดเกิดบอสไว้ ไม่ต้องสุ่ม
		x, y = m.BossX-float64(def.Size)/2, m.BossY-float64(def.Size)/2
		tries = 0
	}
	for i := 0; i < tries; i++ {
		tx := 220 + rand.Float64()*float64(m.Width-440)
		ty := 220 + rand.Float64()*float64(m.Height-440)
		near := math.Hypot(tx-m.SpawnX, ty-m.SpawnY) < 420
		for _, w := range m.Warps {
			near = near || math.Hypot(tx-w.X, ty-w.Y) < 420
		}
		if near || solidAt(mapID, tx+float64(def.Size)/2, ty+float64(def.Size)-10) {
			continue
		}
		x, y = tx, ty
		break
	}
	mobs = append(mobs, &Monster{Map: mapID, UID: nextUID, ID: def.ID, HP: def.MaxHP, X: x, Y: y, State: "wander", def: def, boss: true})
	nextUID++
}

// ต้องล็อก usersMu อยู่ตอนเรียก
func grantExp(c *Client, u *User, exp int) {
	u.Exp += exp
	for u.Exp >= u.Level*50 {
		u.Exp -= u.Level * 50
		u.Level++
		c.f.MaxHP = 100 + (u.Level-1)*20 + c.f.bonusHP()
		c.f.HP = c.f.MaxHP
	}
}

// ลบมอนที่ตายและให้รางวัลคนฆ่า
func reap(killer *Client) {
	alive := mobs[:0]
	for _, m := range mobs {
		if m.HP > 0 {
			alive = append(alive, m)
			continue
		}
		if isDungeon(m.Map) {
			// ในดันไม่เกิดใหม่
		} else if m.boss {
			respawns = append(respawns, respawn{25.0, m.Map, m.ID})
		} else {
			respawns = append(respawns, respawn{3.8 + rand.Float64()*2.2, m.Map, ""})
		}
		if isDungeon(m.Map) {
			if m.boss {
				giveCoins(m.Map, coinPerBoss)
			} else {
				giveCoins(m.Map, coinPerMob)
			}
			if r := killer.f.run; r != nil && !killer.f.dead {
				killer.f.heal(r.levels[upSteal] * upStealHP)
			}
		}
		usersMu.Lock()
		u := users[killer.handle]
		if !isDungeon(m.Map) { // ในดันได้ EXP และ Gold ตอนจบชั้นเท่านั้น
			u.Gold += m.def.Gold
			grantExp(killer, u, m.def.Exp)
		}
		usersMu.Unlock()
	}
	mobs = alive
}

func moveMob(m *Monster, dt float64) {
	nx, ny := m.X+m.VX*dt, m.Y+m.VY*dt
	s := float64(m.def.Size)
	if !solidAt(m.Map, nx+s/2, ny+s-10) {
		m.X, m.Y = nx, ny
		return
	}
	if !strings.HasPrefix(m.Map, "dg_sv_") {
		return
	}
	// ชนกำแพง: ไถลตามแกนที่ยังไปได้ ทิศสำรองยึดตาม UID จะได้ไม่เดินกลับไปกลับมา
	speed := math.Hypot(m.VX, m.VY)
	side := speed
	if m.UID%2 == 0 {
		side = -speed
	}
	if !solidAt(m.Map, nx+s/2, m.Y+s-10) && math.Abs(m.VX) > speed*0.3 {
		m.X = nx
	} else if !solidAt(m.Map, m.X+s/2, ny+s-10) && math.Abs(m.VY) > speed*0.3 {
		m.Y = ny
	} else if y := m.Y + side*dt; !solidAt(m.Map, m.X+s/2, y+s-10) && math.Abs(m.VX) > math.Abs(m.VY) {
		m.Y = y
	} else if x := m.X + side*dt; !solidAt(m.Map, x+s/2, m.Y+s-10) {
		m.X = x
	}
}

func tick(dt float64, list []*Client) {
	for i := len(respawns) - 1; i >= 0; i-- {
		if respawns[i].t -= dt; respawns[i].t <= 0 {
			r := respawns[i]
			respawns = append(respawns[:i], respawns[i+1:]...)
			if r.bossID != "" {
				spawnBoss(r.mapID, r.bossID)
			} else {
				spawnMob(r.mapID)
			}
		}
	}
	for _, c := range list {
		c.f.invuln -= dt
		c.f.dashC -= dt
		for k := range c.f.cd {
			c.f.cd[k] -= dt
		}
	}
	for _, m := range mobs {
		m.attack -= dt
		m.Slow = math.Max(0, m.Slow-dt)
		speed := float64(m.def.Speed)
		if m.Slow > 0 {
			speed /= 2
		}
		var target *Client
		var dx, dy float64
		best := 280.0
		if m.boss {
			best = 420.0
		}
		if strings.HasPrefix(m.Map, "dg_sv_") {
			best = math.MaxFloat64
		}
		s := float64(m.def.Size)
		for _, c := range list {
			if c.state.MapID != m.Map {
				continue
			}
			x, y := c.state.X+drawSize/2-(m.X+s/2), c.state.Y+drawSize*0.6-(m.Y+s*0.6)
			if d := math.Hypot(x, y); d < best {
				target, dx, dy, best = c, x, y, d
			}
		}
		switch {
		case m.State == "windup":
			m.VX, m.VY = 0, 0
			if m.Timer -= dt; m.Timer <= 0 {
				hitR := 64.0
				if m.boss {
					hitR = 88.0
				}
				for _, c := range list {
					if c.state.MapID == m.Map && c.f.invuln <= 0 && math.Hypot(c.state.X+drawSize/2-m.WX, c.state.Y+drawSize*0.6-m.WY) <= hitR {
						st, _ := userStats(c.handle)
						st = c.f.buffed(st)
						dmg := max(1, m.def.ATK-st.DEF)
						c.f.HP -= dmg
						c.f.taken += dmg
						c.f.invuln = 0.55
						if c.f.HP <= 0 {
							c.f.HP = c.f.MaxHP
							c.f.dead = isDungeon(c.state.MapID)
						}
					}
				}
				m.State, m.attack = "chase", 1.5
			}
		case target != nil:
			m.State, m.VX, m.VY = "chase", 0, 0
			atkRange := 76.0
			if m.boss {
				atkRange = 104.0
			}
			if best <= atkRange && m.attack <= 0 {
				m.State, m.Timer = "windup", 0.58
				m.WX, m.WY = target.state.X+drawSize/2, target.state.Y+drawSize*0.6
			} else if best > 52 {
				if strings.HasPrefix(m.Map, "dg_sv_") {
					if ux, uy, ok := svSteer(m.Map, m.X+s/2, m.Y+s-10, target.state.X+drawSize/2, target.state.Y+drawSize-8); ok {
						dx, dy = ux*best, uy*best
					}
				}
				m.VX, m.VY = dx/best*speed, dy/best*speed
				moveMob(m, dt)
			}
		default:
			m.State = "wander"
			if m.Timer -= dt; m.Timer <= 0 {
				a := rand.Float64() * 2 * math.Pi
				m.Timer = 1.4 + rand.Float64()*1.8
				m.VX, m.VY = math.Cos(a)*speed*0.45, math.Sin(a)*speed*0.45
			}
			// บอสที่มีจุดเกิด เดินออกไปไกลให้เดินกลับ
			if home, _ := GetMap(m.Map); m.boss && home.BossX > 0 {
				hx, hy := home.BossX-(m.X+s/2), home.BossY-(m.Y+s/2)
				if d := math.Hypot(hx, hy); d > 300 {
					m.VX, m.VY = hx/d*speed*0.45, hy/d*speed*0.45
				}
			}
			moveMob(m, dt)
		}
	}
}

func allClients() []*Client {
	clientsMu.RLock()
	defer clientsMu.RUnlock()
	list := []*Client{}
	for _, c := range clients {
		list = append(list, c)
	}
	return list
}

func runGame() {
	frame := 0
	for id, m := range maps {
		for i := 0; i < m.MobCount; i++ {
			spawnMob(id)
		}
		for _, bid := range m.Bosses {
			spawnBoss(id, bid)
		}
	}
	for range time.Tick(50 * time.Millisecond) {
		gameMu.Lock()
		list := allClients()
		if len(list) > 0 {
			tick(0.05, list)
		}
		struck := stepShots(0.05, list)
		tickDungeons(0.05, list)
		// จำลอง 20 ครั้ง/วินาที แต่ส่งสถานะ 10 ครั้ง/วินาที ฝั่งเกมเกลี่ยการเคลื่อนที่เอง
		frame++
		out := make([][]byte, len(list))
		if frame%2 == 0 {
			for i, c := range list {
				usersMu.RLock()
				out[i] = encodeState(c, users[c.handle])
				usersMu.RUnlock()
				c.f.taken = 0
			}
		}
		queued := flushOutbox()
		gameMu.Unlock()
		for _, send := range queued {
			send()
		}
		for i, c := range list {
			if out[i] != nil {
				_ = c.sendBinary(out[i])
			}
			if len(struck[c]) > 0 {
				_ = c.sendJSON(map[string]any{"type": "hits", "hits": struck[c]})
			}
		}
	}
}