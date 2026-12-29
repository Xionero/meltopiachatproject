package main

import (
	"encoding/json"
	"math/rand"
	"net/http"
	"slices"
)

// Atk = % ATK/Magic, Basic = % ดาเมจโจมตีปกติ, Skill = % ดาเมจ/ฮีลของสกิล
type Pet struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Rarity string `json:"rarity"`
	Atk    int    `json:"atk"`
	Basic  int    `json:"basic"`
	Skill  int    `json:"skill"`
}

const petEggCost = 1000

var petRefund = map[string]int{"common": 60, "rare": 120, "epic": 250, "legendary": 600}

var petList = []Pet{
	{"slime_green", "สไลม์ใบไม้", "common", 3, 2, 2},
	{"cat_orange", "แมวส้ม", "common", 2, 5, 1},
	{"bird_blue", "นกฟ้า", "common", 2, 1, 5},
	{"bunny_white", "กระต่ายขาว", "common", 4, 2, 1},
	{"slime_blue", "สไลม์วารี", "rare", 6, 4, 8},
	{"cat_black", "แมวเงา", "rare", 6, 10, 3},
	{"fox_red", "จิ้งจอกแดง", "rare", 8, 6, 5},
	{"bird_fire", "นกเพลิง", "epic", 11, 8, 15},
	{"bunny_moon", "กระต่ายจันทรา", "epic", 14, 10, 9},
	{"dragon_green", "มังกรหยก", "epic", 12, 15, 8},
	{"fox_spirit", "จิ้งจอกเก้าแสง", "legendary", 20, 16, 25},
	{"dragon_gold", "มังกรทอง", "legendary", 25, 22, 18},
}

func findPet(id string) Pet {
	for _, p := range petList {
		if p.ID == id {
			return p
		}
	}
	return Pet{}
}

// สุ่มความแรร์: 60 / 28 / 10 / 2
func rollPet() Pet {
	n, rarity := rand.Intn(100), "common"
	switch {
	case n < 2:
		rarity = "legendary"
	case n < 12:
		rarity = "epic"
	case n < 40:
		rarity = "rare"
	}
	pool := []Pet{}
	for _, p := range petList {
		if p.Rarity == rarity {
			pool = append(pool, p)
		}
	}
	return pool[rand.Intn(len(pool))]
}

func handlePet(w http.ResponseWriter, r *http.Request) {
	var req struct{ Token, Action, ID string }
	if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&req) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "คำขอไม่ถูกต้อง"})
		return
	}
	key, ok := lookupToken(req.Token)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "เซสชันหมดอายุ กรุณาล็อกอินใหม่"})
		return
	}
	if req.Action == "equip" && rejectInRun(w, key) {
		return
	}
	usersMu.Lock()
	u := users[key]
	fail := ""
	var got *Pet
	refund := 0
	switch {
	case u == nil:
		fail = "ไม่พบบัญชี"
	case req.Action == "roll":
		if u.Gold < petEggCost {
			fail = "Gold ไม่พอ"
			break
		}
		u.Gold -= petEggCost
		p := rollPet()
		got = &p
		if slices.Contains(u.Pets, p.ID) {
			refund = petRefund[p.Rarity]
			u.Gold += refund
		} else {
			u.Pets = append(u.Pets, p.ID)
		}
	case req.Action == "equip":
		if req.ID != "" && !slices.Contains(u.Pets, req.ID) {
			fail = "ยังไม่มีสัตว์เลี้ยงตัวนี้"
			break
		}
		u.Equipped.Pet = req.ID
	}
	if fail != "" {
		usersMu.Unlock()
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fail})
		return
	}
	eq, handle := u.Equipped, u.Handle
	resp := map[string]any{"pets": petList, "owned": append([]string{}, u.Pets...), "equipped": eq,
		"gold": u.Gold, "cost": petEggCost, "got": got, "refund": refund, "effective_stats": ComputeEffectiveStats(u)}
	usersMu.Unlock()

	if req.Action == "equip" {
		clientsMu.Lock()
		if c, online := clients[key]; online {
			c.state.Equipped = eq
		}
		clientsMu.Unlock()
		broadcast(WSMessage{Type: "equip", Handle: handle, Equipped: &eq}, key)
	}
	writeJSON(w, http.StatusOK, resp)
}
