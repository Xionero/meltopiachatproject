package main

import (
	"encoding/json"
	"log"
	"os"
	"regexp"
	"sync"
)

const usersFile = "users.json"

var (
	usersMu         sync.RWMutex
	users           = make(map[string]*User)
	usersDirty      bool
	saveImmediately bool
	handleRegex     = regexp.MustCompile(`^@[a-zA-Z0-9._-]{3,30}$`)
	pinRegex        = regexp.MustCompile(`^[0-9]{4}$`)
)

func loadUsers() {
	usersMu.Lock()
	defer usersMu.Unlock()

	data, err := os.ReadFile(usersFile)
	if err != nil {
		if os.IsNotExist(err) {
			saveUsersLocked()
			return
		}
		log.Fatal("อ่าน users.json ไม่ได้:", err)
	}
	if err := json.Unmarshal(data, &users); err != nil {
		log.Fatal("ไฟล์ users.json พัง:", err)
	}

	migrated := false
	for _, u := range users {
		if ensureDefaults(u) {
			migrated = true
		}
	}
	if migrated {
		saveUsersLocked()
		log.Println("อัปเกรดบัญชีเก่าเข้าโครงสร้างล่าสุดแล้ว")
	}
	log.Printf("โหลดข้อมูลผู้ใช้ %d บัญชีเข้า RAM\n", len(users))
}

func saveUsersLocked() {
	data, err := json.MarshalIndent(users, "", "  ")
	if err != nil {
		log.Println("Marshal users error:", err)
		return
	}
	tmpFile := usersFile + ".tmp"
	if err := os.WriteFile(tmpFile, data, 0644); err != nil {
		log.Println("เขียน users.json.tmp ไม่ได้:", err)
		return
	}
	if err := os.Rename(tmpFile, usersFile); err != nil {
		log.Println("Rename users.json ไม่ได้:", err)
		return
	}
	usersDirty = false
}

func markUsersDirtyLocked() {
	usersDirty = true
	if saveImmediately {
		saveUsersLocked()
	}
}
