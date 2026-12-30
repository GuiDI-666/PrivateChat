package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"privatechat/internal/config"
	"privatechat/internal/store"
)

func doJSON(t *testing.T, client *http.Client, method, url, token string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("new req: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func dialWS(t *testing.T, baseURL, token string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/ws?token=" + token
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	// Drain sys.welcome
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _, err = conn.ReadMessage()
	if err != nil {
		t.Fatalf("ws welcome read: %v", err)
	}
	return conn
}

func readUntilType(t *testing.T, conn *websocket.Conn, wantType string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(deadline)
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("wait %s failed: %v", wantType, err)
		}
		var pkt map[string]any
		_ = json.Unmarshal(data, &pkt)
		if pkt["type"] == wantType {
			return pkt
		}
	}
	t.Fatalf("timed out waiting for %s", wantType)
	return nil
}

func TestEndToEndFlow(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	cfg.MsgTTLHours = 24
	cfg.MediaTTLHours = 24
	cfg.GroupFileTTLDays = 7

	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("store open: %v", err)
	}
	defer st.Close()

	srv := NewServer(cfg, st, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// 1. Register Alice (first user => superadmin) and Bob
	code, resA := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "alice", "password": "password123", "nickname": "Alice",
	})
	if code != 201 {
		t.Fatalf("register alice: %d %v", code, resA)
	}
	tokA := resA["token"].(string)
	userA := resA["user"].(map[string]any)
	if userA["role"] != "superadmin" {
		t.Fatalf("expected first user superadmin, got %v", userA["role"])
	}
	uidA := int64(userA["id"].(float64))

	code, resB := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "bob", "password": "password123", "nickname": "Bob",
	})
	if code != 201 {
		t.Fatalf("register bob: %d %v", code, resB)
	}
	tokB := resB["token"].(string)
	uidB := int64(resB["user"].(map[string]any)["id"].(float64))

	// 2. Friend request + accept
	code, frRes := doJSON(t, client, "POST", ts.URL+"/api/friends/requests", tokA, map[string]any{
		"to_user_id": uidB, "greeting": "hi bob",
	})
	if code != 201 {
		t.Fatalf("friend req: %d %v", code, frRes)
	}
	frID := int64(frRes["request"].(map[string]any)["id"].(float64))
	code, _ = doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/friends/requests/%d/handle", frID), tokB, map[string]bool{"accept": true})
	if code != 200 {
		t.Fatalf("accept friend: %d", code)
	}

	// 3. Create group + Bob joins by invite code
	code, gRes := doJSON(t, client, "POST", ts.URL+"/api/groups", tokA, map[string]string{
		"name": "开黑小队", "description": "私有测试群",
	})
	if code != 201 {
		t.Fatalf("create group: %d %v", code, gRes)
	}
	gObj := gRes["group"].(map[string]any)
	gid := int64(gObj["id"].(float64))
	invCode := gObj["invite_code"].(string)

	code, jRes := doJSON(t, client, "POST", ts.URL+"/api/groups/join", tokB, map[string]string{"invite_code": invCode})
	if code != 200 || jRes["status"] != "joined" {
		t.Fatalf("bob join group: %d %v", code, jRes)
	}

	// 4. WebSocket DM & Group message + built-in bot /roll + /poll
	wsA := dialWS(t, ts.URL, tokA)
	defer wsA.Close()
	wsB := dialWS(t, ts.URL, tokB)
	defer wsB.Close()

	// Alice sends DM to Bob
	if err := wsA.WriteJSON(map[string]any{
		"type": "msg.send",
		"payload": map[string]any{
			"client_msg_id": "dm_1",
			"target_type":   "dm",
			"target_id":     uidB,
			"kind":          "text",
			"body":          "你好 Bob",
		},
	}); err != nil {
		t.Fatalf("ws send dm: %v", err)
	}
	dmPkt := readUntilType(t, wsB, "msg.deliver")
	dmMsg := dmPkt["payload"].(map[string]any)
	if dmMsg["body"] != "你好 Bob" {
		t.Fatalf("unexpected dm body: %v", dmMsg["body"])
	}
	// Verify 24h TTL set on message
	if int64(dmMsg["expires_at"].(float64))-int64(dmMsg["created_at"].(float64)) != 24*3600 {
		t.Fatalf("dm msg ttl != 24h")
	}

	// Alice triggers /roll in group
	if err := wsA.WriteJSON(map[string]any{
		"type": "msg.send",
		"payload": map[string]any{
			"client_msg_id": "grp_roll_1",
			"target_type":   "group",
			"target_id":     gid,
			"kind":          "text",
			"body":          "/roll 2d6",
		},
	}); err != nil {
		t.Fatalf("ws send roll: %v", err)
	}
	// Wait for Bob to receive both user msg and bot reply
	gotBot := false
	for i := 0; i < 6; i++ {
		pkt := readUntilType(t, wsB, "msg.deliver")
		p := pkt["payload"].(map[string]any)
		if p["sender_kind"] == "bot" && strings.Contains(p["body"].(string), "2d6") {
			gotBot = true
			break
		}
	}
	if !gotBot {
		t.Fatalf("did not receive built-in bot /roll reply")
	}

	// 5. Upload group file & verify 7d TTL + access control + SVG XSS protection
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("scope", "group_file")
	_ = mw.WriteField("target_type", "group")
	_ = mw.WriteField("target_id", fmt.Sprintf("%d", gid))
	part, _ := mw.CreateFormFile("file", "note.svg")
	_, _ = part.Write([]byte("<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script></svg>"))
	_ = mw.Close()
	req, _ := http.NewRequest("POST", ts.URL+"/api/files/upload", &buf)
	req.Header.Set("Authorization", "Bearer "+tokA)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	fResp, err := client.Do(req)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	defer fResp.Body.Close()
	if fResp.StatusCode != 201 {
		b, _ := io.ReadAll(fResp.Body)
		t.Fatalf("upload status %d: %s", fResp.StatusCode, string(b))
	}
	var upOut map[string]any
	_ = json.NewDecoder(fResp.Body).Decode(&upOut)
	fObj := upOut["file"].(map[string]any)
	fid := fObj["id"].(string)
	ttl := int64(fObj["expires_at"].(float64)) - int64(fObj["created_at"].(float64))
	if ttl != 7*86400 {
		t.Fatalf("expected group file 7d ttl, got %ds", ttl)
	}

	// Download SVG must force attachment + nosniff (XSS safe)
	dlReq, _ := http.NewRequest("GET", ts.URL+"/api/files/"+fid, nil)
	dlReq.Header.Set("Authorization", "Bearer "+tokB)
	dlResp, err := client.Do(dlReq)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	defer dlResp.Body.Close()
	if !strings.HasPrefix(dlResp.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("expected svg forced download attachment, got %q", dlResp.Header.Get("Content-Disposition"))
	}
	if dlResp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected nosniff header")
	}

	// Third stranger user cannot access group file or messages
	code, resC := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "charlie", "password": "password123", "nickname": "Charlie",
	})
	if code != 201 {
		t.Fatalf("register charlie: %d", code)
	}
	tokC := resC["token"].(string)
	stReq, _ := http.NewRequest("GET", ts.URL+"/api/files/"+fid, nil)
	stReq.Header.Set("Authorization", "Bearer "+tokC)
	stResp, _ := client.Do(stReq)
	_ = stResp.Body.Close()
	if stResp.StatusCode != 403 {
		t.Fatalf("expected stranger 403 on group file, got %d", stResp.StatusCode)
	}
	code, _ = doJSON(t, client, "GET", ts.URL+fmt.Sprintf("/api/messages?target_type=group&target_id=%d", gid), tokC, nil)
	if code != 403 {
		t.Fatalf("expected stranger 403 on group msgs, got %d", code)
	}

	// 6. External Bot API permission gating
	code, botRes := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/bots", gid), tokA, map[string]any{
		"name": "测试Bot", "permissions": []string{"send_msg"},
	})
	if code != 201 {
		t.Fatalf("create bot: %d %v", code, botRes)
	}
	botTok := botRes["token"].(string)
	code, _ = doJSON(t, client, "POST", ts.URL+"/api/bot/v1/send_msg", botTok, map[string]string{"message": "hello from bot"})
	if code != 200 {
		t.Fatalf("bot send_msg: %d", code)
	}
	code, _ = doJSON(t, client, "POST", ts.URL+"/api/bot/v1/mute", botTok, map[string]any{"user_id": uidB, "mute_mins": 5})
	if code != 403 {
		t.Fatalf("expected bot without mute perm to get 403, got %d", code)
	}

	// 7. System status & manual cleanup
	code, sysRes := doJSON(t, client, "GET", ts.URL+"/api/system/status", tokA, nil)
	if code != 200 {
		t.Fatalf("system status: %d", code)
	}
	if int64(sysRes["stats"].(map[string]any)["group_file_count"].(float64)) != 1 {
		t.Fatalf("expected 1 group file in status, got %v", sysRes["stats"])
	}
	_ = filepath.Join(tmp, "privatechat.db")
	_ = uidA
	code, _ = doJSON(t, client, "POST", ts.URL+"/api/admin/cleanup", tokB, nil)
	if code != 403 {
		t.Fatalf("expected non-superadmin cleanup 403, got %d", code)
	}
	code, _ = doJSON(t, client, "POST", ts.URL+"/api/admin/cleanup", tokA, nil)
	if code != 200 {
		t.Fatalf("expected superadmin cleanup 200, got %d", code)
	}
}
