package main

import (
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

func loadEnv(filename string) {
	data, err := os.ReadFile(filename)
	if err != nil {
		log.Println("ไม่พบไฟล์ .env (ใช้ค่าเริ่มต้นแทน)")
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			os.Setenv(strings.TrimSpace(parts[0]), strings.Trim(strings.TrimSpace(parts[1]), `"'`))
		}
	}
}

func main() {
	loadEnv(".env")

	loadAllData()
	initSheets()
	initGM()
	go runGame()

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	http.HandleFunc("/api/register", withCORS(handleRegister))
	http.HandleFunc("/api/login", withCORS(handleLogin))
	http.HandleFunc("/api/logout", withCORS(handleLogout))
	http.HandleFunc("/api/map", withCORS(handleMapAPI))
	http.HandleFunc("/api/monsters", withCORS(handleMonstersAPI))
	http.HandleFunc("/api/skills", withCORS(handleSkillsAPI))
	http.HandleFunc("/api/items", withCORS(handleItemsAPI))
	http.HandleFunc("/api/weapons", withCORS(handleWeaponsAPI))
	http.HandleFunc("/api/unlock", withCORS(handleUnlock))
	http.HandleFunc("/api/unlock_weapon", withCORS(handleUnlockWeapon))
	http.HandleFunc("/api/equip", withCORS(handleEquip))
	http.HandleFunc("/api/unlock_skill", withCORS(handleUnlockSkill))
	http.HandleFunc("/api/equip_skills", withCORS(handleEquipSkills))
	http.HandleFunc("/api/rename", withCORS(handleRename))
	http.HandleFunc("/api/pet", withCORS(handlePet))
	http.HandleFunc("/ws", handleWS)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	go func() {
		log.Printf("🚀 Game Server (RAM + Google Sheet) รันที่ :%s\n", port)
		if err := http.ListenAndServe(":"+port, nil); err != nil {
			log.Fatal(err)
		}
	}()

	<-sigCh
	gameMu.Lock() // จ่ายรางวัลดันที่ยังค้างก่อนบันทึก
	for _, c := range allClients() {
		settleRun(c)
	}
	gameMu.Unlock()
	syncSheets()
	log.Println("ปิดเซิร์ฟเวอร์เรียบร้อย")
}