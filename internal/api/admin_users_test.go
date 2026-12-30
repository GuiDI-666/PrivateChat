package api

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"privatechat/internal/config"
	"privatechat/internal/store"
)

func TestAccountSecurityRecoveryAndAdmin(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	srv := NewServer(cfg, st, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// First registered user is superadmin and receives one-time recovery_key
	code, regAdmin := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "adm_root", "password": "password123", "nickname": "Root",
	})
	if code != 201 || regAdmin["recovery_key"] == "" {
		t.Fatalf("register admin: %d %v", code, regAdmin)
	}
	tokAdmin := regAdmin["token"].(string)
	adminID := int64(regAdmin["user"].(map[string]any)["id"].(float64))

	// Last superadmin cannot delete or demote self
	code, _ = doJSON(t, client, "PATCH", ts.URL+fmt.Sprintf("/api/admin/users/%d", adminID), tokAdmin, map[string]string{"role": "user"})
	if code != 409 {
		t.Fatalf("expected demoting last admin 409, got %d", code)
	}
	code, _ = doJSON(t, client, "DELETE", ts.URL+fmt.Sprintf("/api/admin/users/%d", adminID), tokAdmin, nil)
	if code != 409 {
		t.Fatalf("expected deleting self 409, got %d", code)
	}

	// Admin creates user with auto temp password and must_change_password=true
	code, created := doJSON(t, client, "POST", ts.URL+"/api/admin/users", tokAdmin, map[string]any{
		"account": "member1", "nickname": "MemberOne", "role": "user", "must_change_password": true,
	})
	if code != 201 {
		t.Fatalf("admin create user: %d %v", code, created)
	}
	uidM := int64(created["user"].(map[string]any)["id"].(float64))
	tempPwd := created["temp_password"].(string)
	recKey := created["recovery_key"].(string)

	// Member logs in with temp password -> sees must_change_password=true
	code, loginM := doJSON(t, client, "POST", ts.URL+"/api/auth/login", "", map[string]string{
		"account": "member1", "password": tempPwd,
	})
	if code != 200 || loginM["user"].(map[string]any)["must_change_password"] != true {
		t.Fatalf("member temp login: %d %v", code, loginM)
	}
	tokM := loginM["token"].(string)

	// Regular user blocked from admin API
	code, _ = doJSON(t, client, "GET", ts.URL+"/api/admin/users", tokM, nil)
	if code != 403 {
		t.Fatalf("expected member admin list 403, got %d", code)
	}

	// Change password rejects wrong old password, accepts valid change & clears must_change_password
	code, _ = doJSON(t, client, "POST", ts.URL+"/api/auth/change-password", tokM, map[string]string{
		"old_password": "wrong", "new_password": "newPassword1",
	})
	if code != 401 {
		t.Fatalf("expected wrong old pwd 401, got %d", code)
	}
	code, chRes := doJSON(t, client, "POST", ts.URL+"/api/auth/change-password", tokM, map[string]string{
		"old_password": tempPwd, "new_password": "newPassword1",
	})
	if code != 200 || chRes["user"].(map[string]any)["must_change_password"] != false {
		t.Fatalf("change password failed: %d %v", code, chRes)
	}

	// Forgot password via recovery key resets password and rotates key (old key rejected on replay)
	code, _ = doJSON(t, client, "POST", ts.URL+"/api/auth/reset-password", "", map[string]string{
		"account": "member1", "recovery_key": "AAAA-BBBB-CCCC-DDDD", "new_password": "recoveredPwd1",
	})
	if code != 401 {
		t.Fatalf("expected wrong recovery key 401, got %d", code)
	}
	code, rstRes := doJSON(t, client, "POST", ts.URL+"/api/auth/reset-password", "", map[string]string{
		"account": "member1", "recovery_key": recKey, "new_password": "recoveredPwd1",
	})
	if code != 200 || rstRes["new_recovery_key"] == "" {
		t.Fatalf("recovery reset failed: %d %v", code, rstRes)
	}
	// Old session invalidated & old recovery key replayed fails
	code, _ = doJSON(t, client, "GET", ts.URL+"/api/auth/me", tokM, nil)
	if code != 401 {
		t.Fatalf("expected old token invalidated after reset, got %d", code)
	}
	code, _ = doJSON(t, client, "POST", ts.URL+"/api/auth/reset-password", "", map[string]string{
		"account": "member1", "recovery_key": recKey, "new_password": "recoveredPwd2",
	})
	if code != 401 {
		t.Fatalf("expected old recovery key rejected on replay, got %d", code)
	}

	// New recovered password logs in cleanly
	code, loginM2 := doJSON(t, client, "POST", ts.URL+"/api/auth/login", "", map[string]string{
		"account": "member1", "password": "recoveredPwd1",
	})
	if code != 200 {
		t.Fatalf("login with recovered pwd failed: %d %v", code, loginM2)
	}
	tokM2 := loginM2["token"].(string)

	// Admin bans member -> old session 401, new login 403
	code, _ = doJSON(t, client, "PATCH", ts.URL+fmt.Sprintf("/api/admin/users/%d", uidM), tokAdmin, map[string]bool{"is_banned": true})
	if code != 200 {
		t.Fatalf("ban member: %d", code)
	}
	code, _ = doJSON(t, client, "GET", ts.URL+"/api/auth/me", tokM2, nil)
	if code != 401 {
		t.Fatalf("expected banned token 401, got %d", code)
	}
	code, _ = doJSON(t, client, "POST", ts.URL+"/api/auth/login", "", map[string]string{
		"account": "member1", "password": "recoveredPwd1",
	})
	if code != 403 {
		t.Fatalf("expected banned login 403, got %d", code)
	}

	// Deleting a user who owns a group returns 409 OWNS_GROUPS
	doJSON(t, client, "PATCH", ts.URL+fmt.Sprintf("/api/admin/users/%d", uidM), tokAdmin, map[string]bool{"is_banned": false})
	_, lm3 := doJSON(t, client, "POST", ts.URL+"/api/auth/login", "", map[string]string{"account": "member1", "password": "recoveredPwd1"})
	_, gRes := doJSON(t, client, "POST", ts.URL+"/api/groups", lm3["token"].(string), map[string]string{"name": "成员群"})
	gid := int64(gRes["group"].(map[string]any)["id"].(float64))
	code, delErr := doJSON(t, client, "DELETE", ts.URL+fmt.Sprintf("/api/admin/users/%d", uidM), tokAdmin, nil)
	if code != 409 || delErr["error"] != "OWNS_GROUPS" {
		t.Fatalf("expected 409 OWNS_GROUPS, got %d %v", code, delErr)
	}
	// Dissolve group -> deleting member now succeeds
	doJSON(t, client, "DELETE", ts.URL+fmt.Sprintf("/api/groups/%d", gid), lm3["token"].(string), nil)
	code, _ = doJSON(t, client, "DELETE", ts.URL+fmt.Sprintf("/api/admin/users/%d", uidM), tokAdmin, nil)
	if code != 200 {
		t.Fatalf("expected delete member 200, got %d", code)
	}
}

func TestReleaseCleanupPrunesOldTempAndOrphans(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	cfg.KeepReleases = 2
	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	srv := NewServer(cfg, st, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	_, rAdmin := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "clean_adm", "password": "password123", "nickname": "Adm",
	})
	tok := rAdmin["token"].(string)

	for _, v := range []string{"1.0.0", "1.1.0", "1.2.0", "1.3.0"} {
		c, body := uploadTestRelease(t, client, ts.URL, tok, v, "V"+v, "notes", "setup_"+v+".exe", []byte("MZ"+v), "false")
		if c != 201 {
			t.Fatalf("upload %s failed: %d %v", v, c, body)
		}
	}

	// Only newest 2 releases (1.2.0 and 1.3.0) should remain
	list, err := st.ListAppReleases("windows-x64", 20)
	if err != nil || len(list) != 2 {
		t.Fatalf("expected 2 kept releases, got %d (%v)", len(list), err)
	}

	// Drop stale .tmp and unreferenced orphan file backdated by 2 hours
	relDir := st.ReleasesDir()
	staleTmp := filepath.Join(relDir, "interrupted.tmp")
	orphan := filepath.Join(relDir, "orphan.exe")
	_ = os.WriteFile(staleTmp, []byte("tmp"), 0o644)
	_ = os.WriteFile(orphan, []byte("orphan"), 0o644)
	oldTime := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(staleTmp, oldTime, oldTime)
	_ = os.Chtimes(orphan, oldTime, oldTime)

	res, err := st.CleanupReleases(2)
	if err != nil {
		t.Fatalf("cleanup releases: %v", err)
	}
	if res.DeletedTemps != 1 || res.DeletedOrphans != 1 {
		t.Fatalf("expected 1 temp + 1 orphan deleted, got %+v", res)
	}
	entries, _ := os.ReadDir(relDir)
	if len(entries) != 2 {
		t.Fatalf("expected strictly 2 installer files remaining, got %d", len(entries))
	}
}

func TestServerOwnerSettingsInvitesAndCustomRecoveryKey(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	srv := NewServer(cfg, st, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// 1. First user registers with custom recovery key -> becomes Server Owner
	customKey := "MYKEY-2026-PRIVATE-CHAT"
	code, regOwner := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "owner1", "password": "ownerPassword1", "nickname": "服主一号", "recovery_key": customKey,
	})
	if code != 201 {
		t.Fatalf("register owner: %d %v", code, regOwner)
	}
	ownerUser := regOwner["user"].(map[string]any)
	if ownerUser["is_server_owner"] != true || ownerUser["role"] != "superadmin" {
		t.Fatalf("expected first user to be server owner + superadmin, got %v", ownerUser)
	}
	if regOwner["recovery_key"] != customKey {
		t.Fatalf("expected custom recovery key echoed, got %v", regOwner["recovery_key"])
	}
	tokOwner := regOwner["token"].(string)
	ownerID := int64(ownerUser["id"].(float64))

	// 2. Owner switches server to invite mode & updates server_name
	code, patchRes := doJSON(t, client, "PATCH", ts.URL+"/api/admin/settings", tokOwner, map[string]any{
		"server_name":       "极密基地",
		"registration_mode": "invite",
		"msg_ttl_hours":     48,
	})
	if code != 200 {
		t.Fatalf("patch settings: %d %v", code, patchRes)
	}

	// Bootstrap reflects live settings
	code, boot := doJSON(t, client, "GET", ts.URL+"/api/auth/bootstrap", "", nil)
	if code != 200 || boot["server_name"] != "极密基地" || boot["registration_mode"] != "invite" || boot["allow_public_register"] != false {
		t.Fatalf("unexpected bootstrap after patch: %d %v", code, boot)
	}

	// Registration without invite fails in invite mode
	code, noInvErr := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "bob_new", "password": "bobPassword1", "nickname": "Bob",
	})
	if code != 403 || noInvErr["error"] != "INVITE_REQUIRED" {
		t.Fatalf("expected 403 INVITE_REQUIRED, got %d %v", code, noInvErr)
	}

	// Create invite with note, test delete invite, create another invite & register with lowercase code
	code, inv1 := doJSON(t, client, "POST", ts.URL+"/api/admin/invites", tokOwner, map[string]any{
		"max_uses": 3, "expires_days": 7, "note": "待撤销",
	})
	if code != 201 {
		t.Fatalf("create invite 1: %d %v", code, inv1)
	}
	code1 := inv1["invite"].(map[string]any)["code"].(string)
	code, _ = doJSON(t, client, "DELETE", ts.URL+"/api/admin/invites/"+code1, tokOwner, nil)
	if code != 200 {
		t.Fatalf("delete invite 1: %d", code)
	}
	// Deleted invite rejected
	code, _ = doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "bob_new", "password": "bobPassword1", "nickname": "Bob", "invite_code": code1,
	})
	if code != 403 {
		t.Fatalf("expected deleted invite 403, got %d", code)
	}

	// Valid invite succeeds
	code, inv2 := doJSON(t, client, "POST", ts.URL+"/api/admin/invites", tokOwner, map[string]any{
		"max_uses": 2, "expires_days": 7, "note": "给朋友Bob",
	})
	if code != 201 || inv2["invite"].(map[string]any)["note"] != "给朋友Bob" {
		t.Fatalf("create invite 2: %d %v", code, inv2)
	}
	code2 := inv2["invite"].(map[string]any)["code"].(string)
	code, regBob := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "bob_new", "password": "bobPassword1", "nickname": "Bob", "invite_code": code2, "recovery_key": "BOB-RECOVERY-9999",
	})
	if code != 201 {
		t.Fatalf("register bob with invite: %d %v", code, regBob)
	}
	bobID := int64(regBob["user"].(map[string]any)["id"].(float64))

	// Promote Bob to superadmin -> Bob STILL cannot ban/demote/delete Server Owner!
	code, _ = doJSON(t, client, "PATCH", ts.URL+fmt.Sprintf("/api/admin/users/%d", bobID), tokOwner, map[string]string{"role": "superadmin"})
	if code != 200 {
		t.Fatalf("promote bob: %d", code)
	}
	tokBob := regBob["token"].(string)
	code, protErr := doJSON(t, client, "PATCH", ts.URL+fmt.Sprintf("/api/admin/users/%d", ownerID), tokBob, map[string]any{"is_banned": true})
	if code != 403 || protErr["error"] != "OWNER_PROTECTED" {
		t.Fatalf("expected 403 OWNER_PROTECTED when banning owner, got %d %v", code, protErr)
	}
	code, protErr = doJSON(t, client, "DELETE", ts.URL+fmt.Sprintf("/api/admin/users/%d", ownerID), tokBob, nil)
	if code != 409 || protErr["error"] != "OWNER_PROTECTED" {
		t.Fatalf("expected 409 OWNER_PROTECTED when deleting owner, got %d %v", code, protErr)
	}

	// Closed registration mode blocks even with valid invite
	code, _ = doJSON(t, client, "PATCH", ts.URL+"/api/admin/settings", tokOwner, map[string]any{"registration_mode": "closed"})
	if code != 200 {
		t.Fatalf("set closed mode: %d", code)
	}
	code, closedErr := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "charlie", "password": "password123", "invite_code": code2,
	})
	if code != 403 || closedErr["error"] != "REGISTRATION_CLOSED" {
		t.Fatalf("expected 403 REGISTRATION_CLOSED, got %d %v", code, closedErr)
	}

	// Settings persist across server restart (new Server instance on same Store)
	srv2 := NewServer(cfg, st, nil)
	ts2 := httptest.NewServer(srv2.Handler())
	defer ts2.Close()
	code, boot2 := doJSON(t, ts2.Client(), "GET", ts2.URL+"/api/auth/bootstrap", "", nil)
	if code != 200 || boot2["server_name"] != "极密基地" || boot2["registration_mode"] != "closed" || int(boot2["msg_ttl_hours"].(float64)) != 48 {
		t.Fatalf("persisted settings lost across restart: %d %v", code, boot2)
	}

	// Custom recovery key actually works for password recovery
	code, rstBob := doJSON(t, ts2.Client(), "POST", ts2.URL+"/api/auth/reset-password", "", map[string]string{
		"account": "bob_new", "recovery_key": "BOB-RECOVERY-9999", "new_password": "bobPassword2",
	})
	if code != 200 || rstBob["new_recovery_key"] == "" {
		t.Fatalf("custom recovery key reset failed: %d %v", code, rstBob)
	}

	// Non-owner superadmin cannot transfer ownership
	code, loginBob2 := doJSON(t, ts2.Client(), "POST", ts2.URL+"/api/auth/login", "", map[string]string{
		"account": "bob_new", "password": "bobPassword2",
	})
	if code != 200 {
		t.Fatalf("bob relogin: %d %v", code, loginBob2)
	}
	tokBob2 := loginBob2["token"].(string)
	code, _ = doJSON(t, ts2.Client(), "POST", ts2.URL+"/api/admin/owner/transfer", tokBob2, map[string]any{
		"to_user_id": bobID,
	})
	if code != 403 {
		t.Fatalf("expected non-owner transfer 403, got %d", code)
	}
	// Owner transfers ownership to bob_new
	code, _ = doJSON(t, ts2.Client(), "POST", ts2.URL+"/api/admin/owner/transfer", tokOwner, map[string]any{
		"to_user_id": bobID,
	})
	if code != 200 {
		t.Fatalf("transfer owner failed: %d", code)
	}
	code, meOwnerAfter := doJSON(t, ts2.Client(), "GET", ts2.URL+"/api/auth/me", tokOwner, nil)
	if code != 200 || meOwnerAfter["user"].(map[string]any)["is_server_owner"] != false {
		t.Fatalf("expected old owner is_server_owner=false, got %d %v", code, meOwnerAfter)
	}
	code, meBobAfter := doJSON(t, ts2.Client(), "GET", ts2.URL+"/api/auth/me", tokBob2, nil)
	if code != 200 || meBobAfter["user"].(map[string]any)["is_server_owner"] != true {
		t.Fatalf("expected new owner is_server_owner=true, got %d %v", code, meBobAfter)
	}
	sid1, _ := boot2["server_instance_id"].(string)
	sidMe, _ := meBobAfter["server_instance_id"].(string)
	if sid1 == "" || sid1 != sidMe {
		t.Fatalf("expected consistent non-empty server_instance_id, got boot=%q me=%q", sid1, sidMe)
	}

	// Separate DB instance must get a distinct server_instance_id
	tmp2 := t.TempDir()
	cfgOther := config.Default()
	cfgOther.DataDir = tmp2
	stOther, err := store.Open(cfgOther.DBPath(), cfgOther.FilesDir())
	if err != nil {
		t.Fatalf("open second store: %v", err)
	}
	defer stOther.Close()
	if sidOther := stOther.EnsureServerInstanceID(); sidOther == "" || sidOther == sid1 {
		t.Fatalf("expected distinct server_instance_id for separate DB, got %q vs %q", sidOther, sid1)
	}

	// New Server Owner (bob_new) changing password preserves is_server_owner=true
	code, chOwner := doJSON(t, ts2.Client(), "POST", ts2.URL+"/api/auth/change-password", tokBob2, map[string]string{
		"old_password": "bobPassword2", "new_password": "bobPassword3",
	})
	if code != 200 || chOwner["user"].(map[string]any)["is_server_owner"] != true {
		t.Fatalf("expected is_server_owner=true after change-password, got %d %v", code, chOwner)
	}

	// Server Owner cannot self-delete even when another superadmin (owner1) exists
	code, selfDelErr := doJSON(t, ts2.Client(), "POST", ts2.URL+"/api/auth/delete-account", tokBob2, map[string]string{
		"password": "bobPassword3",
	})
	if code != 409 || selfDelErr["error"] != "OWNER_PROTECTED" {
		t.Fatalf("expected 409 OWNER_PROTECTED on server owner self-delete, got %d %v", code, selfDelErr)
	}
}
