package main

// สำรอง/โหลดข้อมูลผู้เล่นกับ Google Sheet (ใช้ service account)
import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	sheetID, sheetTab   string
	saEmail, saTokenURL string
	saKey               *rsa.PrivateKey
	accessToken         string
	tokenExpiry         time.Time
	sheetMu             sync.Mutex // กันอัปโหลดซ้อนกัน
	lastUploaded        [32]byte
	sheetClient         = &http.Client{Timeout: 20 * time.Second}
)

// คอลัมน์ A-F ไว้ดู, คอลัมน์ G (data) คือข้อมูลจริงที่ใช้โหลดกลับ
var sheetHeader = []any{"handle", "level", "exp", "cash", "map_id", "created_at", "data"}

// เรียกหลัง loadUsers() ถ้าไม่ได้ตั้ง GOOGLE_SHEET_ID จะใช้แค่ users.json เหมือนเดิม
func initSheets() {
	sheetID = os.Getenv("GOOGLE_SHEET_ID")
	if sheetID == "" {
		log.Println("ไม่ได้ตั้ง GOOGLE_SHEET_ID: ข้าม Google Sheet")
		return
	}
	sheetTab = os.Getenv("SHEET_TAB")
	if sheetTab == "" {
		sheetTab = "data_player"
	}
	// ถ้าต่อไม่ได้ให้หยุดเลย กันเอาข้อมูลเก่าในเครื่องไปทับ Sheet
	if err := loadServiceAccount(); err != nil {
		log.Fatal("อ่าน key ของ service account ไม่ได้: ", err)
	}
	if err := loadFromSheet(); err != nil {
		log.Fatal("โหลดจาก Google Sheet ไม่ได้: ", err)
	}
	syncSheets()
	go func() {
		for range time.Tick(time.Minute) {
			syncSheets()
		}
	}()
}

func loadServiceAccount() error {
	// บน host ใส่ JSON ทั้งก้อนใน GOOGLE_CREDENTIALS_JSON ได้
	raw := []byte(os.Getenv("GOOGLE_CREDENTIALS_JSON"))
	if len(raw) == 0 {
		path := os.Getenv("GOOGLE_CREDENTIALS_FILE")
		if path == "" {
			path = "credentials.json"
		}
		var err error
		if raw, err = os.ReadFile(path); err != nil {
			return err
		}
	}
	var sa struct {
		Email    string `json:"client_email"`
		Key      string `json:"private_key"`
		TokenURL string `json:"token_uri"`
	}
	if err := json.Unmarshal(raw, &sa); err != nil {
		return err
	}
	block, _ := pem.Decode([]byte(sa.Key))
	if block == nil {
		return errors.New("private_key ไม่ถูกต้อง")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return err
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return errors.New("private_key ไม่ใช่ RSA")
	}
	saEmail, saTokenURL, saKey = sa.Email, sa.TokenURL, key
	return nil
}

func getToken() (string, error) {
	if accessToken != "" && time.Now().Before(tokenExpiry) {
		return accessToken, nil
	}
	enc := base64.RawURLEncoding
	now := time.Now().Unix()
	claims, _ := json.Marshal(map[string]any{
		"iss": saEmail, "aud": saTokenURL, "iat": now, "exp": now + 3600,
		"scope": "https://www.googleapis.com/auth/spreadsheets",
	})
	unsigned := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, saKey, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	res, err := sheetClient.PostForm(saTokenURL, url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"},
		"assertion":  {unsigned + "." + enc.EncodeToString(sig)},
	})
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	var out struct {
		Token string `json:"access_token"`
	}
	if res.StatusCode != http.StatusOK || json.Unmarshal(body, &out) != nil || out.Token == "" {
		return "", fmt.Errorf("ขอ token ไม่ได้: %s %s", res.Status, body)
	}
	accessToken, tokenExpiry = out.Token, time.Now().Add(50*time.Minute)
	return accessToken, nil
}

func sheetRequest(method, rng, query string, payload []byte) ([]byte, error) {
	token, err := getToken()
	if err != nil {
		return nil, err
	}
	u := "https://sheets.googleapis.com/v4/spreadsheets/" + sheetID + "/values/" +
		url.PathEscape("'"+strings.ReplaceAll(sheetTab, "'", "''")+"'!"+rng) + query
	req, err := http.NewRequest(method, u, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := sheetClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err == nil && res.StatusCode != http.StatusOK {
		err = fmt.Errorf("%s %s", res.Status, body)
	}
	return body, err
}

// ถ้า Sheet มีข้อมูล จะใช้ Sheet เป็นหลัก / ถ้าว่าง จะอัปโหลดของในเครื่องขึ้นไป
func loadFromSheet() error {
	body, err := sheetRequest(http.MethodGet, "A2:G", "", nil)
	if err != nil {
		return err
	}
	var out struct {
		Values [][]string `json:"values"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return err
	}
	loaded := map[string]*User{}
	for i, row := range out.Values {
		if len(row) == 0 {
			continue
		}
		var u User
		if len(row) < 7 || json.Unmarshal([]byte(row[6]), &u) != nil || u.Handle == "" {
			return fmt.Errorf("แถว %d ข้อมูลในคอลัมน์ data เสีย", i+2)
		}
		ensureDefaults(&u)
		loaded[strings.ToLower(u.Handle)] = &u
	}
	if len(loaded) == 0 {
		return nil
	}
	usersMu.Lock()
	defer usersMu.Unlock()
	if old, err := os.ReadFile(usersFile); err == nil {
		if err := os.WriteFile(usersFile+".bak", old, 0600); err != nil {
			return err
		}
	}
	users = loaded
	saveUsersLocked()
	log.Printf("โหลดผู้เล่น %d คนจาก Google Sheet\n", len(loaded))
	return nil
}

func sheetRows() ([]byte, error) {
	usersMu.RLock()
	defer usersMu.RUnlock()
	keys := make([]string, 0, len(users))
	for k := range users {
		keys = append(keys, k)
	}
	// เรียงตามวันสมัคร คนใหม่ต่อท้าย
	sort.Slice(keys, func(i, j int) bool {
		a, b := users[keys[i]], users[keys[j]]
		if a.CreatedAt != b.CreatedAt {
			return a.CreatedAt < b.CreatedAt
		}
		return keys[i] < keys[j]
	})
	rows := [][]any{sheetHeader}
	for _, k := range keys {
		u := users[k]
		data, err := json.Marshal(u)
		if err != nil {
			return nil, err
		}
		rows = append(rows, []any{u.Handle, u.Level, u.Exp, u.Cash, u.MapID, u.CreatedAt, string(data)})
	}
	return json.Marshal(map[string]any{"values": rows})
}

// อัปโหลดเฉพาะตอนข้อมูลเปลี่ยน ถ้าพลาดจะลองใหม่รอบหน้า
func syncSheets() {
	if sheetID == "" {
		return
	}
	sheetMu.Lock()
	defer sheetMu.Unlock()
	payload, err := sheetRows()
	if err != nil {
		log.Println("เตรียมข้อมูล Sheet ไม่ได้:", err)
		return
	}
	sum := sha256.Sum256(payload)
	if sum == lastUploaded {
		return
	}
	// RAW: ไม่ให้ Sheet ตีความข้อความเป็นสูตร
	if _, err := sheetRequest(http.MethodPut, "A1", "?valueInputOption=RAW", payload); err != nil {
		log.Println("บันทึกลง Google Sheet ไม่ได้:", err)
		return
	}
	lastUploaded = sum
	log.Println("บันทึกลง Google Sheet แล้ว")
}