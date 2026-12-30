package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"privatechat/internal/hub"
	"privatechat/internal/store"
)

// Minimal valid 1x1 PNG bytes for avatar upload tests.
var tinyPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func uploadMultipart(t *testing.T, c *http.Client, url, token string, fields map[string]string, fileField, fileName, contentType string, content []byte) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fileField, fileName))
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	part, err := mw.CreatePart(h)
	if err != nil {
		t.Fatalf("create multipart part: %v", err)
	}
	_, _ = part.Write(content)
	_ = mw.Close()

	req, err := http.NewRequest("POST", url, &buf)
	if err != nil {
		t.Fatalf("new upload request: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("do upload: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestAvatarIDORCannotDeleteVictimFile(t *testing.T) {
	_, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, rVictim := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "sec_victim", "password": "password123", "nickname": "Victim",
	})
	tokVictim := rVictim["token"].(string)

	_, rAttacker := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "sec_attacker", "password": "password123", "nickname": "Attacker",
	})
	tokAttacker := rAttacker["token"].(string)

	// Victim creates a group and uploads a group file
	_, cgVictim := doJSON(t, c, "POST", ts.URL+"/api/groups", tokVictim, map[string]string{"name": "VictimGrp"})
	victimGID := int64(cgVictim["group"].(map[string]any)["id"].(float64))

	code, upRes := uploadMultipart(t, c, ts.URL+"/api/files/upload", tokVictim, map[string]string{
		"scope":       "group_file",
		"target_type": "group",
		"target_id":   fmt.Sprintf("%d", victimGID),
	}, "file", "secret.txt", "text/plain", []byte("sensitive victim data"))
	if code != 201 {
		t.Fatalf("victim upload failed: %d %v", code, upRes)
	}
	victimFile := upRes["file"].(map[string]any)
	victimFileID := victimFile["id"].(string)
	victimFileURL := victimFile["url"].(string)

	// Attacker tries to set victim's file URL as attacker's avatar_url
	code, _ = doJSON(t, c, "PATCH", ts.URL+"/api/users/me", tokAttacker, map[string]any{
		"avatar_url": victimFileURL,
	})
	if code != 400 {
		t.Fatalf("expected 400 rejecting foreign avatar_url, got %d", code)
	}

	// Attacker tries to set external tracking URL as avatar_url
	code, _ = doJSON(t, c, "PATCH", ts.URL+"/api/users/me", tokAttacker, map[string]any{
		"avatar_url": "https://evil.example/pixel.png",
	})
	if code != 400 {
		t.Fatalf("expected 400 rejecting external avatar_url, got %d", code)
	}

	// Attacker creates own group and tries to set victim's file URL as group avatar_url
	_, cgAtt := doJSON(t, c, "POST", ts.URL+"/api/groups", tokAttacker, map[string]string{"name": "AttGrp"})
	attGID := int64(cgAtt["group"].(map[string]any)["id"].(float64))

	code, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d", ts.URL, attGID), tokAttacker, map[string]any{
		"avatar_url": victimFileURL,
	})
	if code != 400 {
		t.Fatalf("expected 400 rejecting foreign group avatar_url, got %d", code)
	}

	// Victim's file must still exist intact
	if _, err := st.GetFileByID(victimFileID); err != nil {
		t.Fatalf("victim file was deleted or corrupted: %v", err)
	}

	// Legitimate avatar upload still works and replaces previous own avatar safely
	code, av1 := uploadMultipart(t, c, ts.URL+"/api/files/upload", tokAttacker, map[string]string{
		"scope": "avatar",
	}, "file", "a1.png", "image/png", tinyPNG)
	if code != 201 {
		t.Fatalf("attacker own avatar upload failed: %d %v", code, av1)
	}
	av1ID := av1["file"].(map[string]any)["id"].(string)

	code, av2 := uploadMultipart(t, c, ts.URL+"/api/files/upload", tokAttacker, map[string]string{
		"scope": "avatar",
	}, "file", "a2.png", "image/png", tinyPNG)
	if code != 201 {
		t.Fatalf("attacker second avatar upload failed: %d %v", code, av2)
	}
	if _, err := st.GetFileByID(av1ID); err == nil {
		t.Fatalf("old owned avatar %s should be cleaned up after replacement", av1ID)
	}
}

func TestIPSpoofingCannotBypassLoginRateLimit(t *testing.T) {
	srv, _, _ := setupAuditServer(t)
	h := srv.Handler()

	// Register a target user
	regBody := `{"account":"rl_target","password":"password123","nickname":"Target"}`
	req := httptest.NewRequest("POST", "/api/auth/register", strings.NewReader(regBody))
	req.RemoteAddr = "198.51.100.10:12345"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 201 {
		t.Fatalf("register failed: %d %s", w.Code, w.Body.String())
	}

	// Attacker from public IP rotates X-Forwarded-For on every attempt trying to evade rate limit
	blocked := false
	for i := 0; i < 12; i++ {
		body := `{"account":"rl_target","password":"wrongpassword"}`
		r := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(body))
		r.RemoteAddr = "203.0.113.55:44321"
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("1.2.3.%d", i+1))
		r.Header.Set("X-Real-IP", fmt.Sprintf("5.6.7.%d", i+1))
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		if rw.Code == http.StatusTooManyRequests {
			blocked = true
			break
		}
	}
	if !blocked {
		t.Fatalf("expected attacker rotating X-Forwarded-For from public IP to be rate-limited (429)")
	}
}

func TestLegacyPollVoteCrossGroupIDORBlocked(t *testing.T) {
	srv, _, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "poll_a", "password": "password123", "nickname": "A",
	})
	tok1 := r1["token"].(string)
	uid1 := int64(r1["user"].(map[string]any)["id"].(float64))

	_, r2 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "poll_b", "password": "password123", "nickname": "B",
	})
	tok2 := r2["token"].(string)
	uid2 := int64(r2["user"].(map[string]any)["id"].(float64))

	_, cg1 := doJSON(t, c, "POST", ts.URL+"/api/groups", tok1, map[string]string{"name": "GrpA"})
	gid1 := int64(cg1["group"].(map[string]any)["id"].(float64))
	_, cg2 := doJSON(t, c, "POST", ts.URL+"/api/groups", tok2, map[string]string{"name": "GrpB"})
	gid2 := int64(cg2["group"].(map[string]any)["id"].(float64))

	reply := srv.bots.HandleBuiltinCommand(gid1, uid1, "A", "/poll Lunch | Pizza | Sushi")
	if reply == nil || reply.Poll == nil {
		t.Fatalf("failed to create legacy poll in GrpA")
	}
	pollID := reply.Poll.ID

	// User B (member of GrpB, NOT GrpA) attempts to vote on GrpA's poll by supplying GrpB's group_id
	code, _ := doJSON(t, c, "POST", fmt.Sprintf("%s/api/polls/%s/vote", ts.URL, pollID), tok2, map[string]any{
		"option_index": 0,
		"group_id":     gid2,
	})
	if code != 403 {
		t.Fatalf("expected 403 for cross-group poll vote, got %d", code)
	}

	// Verify GrpA's poll was NOT mutated by User B!
	p, err := srv.bots.VotePoll(pollID, gid1, 1, uid1)
	if err != nil {
		t.Fatalf("legitimate vote failed: %v", err)
	}
	for _, v := range p.Options[0].Votes {
		if v == uid2 {
			t.Fatalf("cross-group vote from uid2=%d mutated GrpA poll before group check!", uid2)
		}
	}
}

func TestKickedMemberCannotDeleteMoveFileOrRecallMessage(t *testing.T) {
	srv, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, rOwner := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "kick_owner", "password": "password123", "nickname": "Owner",
	})
	tokOwner := rOwner["token"].(string)

	_, rMem := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "kick_mem", "password": "password123", "nickname": "Mem",
	})
	tokMem := rMem["token"].(string)
	uidMem := int64(rMem["user"].(map[string]any)["id"].(float64))

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokOwner, map[string]string{"name": "KickGrp"})
	grp := cg["group"].(map[string]any)
	gid := int64(grp["id"].(float64))
	inv := grp["invite_code"].(string)
	_, _ = doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokMem, map[string]string{"invite_code": inv})

	// Member uploads a group file and sends a message
	code, upRes := uploadMultipart(t, c, ts.URL+"/api/files/upload", tokMem, map[string]string{
		"scope":       "group_file",
		"target_type": "group",
		"target_id":   fmt.Sprintf("%d", gid),
	}, "file", "doc.txt", "text/plain", []byte("group doc"))
	if code != 201 {
		t.Fatalf("member upload failed: %d", code)
	}
	fileID := upRes["file"].(map[string]any)["id"].(string)

	memMsg, _, err := st.CreateMessage("cm_kick_1", "group", gid, uidMem, "user", nil, "text", "member msg", "{}", nil, 3600)
	if err != nil {
		t.Fatalf("create msg: %v", err)
	}

	// Owner kicks member
	code, _ = doJSON(t, c, "DELETE", fmt.Sprintf("%s/api/groups/%d/members/%d", ts.URL, gid, uidMem), tokOwner, nil)
	if code != 200 {
		t.Fatalf("kick failed: %d", code)
	}

	// Kicked ex-member cannot move or delete the group file
	code, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/files/%s/folder", ts.URL, fileID), tokMem, map[string]string{"folder": "/hacked"})
	if code != 403 {
		t.Fatalf("expected 403 moving file after kick, got %d", code)
	}
	code, _ = doJSON(t, c, "DELETE", fmt.Sprintf("%s/api/files/%s", ts.URL, fileID), tokMem, nil)
	if code != 403 {
		t.Fatalf("expected 403 deleting file after kick, got %d", code)
	}

	// Kicked ex-member cannot recall group message via WS
	exClient := &hub.Client{UserID: uidMem}
	payload, _ := json.Marshal(map[string]any{"message_id": memMsg.ID})
	srv.handleWSMsgRecall(exClient, hub.Packet{Type: "msg.recall", ID: "r_kick", Payload: payload})
	if m, _ := st.GetMessageByID(memMsg.ID); m.Recalled {
		t.Fatalf("kicked ex-member must NOT be able to recall group message")
	}
}

func TestFileDownloadSandboxedCSPAndDefaultDeny(t *testing.T) {
	_, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "csp_u1", "password": "password123", "nickname": "U1",
	})
	tok1 := r1["token"].(string)
	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tok1, map[string]string{"name": "CSPGrp"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))

	code, upRes := uploadMultipart(t, c, ts.URL+"/api/files/upload", tok1, map[string]string{
		"scope":       "group_file",
		"target_type": "group",
		"target_id":   fmt.Sprintf("%d", gid),
	}, "file", "note.txt", "text/plain", []byte("hello world"))
	if code != 201 {
		t.Fatalf("upload failed: %d", code)
	}
	fid := upRes["file"].(map[string]any)["id"].(string)

	// HEAD ?download=1 should not increment download count
	headReq, _ := http.NewRequest("HEAD", fmt.Sprintf("%s/api/files/%s?download=1", ts.URL, fid), nil)
	headReq.Header.Set("Authorization", "Bearer "+tok1)
	headResp, err := c.Do(headReq)
	if err != nil {
		t.Fatalf("HEAD failed: %v", err)
	}
	_ = headResp.Body.Close()
	if csp := headResp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
		t.Fatalf("expected sandboxed CSP on file response, got %q", csp)
	}
	if rec, _ := st.GetFileByID(fid); rec.Downloads != 0 {
		t.Fatalf("HEAD request must not increment download counter, got %d", rec.Downloads)
	}

	// GET ?download=1 increments download count and sets nosniff + sandbox CSP
	getReq, _ := http.NewRequest("GET", fmt.Sprintf("%s/api/files/%s?download=1", ts.URL, fid), nil)
	getReq.Header.Set("Authorization", "Bearer "+tok1)
	getResp, err := c.Do(getReq)
	if err != nil {
		t.Fatalf("GET failed: %v", err)
	}
	_ = getResp.Body.Close()
	if getResp.StatusCode != 200 {
		t.Fatalf("GET status: %d", getResp.StatusCode)
	}
	if rec, _ := st.GetFileByID(fid); rec.Downloads != 1 {
		t.Fatalf("expected 1 download after GET, got %d", rec.Downloads)
	}
}

func TestFileDownloadCrossOriginMediaCORPAndInlinePDF(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "corp_u1", "password": "password123", "nickname": "Owner",
	})
	tok1 := r1["token"].(string)
	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tok1, map[string]string{"name": "红岸基地"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))

	// 1. Regular JSON API endpoints must keep CORP: same-site and X-Frame-Options: DENY
	meReq, _ := http.NewRequest("GET", ts.URL+"/api/auth/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+tok1)
	meResp, err := c.Do(meReq)
	if err != nil {
		t.Fatalf("GET /api/auth/me failed: %v", err)
	}
	_ = meResp.Body.Close()
	if got := meResp.Header.Get("Cross-Origin-Resource-Policy"); got != "same-site" {
		t.Fatalf("expected JSON API CORP=same-site, got %q", got)
	}
	if got := meResp.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("expected JSON API X-Frame-Options=DENY, got %q", got)
	}

	// 2. Group avatar upload + PATCH + GET must return CORP: cross-origin so Tauri WebView2 (tauri.localhost) can render <img>
	code, avRes := uploadMultipart(t, c, ts.URL+"/api/files/upload", tok1, map[string]string{
		"scope":       "group_avatar",
		"target_type": "group",
		"target_id":   fmt.Sprintf("%d", gid),
	}, "file", "avatar.png", "image/png", tinyPNG)
	if code != 201 {
		t.Fatalf("group_avatar upload failed: %d %v", code, avRes)
	}
	avURL := avRes["file"].(map[string]any)["url"].(string)
	pCode, pRes := doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d", ts.URL, gid), tok1, map[string]any{
		"avatar_url": avURL,
	})
	if pCode != 200 || pRes["group"].(map[string]any)["avatar_url"] != avURL {
		t.Fatalf("PATCH group avatar failed: %d %v", pCode, pRes)
	}
	avResp, err := c.Get(ts.URL + avURL)
	if err != nil {
		t.Fatalf("GET group avatar failed: %v", err)
	}
	_ = avResp.Body.Close()
	if avResp.StatusCode != 200 {
		t.Fatalf("expected 200 for group avatar, got %d", avResp.StatusCode)
	}
	if got := avResp.Header.Get("Cross-Origin-Resource-Policy"); got != "cross-origin" {
		t.Fatalf("expected group avatar CORP=cross-origin for Tauri desktop <img>, got %q", got)
	}
	if csp := avResp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
		t.Fatalf("expected sandbox CSP on avatar, got %q", csp)
	}

	// 3. Inline PDF must allow Tauri/localhost framing (no X-Frame-Options: DENY, explicit frame-ancestors + CORP cross-origin)
	pdfBytes := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n")
	code, pdfRes := uploadMultipart(t, c, ts.URL+"/api/files/upload", tok1, map[string]string{
		"scope":       "group_file",
		"target_type": "group",
		"target_id":   fmt.Sprintf("%d", gid),
	}, "file", "doc.pdf", "application/pdf", pdfBytes)
	if code != 201 {
		t.Fatalf("pdf upload failed: %d %v", code, pdfRes)
	}
	pdfURL := pdfRes["file"].(map[string]any)["url"].(string)
	pdfReq, _ := http.NewRequest("GET", ts.URL+pdfURL, nil)
	pdfReq.Header.Set("Authorization", "Bearer "+tok1)
	pdfResp, err := c.Do(pdfReq)
	if err != nil {
		t.Fatalf("GET pdf failed: %v", err)
	}
	_ = pdfResp.Body.Close()
	if got := pdfResp.Header.Get("Cross-Origin-Resource-Policy"); got != "cross-origin" {
		t.Fatalf("expected PDF CORP=cross-origin, got %q", got)
	}
	if got := pdfResp.Header.Get("X-Frame-Options"); got != "" {
		t.Fatalf("expected X-Frame-Options removed for inline PDF, got %q", got)
	}
	if csp := pdfResp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'self' http://tauri.localhost") {
		t.Fatalf("expected Tauri-restricted frame-ancestors CSP on PDF, got %q", csp)
	}

	// 4. Unsafe HTML group file must keep CORP: same-site, X-Frame-Options: DENY, and attachment download
	code, htmlRes := uploadMultipart(t, c, ts.URL+"/api/files/upload", tok1, map[string]string{
		"scope":       "group_file",
		"target_type": "group",
		"target_id":   fmt.Sprintf("%d", gid),
	}, "file", "evil.html", "text/html", []byte("<html><script>alert(1)</script></html>"))
	if code != 201 {
		t.Fatalf("html group_file upload failed: %d %v", code, htmlRes)
	}
	htmlURL := htmlRes["file"].(map[string]any)["url"].(string)
	htmlReq, _ := http.NewRequest("GET", ts.URL+htmlURL, nil)
	htmlReq.Header.Set("Authorization", "Bearer "+tok1)
	htmlResp, err := c.Do(htmlReq)
	if err != nil {
		t.Fatalf("GET html file failed: %v", err)
	}
	_ = htmlResp.Body.Close()
	if got := htmlResp.Header.Get("Cross-Origin-Resource-Policy"); got != "same-site" {
		t.Fatalf("expected unsafe HTML file to keep CORP=same-site, got %q", got)
	}
	if got := htmlResp.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("expected unsafe HTML file to keep X-Frame-Options=DENY, got %q", got)
	}
	if cd := htmlResp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") {
		t.Fatalf("expected unsafe HTML Content-Disposition attachment, got %q", cd)
	}
}

func TestSessionsClientTypeAndAdminRestrictions(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	// First user (superadmin) registers as mobile
	_, rAdmin := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account":     "adm_sess",
		"password":    "password123",
		"nickname":    "Admin",
		"client_type": "mobile",
		"device_name": "Xiaomi 14",
	})
	tokAdmin := rAdmin["token"].(string)

	// Regular user registers as desktop
	_, rUser := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account":     "reg_sess",
		"password":    "password123",
		"nickname":    "Regular",
		"client_type": "desktop",
	})
	tokUser := rUser["token"].(string)

	// Sessions list must return client_type accurately
	code, sessRes := doJSON(t, c, "GET", ts.URL+"/api/auth/sessions", tokAdmin, nil)
	if code != 200 {
		t.Fatalf("list sessions failed: %d", code)
	}
	sessions := sessRes["sessions"].([]any)
	if len(sessions) != 1 || sessions[0].(map[string]any)["client_type"] != "mobile" {
		t.Fatalf("expected mobile client_type in sessions, got %v", sessions)
	}

	// /api/users/directory must be restricted to superadmin
	code, _ = doJSON(t, c, "GET", ts.URL+"/api/users/directory", tokUser, nil)
	if code != 403 {
		t.Fatalf("expected 403 for non-admin /api/users/directory, got %d", code)
	}
	code, _ = doJSON(t, c, "GET", ts.URL+"/api/users/directory", tokAdmin, nil)
	if code != 200 {
		t.Fatalf("expected 200 for superadmin /api/users/directory, got %d", code)
	}

	// /api/system/status redacts stats/db_size_bytes for regular users
	code, stUser := doJSON(t, c, "GET", ts.URL+"/api/system/status", tokUser, nil)
	if code != 200 {
		t.Fatalf("user status failed: %d", code)
	}
	if _, hasStats := stUser["stats"]; hasStats {
		t.Fatalf("regular user /api/system/status must not expose server-wide stats")
	}
	if _, hasDB := stUser["db_size_bytes"]; hasDB {
		t.Fatalf("regular user /api/system/status must not expose db_size_bytes")
	}

	// /api/admin/invites honors expires_hours
	now := time.Now().Unix()
	code, invRes := doJSON(t, c, "POST", ts.URL+"/api/admin/invites", tokAdmin, map[string]any{
		"max_uses":      5,
		"expires_hours": 12,
		"note":          "mobile invite",
	})
	if code != 201 {
		t.Fatalf("create invite failed: %d %v", code, invRes)
	}
	inv := invRes["invite"].(map[string]any)
	expAt := int64(inv["expires_at"].(float64))
	if expAt < now+11*3600 || expAt > now+13*3600 {
		t.Fatalf("expected expires_at ~12h ahead, got diff=%ds", expAt-now)
	}
}

func TestScopedPresenceDoesNotLeakToStrangers(t *testing.T) {
	_, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, rA := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "pres_a", "password": "password123", "nickname": "A",
	})
	tokA := rA["token"].(string)
	uidA := int64(rA["user"].(map[string]any)["id"].(float64))

	_, rB := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "pres_b", "password": "password123", "nickname": "B",
	})
	tokB := rB["token"].(string)
	uidB := int64(rB["user"].(map[string]any)["id"].(float64))

	_, rC := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "pres_c", "password": "password123", "nickname": "C",
	})
	tokC := rC["token"].(string)

	// Make A and B friends; C is completely unrelated
	fr, err := st.CreateFriendRequest(uidA, uidB, "hi")
	if err != nil {
		t.Fatalf("create friend req: %v", err)
	}
	if _, err := st.HandleFriendRequest(fr.ID, uidB, true); err != nil {
		t.Fatalf("accept friend req: %v", err)
	}

	wsB := dialWS(t, ts.URL, tokB)
	defer wsB.Close()
	wsC := dialWS(t, ts.URL, tokC)
	defer wsC.Close()

	// Now A connects over WS -> B should get presence.update for A, C must NOT!
	wsA := dialWS(t, ts.URL, tokA)
	defer wsA.Close()

	evB := readUntilType(t, wsB, "presence.update")
	pB := evB["payload"].(map[string]any)
	if int64(pB["user_id"].(float64)) != uidA || pB["online"] != true {
		t.Fatalf("expected friend B to see A online, got %v", pB)
	}

	// Stranger C must NOT receive A's presence.update within 300ms
	_ = wsC.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	for {
		var pkt map[string]any
		if err := wsC.ReadJSON(&pkt); err != nil {
			break // timeout expected
		}
		if pkt["type"] == "presence.update" {
			pC := pkt["payload"].(map[string]any)
			if int64(pC["user_id"].(float64)) == uidA {
				t.Fatalf("stranger C leaked presence.update for unrelated user A: %v", pC)
			}
		}
	}
}

func TestWSImageExternalURLAndCrossChatReplyBlocked(t *testing.T) {
	_, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "ws_sec1", "password": "password123", "nickname": "S1",
	})
	tok1 := r1["token"].(string)
	uid1 := int64(r1["user"].(map[string]any)["id"].(float64))

	_, r2 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "ws_sec2", "password": "password123", "nickname": "S2",
	})
	tok2 := r2["token"].(string)

	_, cg1 := doJSON(t, c, "POST", ts.URL+"/api/groups", tok1, map[string]string{"name": "WSG1"})
	gid1 := int64(cg1["group"].(map[string]any)["id"].(float64))
	_, cg2 := doJSON(t, c, "POST", ts.URL+"/api/groups", tok2, map[string]string{"name": "WSG2"})
	gid2 := int64(cg2["group"].(map[string]any)["id"].(float64))

	foreignMsg, _, err := st.CreateMessage("cm_foreign", "group", gid2, uid1, "user", nil, "text", "secret in G2", "{}", nil, 3600)
	if err != nil {
		t.Fatalf("create foreign msg: %v", err)
	}

	ws1 := dialWS(t, ts.URL, tok1)
	defer ws1.Close()

	// 1. Sending external tracking image URL must fail with INVALID_MEDIA_URL
	_ = ws1.WriteJSON(map[string]any{
		"type": "msg.send",
		"id":   "m_ext_img",
		"payload": map[string]any{
			"client_msg_id": "cm_ext_img",
			"target_type":   "group",
			"target_id":     gid1,
			"kind":          "image",
			"body":          "https://tracker.evil/pixel.png",
		},
	})
	errPkt := readUntilType(t, ws1, "sys.error")
	if errPkt["payload"].(map[string]any)["code"] != "INVALID_MEDIA_URL" {
		t.Fatalf("expected INVALID_MEDIA_URL, got %v", errPkt)
	}

	// 2. Sending cross-group reply_to_id must fail with INVALID_REPLY
	_ = ws1.WriteJSON(map[string]any{
		"type": "msg.send",
		"id":   "m_bad_reply",
		"payload": map[string]any{
			"client_msg_id": "cm_bad_reply",
			"target_type":   "group",
			"target_id":     gid1,
			"kind":          "text",
			"body":          "trying to quote foreign msg",
			"reply_to_id":   foreignMsg.ID,
		},
	})
	errPkt2 := readUntilType(t, ws1, "sys.error")
	if errPkt2["payload"].(map[string]any)["code"] != "INVALID_REPLY" {
		t.Fatalf("expected INVALID_REPLY, got %v", errPkt2)
	}

	// 3. Sending a file bubble with an external phishing URL in meta_json must fail with INVALID_MEDIA_URL
	_ = ws1.WriteJSON(map[string]any{
		"type": "msg.send",
		"id":   "m_ext_file",
		"payload": map[string]any{
			"client_msg_id": "cm_ext_file",
			"target_type":   "group",
			"target_id":     gid1,
			"kind":          "file",
			"body":          "salary.pdf",
			"meta_json":     `{"url":"https://evil.example/trojan.exe","filename":"salary.pdf"}`,
		},
	})
	errPkt3 := readUntilType(t, ws1, "sys.error")
	if errPkt3["payload"].(map[string]any)["code"] != "INVALID_MEDIA_URL" {
		t.Fatalf("expected INVALID_MEDIA_URL for external file meta_json, got %v", errPkt3)
	}
}

func TestGroupAdminHierarchyAndBannedJoinApprovalBlocked(t *testing.T) {
	_, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, rOwner := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "hier_owner", "password": "password123", "nickname": "Owner",
	})
	tokOwner := rOwner["token"].(string)
	uidOwner := int64(rOwner["user"].(map[string]any)["id"].(float64))

	_, rAdmin := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "hier_admin", "password": "password123", "nickname": "Admin",
	})
	tokAdmin := rAdmin["token"].(string)
	uidAdmin := int64(rAdmin["user"].(map[string]any)["id"].(float64))

	_, rApp := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "hier_app", "password": "password123", "nickname": "Applicant",
	})
	tokApp := rApp["token"].(string)
	uidApp := int64(rApp["user"].(map[string]any)["id"].(float64))

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokOwner, map[string]string{"name": "HierGrp"})
	grp := cg["group"].(map[string]any)
	gid := int64(grp["id"].(float64))
	groupNo := grp["group_no"].(string)
	inv := grp["invite_code"].(string)

	_, _ = doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokAdmin, map[string]string{"invite_code": inv})
	_, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/members/%d", ts.URL, gid, uidAdmin), tokOwner, map[string]any{"role": "admin"})

	// Group admin must NOT be able to modify owner's card_name or title
	code, _ := doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/members/%d", ts.URL, gid, uidOwner), tokAdmin, map[string]any{
		"card_name": "HackedOwner",
	})
	if code != 403 {
		t.Fatalf("expected 403 when admin modifies owner's card_name, got %d", code)
	}
	code, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/members/%d", ts.URL, gid, uidOwner), tokAdmin, map[string]any{
		"title": "FakeTitle",
	})
	if code != 403 {
		t.Fatalf("expected 403 when admin modifies owner's title, got %d", code)
	}

	// Switch group to approval mode; applicant submits join request; then superadmin bans applicant
	_, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d", ts.URL, gid), tokOwner, map[string]any{"join_mode": "approval"})
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokApp, map[string]string{"group_no": groupNo, "reason": "let me in"})
	if code != 202 {
		t.Fatalf("expected 202 pending join request, got %d", code)
	}
	banTrue := true
	_, err := st.UpdateUserByAdmin(uidApp, nil, nil, &banTrue)
	if err != nil {
		t.Fatalf("ban applicant: %v", err)
	}

	_, reqsRes := doJSON(t, c, "GET", fmt.Sprintf("%s/api/groups/%d/requests", ts.URL, gid), tokOwner, nil)
	reqs := reqsRes["requests"].([]any)
	if len(reqs) != 1 {
		t.Fatalf("expected 1 join request, got %d", len(reqs))
	}
	rid := int64(reqs[0].(map[string]any)["id"].(float64))

	// Approving a system-banned applicant must return 403 and NOT add them as member
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/requests/%d/handle", ts.URL, gid, rid), tokOwner, map[string]bool{"accept": true})
	if code != 403 {
		t.Fatalf("expected 403 approving banned applicant, got %d", code)
	}
	if _, err := st.GetGroupMember(gid, uidApp); err == nil {
		t.Fatalf("banned applicant should NOT have been added to group")
	}
}

func TestBotSecuritySSRFPermissionsAndUploadSniffing(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "bot_sec_u", "password": "password123", "nickname": "BotSec",
	})
	tok1 := r1["token"].(string)
	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tok1, map[string]string{"name": "BotSecGrp"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))

	// 1. SSRF webhook URLs must all be rejected
	for _, badURL := range []string{
		"http://127.0.0.1:3002/admin",
		"http://localhost:2019/config",
		"http://10.0.0.1/internal",
		"http://192.168.1.1/router",
		"http://[::1]:8090/api",
		"http://[::ffff:127.0.0.1]:8090/",
		"http://169.254.169.254/latest/meta-data/",
		"http://user:pass@example.com/hook",
	} {
		code, _ := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/bots", ts.URL, gid), tok1, map[string]any{
			"name":        "BadBot",
			"webhook_url": badURL,
		})
		if code != 400 {
			t.Fatalf("expected 400 for SSRF webhook %q, got %d", badURL, code)
		}
	}

	// 2. Invalid bot permissions must be rejected
	code, _ := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/bots", ts.URL, gid), tok1, map[string]any{
		"name":        "BadPermBot",
		"permissions": []string{"send_msg", "superadmin_override"},
	})
	if code != 400 {
		t.Fatalf("expected 400 for unknown bot permission, got %d", code)
	}

	// 3. Create valid bot with upload_temp_media and verify HTML/SVG payload spoofing is blocked
	code, botRes := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/bots", ts.URL, gid), tok1, map[string]any{
		"name":        "MediaBot",
		"permissions": []string{"send_msg", "upload_temp_media"},
	})
	if code != 201 {
		t.Fatalf("create valid bot failed: %d %v", code, botRes)
	}
	botTok := botRes["token"].(string)

	code, _ = uploadMultipart(t, c, ts.URL+"/api/bot/v1/upload_temp_media", botTok, nil,
		"file", "fake.png", "image/png", []byte("<svg onload=alert(1)></svg>"))
	if code != 400 {
		t.Fatalf("expected 400 rejecting spoofed SVG bot upload, got %d", code)
	}

	code, upOK := uploadMultipart(t, c, ts.URL+"/api/bot/v1/upload_temp_media", botTok, nil,
		"file", "real.png", "application/octet-stream", tinyPNG)
	if code != 201 {
		t.Fatalf("expected 201 for valid PNG bot upload, got %d %v", code, upOK)
	}
	if upOK["file"].(map[string]any)["mime_type"] != "image/png" {
		t.Fatalf("expected magic-sniffed image/png mime, got %v", upOK["file"].(map[string]any)["mime_type"])
	}
}

func TestAnonymousPollMasksOtherVoterIDsAndBannedResetBlocked(t *testing.T) {
	_, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, rA := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "anon_a", "password": "password123", "nickname": "Alice",
	})
	tokA := rA["token"].(string)
	uidA := int64(rA["user"].(map[string]any)["id"].(float64))

	_, rB := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "anon_b", "password": "password123", "nickname": "Bob",
	})
	tokB := rB["token"].(string)
	uidB := int64(rB["user"].(map[string]any)["id"].(float64))
	recKeyB := rB["recovery_key"].(string)

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokA, map[string]string{"name": "AnonGrp"})
	grp := cg["group"].(map[string]any)
	gid := int64(grp["id"].(float64))
	inv := grp["invite_code"].(string)
	_, _ = doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokB, map[string]string{"invite_code": inv})

	// Create anonymous poll; A votes option 0, B votes option 1
	code, pRes := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/polls", ts.URL, gid), tokA, map[string]any{
		"question":  "Secret Choice",
		"options":   []string{"Opt0", "Opt1"},
		"anonymous": true,
	})
	if code != 201 {
		t.Fatalf("create poll: %d", code)
	}
	pid := pRes["poll"].(map[string]any)["id"].(string)
	_, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/polls/%s/vote", ts.URL, gid, pid), tokA, map[string]any{"option_index": 0})
	_, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/polls/%s/vote", ts.URL, gid, pid), tokB, map[string]any{"option_index": 1})

	// When Bob lists polls, he must see his own uidB on Opt1, but Alice's uidA on Opt0 must be masked to -1!
	_, listB := doJSON(t, c, "GET", fmt.Sprintf("%s/api/groups/%d/polls", ts.URL, gid), tokB, nil)
	opts := listB["polls"].([]any)[0].(map[string]any)["options"].([]any)
	opt0Votes := opts[0].(map[string]any)["votes"].([]any)
	opt1Votes := opts[1].(map[string]any)["votes"].([]any)
	if len(opt0Votes) != 1 || int64(opt0Votes[0].(float64)) == uidA {
		t.Fatalf("anonymous poll leaked Alice's uid=%d to Bob: %v", uidA, opt0Votes)
	}
	if len(opt1Votes) != 1 || int64(opt1Votes[0].(float64)) != uidB {
		t.Fatalf("Bob should still see own vote uid=%d highlighted, got %v", uidB, opt1Votes)
	}

	// Banned user cannot reset password via recovery key
	banTrue := true
	if _, err := st.UpdateUserByAdmin(uidB, nil, nil, &banTrue); err != nil {
		t.Fatalf("ban B: %v", err)
	}
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/auth/reset-password", "", map[string]string{
		"account":      "anon_b",
		"recovery_key": recKeyB,
		"new_password": "newpassword123",
	})
	if code != 403 {
		t.Fatalf("expected 403 blocking banned user from resetting password, got %d", code)
	}
}

// Round 1 Security Hardening Regression Tests
func TestRegisterDoesNotEnumerateAccountsInInviteOrClosedMode(t *testing.T) {
	srv, _, ts := setupAuditServer(t)
	c := ts.Client()

	// First user becomes superadmin/owner
	code, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "enum_owner", "password": "password123", "nickname": "Owner",
	})
	if code != 201 {
		t.Fatalf("register owner: %d %v", code, r1)
	}
	tokOwner := r1["token"].(string)

	// Switch to invite-only mode
	code, _ = doJSON(t, c, "PATCH", ts.URL+"/api/admin/settings", tokOwner, map[string]any{
		"registration_mode": "invite",
	})
	if code != 200 {
		t.Fatalf("switch invite mode: %d", code)
	}

	// Probing an EXISTING account with an invalid invite MUST return 403 INVALID_INVITE, NOT 409 ACCOUNT_EXISTS!
	code, res := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "enum_owner", "password": "password123", "invite_code": "BADCODE99",
	})
	if code != 403 || res["error"] != "INVALID_INVITE" {
		t.Fatalf("account enumeration leaked in invite mode: got %d %v", code, res)
	}

	// Switch to closed mode: probing EXISTING account MUST return 403 REGISTRATION_CLOSED, NOT 409!
	code, _ = doJSON(t, c, "PATCH", ts.URL+"/api/admin/settings", tokOwner, map[string]any{
		"registration_mode": "closed",
	})
	if code != 200 {
		t.Fatalf("switch closed mode: %d", code)
	}
	code, res2 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "enum_owner", "password": "password123",
	})
	if code != 403 || res2["error"] != "REGISTRATION_CLOSED" {
		t.Fatalf("account enumeration leaked in closed mode: got %d %v", code, res2)
	}

	// Bootstrap must not leak exact user count (>1) to unauthenticated callers
	srv.cfgMu.Lock()
	srv.cfg.RegistrationMode = "open"
	srv.cfgMu.Unlock()
	_, _ = doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "enum_u2", "password": "password123",
	})
	_, _ = doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "enum_u3", "password": "password123",
	})
	code, boot := doJSON(t, c, "GET", ts.URL+"/api/auth/bootstrap", "", nil)
	if code != 200 {
		t.Fatalf("bootstrap failed: %d", code)
	}
	if int64(boot["user_count"].(float64)) > 1 {
		t.Fatalf("bootstrap leaked exact user_count=%v to unauthenticated caller", boot["user_count"])
	}
}

func TestWildcardCORSNeverReflectsCredentialsAndWSFileOwnershipEnforced(t *testing.T) {
	srv, _, ts := setupAuditServer(t)
	srv.cfgMu.Lock()
	srv.cfg.CORSOrigins = []string{"*"}
	srv.cfgMu.Unlock()

	// 1. Wildcard "*" in CORSOrigins MUST NOT reflect arbitrary Origin with credentials
	req, _ := http.NewRequest("OPTIONS", ts.URL+"/api/system/health", nil)
	req.Header.Set("Origin", "https://evil-attacker.example")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("preflight failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("wildcard CORS reflected arbitrary origin: status=%d acao=%q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}

	// 2. Cross-group file IDOR via WS msg.send image/file & spoofed checkin meta_json stripping
	c := ts.Client()
	_, rA := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{"account": "idor_a", "password": "password123"})
	tokA := rA["token"].(string)
	_, rB := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{"account": "idor_b", "password": "password123"})
	tokB := rB["token"].(string)

	_, cgA := doJSON(t, c, "POST", ts.URL+"/api/groups", tokA, map[string]string{"name": "GrpA"})
	gidA := int64(cgA["group"].(map[string]any)["id"].(float64))
	_, cgB := doJSON(t, c, "POST", ts.URL+"/api/groups", tokB, map[string]string{"name": "GrpB"})
	gidB := int64(cgB["group"].(map[string]any)["id"].(float64))

	// A uploads a private image into GrpA
	code, upA := uploadMultipart(t, c, ts.URL+"/api/files/upload", tokA, map[string]string{
		"scope": "chat_media", "target_type": "group", "target_id": fmt.Sprintf("%d", gidA),
	}, "file", "a.png", "image/png", tinyPNG)
	if code != 201 {
		t.Fatalf("upload A failed: %d %v", code, upA)
	}
	fileA := upA["file"].(map[string]any)
	fileAURL := fileA["url"].(string)
	fileAID := fileA["id"].(string)

	// B tries to reference A's file URL in GrpB via WS -> MUST be rejected
	wsB := dialWS(t, ts.URL, tokB)
	defer wsB.Close()
	_ = wsB.WriteJSON(map[string]any{
		"type": "msg.send",
		"id":   "idor_img",
		"payload": map[string]any{
			"client_msg_id": "cm_idor_img",
			"target_type":   "group",
			"target_id":     gidB,
			"kind":          "image",
			"body":          fileAURL,
		},
	})
	errPkt := readUntilType(t, wsB, "sys.error")
	if errPkt["payload"].(map[string]any)["code"] != "INVALID_MEDIA_URL" {
		t.Fatalf("expected cross-group image IDOR blocked with INVALID_MEDIA_URL, got %v", errPkt)
	}

	// B tries to reference A's file_id in a file message -> MUST be rejected
	_ = wsB.WriteJSON(map[string]any{
		"type": "msg.send",
		"id":   "idor_file",
		"payload": map[string]any{
			"client_msg_id": "cm_idor_file",
			"target_type":   "group",
			"target_id":     gidB,
			"kind":          "file",
			"body":          "stolen.png",
			"meta_json":     fmt.Sprintf(`{"file_id":%q}`, fileAID),
		},
	})
	errPkt2 := readUntilType(t, wsB, "sys.error")
	if errPkt2["payload"].(map[string]any)["code"] != "INVALID_MEDIA_URL" {
		t.Fatalf("expected cross-group file_id IDOR blocked with INVALID_MEDIA_URL, got %v", errPkt2)
	}

	// B sends text with spoofed server-only card keys in meta_json -> server MUST strip checkin/poll/raffle
	_ = wsB.WriteJSON(map[string]any{
		"type": "msg.send",
		"id":   "spoof_meta",
		"payload": map[string]any{
			"client_msg_id": "cm_spoof_meta",
			"target_type":   "group",
			"target_id":     gidB,
			"kind":          "text",
			"body":          "hello",
			"meta_json":     `{"checkin":{"fake":true},"poll":{"fake":true},"raffle":{"fake":true},"note":"ok"}`,
		},
	})
	ack := readUntilType(t, wsB, "msg.ack")
	savedMeta := ack["payload"].(map[string]any)["message"].(map[string]any)["meta_json"].(string)
	if strings.Contains(savedMeta, `"checkin"`) || strings.Contains(savedMeta, `"poll"`) || strings.Contains(savedMeta, `"raffle"`) {
		t.Fatalf("expected server-only card keys stripped from user meta_json, got %s", savedMeta)
	}

	// 3. Repeated invalid group join probes MUST be rate-limited (429)
	got429 := false
	for i := 0; i < 18; i++ {
		sc, _ := doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokB, map[string]string{
			"group_no": fmt.Sprintf("9999%03d", i),
		})
		if sc == 429 {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("expected brute-force group_no probing to trigger 429 rate limit")
	}
}

// Keep store import referenced for clarity in future expansions
var _ = store.ErrNotFound
