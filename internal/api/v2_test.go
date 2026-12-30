package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gorilla/websocket"

	"privatechat/internal/config"
	"privatechat/internal/store"
)

func TestV2FeaturesAndBotWS(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	cfg.VoiceMode = "sfu"
	cfg.SingleSession = false // Exercise optional multi-device revoke APIs

	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("store open: %v", err)
	}
	defer st.Close()

	srv := NewServer(cfg, st, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// Register Alice & Bob
	_, resA := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "alice2", "password": "password123", "nickname": "Alice2",
	})
	tokA := resA["token"].(string)
	_, resB := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "bob2", "password": "password123", "nickname": "Bob2",
	})
	tokB := resB["token"].(string)
	uidB := int64(resB["user"].(map[string]any)["id"].(float64))

	// 1. Device sessions management (login second session for Alice, then revoke others)
	_, login2 := doJSON(t, client, "POST", ts.URL+"/api/auth/login", "", map[string]string{
		"account": "alice2", "password": "password123",
	})
	tokA2 := login2["token"].(string)
	code, sessRes := doJSON(t, client, "GET", ts.URL+"/api/auth/sessions", tokA, nil)
	if code != 200 || len(sessRes["sessions"].([]any)) != 2 {
		t.Fatalf("expected 2 sessions, got code=%d res=%v", code, sessRes)
	}
	code, revRes := doJSON(t, client, "POST", ts.URL+"/api/auth/sessions/revoke-others", tokA, nil)
	if code != 200 || int(revRes["revoked"].(float64)) != 1 {
		t.Fatalf("expected 1 revoked, got %v", revRes)
	}
	code, _ = doJSON(t, client, "GET", ts.URL+"/api/auth/me", tokA2, nil)
	if code != 401 {
		t.Fatalf("expected revoked token to return 401, got %d", code)
	}

	// 2. Friend + group rename + pin/mute + group bans list/unban
	_, frRes := doJSON(t, client, "POST", ts.URL+"/api/friends/requests", tokA, map[string]any{"to_user_id": uidB})
	frID := int64(frRes["request"].(map[string]any)["id"].(float64))
	doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/friends/requests/%d/handle", frID), tokB, map[string]bool{"accept": true})
	code, _ = doJSON(t, client, "PATCH", ts.URL+fmt.Sprintf("/api/friends/%d", uidB), tokA, map[string]string{"remark": "小博", "group_name": "游戏开黑"})
	if code != 200 {
		t.Fatalf("update friend: %d", code)
	}
	code, _ = doJSON(t, client, "PATCH", ts.URL+"/api/friends/groups/rename", tokA, map[string]string{"old_name": "游戏开黑", "new_name": "常用开黑"})
	if code != 200 {
		t.Fatalf("rename friend group: %d", code)
	}
	pinned := true
	code, _ = doJSON(t, client, "POST", ts.URL+"/api/conversations/meta", tokA, map[string]any{"target_type": "dm", "target_id": uidB, "pinned": pinned})
	if code != 200 {
		t.Fatalf("pin conv: %d", code)
	}

	// 3. RTC SFU config endpoint
	code, rtcCfg := doJSON(t, client, "GET", ts.URL+"/api/rtc/config", tokA, nil)
	if code != 200 || rtcCfg["mode"] != "sfu" {
		t.Fatalf("expected sfu mode, got %d %v", code, rtcCfg)
	}

	// 4. Create group, invite Bob, ban/list/unban, test message search
	_, gRes := doJSON(t, client, "POST", ts.URL+"/api/groups", tokA, map[string]string{"name": "V2测试群"})
	gObj := gRes["group"].(map[string]any)
	gid := int64(gObj["id"].(float64))
	invCode := gObj["invite_code"].(string)
	doJSON(t, client, "POST", ts.URL+"/api/groups/join", tokB, map[string]string{"invite_code": invCode})

	// Kick & ban Bob
	code, _ = doJSON(t, client, "DELETE", ts.URL+fmt.Sprintf("/api/groups/%d/members/%d?ban=1", gid, uidB), tokA, nil)
	if code != 200 {
		t.Fatalf("kick ban bob: %d", code)
	}
	code, bansRes := doJSON(t, client, "GET", ts.URL+fmt.Sprintf("/api/groups/%d/bans", gid), tokA, nil)
	if code != 200 || len(bansRes["bans"].([]any)) != 1 {
		t.Fatalf("expected 1 banned user, got %v", bansRes)
	}
	code, _ = doJSON(t, client, "POST", ts.URL+"/api/groups/join", tokB, map[string]string{"invite_code": invCode})
	if code != 403 {
		t.Fatalf("expected banned user blocked 403, got %d", code)
	}
	code, _ = doJSON(t, client, "DELETE", ts.URL+fmt.Sprintf("/api/groups/%d/bans/%d", gid, uidB), tokA, nil)
	if code != 200 {
		t.Fatalf("unban bob: %d", code)
	}
	code, _ = doJSON(t, client, "POST", ts.URL+"/api/groups/join", tokB, map[string]string{"invite_code": invCode})
	if code != 200 {
		t.Fatalf("expected unbanned bob rejoin 200, got %d", code)
	}

	// 5. External Bot /ws/bot gateway + upload_temp_media
	_, botRes := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/bots", gid), tokA, map[string]any{
		"name":         "WS机器人",
		"trigger_mode": "mention_or_slash",
		"permissions":  []string{"send_msg", "upload_temp_media"},
	})
	botTok := botRes["token"].(string)

	// Upload temp media via bot API
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	p, _ := mw.CreateFormFile("file", "botimg.png")
	_, _ = p.Write([]byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a})
	_ = mw.Close()
	req, _ := http.NewRequest("POST", ts.URL+"/api/bot/v1/upload_temp_media", &buf)
	req.Header.Set("Authorization", "Bearer "+botTok)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	mResp, err := client.Do(req)
	if err != nil {
		t.Fatalf("bot upload media: %v", err)
	}
	raw, _ := io.ReadAll(mResp.Body)
	_ = mResp.Body.Close()
	if mResp.StatusCode != 201 {
		t.Fatalf("bot media status %d: %s", mResp.StatusCode, string(raw))
	}

	// Connect bot to /ws/bot and Alice to /ws
	wsBotURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/bot?token=" + botTok
	botWS, _, err := websocket.DefaultDialer.Dial(wsBotURL, nil)
	if err != nil {
		t.Fatalf("bot ws dial: %v", err)
	}
	defer botWS.Close()

	wsA := dialWS(t, ts.URL, tokA)
	defer wsA.Close()

	// Alice mentions @WS机器人 in group
	_ = wsA.WriteJSON(map[string]any{
		"type": "msg.send",
		"payload": map[string]any{
			"client_msg_id": "bot_trig_1",
			"target_type":   "group",
			"target_id":     gid,
			"kind":          "text",
			"body":          "你好 @WS机器人 搜索关键词XYZ",
		},
	})
	_ = botWS.SetReadDeadline(time.Now().Add(4 * time.Second))
	_, evBytes, err := botWS.ReadMessage()
	if err != nil {
		t.Fatalf("bot ws did not receive trigger: %v", err)
	}
	var ev map[string]any
	_ = json.Unmarshal(evBytes, &ev)
	if !strings.Contains(ev["body"].(string), "关键词XYZ") {
		t.Fatalf("unexpected bot event: %v", ev)
	}

	// Server message search
	code, sr := doJSON(t, client, "GET", ts.URL+fmt.Sprintf("/api/messages/search?target_type=group&target_id=%d&q=XYZ", gid), tokA, nil)
	if code != 200 || len(sr["messages"].([]any)) != 1 {
		t.Fatalf("expected 1 search hit, got %d %v", code, sr)
	}

	// 6. Verify updating ONLY announcement does NOT emit unmute system message
	code, _ = doJSON(t, client, "PATCH", ts.URL+fmt.Sprintf("/api/groups/%d", gid), tokA, map[string]any{
		"announcement": "周末开黑8点集合",
		"mute_all":     false, // unchanged from false!
	})
	if code != 200 {
		t.Fatalf("update announcement: %d", code)
	}
	code, msgRes := doJSON(t, client, "GET", ts.URL+fmt.Sprintf("/api/messages?target_type=group&target_id=%d&limit=50", gid), tokA, nil)
	if code != 200 {
		t.Fatalf("list group msgs: %d", code)
	}
	annCount, muteCount := 0, 0
	for _, item := range msgRes["messages"].([]any) {
		body := item.(map[string]any)["body"].(string)
		if strings.Contains(body, "周末开黑8点集合") {
			annCount++
		}
		if strings.Contains(body, "解除全员禁言") {
			muteCount++
		}
	}
	if annCount != 1 || muteCount != 0 {
		t.Fatalf("expected 1 announcement notice and 0 spurious unmute notices, got ann=%d mute=%d", annCount, muteCount)
	}

	// 7. Security: allow_at_all enforcement on backend for non-admin member
	wsB := dialWS(t, ts.URL, tokB)
	defer wsB.Close()
	_ = wsB.WriteJSON(map[string]any{
		"type": "msg.send",
		"payload": map[string]any{
			"client_msg_id": "at_all_blocked",
			"target_type":   "group",
			"target_id":     gid,
			"kind":          "text",
			"body":          "大家快看 @全体成员",
		},
	})
	errPkt := readUntilType(t, wsB, "sys.error")
	if errPkt["payload"].(map[string]any)["code"] != "FORBIDDEN" {
		t.Fatalf("expected FORBIDDEN for non-admin @全体成员, got %v", errPkt)
	}

	// 8. Performance/Correctness: ListConversations reflects pinned=true from single-query map
	code, convRes := doJSON(t, client, "GET", ts.URL+"/api/conversations", tokA, nil)
	if code != 200 {
		t.Fatalf("list convs: %d", code)
	}
	foundPinned := false
	for _, c := range convRes["conversations"].([]any) {
		m := c.(map[string]any)
		if m["target_type"] == "dm" && int64(m["target_id"].(float64)) == uidB && m["pinned"] == true {
			foundPinned = true
		}
	}
	if !foundPinned {
		t.Fatalf("expected DM conversation with bob to have pinned=true")
	}

	// 9. Security: login brute-force lockout (10 bad attempts -> 429)
	for i := 0; i < 10; i++ {
		c, _ := doJSON(t, client, "POST", ts.URL+"/api/auth/login", "", map[string]string{
			"account": "alice2", "password": "wrong-password",
		})
		if c != 401 {
			t.Fatalf("attempt %d expected 401, got %d", i, c)
		}
	}
	c, _ := doJSON(t, client, "POST", ts.URL+"/api/auth/login", "", map[string]string{
		"account": "alice2", "password": "wrong-password",
	})
	if c != 429 {
		t.Fatalf("expected 429 after 10 failed logins, got %d", c)
	}

	// 10. Round 2 Security: stranger cannot join private group voice room or eavesdrop
	_, resC := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "charlie2", "password": "password123", "nickname": "Charlie2",
	})
	tokC := resC["token"].(string)
	wsC := dialWS(t, ts.URL, tokC)
	defer wsC.Close()
	_ = wsC.WriteJSON(map[string]any{
		"type":    "rtc.join",
		"payload": map[string]any{"room_id": fmt.Sprintf("group:%d", gid)},
	})
	errRoom := readUntilType(t, wsC, "sys.error")
	if errRoom["payload"].(map[string]any)["code"] != "FORBIDDEN" {
		t.Fatalf("expected stranger rtc.join FORBIDDEN, got %v", errRoom)
	}

	// 11. Round 2 Security: SSRF webhook URL rejected immediately on bot create
	code, badBot := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/bots", gid), tokA, map[string]any{
		"name": "EvilBot", "webhook_url": "http://169.254.169.254/latest/meta-data",
	})
	if code != 400 || badBot["error"] != "INVALID_WEBHOOK" {
		t.Fatalf("expected 400 INVALID_WEBHOOK, got %d %v", code, badBot)
	}

	// 12. Round 2 Security: revoking session kicks live WebSocket immediately
	_, loginB2 := doJSON(t, client, "POST", ts.URL+"/api/auth/login", "", map[string]string{
		"account": "bob2", "password": "password123",
	})
	tokB2 := loginB2["token"].(string)
	wsB2 := dialWS(t, ts.URL, tokB2)
	defer wsB2.Close()
	code, _ = doJSON(t, client, "POST", ts.URL+"/api/auth/sessions/revoke-others", tokB, nil)
	if code != 200 {
		t.Fatalf("revoke bob others: %d", code)
	}
	kickPkt := readUntilType(t, wsB2, "sys.kick")
	if kickPkt["type"] != "sys.kick" {
		t.Fatalf("expected live wsB2 to receive sys.kick")
	}

	// 13. Round 2 Security/Data: invalid avatar_url rejected
	code, _ = doJSON(t, client, "PATCH", ts.URL+"/api/users/me", tokA, map[string]string{
		"avatar_url": "javascript:alert(1)",
	})
	if code != 400 {
		t.Fatalf("expected javascript avatar_url rejected 400, got %d", code)
	}

	// 14. Round 2 Leak Check: dissolving group physically deletes its files from disk
	var fbuf bytes.Buffer
	fmw := multipart.NewWriter(&fbuf)
	_ = fmw.WriteField("scope", "group_file")
	_ = fmw.WriteField("target_type", "group")
	_ = fmw.WriteField("target_id", fmt.Sprintf("%d", gid))
	fp, _ := fmw.CreateFormFile("file", "bye.txt")
	_, _ = fp.Write([]byte("delete-me-with-group"))
	_ = fmw.Close()
	freq, _ := http.NewRequest("POST", ts.URL+"/api/files/upload", &fbuf)
	freq.Header.Set("Authorization", "Bearer "+tokA)
	freq.Header.Set("Content-Type", fmw.FormDataContentType())
	fresp, _ := client.Do(freq)
	var fjson map[string]any
	_ = json.NewDecoder(fresp.Body).Decode(&fjson)
	_ = fresp.Body.Close()
	gfid := fjson["file"].(map[string]any)["id"].(string)

	code, _ = doJSON(t, client, "DELETE", ts.URL+fmt.Sprintf("/api/groups/%d", gid), tokA, nil)
	if code != 200 {
		t.Fatalf("dissolve group: %d", code)
	}
	if _, err := st.GetFileByID(gfid); err != store.ErrNotFound {
		t.Fatalf("expected dissolved group file metadata deleted, got %v", err)
	}
}

func TestSingleSessionDuplicateLoginKick(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	if !cfg.SingleSession {
		t.Fatalf("expected default SingleSession=true")
	}
	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("store open: %v", err)
	}
	defer st.Close()
	srv := NewServer(cfg, st, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// Register A and open live WS #1
	code, regA := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "single_alice", "password": "password123", "nickname": "SingleAlice",
	})
	if code != 201 {
		t.Fatalf("register: %d %v", code, regA)
	}
	tokA1 := regA["token"].(string)
	ws1 := dialWS(t, ts.URL, tokA1)
	defer ws1.Close()

	// Second login for same user kicks old DB session and live WS #1 immediately
	code, login2 := doJSON(t, client, "POST", ts.URL+"/api/auth/login", "", map[string]string{
		"account": "single_alice", "password": "password123",
	})
	if code != 200 || login2["kicked_previous"] != true {
		t.Fatalf("expected login2 200 with kicked_previous=true, got %d %v", code, login2)
	}
	tokA2 := login2["token"].(string)
	kickPkt := readUntilType(t, ws1, "sys.kick")
	if kickPkt["type"] != "sys.kick" {
		t.Fatalf("expected ws1 to receive sys.kick, got %v", kickPkt)
	}
	code, _ = doJSON(t, client, "GET", ts.URL+"/api/auth/me", tokA1, nil)
	if code != 401 {
		t.Fatalf("expected old token tokA1 revoked (401), got %d", code)
	}
	code, sessRes := doJSON(t, client, "GET", ts.URL+"/api/auth/sessions", tokA2, nil)
	if code != 200 || len(sessRes["sessions"].([]any)) != 1 {
		t.Fatalf("expected strictly 1 session for single_alice, got %d %v", code, sessRes)
	}

	// Duplicate WebSocket with the EXACT SAME token also evicts older connection without offline drop
	ws2a := dialWS(t, ts.URL, tokA2)
	defer ws2a.Close()
	ws2b := dialWS(t, ts.URL, tokA2)
	defer ws2b.Close()
	kickSame := readUntilType(t, ws2a, "sys.kick")
	if kickSame["type"] != "sys.kick" {
		t.Fatalf("expected same-token ws2a kicked, got %v", kickSame)
	}
	if srv.Hub().OnlineCount() != 1 {
		t.Fatalf("expected OnlineCount=1 after exclusive replace, got %d", srv.Hub().OnlineCount())
	}
	_ = ws2b.WriteJSON(map[string]any{"type": "sys.ping", "id": "p1"})
	pong := readUntilType(t, ws2b, "sys.pong")
	if pong["type"] != "sys.pong" {
		t.Fatalf("expected ws2b still alive and answering pong, got %v", pong)
	}

	// Concurrent burst logins for B leave strictly 1 session in SQLite
	_, regB := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "single_bob", "password": "password123", "nickname": "SingleBob",
	})
	uidB := int64(regB["user"].(map[string]any)["id"].(float64))
	done := make(chan string, 4)
	for i := 0; i < 4; i++ {
		go func() {
			c, body := doJSON(t, client, "POST", ts.URL+"/api/auth/login", "", map[string]string{
				"account": "single_bob", "password": "password123",
			})
			if c != 200 {
				t.Errorf("concurrent login failed: %d %v", c, body)
				done <- ""
				return
			}
			done <- body["token"].(string)
		}()
	}
	for i := 0; i < 4; i++ {
		<-done
	}
	sessionsB, err := st.ListUserSessions(uidB)
	if err != nil || len(sessionsB) != 1 {
		t.Fatalf("expected strictly 1 session after concurrent login burst, got %d (err=%v)", len(sessionsB), err)
	}
}

func TestWebClientDisabledByDefault(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	if cfg.EnableWebClient {
		t.Fatalf("expected default EnableWebClient=false")
	}
	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("store open: %v", err)
	}
	defer st.Close()
	fakeFS := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<html>web-ui</html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log(1)")},
	}

	srv := NewServer(cfg, st, fakeFS)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	resp, err := ts.Client().Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on / when web client disabled, got %d", resp.StatusCode)
	}
	resp2, err := ts.Client().Get(ts.URL + "/assets/app.js")
	if err != nil {
		t.Fatalf("GET /assets/app.js: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on /assets/app.js when web client disabled, got %d", resp2.StatusCode)
	}
	code, health := doJSON(t, ts.Client(), "GET", ts.URL+"/api/system/health", "", nil)
	if code != 200 || health["web_client_enabled"] != false {
		t.Fatalf("expected health 200 with web_client_enabled=false, got %d %v", code, health)
	}

	// Explicitly enabling web client serves SPA normally
	cfgOn := cfg
	cfgOn.EnableWebClient = true
	srvOn := NewServer(cfgOn, st, fakeFS)
	tsOn := httptest.NewServer(srvOn.Handler())
	defer tsOn.Close()
	respOn, err := tsOn.Client().Get(tsOn.URL + "/")
	if err != nil {
		t.Fatalf("GET / enabled: %v", err)
	}
	_ = respOn.Body.Close()
	if respOn.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on / when web client enabled, got %d", respOn.StatusCode)
	}
}
