package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type Warp struct {
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
	R  float64 `json:"r"`
	To string  `json:"to"`
	TX float64 `json:"tx"`
	TY float64 `json:"ty"`
}

type MapData struct {
	Theme     string   `json:"theme"`
	Safe      bool     `json:"safe"`
	SpawnX    float64  `json:"spawn_x"`
	SpawnY    float64  `json:"spawn_y"`
	Monsters  []string `json:"monsters"`
	MobCount  int      `json:"mob_count"`
	Bosses    []string `json:"bosses"`
	BossX     float64  `json:"boss_x,omitempty"` // จุดเกิดบอส (0 = สุ่ม)
	BossY     float64  `json:"boss_y,omitempty"`
	Warps     []Warp   `json:"warps"`
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Width     int      `json:"width"`
	Height    int      `json:"height"`
	TileSize  int      `json:"tile_size"`
	Collision []string `json:"collision"`
	Dungeon   *DungeonInfo `json:"dungeon,omitempty"`
}

type MonsterDef struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	MaxHP int    `json:"max_hp"`
	ATK   int    `json:"atk"`
	DEF   int    `json:"def"`
	MDEF  int    `json:"mdef"`
	Speed int    `json:"speed"`
	Size  int    `json:"size"`
	Exp   int    `json:"exp"`
	Gold  int    `json:"gold"`
	Boss  bool   `json:"boss,omitempty"`
}

type Skill struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	Multiplier float64 `json:"multiplier"`
	BaseCastMs int     `json:"base_cast_ms"`
	Price      int     `json:"price"`
	Currency   string  `json:"currency,omitempty"` // "gold" หรือ "cash" (ว่าง = cash)
	Desc       string  `json:"desc"`
	Sound      string  `json:"sound"`
}


type ItemDef struct {
	ID       string `json:"id"`
	Slot     string `json:"slot"`
	Name     string `json:"name"`
	Price    int    `json:"price"`
	Currency string `json:"currency,omitempty"`
}


type WeaponDef struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Price    int    `json:"price"`
	Currency string `json:"currency,omitempty"`
	ATK      int    `json:"atk"`
	Magic    int    `json:"magic"`
	Cast     int    `json:"cast"`
	Speed    int    `json:"speed"`
}

const dataDir = "data"

var (
	maps       = make(map[string]*MapData)
	monsters   = make([]MonsterDef, 0)
	items      = make([]ItemDef, 0)
	itemsMap   = make(map[string]ItemDef)
	skills     = make([]Skill, 0)
	skillsMap  = make(map[string]Skill)
	weapons    = make([]WeaponDef, 0)
	weaponsMap = make(map[string]WeaponDef)
)

func readJSONFile(filename string, target interface{}) {
	path := filepath.Join(dataDir, filename)
	raw, err := os.ReadFile(path)
	if err != nil {
		log.Fatalf("❌ ไม่พบไฟล์ %s: %v", path, err)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		log.Fatalf("❌ ไฟล์ %s รูปแบบ JSON ไม่ถูกต้อง: %v", path, err)
	}
}

func loadAllData() {
	readJSONFile("items.json", &items)
	itemsMap = make(map[string]ItemDef, len(items))
	for _, it := range items {
		itemsMap[it.ID] = it
	}

	readJSONFile("weapons.json", &weapons)
	weaponsMap = make(map[string]WeaponDef, len(weapons))
	for _, w := range weapons {
		weaponsMap[w.ID] = w
	}

	readJSONFile("maps.json", &maps)
	for id, m := range maps {
		raw, err := os.ReadFile(filepath.Join(dataDir, "collision", id+".txt"))
		if err == nil {
			m.Collision = strings.Fields(string(raw))
		} else { // ไม่มีไฟล์ = เดินได้ทั้งแมพ
			for i := 0; i < m.Height/10; i++ {
				m.Collision = append(m.Collision, strings.Repeat("0", m.Width/10))
			}
		}
	}
	readJSONFile("monsters.json", &monsters)

	readJSONFile("skills.json", &skills)
	skillsMap = make(map[string]Skill, len(skills))
	for _, sk := range skills {
		skillsMap[sk.ID] = sk
	}

	log.Printf("📦 โหลดจาก %s/: ชุด %d | อาวุธ %d | แมพ %d | มอน %d | สกิล %d\n",
		dataDir, len(items), len(weapons), len(maps), len(monsters), len(skills))
}

// แมพดันถูกเพิ่ม/ลบระหว่างเกมรัน จึงต้องล็อก
var mapsMu sync.RWMutex

func putMap(m *MapData) {
	mapsMu.Lock()
	defer mapsMu.Unlock()
	maps[m.ID] = m
}

func delMap(id string) {
	mapsMu.Lock()
	defer mapsMu.Unlock()
	delete(maps, id)
}

func dungeonIDs() []string {
	mapsMu.RLock()
	defer mapsMu.RUnlock()
	out := []string{}
	for id := range maps {
		if isDungeon(id) {
			out = append(out, id)
		}
	}
	return out
}

func GetMap(id string) (*MapData, bool) {
	mapsMu.RLock()
	defer mapsMu.RUnlock()
	m, ok := maps[id]
	return m, ok
}

func DefaultMapID() string {
	if _, ok := maps["town"]; ok {
		return "town"
	}
	for id := range maps {
		return id
	}
	return ""
}

func GetMonsters() []MonsterDef { return monsters }
func GetItems() []ItemDef       { return items }
func GetItem(id string) (ItemDef, bool) {
	it, ok := itemsMap[id]
	return it, ok
}
func GetWeapons() []WeaponDef { return weapons }
func GetWeapon(id string) (WeaponDef, bool) {
	w, ok := weaponsMap[id]
	return w, ok
}
func GetSkills() []Skill { return skills }
func GetSkill(id string) (Skill, bool) {
	sk, ok := skillsMap[id]
	return sk, ok
}

func DefaultUnlockedIDs() []string {
	out := make([]string, 0)
	for _, it := range items {
		if it.Price <= 0 {
			out = append(out, it.ID)
		}
	}
	return out
}

func DefaultEquipped() Equipped {
	eq := Equipped{EyeStyle: "normal"}
	for _, it := range items {
		if it.Price <= 0 {
			if it.Slot == "hair" && eq.Hair == "" {
				eq.Hair = it.ID
			} else if it.Slot == "clothes" && eq.Clothes == "" {
				eq.Clothes = it.ID
			}
		}
	}
	return eq
}

func DefaultUnlockedWeaponIDs() []string {
	out := make([]string, 0)
	for _, w := range weapons {
		if w.Price <= 0 {
			out = append(out, w.ID)
		}
	}
	return out
}

func DefaultUnlockedSkillIDs() []string {
	out := make([]string, 0)
	for _, sk := range skills {
		if sk.Price <= 0 {
			out = append(out, sk.ID)
		}
	}
	return out
}

func DefaultEquippedSkills() []string {
	first := ""
	for _, sk := range skills {
		if sk.Price <= 0 {
			first = sk.ID
			break
		}
	}
	return []string{first, "", ""}
}

func Clamp(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}
