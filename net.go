package main

// โปรโตคอล binary (little-endian) สำหรับข้อมูลที่ส่งถี่ ต้องตรงกับ js/net.js
import (
	"encoding/binary"
	"github.com/gorilla/websocket"
	"math"
	"slices"
	"time"
)

const (
	pktMove  = 1 // เข้า: เดิน | ออก: สถานะเกม
	pktPeer  = 2
	pktPos   = 3
	pktState = 1
)

var dirs = []string{"south", "south-east", "east", "north-east", "north", "north-west", "west", "south-west"}

var le = binary.LittleEndian

func u16(v float64) uint16 { return uint16(Clamp(math.Round(v), 0, 65535)) }
func i8(v float64) byte    { return byte(int8(Clamp(math.Round(v), -127, 127))) }

func (c *Client) sendBinary(b []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(time.Second))
	return c.conn.WriteMessage(websocket.BinaryMessage, b)
}

// มอน 18 ตัว + ข้อมูลผู้เล่น = ประมาณ 340 byte
func encodeState(c *Client, u *User) []byte {
	list := mobsOn(c.state.MapID)
	b := []byte{pktState, byte(len(list))}
	for _, m := range list {
		kind := slices.IndexFunc(monsters, func(d MonsterDef) bool { return d.ID == m.ID })
		state := byte(0)
		switch m.State {
		case "chase":
			state = 1
		case "windup":
			state = 2
		}
		b = le.AppendUint16(b, uint16(m.UID))
		b = append(b, byte(kind))
		b = le.AppendUint16(b, u16(float64(m.HP)))
		b = le.AppendUint16(b, u16(m.X))
		b = le.AppendUint16(b, u16(m.Y))
		b = append(b, i8(m.VX), i8(m.VY), state, byte(Clamp(m.Timer*100, 0, 255)), byte(Clamp(m.Slow*10, 0, 255)))
		b = le.AppendUint16(b, u16(m.WX))
		b = le.AppendUint16(b, u16(m.WY))
	}
	st := c.f.buffed(ComputeEffectiveStats(u))
	for _, v := range []int{c.f.HP, c.f.MaxHP, u.Level, c.f.taken, st.ATK, st.Magic, st.DEF, st.MDEF, st.Speed, st.Cast} {
		b = le.AppendUint16(b, u16(float64(v)))
	}
	b = le.AppendUint32(b, uint32(u.Exp))
	b = le.AppendUint32(b, uint32(u.Cash))
	return le.AppendUint32(b, uint32(u.Gold))
}

func dirFlags(s PlayerState) byte {
	f := byte(max(0, slices.Index(dirs, s.Dir)))
	if s.IsMoving {
		f |= 0x80
	}
	return f
}

func encodePos(kind byte, pid uint16, s PlayerState) []byte {
	b := []byte{kind}
	if kind == pktPeer {
		b = le.AppendUint16(b, pid)
	}
	b = le.AppendUint16(b, u16(s.X))
	b = le.AppendUint16(b, u16(s.Y))
	return append(b, dirFlags(s), s.Aim)
}

// ขาเข้า: [1][x u16][y u16][flags][aim]
func handleMove(c *Client, b []byte) {
	if len(b) != 7 || b[0] != pktMove {
		return
	}
	gameMu.Lock()
	ok := applyMove(c, float64(le.Uint16(b[1:])), float64(le.Uint16(b[3:])))
	c.state.Dir = dirs[int(b[5]&0x7f)%len(dirs)]
	c.state.IsMoving = b[5]&0x80 != 0
	c.state.Aim = b[6]
	s := c.state
	var warp *Warp
	if ok {
		warp = warpAt(s)
	}
	if warp != nil {
		changeMap(c, *warp) // ปลดล็อกข้างใน
		return
	}
	gameMu.Unlock()
	if !ok {
		_ = c.sendBinary(encodePos(pktPos, 0, s))
	}
	peer := encodePos(pktPeer, s.PID, s)
	for _, o := range mapClients(s.MapID) {
		if o != c {
			_ = o.sendBinary(peer)
		}
	}
}
