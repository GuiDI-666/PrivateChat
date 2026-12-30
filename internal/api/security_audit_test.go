package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"sync"
	"sync/atomic"
	"testing"

	"privatechat/internal/config"
	"privatechat/internal/hub"
	"privatechat/internal/store"
)

func setupAuditServer(t *testing.T) (*Server, *store.Store, *httptest.Server) {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	cfg.VoiceMode = "mesh"
	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srv := NewServer(cfg, st, nil)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, st, ts
}

func TestGroupInviteCodeHiddenFromRegularMembers(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "owner_u", "password": "password123", "nickname": "Owner",
	})
	tokOwner := r1["token"].(string)

	_, r2 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "member_u", "password": "password123", "nickname": "Member",
	})
	tokMember := r2["token"].(string)

	code, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokOwner, map[string]string{"name": "SecretGroup"})
	if code != 201 {
		t.Fatalf("create group: %d %v", code, cg)
	}
	grp := cg["group"].(map[string]any)
	gid := int64(grp["id"].(float64))
	inviteCode := grp["invite_code"].(string)
	if inviteCode == "" {
		t.Fatalf("owner should receive invite_code")
	}

	// Member joins using invite code; join response must strip invite_code for member
	code, jg := doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokMember, map[string]string{"invite_code": inviteCode})
	if code != 200 {
		t.Fatalf("join group: %d %v", code, jg)
	}
	if jgrp, ok := jg["group"].(map[string]any); ok {
		if ic, _ := jgrp["invite_code"].(string); ic != "" {
			t.Fatalf("join response leaked invite_code %q to regular member", ic)
		}
	}

	// GET /api/groups must NOT expose invite_code to regular member, while exposing it to owner
	_, lgMember := doJSON(t, c, "GET", ts.URL+"/api/groups", tokMember, nil)
	mGroups := lgMember["groups"].([]any)
	if len(mGroups) != 1 {
		t.Fatalf("expected 1 group for member, got %d", len(mGroups))
	}
	if ic, _ := mGroups[0].(map[string]any)["invite_code"].(string); ic != "" {
		t.Fatalf("GET /api/groups leaked invite_code %q to regular member", ic)
	}

	_, lgOwner := doJSON(t, c, "GET", ts.URL+"/api/groups", tokOwner, nil)
	oGroups := lgOwner["groups"].([]any)
	if ic, _ := oGroups[0].(map[string]any)["invite_code"].(string); ic != inviteCode {
		t.Fatalf("owner should still see invite_code %q, got %q", inviteCode, ic)
	}

	// Re-joining as owner must preserve my_role=owner (not overwrite with "member")
	_, jOwner := doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokOwner, map[string]string{"invite_code": inviteCode})
	if jOwner["group"].(map[string]any)["my_role"] != "owner" {
		t.Fatalf("expected owner role preserved on already_member join, got %v", jOwner["group"].(map[string]any)["my_role"])
	}

	// Updating group must NOT leak invite_code via WS group.event to member
	wsMember := dialWS(t, ts.URL, tokMember)
	defer wsMember.Close()
	code, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d", ts.URL, gid), tokOwner, map[string]any{
		"announcement": "New announcement",
	})
	if code != 200 {
		t.Fatalf("update group failed: %d", code)
	}
	ev := readUntilType(t, wsMember, "group.event")
	payload := ev["payload"].(map[string]any)
	if evGrp, ok := payload["group"].(map[string]any); ok {
		if ic, _ := evGrp["invite_code"].(string); ic != "" {
			t.Fatalf("WS group.event leaked invite_code %q to member", ic)
		}
	}
}

func TestLegacyVotePollCannotOverwriteForeignMessage(t *testing.T) {
	srv, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "u_alpha", "password": "password123", "nickname": "Alpha",
	})
	tok1 := r1["token"].(string)
	uid1 := int64(r1["user"].(map[string]any)["id"].(float64))

	_, r2 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "u_beta", "password": "password123", "nickname": "Beta",
	})
	tok2 := r2["token"].(string)

	_, cg1 := doJSON(t, c, "POST", ts.URL+"/api/groups", tok1, map[string]string{"name": "G1"})
	gid1 := int64(cg1["group"].(map[string]any)["id"].(float64))

	_, cg2 := doJSON(t, c, "POST", ts.URL+"/api/groups", tok2, map[string]string{"name": "G2"})
	gid2 := int64(cg2["group"].(map[string]any)["id"].(float64))

	// Create a sensitive text message in G2
	victimMsg, _, err := st.CreateMessage("cm_victim", "group", gid2, uid1, "user", nil, "text", "DO NOT OVERWRITE", "{}", nil, 3600)
	if err != nil {
		t.Fatalf("create victim msg: %v", err)
	}

	// Create an in-memory bot poll in G1
	reply := srv.bots.HandleBuiltinCommand(gid1, uid1, "Alpha", "/poll Lunch? | Noodles | Rice")
	if reply == nil {
		t.Fatalf("expected bot poll reply")
	}
	// Extract poll id from meta_json
	var parsed struct {
		Poll struct {
			ID string `json:"id"`
		} `json:"poll"`
	}
	if err := json.Unmarshal([]byte(reply.MetaJSON), &parsed); err != nil || parsed.Poll.ID == "" {
		t.Fatalf("failed to extract poll ID from %s: %v", reply.MetaJSON, err)
	}
	pollID := parsed.Poll.ID

	// Attacker in G1 votes on G1's poll while supplying victimMsg.ID from G2!
	code, _ := doJSON(t, c, "POST", fmt.Sprintf("%s/api/polls/%s/vote", ts.URL, pollID), tok1, map[string]any{
		"option_index": 0,
		"group_id":     gid1,
		"message_id":   victimMsg.ID,
	})
	if code != 200 {
		t.Fatalf("vote failed: %d", code)
	}

	// Victim message in G2 MUST remain untouched!
	after, err := st.GetMessageByID(victimMsg.ID)
	if err != nil {
		t.Fatalf("get victim msg: %v", err)
	}
	if after.Body != "DO NOT OVERWRITE" {
		t.Fatalf("foreign message was overwritten by poll vote! got %q", after.Body)
	}
}

func TestSearchLikeWildcardsEscaped(t *testing.T) {
	_, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "alice_one", "password": "password123", "nickname": "AliceOne",
	})
	uid1 := int64(r1["user"].(map[string]any)["id"].(float64))
	tok1 := r1["token"].(string)

	_, _ = doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "bob_two", "password": "password123", "nickname": "BobTwo",
	})

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tok1, map[string]string{"name": "SearchGrp"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))

	_, _, _ = st.CreateMessage("m1", "group", gid, uid1, "user", nil, "text", "normal hello world", "{}", nil, 3600)
	_, _, _ = st.CreateMessage("m2", "group", gid, uid1, "user", nil, "text", "discount 50% off", "{}", nil, 3600)

	// Searching literal "%" should only match the message containing "%"
	msgs, err := st.SearchMessages(uid1, "group", gid, "%", 50)
	if err != nil {
		t.Fatalf("search messages: %v", err)
	}
	if len(msgs) != 1 || msgs[0].Body != "discount 50% off" {
		t.Fatalf("expected 1 literal %% match, got %d: %+v", len(msgs), msgs)
	}

	// Searching literal "%" in SearchUsers must not match all users
	users, err := st.SearchUsers("%", uid1, 20)
	if err != nil {
		t.Fatalf("search users: %v", err)
	}
	if len(users) != 0 {
		t.Fatalf("expected 0 users for literal %%, got %d", len(users))
	}
}

func TestRaffleDrawAndCheckinAtomicity(t *testing.T) {
	_, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "raffle_owner", "password": "password123", "nickname": "RaffleOwner",
	})
	uid1 := int64(r1["user"].(map[string]any)["id"].(float64))
	tok1 := r1["token"].(string)

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tok1, map[string]string{"name": "RaffleGrp"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))

	// Concurrent check-in: exactly 1 succeeds, others get ErrAlreadyCheckedIn
	var checkinOK atomic.Int32
	var checkinDup atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := st.DoGroupCheckin(gid, uid1, "hi")
			if err == nil {
				checkinOK.Add(1)
			} else if err == store.ErrAlreadyCheckedIn {
				checkinDup.Add(1)
			}
		}()
	}
	wg.Wait()
	if checkinOK.Load() != 1 || checkinDup.Load() != 5 {
		t.Fatalf("expected 1 checkin ok & 5 ErrAlreadyCheckedIn, got ok=%d dup=%d", checkinOK.Load(), checkinDup.Load())
	}

	// Concurrent raffle draw: exactly 1 succeeds, others get ErrRaffleClosed
	raf, err := st.CreateGroupRaffle("raf_atomic_1", gid, uid1, "Prize", "Coffee", 1)
	if err != nil {
		t.Fatalf("create raffle: %v", err)
	}
	if _, err := st.JoinGroupRaffle(raf.ID, uid1); err != nil {
		t.Fatalf("join raffle: %v", err)
	}
	var drawOK atomic.Int32
	var drawClosed atomic.Int32
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := st.DrawGroupRaffle(raf.ID)
			if err == nil {
				drawOK.Add(1)
			} else if err == store.ErrRaffleClosed {
				drawClosed.Add(1)
			}
		}()
	}
	wg.Wait()
	if drawOK.Load() != 1 || drawClosed.Load() != 5 {
		t.Fatalf("expected 1 draw ok & 5 ErrRaffleClosed, got ok=%d closed=%d", drawOK.Load(), drawClosed.Load())
	}
}

func TestSystemStatusFiltersPrivateVoiceRooms(t *testing.T) {
	srv, _, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "v_owner", "password": "password123", "nickname": "VOwner",
	})
	tok1 := r1["token"].(string)
	uid1 := int64(r1["user"].(map[string]any)["id"].(float64))

	_, r2 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "v_outsider", "password": "password123", "nickname": "Outsider",
	})
	tok2 := r2["token"].(string)

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tok1, map[string]string{"name": "PrivateVoice"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))
	roomID := fmt.Sprintf("group:%d", gid)
	srv.hub.JoinVoiceRoom(roomID, hub.VoicePeer{UserID: uid1, Nickname: "VOwner"})

	code, status := doJSON(t, c, "GET", ts.URL+"/api/system/status", tok2, nil)
	if code != 200 {
		t.Fatalf("system status failed: %d", code)
	}
	rooms := status["voice_rooms"].(map[string]any)
	if _, leaked := rooms[roomID]; leaked {
		t.Fatalf("system status leaked private voice room %s to outsider", roomID)
	}
}

func TestConcurrentMessageBurstAndCleanup(t *testing.T) {
	_, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "burst_owner", "password": "password123", "nickname": "BurstOwner",
	})
	tok1 := r1["token"].(string)
	uid1 := int64(r1["user"].(map[string]any)["id"].(float64))

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tok1, map[string]string{"name": "BurstGrp"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))

	// 10 goroutines concurrently writing 10 messages each + duplicate retries
	var wg sync.WaitGroup
	var errCount atomic.Int32
	for g := 0; g < 10; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				cid := fmt.Sprintf("burst_%d_%d", worker, i)
				if _, _, err := st.CreateMessage(cid, "group", gid, uid1, "user", nil, "text", fmt.Sprintf("msg-%d-%d", worker, i), "{}", nil, 3600); err != nil {
					errCount.Add(1)
				}
				// Idempotent duplicate should not error or double-insert
				if _, dup, err := st.CreateMessage(cid, "group", gid, uid1, "user", nil, "text", fmt.Sprintf("msg-%d-%d", worker, i), "{}", nil, 3600); err != nil || !dup {
					errCount.Add(1)
				}
			}
		}(g)
	}
	wg.Wait()
	if errCount.Load() != 0 {
		t.Fatalf("expected 0 errors during concurrent message burst, got %d", errCount.Load())
	}

	msgs, err := st.ListMessages(uid1, "group", gid, 0, 100)
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	// 100 burst messages + 1 system create_group message => limit 100 caps at 100
	if len(msgs) != 100 {
		t.Fatalf("expected 100 messages returned at cap, got %d", len(msgs))
	}
}

func TestGroupAvatarPermanentRetention(t *testing.T) {
	_, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "ga_owner", "password": "password123", "nickname": "GAOwner",
	})
	tokOwner := r1["token"].(string)

	_, r2 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "ga_member", "password": "password123", "nickname": "GAMember",
	})
	tokMember := r2["token"].(string)

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokOwner, map[string]string{"name": "AvatarGrp"})
	grp := cg["group"].(map[string]any)
	gid := int64(grp["id"].(float64))
	inviteCode := grp["invite_code"].(string)
	_, _ = doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokMember, map[string]string{"invite_code": inviteCode})

	uploadAvatar := func(tok string) (int, map[string]any) {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		_ = w.WriteField("scope", "group_avatar")
		_ = w.WriteField("target_type", "group")
		_ = w.WriteField("target_id", fmt.Sprintf("%d", gid))
		part, _ := w.CreateFormFile("file", "grp.png")
		// Valid minimal 1x1 PNG header bytes so http.DetectContentType returns image/png
		_, _ = part.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'})
		_ = w.Close()
		req, _ := http.NewRequest("POST", ts.URL+"/api/files/upload", &body)
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", w.FormDataContentType())
		resp, err := c.Do(req)
		if err != nil {
			t.Fatalf("upload req: %v", err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// Regular member must NOT be allowed to upload group_avatar
	if code, _ := uploadAvatar(tokMember); code != 403 {
		t.Fatalf("expected 403 for regular member uploading group_avatar, got %d", code)
	}

	// Owner succeeds and expires_at MUST be nil (permanent)
	code, res := uploadAvatar(tokOwner)
	if code != 201 {
		t.Fatalf("expected 201 for owner uploading group_avatar, got %d: %v", code, res)
	}
	fObj := res["file"].(map[string]any)
	if fObj["expires_at"] != nil {
		t.Fatalf("group_avatar should be permanent (expires_at=nil), got %v", fObj["expires_at"])
	}
	fid := fObj["id"].(string)
	if _, err := st.CleanupExpired(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if _, err := st.GetFileByID(fid); err != nil {
		t.Fatalf("group_avatar should survive cleanup: %v", err)
	}
}

func TestRegisterDoesNotBurnInviteOnConflict(t *testing.T) {
	_, st, ts := setupAuditServer(t)
	c := ts.Client()

	// 1st user becomes server owner
	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "inv_owner", "password": "password123", "nickname": "Owner",
	})
	tokOwner := r1["token"].(string)

	// Switch to invite mode
	code, _ := doJSON(t, c, "PATCH", ts.URL+"/api/admin/settings", tokOwner, map[string]any{
		"registration_mode": "invite",
	})
	if code != 200 {
		t.Fatalf("set invite mode failed: %d", code)
	}

	// Create single-use invite code
	inv, err := st.CreateInvite("ONESHOT1", 1, 1, nil, "one-shot")
	if err != nil {
		t.Fatalf("create invite: %v", err)
	}

	// Attempting to register with an existing account name must return 409 WITHOUT burning the invite
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "inv_owner", "password": "password123", "nickname": "Dup", "invite_code": inv.Code,
	})
	if code != 409 {
		t.Fatalf("expected 409 on duplicate account, got %d", code)
	}

	// Attempting with too-short recovery key must return 400 WITHOUT burning the invite
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "inv_user2", "password": "password123", "nickname": "U2", "invite_code": inv.Code, "recovery_key": "123",
	})
	if code != 400 {
		t.Fatalf("expected 400 on short recovery key, got %d", code)
	}

	// Now valid registration with the same single-use invite MUST succeed
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "inv_user2", "password": "password123", "nickname": "U2", "invite_code": inv.Code,
	})
	if code != 201 {
		t.Fatalf("single-use invite should still work after failed attempts, got %d", code)
	}
}

func TestMarkReadAuthorization(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "mr_alice", "password": "password123", "nickname": "Alice",
	})
	tokAlice := r1["token"].(string)
	uidAlice := int64(r1["user"].(map[string]any)["id"].(float64))

	_, r2 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "mr_stranger", "password": "password123", "nickname": "Stranger",
	})
	tokStranger := r2["token"].(string)

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokAlice, map[string]string{"name": "PrivateGrp"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))

	// Stranger cannot mark read in non-friend DM
	if code, _ := doJSON(t, c, "POST", ts.URL+"/api/messages/read", tokStranger, map[string]any{
		"target_type": "dm", "target_id": uidAlice, "last_read_msg_id": 10,
	}); code != 403 {
		t.Fatalf("expected 403 for non-friend DM mark-read, got %d", code)
	}

	// Stranger cannot mark read in non-member group
	if code, _ := doJSON(t, c, "POST", ts.URL+"/api/messages/read", tokStranger, map[string]any{
		"target_type": "group", "target_id": gid, "last_read_msg_id": 10,
	}); code != 403 {
		t.Fatalf("expected 403 for non-member group mark-read, got %d", code)
	}

	// Owner can mark read in own group
	if code, _ := doJSON(t, c, "POST", ts.URL+"/api/messages/read", tokAlice, map[string]any{
		"target_type": "group", "target_id": gid, "last_read_msg_id": 10,
	}); code != 200 {
		t.Fatalf("expected 200 for member group mark-read, got %d", code)
	}
}

func TestAvatarUploadRejectsSpoofedMime(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "mime_user", "password": "password123", "nickname": "MimeUser",
	})
	tok := r1["token"].(string)

	uploadSpoofed := func(filename, spoofedContentType string, payload []byte) int {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		_ = w.WriteField("scope", "avatar")
		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, filename))
		h.Set("Content-Type", spoofedContentType)
		part, _ := w.CreatePart(h)
		_, _ = part.Write(payload)
		_ = w.Close()
		req, _ := http.NewRequest("POST", ts.URL+"/api/files/upload", &body)
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", w.FormDataContentType())
		resp, err := c.Do(req)
		if err != nil {
			t.Fatalf("upload: %v", err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}

	// HTML disguised as image/png must be rejected (400)
	if code := uploadSpoofed("evil.png", "image/png", []byte("<html><script>alert(1)</script></html>")); code != 400 {
		t.Fatalf("expected 400 for spoofed HTML avatar, got %d", code)
	}
	// SVG disguised as image/png must be rejected (400)
	if code := uploadSpoofed("evil2.png", "image/png", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)); code != 400 {
		t.Fatalf("expected 400 for spoofed SVG avatar, got %d", code)
	}
	// Real PNG magic bytes succeed (201)
	if code := uploadSpoofed("ok.png", "application/octet-stream", []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}); code != 201 {
		t.Fatalf("expected 201 for valid PNG avatar, got %d", code)
	}
}

func TestOriginValidationStrictness(t *testing.T) {
	srv, _, _ := setupAuditServer(t)

	allowed := [][2]string{
		{"", "203.0.113.10:8090"},
		{"tauri://localhost", "203.0.113.10:8090"},
		{"http://tauri.localhost", "203.0.113.10:8090"},
		{"https://tauri.localhost", "203.0.113.10:8090"},
		{"http://127.0.0.1:5173", "203.0.113.10:8090"},
		{"http://localhost:8090", "203.0.113.10:8090"},
		{"http://203.0.113.10:8090", "203.0.113.10:8090"},
	}
	for _, tc := range allowed {
		if !srv.isAllowedOrigin(tc[0], tc[1]) {
			t.Errorf("expected origin %q (host %q) to be allowed", tc[0], tc[1])
		}
	}

	blocked := [][2]string{
		{"http://localhost.evil.com", "203.0.113.10:8090"},
		{"http://127.0.0.1.evil.com", "203.0.113.10:8090"},
		{"http://evil.com/http://203.0.113.10:8090", "203.0.113.10:8090"},
		{"https://attacker.example", "203.0.113.10:8090"},
		{"javascript://localhost", "203.0.113.10:8090"},
	}
	for _, tc := range blocked {
		if srv.isAllowedOrigin(tc[0], tc[1]) {
			t.Errorf("expected origin %q (host %q) to be blocked", tc[0], tc[1])
		}
	}
}

func TestAdminCannotRecallOwnerMessage(t *testing.T) {
	srv, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, r1 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "rec_owner", "password": "password123", "nickname": "Owner",
	})
	tokOwner := r1["token"].(string)
	uidOwner := int64(r1["user"].(map[string]any)["id"].(float64))

	_, r2 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "rec_admin", "password": "password123", "nickname": "Admin",
	})
	tokAdmin := r2["token"].(string)
	uidAdmin := int64(r2["user"].(map[string]any)["id"].(float64))

	_, r3 := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "rec_mem", "password": "password123", "nickname": "Member",
	})
	tokMem := r3["token"].(string)
	uidMem := int64(r3["user"].(map[string]any)["id"].(float64))

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokOwner, map[string]string{"name": "RecallGrp"})
	grp := cg["group"].(map[string]any)
	gid := int64(grp["id"].(float64))
	invCode := grp["invite_code"].(string)

	_, _ = doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokAdmin, map[string]string{"invite_code": invCode})
	_, _ = doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokMem, map[string]string{"invite_code": invCode})
	_, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/members/%d", ts.URL, gid, uidAdmin), tokOwner, map[string]any{"role": "admin"})

	ownerMsg, _, err := st.CreateMessage("cm_owner_1", "group", gid, uidOwner, "user", nil, "text", "Owner notice", "{}", nil, 3600)
	if err != nil {
		t.Fatalf("create owner msg: %v", err)
	}
	memMsg, _, err := st.CreateMessage("cm_mem_1", "group", gid, uidMem, "user", nil, "text", "Member msg", "{}", nil, 3600)
	if err != nil {
		t.Fatalf("create mem msg: %v", err)
	}

	adminClient := &hub.Client{UserID: uidAdmin}
	payloadOwner, _ := json.Marshal(map[string]any{"message_id": ownerMsg.ID})
	srv.handleWSMsgRecall(adminClient, hub.Packet{Type: "msg.recall", ID: "r1", Payload: payloadOwner})
	if m, _ := st.GetMessageByID(ownerMsg.ID); m.Recalled {
		t.Fatalf("group admin must NOT be able to recall group owner's message")
	}

	payloadMem, _ := json.Marshal(map[string]any{"message_id": memMsg.ID})
	srv.handleWSMsgRecall(adminClient, hub.Packet{Type: "msg.recall", ID: "r2", Payload: payloadMem})
	if m, _ := st.GetMessageByID(memMsg.ID); !m.Recalled {
		t.Fatalf("group admin should be able to recall regular member's message")
	}
}
