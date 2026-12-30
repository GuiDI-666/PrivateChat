package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"privatechat/internal/store"
)

func TestUserProfilePrivacyAndNoOtherAccountExposure(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	_, rA := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "secret_alice_01", "password": "password123", "nickname": "小艾",
	})
	tokA := rA["token"].(string)

	_, rB := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "secret_bob_02", "password": "password123", "nickname": "阿博",
	})
	tokB := rB["token"].(string)
	uidB := int64(rB["user"].(map[string]any)["id"].(float64))

	// 1. Search by nickname returns Bob with empty account
	st, searchRes := doJSON(t, c, "GET", ts.URL+"/api/users/search?q=阿博", tokA, nil)
	if st != http.StatusOK {
		t.Fatalf("search failed: %d", st)
	}
	users := searchRes["users"].([]any)
	if len(users) != 1 || users[0].(map[string]any)["account"].(string) != "" {
		t.Fatalf("expected Bob account stripped in /api/users/search, got %+v", users)
	}

	// 2. Wildcard account substring probe must NOT match Bob's account
	_, probeRes := doJSON(t, c, "GET", ts.URL+"/api/users/search?q=secret_bob", tokA, nil)
	if len(probeRes["users"].([]any)) != 0 {
		t.Fatalf("wildcard account probe leaked user: %+v", probeRes)
	}

	// 3. GET /api/users/{id} returns public profile with empty account and friend status
	st, profRes := doJSON(t, c, "GET", ts.URL+"/api/users/"+strconv.FormatInt(uidB, 10), tokA, nil)
	if st != http.StatusOK {
		t.Fatalf("profile failed: %d", st)
	}
	if profRes["user"].(map[string]any)["account"].(string) != "" || profRes["is_friend"] != false {
		t.Fatalf("unexpected profile response: %+v", profRes)
	}

	// 4. Become friends -> friend request, friends list, conversations, group members MUST strip other account
	_, fr := doJSON(t, c, "POST", ts.URL+"/api/friends/requests", tokA, map[string]any{
		"to_user_id": uidB, "greeting": "你好",
	})
	if fr["request"].(map[string]any)["from_user"].(map[string]any)["account"].(string) != "" {
		t.Fatalf("friend request leaked sender account: %+v", fr)
	}
	reqID := int64(fr["request"].(map[string]any)["id"].(float64))
	_, frHandled := doJSON(t, c, "POST", ts.URL+"/api/friends/requests/"+strconv.FormatInt(reqID, 10)+"/handle", tokB, map[string]any{"accept": true})
	if frHandled["request"].(map[string]any)["from_user"].(map[string]any)["account"].(string) != "" {
		t.Fatalf("handleRespondFriendRequest leaked sender account: %+v", frHandled)
	}

	_, fl := doJSON(t, c, "GET", ts.URL+"/api/friends", tokA, nil)
	if fl["friends"].([]any)[0].(map[string]any)["account"].(string) != "" {
		t.Fatalf("friends list leaked account: %+v", fl)
	}

	_, cl := doJSON(t, c, "GET", ts.URL+"/api/conversations", tokA, nil)
	for _, item := range cl["conversations"].([]any) {
		m := item.(map[string]any)
		if acc, ok := m["account"].(string); ok && acc != "" {
			t.Fatalf("conversations leaked friend account: %+v", m)
		}
	}

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokA, map[string]string{"name": "隐私测试群"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))
	inv := cg["group"].(map[string]any)["invite_code"].(string)
	_, _ = doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokB, map[string]string{"invite_code": inv})

	_, ml := doJSON(t, c, "GET", fmt.Sprintf("%s/api/groups/%d/members", ts.URL, gid), tokA, nil)
	for _, raw := range ml["members"].([]any) {
		mem := raw.(map[string]any)
		if int64(mem["user_id"].(float64)) == uidB && mem["account"].(string) != "" {
			t.Fatalf("group members leaked other member account: %+v", mem)
		}
	}

	// 5. Updating another member's title MUST NOT leak their account in response
	st, updMem := doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/members/%d", ts.URL, gid, uidB), tokA, map[string]string{
		"title": "MVP",
	})
	if st != http.StatusOK {
		t.Fatalf("update member failed: %d", st)
	}
	if updMem["member"].(map[string]any)["account"].(string) != "" {
		t.Fatalf("handleUpdateGroupMember leaked member account: %+v", updMem)
	}

	// 6. External bot with read_members MUST NOT receive member login accounts
	st, botRes := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/bots", ts.URL, gid), tokA, map[string]any{
		"name":        "PrivacyBot",
		"permissions": []string{"read_members"},
	})
	if st != http.StatusCreated {
		t.Fatalf("create bot failed: %d", st)
	}
	botTok := botRes["token"].(string)
	st, botMems := doJSON(t, c, "GET", ts.URL+"/api/bot/v1/group_members", botTok, nil)
	if st != http.StatusOK {
		t.Fatalf("bot group_members failed: %d", st)
	}
	for _, raw := range botMems["members"].([]any) {
		mem := raw.(map[string]any)
		if mem["account"].(string) != "" {
			t.Fatalf("external bot group_members leaked account: %+v", mem)
		}
	}
}

func TestGroupApprovalAdminNotificationAndPendingInbox(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	_, rOwner := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "appr_owner", "password": "password123", "nickname": "群主",
	})
	tokOwner := rOwner["token"].(string)

	_, rAdmin := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "appr_admin", "password": "password123", "nickname": "管理员",
	})
	tokAdmin := rAdmin["token"].(string)
	uidAdmin := int64(rAdmin["user"].(map[string]any)["id"].(float64))

	_, rApplicant := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "appr_newbie", "password": "password123", "nickname": "新人小王",
	})
	tokApplicant := rApplicant["token"].(string)

	// Create group in approval mode & promote Admin
	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokOwner, map[string]string{"name": "审批测试群"})
	grp := cg["group"].(map[string]any)
	gid := int64(grp["id"].(float64))
	groupNo := grp["group_no"].(string)
	inv := grp["invite_code"].(string)

	_, _ = doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokAdmin, map[string]string{"invite_code": inv})
	_, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/members/%d", ts.URL, gid, uidAdmin), tokOwner, map[string]string{"role": "admin"})
	_, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d", ts.URL, gid), tokOwner, map[string]string{"join_mode": "approval"})

	wsAdmin := dialWS(t, ts.URL, tokAdmin)
	defer wsAdmin.Close()
	wsApplicant := dialWS(t, ts.URL, tokApplicant)
	defer wsApplicant.Close()

	// Applicant requests to join by group_no with reason
	st, jr := doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokApplicant, map[string]string{
		"group_no": groupNo, "reason": "我是朋友介绍来的",
	})
	if st != http.StatusAccepted || jr["status"] != "pending" {
		t.Fatalf("expected 202 pending join request, got %d %+v", st, jr)
	}

	// Admin MUST receive real-time group.event { kind: "join_request" } with applicant & group info
	ev := readUntilType(t, wsAdmin, "group.event")
	payload := ev["payload"].(map[string]any)
	if payload["kind"] != "join_request" || payload["applicant_name"] != "新人小王" || payload["group_name"] != "审批测试群" {
		t.Fatalf("unexpected admin join_request ws event: %+v", payload)
	}

	// Admin pending inbox MUST list the request with group_name and stripped applicant account
	st, pend := doJSON(t, c, "GET", ts.URL+"/api/groups/requests/pending", tokAdmin, nil)
	if st != http.StatusOK {
		t.Fatalf("pending inbox failed: %d", st)
	}
	reqs := pend["requests"].([]any)
	if len(reqs) != 1 {
		t.Fatalf("expected 1 pending request in admin inbox, got %d", len(reqs))
	}
	reqObj := reqs[0].(map[string]any)
	if reqObj["group_name"] != "审批测试群" || reqObj["user"].(map[string]any)["account"].(string) != "" {
		t.Fatalf("unexpected pending request object: %+v", reqObj)
	}
	reqID := int64(reqObj["id"].(float64))

	// GET /api/groups reports pending_requests_count=1 for admin
	_, gl := doJSON(t, c, "GET", ts.URL+"/api/groups", tokAdmin, nil)
	if int(gl["groups"].([]any)[0].(map[string]any)["pending_requests_count"].(float64)) != 1 {
		t.Fatalf("expected pending_requests_count=1 for admin, got %+v", gl)
	}

	// Admin approves -> applicant receives join_request_handled(accepted=true), pending inbox becomes empty
	st, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/requests/%d/handle", ts.URL, gid, reqID), tokAdmin, map[string]bool{"accept": true})
	if st != http.StatusOK {
		t.Fatalf("approve request failed: %d", st)
	}
	appEv := readUntilType(t, wsApplicant, "group.event")
	if appEv["payload"].(map[string]any)["kind"] != "join_request_handled" || appEv["payload"].(map[string]any)["accepted"] != true {
		t.Fatalf("unexpected applicant approval event: %+v", appEv["payload"])
	}

	// Second approval attempt on already-handled request MUST return 409 Conflict (prevents duplicate join messages)
	stDup, _ := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/requests/%d/handle", ts.URL, gid, reqID), tokOwner, map[string]bool{"accept": true})
	if stDup != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on duplicate join request handle, got %d", stDup)
	}

	_, pendAfter := doJSON(t, c, "GET", ts.URL+"/api/groups/requests/pending", tokAdmin, nil)
	if len(pendAfter["requests"].([]any)) != 0 {
		t.Fatalf("expected 0 pending requests after approval, got %+v", pendAfter)
	}
}

func TestBotHelpSeparatesGroupUIFeatures(t *testing.T) {
	srv, _, ts := setupAuditServer(t)
	_ = ts
	rep := srv.bots.HandleBuiltinCommand(1, 1, "Alice", "/help")
	if rep == nil {
		t.Fatalf("expected /help reply")
	}
	for _, removed := range []string{"/checkin", "/poll", "/qqspeed"} {
		if strings.Contains(rep.Body, removed) {
			t.Fatalf("bot /help should not advertise UI group feature command %q: %s", removed, rep.Body)
		}
	}
	for _, kept := range []string{"/roll", "/choose", "/remind", "/ping"} {
		if !strings.Contains(rep.Body, kept) {
			t.Fatalf("bot /help missing pure bot command %q: %s", kept, rep.Body)
		}
	}
}

func TestRecallPurgesChatMediaButPreservesGroupFile(t *testing.T) {
	_, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, rA := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "rec_owner", "password": "password123", "nickname": "Owner",
	})
	tokA := rA["token"].(string)
	uidA := int64(rA["user"].(map[string]any)["id"].(float64))

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokA, map[string]string{"name": "撤回测试群"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))

	now := time.Now().Unix()
	exp := now + 86400
	makeDiskFile := func(id, scope string) string {
		storage := id + ".png"
		full := filepath.Join(st.FilesDir(), storage)
		// Minimal valid PNG header bytes
		if err := os.WriteFile(full, []byte("\x89PNG\r\n\x1a\nfake"), 0o644); err != nil {
			t.Fatalf("write file: %v", err)
		}
		if err := st.InsertFile(&store.FileRecord{
			ID: id, Scope: scope, TargetType: "group", TargetID: gid, UploaderID: uidA,
			Filename: storage, MimeType: "image/png", SizeBytes: 12, SHA256: "abc",
			StorageName: storage, Folder: "/", ExpiresAt: &exp, CreatedAt: now, URL: "/api/files/" + id,
		}); err != nil {
			t.Fatalf("insert file: %v", err)
		}
		return full
	}

	mediaPath := makeDiskFile("f_rec_media", "chat_media")
	groupFilePath := makeDiskFile("f_rec_gfile", "group_file")

	wsA := dialWS(t, ts.URL, tokA)
	defer wsA.Close()

	// 1. Send & recall chat_media image -> MUST delete from DB & disk immediately
	_ = wsA.WriteJSON(map[string]any{
		"type": "msg.send", "id": "m1",
		"payload": map[string]any{
			"client_msg_id": "cm_rec_img", "target_type": "group", "target_id": gid,
			"kind": "image", "body": "/api/files/f_rec_media",
		},
	})
	ack1 := readUntilType(t, wsA, "msg.ack")
	imgMsgID := int64(ack1["payload"].(map[string]any)["message"].(map[string]any)["id"].(float64))

	_ = wsA.WriteJSON(map[string]any{
		"type": "msg.recall", "id": "rec1",
		"payload": map[string]any{"message_id": imgMsgID},
	})
	_ = readUntilType(t, wsA, "msg.recalled")
	if _, err := st.GetFileByID("f_rec_media"); err != store.ErrNotFound {
		t.Fatalf("expected recalled chat_media removed from DB, got err=%v", err)
	}
	if _, err := os.Stat(mediaPath); !os.IsNotExist(err) {
		t.Fatalf("expected recalled chat_media removed from disk")
	}

	// 2. Send & recall group_file card -> MUST preserve shared group_file on disk & DB
	_ = wsA.WriteJSON(map[string]any{
		"type": "msg.send", "id": "m2",
		"payload": map[string]any{
			"client_msg_id": "cm_rec_gf", "target_type": "group", "target_id": gid,
			"kind": "file", "body": "f_rec_gfile.png",
			"meta_json": `{"file_id":"f_rec_gfile","url":"/api/files/f_rec_gfile"}`,
		},
	})
	ack2 := readUntilType(t, wsA, "msg.ack")
	gfMsgID := int64(ack2["payload"].(map[string]any)["message"].(map[string]any)["id"].(float64))

	_ = wsA.WriteJSON(map[string]any{
		"type": "msg.recall", "id": "rec2",
		"payload": map[string]any{"message_id": gfMsgID},
	})
	_ = readUntilType(t, wsA, "msg.recalled")
	if _, err := st.GetFileByID("f_rec_gfile"); err != nil {
		t.Fatalf("expected shared group_file preserved after recalling chat card, got err=%v", err)
	}
	if _, err := os.Stat(groupFilePath); err != nil {
		t.Fatalf("expected shared group_file preserved on disk, got err=%v", err)
	}
}

func TestUpdateMePreservesServerOwnerAndAnonymousPollViewerVotes(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	// 1. Register server owner (first user) and member Bob
	_, rA := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "own_keep", "password": "password123", "nickname": "OwnerOne",
	})
	tokA := rA["token"].(string)
	uidA := int64(rA["user"].(map[string]any)["id"].(float64))
	if rA["user"].(map[string]any)["is_server_owner"] != true {
		t.Fatalf("expected first user to be server owner")
	}

	// Updating own profile via PATCH /api/users/me MUST preserve is_server_owner=true
	code, upd := doJSON(t, c, "PATCH", ts.URL+"/api/users/me", tokA, map[string]any{
		"nickname":  "OwnerRenamed",
		"signature": "still owner",
	})
	if code != 200 || upd["user"].(map[string]any)["is_server_owner"] != true {
		t.Fatalf("PATCH /api/users/me dropped is_server_owner: code=%d resp=%v", code, upd)
	}

	_, rB := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "poll_bob", "password": "password123", "nickname": "Bob",
	})
	tokB := rB["token"].(string)
	uidB := int64(rB["user"].(map[string]any)["id"].(float64))

	// Create group and add Bob
	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokA, map[string]string{"name": "匿名投票群"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))
	_, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/members", ts.URL, gid), tokA, map[string]any{"user_id": uidB})

	wsA := dialWS(t, ts.URL, tokA)
	defer wsA.Close()
	wsB := dialWS(t, ts.URL, tokB)
	defer wsB.Close()

	// Create an anonymous multi-select poll
	pCode, pRes := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/polls", ts.URL, gid), tokA, map[string]any{
		"question":     "团建选址",
		"options":      []string{"烧烤", "火锅", "露营"},
		"multi_select": true,
		"anonymous":    true,
	})
	if pCode != 201 {
		t.Fatalf("create poll failed: %d %v", pCode, pRes)
	}
	pollID := pRes["poll"].(map[string]any)["id"].(string)
	_ = readUntilType(t, wsA, "poll.updated")
	_ = readUntilType(t, wsB, "poll.updated")

	// Owner votes for [0, 2]: Owner's WS event MUST include uidA; Bob's WS event MUST mask uidA to -1
	vCode, _ := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/polls/%s/vote", ts.URL, gid, pollID), tokA, map[string]any{
		"option_indices": []int{0, 2},
	})
	if vCode != 200 {
		t.Fatalf("vote failed: %d", vCode)
	}
	evA := readUntilType(t, wsA, "poll.updated")
	evB := readUntilType(t, wsB, "poll.updated")

	hasUID := func(pollMap map[string]any, optIdx int, targetUID int64) bool {
		opts := pollMap["options"].([]any)
		votes := opts[optIdx].(map[string]any)["votes"].([]any)
		for _, v := range votes {
			if int64(v.(float64)) == targetUID {
				return true
			}
		}
		return false
	}

	pollA := evA["payload"].(map[string]any)["poll"].(map[string]any)
	pollB := evB["payload"].(map[string]any)["poll"].(map[string]any)
	if !hasUID(pollA, 0, uidA) || !hasUID(pollA, 2, uidA) {
		t.Fatalf("voter WS poll.updated should retain voter's own uid=%d, got %+v", uidA, pollA["options"])
	}
	if hasUID(pollB, 0, uidA) || hasUID(pollB, 2, uidA) || !hasUID(pollB, 0, -1) {
		t.Fatalf("other member WS poll.updated leaked voter uid=%d: %+v", uidA, pollB["options"])
	}

	// Reload GET /api/messages: Owner sees own uidA in anonymous poll card, Bob sees -1 (zero privacy leak)
	_, msgsA := doJSON(t, c, "GET", fmt.Sprintf("%s/api/messages?target_type=group&target_id=%d&limit=20", ts.URL, gid), tokA, nil)
	_, msgsB := doJSON(t, c, "GET", fmt.Sprintf("%s/api/messages?target_type=group&target_id=%d&limit=20", ts.URL, gid), tokB, nil)

	findPollMeta := func(resp map[string]any) map[string]any {
		for _, raw := range resp["messages"].([]any) {
			m := raw.(map[string]any)
			if m["kind"] == "poll" {
				var meta map[string]any
				_ = json.Unmarshal([]byte(m["meta_json"].(string)), &meta)
				return meta["poll"].(map[string]any)
			}
		}
		return nil
	}
	histPollA := findPollMeta(msgsA)
	histPollB := findPollMeta(msgsB)
	if histPollA == nil || !hasUID(histPollA, 0, uidA) || !hasUID(histPollA, 2, uidA) {
		t.Fatalf("GET /api/messages should preserve owner's own anonymous votes on reload: %+v", histPollA)
	}
	if histPollB == nil || hasUID(histPollB, 0, uidA) || !hasUID(histPollB, 0, -1) {
		t.Fatalf("GET /api/messages must keep anonymous votes masked for other viewers: %+v", histPollB)
	}
}

func TestGroupUpdateMyRoleMemberACLAndCrossDeviceLeave(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	_, rOwner := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "acl_owner", "password": "password123", "nickname": "Owner",
	})
	tokOwner := rOwner["token"].(string)
	uidOwner := int64(rOwner["user"].(map[string]any)["id"].(float64))

	_, rMem := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "acl_mem", "password": "password123", "nickname": "Member",
	})
	tokMem := rMem["token"].(string)
	uidMem := int64(rMem["user"].(map[string]any)["id"].(float64))

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokOwner, map[string]string{"name": "权限测试群"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))
	_, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/members", ts.URL, gid), tokOwner, map[string]any{"user_id": uidMem})

	// 1. PATCH /api/groups/{id} must return caller's my_role ("owner")
	uCode, uRes := doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d", ts.URL, gid), tokOwner, map[string]any{
		"description": "新群简介",
	})
	if uCode != 200 || uRes["group"].(map[string]any)["my_role"] != "owner" {
		t.Fatalf("expected my_role=owner from PATCH group, got code=%d group=%+v", uCode, uRes["group"])
	}

	// 2. Regular member attempting to mute/title/edit another member MUST receive 403 FORBIDDEN (never silent 200)
	fCode1, _ := doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/members/%d", ts.URL, gid, uidOwner), tokMem, map[string]any{
		"mute_mins": 10,
	})
	if fCode1 != http.StatusForbidden {
		t.Fatalf("expected 403 for member muting owner, got %d", fCode1)
	}
	fCode2, _ := doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/members/%d", ts.URL, gid, uidMem), tokMem, map[string]any{
		"title": "自封大佬",
	})
	if fCode2 != http.StatusForbidden {
		t.Fatalf("expected 403 for member setting own title, got %d", fCode2)
	}
	// Owner attempting to override member's personal notify_pref MUST receive 403
	fCode3, _ := doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/members/%d", ts.URL, gid, uidMem), tokOwner, map[string]any{
		"notify_pref": "mute",
	})
	if fCode3 != http.StatusForbidden {
		t.Fatalf("expected 403 for owner modifying other member's notify_pref, got %d", fCode3)
	}
	// Self updating own card_name still succeeds
	okCode, _ := doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/members/%d", ts.URL, gid, uidMem), tokMem, map[string]any{
		"card_name": "小队员",
	})
	if okCode != 200 {
		t.Fatalf("expected 200 for self card_name update, got %d", okCode)
	}

	// 3. Leaving group emits group.event { kind: "left" } to the leaving user's own devices
	wsMem := dialWS(t, ts.URL, tokMem)
	defer wsMem.Close()
	lCode, _ := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/leave", ts.URL, gid), tokMem, nil)
	if lCode != 200 {
		t.Fatalf("leave group failed: %d", lCode)
	}
	ev := readUntilType(t, wsMem, "group.event")
	p := ev["payload"].(map[string]any)
	if p["kind"] != "left" || int64(p["group_id"].(float64)) != gid {
		t.Fatalf("expected self group.event kind=left for gid=%d, got %+v", gid, p)
	}
}

func TestUploadRejectsEmptyFile(t *testing.T) {
	_, st, ts := setupAuditServer(t)
	c := ts.Client()

	_, rA := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "empty_up_u1", "password": "password123", "nickname": "EmptyTester",
	})
	tok := rA["token"].(string)
	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tok, map[string]string{"name": "空文件拦截群"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))

	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("scope", "group_file")
	_ = w.WriteField("target_type", "group")
	_ = w.WriteField("target_id", strconv.FormatInt(gid, 10))
	_, err := w.CreateFormFile("file", "empty.txt")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	_ = w.Close()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/files/upload", &body)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("upload request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 EMPTY_FILE for 0-byte upload, got %d", resp.StatusCode)
	}
	entries, _ := os.ReadDir(st.FilesDir())
	if len(entries) != 0 {
		t.Fatalf("expected no residual file on disk after 0-byte upload rejection, found %d", len(entries))
	}
}
