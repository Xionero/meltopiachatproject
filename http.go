package main

import (
	"encoding/json"
	"net/http"
)

func withCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func handleMapAPI(w http.ResponseWriter, r *http.Request) {
	mapID := r.URL.Query().Get("id")
	if mapID == "" {
		mapID = DefaultMapID()
	}
	m, ok := GetMap(mapID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "ไม่พบแมพ"})
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func handleMonstersAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, GetMonsters())
}
func handleSkillsAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, GetSkills())
}
func handleItemsAPI(w http.ResponseWriter, r *http.Request) { writeJSON(w, http.StatusOK, GetItems()) }
func handleWeaponsAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, GetWeapons())
}
