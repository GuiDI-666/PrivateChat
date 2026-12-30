package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestDesktopAndMobileCoexistSameTypeExclusive(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	// Register 1st user
	code, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]any{
		"account": "dual_user", "password": "password123", "nickname": "DualUser",
		"client_type": "desktop", "device_name": "Windows PC #1",
	})
	if code != 201 {
		t.Fatalf("register failed: %d %v", code, r1)
	}
	pc1Tok := r1["token"].(string)

	// Connect Desktop #1 WebSocket
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws?token="
	wsPC1, _, err := websocket.DefaultDialer.Dial(wsURL+pc1Tok, nil)
	if err != nil {
		t.Fatalf("dial pc1 ws: %v", err)
	}
	defer wsPC1.Close()
	_ = readUntilType(t, wsPC1, "sys.welcome")

	// Login Mobile #1: must NOT kick Desktop #1!
	code, m1 := doJSON(t, c, "POST", ts.URL+"/api/auth/login", "", map[string]any{
		"account": "dual_user", "password": "password123",
		"client_type": "mobile", "device_name": "Android Pixel #1",
	})
	if code != 200 {
		t.Fatalf("mobile1 login failed: %d %v", code, m1)
	}
	if m1["kicked_previous"].(bool) {
		t.Fatalf("first mobile login should NOT kick desktop session")
	}
	mob1Tok := m1["token"].(string)

	// Desktop #1 token must still be valid
	if code, _ := doJSON(t, c, "GET", ts.URL+"/api/auth/me", pc1Tok, nil); code != 200 {
		t.Fatalf("desktop1 token should remain valid after mobile1 login, got %d", code)
	}

	// Connect Mobile #1 WebSocket
	wsMob1, _, err := websocket.DefaultDialer.Dial(wsURL+mob1Tok, nil)
	if err != nil {
		t.Fatalf("dial mob1 ws: %v", err)
	}
	defer wsMob1.Close()
	_ = readUntilType(t, wsMob1, "sys.welcome")

	// Desktop #1 WebSocket must still respond to sys.ping!
	_ = wsPC1.WriteJSON(map[string]any{"type": "sys.ping", "id": "pc_alive"})
	if pong := readUntilType(t, wsPC1, "sys.pong"); pong["type"] != "sys.pong" {
		t.Fatalf("desktop1 ws should stay alive alongside mobile1")
	}

	// Verify GET /api/auth/sessions lists both desktop and mobile
	code, sessRes := doJSON(t, c, "GET", ts.URL+"/api/auth/sessions", pc1Tok, nil)
	if code != 200 {
		t.Fatalf("list sessions failed: %d", code)
	}
	sessions := sessRes["sessions"].([]any)
	if len(sessions) != 2 {
		t.Fatalf("expected 2 active sessions (desktop + mobile), got %d", len(sessions))
	}

	// Login Mobile #2: must kick Mobile #1, while Desktop #1 stays alive!
	code, m2 := doJSON(t, c, "POST", ts.URL+"/api/auth/login", "", map[string]any{
		"account": "dual_user", "password": "password123",
		"client_type": "mobile", "device_name": "Android Phone #2",
	})
	if code != 200 || !m2["kicked_previous"].(bool) {
		t.Fatalf("mobile2 login should kick mobile1: code=%d res=%v", code, m2)
	}
	mob2Tok := m2["token"].(string)

	// Mobile #1 receives sys.kick and its HTTP token is revoked
	_ = wsMob1.SetReadDeadline(time.Now().Add(2 * time.Second))
	kick := readUntilType(t, wsMob1, "sys.kick")
	if kick["type"] != "sys.kick" {
		t.Fatalf("expected mobile1 to receive sys.kick")
	}
	if code, _ := doJSON(t, c, "GET", ts.URL+"/api/auth/me", mob1Tok, nil); code != 401 {
		t.Fatalf("mobile1 token should be revoked (401), got %d", code)
	}
	// Desktop #1 MUST STILL BE ALIVE!
	if code, _ := doJSON(t, c, "GET", ts.URL+"/api/auth/me", pc1Tok, nil); code != 200 {
		t.Fatalf("desktop1 must remain valid when mobile2 replaces mobile1, got %d", code)
	}
	// Mobile #2 token works
	if code, _ := doJSON(t, c, "GET", ts.URL+"/api/auth/me", mob2Tok, nil); code != 200 {
		t.Fatalf("mobile2 token should be valid, got %d", code)
	}
}

func TestMultiPlatformReleaseAPKAndWindowsIsolated(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "rel_owner", "password": "password123", "nickname": "RelOwner",
	})
	tok := r1["token"].(string)

	uploadRel := func(ver, platform, filename string) (int, map[string]any) {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		_ = w.WriteField("version", ver)
		_ = w.WriteField("title", "Release "+ver+" "+platform)
		_ = w.WriteField("notes", "notes for "+platform)
		_ = w.WriteField("platform", platform)
		part, _ := w.CreateFormFile("installer", filename)
		_, _ = part.Write([]byte("PK\x03\x04dummy-installer-" + platform + "-" + ver))
		_ = w.Close()
		req, _ := http.NewRequest("POST", ts.URL+"/api/admin/releases", &body)
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", w.FormDataContentType())
		resp, err := c.Do(req)
		if err != nil {
			t.Fatalf("upload release: %v", err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// Same version 1.0.0 published for BOTH windows-x64 (.exe) and android-arm64 (.apk) must NOT conflict!
	if code, out := uploadRel("1.0.0", "windows-x64", "PrivateChat_1.0.0_x64-setup.exe"); code != 201 {
		t.Fatalf("windows 1.0.0 upload failed: %d %v", code, out)
	}
	if code, out := uploadRel("1.0.0", "android-arm64", "PrivateChat_1.0.0_android.apk"); code != 201 {
		t.Fatalf("android 1.0.0 upload failed: %d %v", code, out)
	}

	// Android update check returns the APK release
	code, upd := doJSON(t, c, "GET", ts.URL+"/api/app/update?current=0.9.0&platform=android-arm64", "", nil)
	if code != 200 || !upd["has_update"].(bool) {
		t.Fatalf("android update check failed: %d %v", code, upd)
	}
	rel := upd["release"].(map[string]any)
	if rel["platform"] != "android-arm64" || rel["filename"] != "PrivateChat_1.0.0_android.apk" {
		t.Fatalf("unexpected android release payload: %v", rel)
	}

	// Windows update check still returns the EXE release cleanly
	code, wUpd := doJSON(t, c, "GET", ts.URL+"/api/app/update?current=0.9.0&platform=windows-x64", "", nil)
	if code != 200 || !wUpd["has_update"].(bool) {
		t.Fatalf("windows update check failed: %d %v", code, wUpd)
	}
	wRel := wUpd["release"].(map[string]any)
	if wRel["platform"] != "windows-x64" || wRel["filename"] != "PrivateChat_1.0.0_x64-setup.exe" {
		t.Fatalf("unexpected windows release payload: %v", wRel)
	}
}
