package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"privatechat/internal/config"
	"privatechat/internal/store"
)

func uploadTestRelease(t *testing.T, client *http.Client, baseURL, token, ver, title, notes, filename string, payload []byte, mandatory string) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("version", ver)
	_ = mw.WriteField("title", title)
	_ = mw.WriteField("notes", notes)
	_ = mw.WriteField("mandatory", mandatory)
	fw, err := mw.CreateFormFile("installer", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	_, _ = fw.Write(payload)
	_ = mw.Close()

	req, _ := http.NewRequest("POST", baseURL+"/api/admin/releases", &buf)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("upload release: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestAppReleasesAutoUpdateAndWSPush(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("store open: %v", err)
	}
	defer st.Close()
	srv := NewServer(cfg, st, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// First user is superadmin; second is regular user
	_, rAdmin := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "rel_admin", "password": "password123", "nickname": "Admin",
	})
	tokAdmin := rAdmin["token"].(string)
	_, rUser := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "rel_user", "password": "password123", "nickname": "User",
	})
	tokUser := rUser["token"].(string)

	// No release yet -> has_update=false
	code, u0 := doJSON(t, client, "GET", ts.URL+"/api/app/update?current=2.7.0", "", nil)
	if code != 200 || u0["has_update"] != false {
		t.Fatalf("expected no update initially, got %d %v", code, u0)
	}

	// Regular user cannot upload release
	code, _ = uploadTestRelease(t, client, ts.URL, tokUser, "2.8.0", "bad", "", "setup.exe", []byte("MZfake"), "false")
	if code != 403 {
		t.Fatalf("expected non-admin release upload 403, got %d", code)
	}

	// Reject non-exe/msi extension and invalid semver
	code, _ = uploadTestRelease(t, client, ts.URL, tokAdmin, "2.8.0", "bad", "", "setup.bat", []byte("echo hi"), "false")
	if code != 400 {
		t.Fatalf("expected .bat upload rejected 400, got %d", code)
	}
	code, _ = uploadTestRelease(t, client, ts.URL, tokAdmin, "not-semver", "bad", "", "setup.exe", []byte("MZfake"), "false")
	if code != 400 {
		t.Fatalf("expected invalid semver rejected 400, got %d", code)
	}

	// Connect regular user over WS to verify live app.update push
	wsUser := dialWS(t, ts.URL, tokUser)
	defer wsUser.Close()

	// Admin publishes V2.8.0
	bin280 := []byte("MZ-FAKE-INSTALLER-2.8.0-PAYLOAD")
	sum280 := sha256.Sum256(bin280)
	wantHash := hex.EncodeToString(sum280[:])
	code, pub := uploadTestRelease(t, client, ts.URL, tokAdmin, "2.8.0", "自动更新版", "- 新增自动更新\n- 支持版本推送", "PrivateChat_2.8.0_x64-setup.exe", bin280, "true")
	if code != 201 {
		t.Fatalf("publish 2.8.0 failed: %d %v", code, pub)
	}
	rel := pub["release"].(map[string]any)
	relID := int64(rel["id"].(float64))
	if rel["sha256"] != wantHash || rel["mandatory"] != true || rel["is_latest"] != true {
		t.Fatalf("unexpected release metadata: %v", rel)
	}

	// Online client immediately receives app.update WS push with release notes
	push := readUntilType(t, wsUser, "app.update")
	pRel := push["payload"].(map[string]any)["release"].(map[string]any)
	if pRel["version"] != "2.8.0" || pRel["title"] != "自动更新版" {
		t.Fatalf("unexpected WS push payload: %v", push)
	}

	// Semver check: 2.7.0 -> has_update=true, 2.8.0 -> false, 2.10.0 -> false
	code, chkOld := doJSON(t, client, "GET", ts.URL+"/api/app/update?current=2.7.0", "", nil)
	if code != 200 || chkOld["has_update"] != true {
		t.Fatalf("expected 2.7.0 sees update 2.8.0, got %d %v", code, chkOld)
	}
	code, chkSame := doJSON(t, client, "GET", ts.URL+"/api/app/update?current=2.8.0", "", nil)
	if code != 200 || chkSame["has_update"] != false {
		t.Fatalf("expected 2.8.0 no update, got %d %v", code, chkSame)
	}
	code, chkNew := doJSON(t, client, "GET", ts.URL+"/api/app/update?current=2.10.0", "", nil)
	if code != 200 || chkNew["has_update"] != false {
		t.Fatalf("expected 2.10.0 no update, got %d %v", code, chkNew)
	}

	// Download matches exact bytes and SHA-256
	resp, err := client.Get(ts.URL + fmt.Sprintf("/api/app/releases/%d/download", relID))
	if err != nil {
		t.Fatalf("download failed: %v", err)
	}
	gotBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Equal(gotBytes, bin280) {
		t.Fatalf("downloaded bytes mismatch: status=%d len=%d", resp.StatusCode, len(gotBytes))
	}

	// Publish 2.10.0 -> must outrank 2.8.0 numerically (not lexicographically)
	code, pub2 := uploadTestRelease(t, client, ts.URL, tokAdmin, "2.10.0", "大版本", "- 重大升级", "PrivateChat_2.10.0_x64-setup.exe", []byte("MZ-210"), "false")
	if code != 201 {
		t.Fatalf("publish 2.10.0 failed: %d %v", code, pub2)
	}
	code, chkAfter := doJSON(t, client, "GET", ts.URL+"/api/app/update?current=2.9.0", "", nil)
	if code != 200 || chkAfter["has_update"] != true || chkAfter["latest_version"] != "2.10.0" {
		t.Fatalf("expected 2.10.0 > 2.9.0, got %d %v", code, chkAfter)
	}

	// Deleting 2.10.0 promotes 2.8.0 back to latest and removes file from disk
	rel2ID := int64(pub2["release"].(map[string]any)["id"].(float64))
	code, _ = doJSON(t, client, "DELETE", ts.URL+fmt.Sprintf("/api/admin/releases/%d", rel2ID), tokAdmin, nil)
	if code != 200 {
		t.Fatalf("delete 2.10.0 failed: %d", code)
	}
	code, chkFallback := doJSON(t, client, "GET", ts.URL+"/api/app/update?current=2.7.0", "", nil)
	if code != 200 || chkFallback["latest_version"] != "2.8.0" {
		t.Fatalf("expected fallback latest=2.8.0 after delete, got %d %v", code, chkFallback)
	}
	entries, _ := os.ReadDir(filepath.Join(tmp, "releases"))
	if len(entries) != 1 {
		t.Fatalf("expected strictly 1 release file remaining on disk, got %d", len(entries))
	}
}
