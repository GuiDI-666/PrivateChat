package api

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/pion/ice/v4"
	"github.com/pion/webrtc/v4"

	"privatechat/internal/config"
	"privatechat/internal/store"
)

func setupSFUTestServer(t *testing.T) (*Server, *store.Store, *httptest.Server) {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	cfg.VoiceMode = "sfu"
	cfg.ICEServers = nil // pure localhost ICE in unit tests
	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srv := NewServer(cfg, st, nil)
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, st, ts
}

var apiTestLoopbackWebRTCAPI = func() *webrtc.API {
	m := &webrtc.MediaEngine{}
	_ = m.RegisterDefaultCodecs()
	se := webrtc.SettingEngine{}
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	se.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
	se.SetIncludeLoopbackCandidate(true)
	return webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithSettingEngine(se))
}()

func createTestClientOffer(t *testing.T) (*webrtc.PeerConnection, webrtc.SessionDescription) {
	t.Helper()
	pc, err := apiTestLoopbackWebRTCAPI.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("new pc: %v", err)
	}
	if _, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio, webrtc.RTPTransceiverInit{
		Direction: webrtc.RTPTransceiverDirectionSendrecv,
	}); err != nil {
		_ = pc.Close()
		t.Fatalf("add transceiver: %v", err)
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		_ = pc.Close()
		t.Fatalf("create offer: %v", err)
	}
	if err := pc.SetLocalDescription(offer); err != nil {
		_ = pc.Close()
		t.Fatalf("set local desc: %v", err)
	}
	return pc, offer
}

func TestDMVoiceCanonicalSingleChannelAndInviteReject(t *testing.T) {
	_, _, ts := setupSFUTestServer(t)
	c := ts.Client()

	_, rA := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "voice_alice", "password": "password123", "nickname": "Alice",
	})
	tokA := rA["token"].(string)
	uidA := int64(rA["user"].(map[string]any)["id"].(float64))

	_, rB := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "voice_bob", "password": "password123", "nickname": "Bob",
	})
	tokB := rB["token"].(string)
	uidB := int64(rB["user"].(map[string]any)["id"].(float64))

	// Become friends
	_, fr := doJSON(t, c, "POST", ts.URL+"/api/friends/requests", tokA, map[string]any{
		"to_user_id": uidB, "greeting": "hi",
	})
	reqID := int64(fr["request"].(map[string]any)["id"].(float64))
	_, _ = doJSON(t, c, "POST", ts.URL+"/api/friends/requests/"+strconv.FormatInt(reqID, 10)+"/handle", tokB, map[string]any{"accept": true})

	wsA := dialWS(t, ts.URL, tokA)
	defer wsA.Close()
	wsB := dialWS(t, ts.URL, tokB)
	defer wsB.Close()

	// Canonical DM room is dm:<min>-<max>, deliberately send reversed ID from Alice!
	canonRoom := fmt.Sprintf("dm:%d-%d", uidA, uidB)
	reversedRoom := fmt.Sprintf("dm:%d-%d", uidB, uidA)
	if uidA > uidB {
		canonRoom, reversedRoom = reversedRoom, canonRoom
	}

	pcA, offerA := createTestClientOffer(t)
	defer pcA.Close()

	// Alice joins using REVERSED room ID -> server MUST normalize to canonRoom and send rtc.invite to Bob
	_ = wsA.WriteJSON(map[string]any{
		"type": "sfu.join",
		"id":   "join_a",
		"payload": map[string]any{
			"room_id": reversedRoom,
			"muted":   false,
			"offer":   offerA,
		},
	})
	ansA := readUntilType(t, wsA, "sfu.answer")
	if ansA["payload"].(map[string]any)["room_id"] != canonRoom {
		t.Fatalf("expected canonical room_id %s in sfu.answer, got %v", canonRoom, ansA["payload"])
	}

	invB := readUntilType(t, wsB, "rtc.invite")
	if invB["payload"].(map[string]any)["room_id"] != canonRoom {
		t.Fatalf("expected rtc.invite room_id %s, got %v", canonRoom, invB["payload"])
	}

	// Bob declines once -> Alice receives rtc.reject
	_ = wsB.WriteJSON(map[string]any{
		"type": "rtc.reject",
		"payload": map[string]any{
			"room_id": reversedRoom,
			"reason":  "declined",
		},
	})
	rejA := readUntilType(t, wsA, "rtc.reject")
	if rejA["payload"].(map[string]any)["room_id"] != canonRoom {
		t.Fatalf("expected rtc.reject for %s, got %v", canonRoom, rejA["payload"])
	}

	// Now Bob joins using canonRoom -> BOTH MUST share the EXACT SAME single channel (never 2 rooms!)
	pcB, offerB := createTestClientOffer(t)
	defer pcB.Close()
	_ = wsB.WriteJSON(map[string]any{
		"type": "sfu.join",
		"id":   "join_b",
		"payload": map[string]any{
			"room_id": canonRoom,
			"muted":   false,
			"offer":   offerB,
		},
	})
	ansB := readUntilType(t, wsB, "sfu.answer")
	if ansB["payload"].(map[string]any)["room_id"] != canonRoom {
		t.Fatalf("expected Bob sfu.answer for %s, got %v", canonRoom, ansB["payload"])
	}

	// Verify /api/rtc/rooms reports strictly 1 DM room with 2 peers
	status, roomsResp := doJSON(t, c, "GET", ts.URL+"/api/rtc/rooms", tokA, nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/rtc/rooms failed: %d", status)
	}
	rooms := roomsResp["rooms"].(map[string]any)
	if len(rooms) != 1 {
		t.Fatalf("expected strictly 1 canonical DM voice room, got %d rooms: %+v", len(rooms), rooms)
	}
	peers := rooms[canonRoom].([]any)
	if len(peers) != 2 {
		t.Fatalf("expected 2 peers inside single canonical room %s, got %d", canonRoom, len(peers))
	}

	// When both peers leave so DM room becomes empty, server MUST emit rtc.invite_dismiss
	_ = wsB.WriteJSON(map[string]any{"type": "sfu.leave", "payload": map[string]any{"room_id": canonRoom}})
	_ = wsA.WriteJSON(map[string]any{"type": "sfu.leave", "payload": map[string]any{"room_id": canonRoom}})
	dism := readUntilType(t, wsB, "rtc.invite_dismiss")
	if dism["payload"].(map[string]any)["room_id"] != canonRoom {
		t.Fatalf("expected rtc.invite_dismiss for %s on empty DM room, got %+v", canonRoom, dism)
	}
}

func TestMeshVoiceSingleRoomExclusivityAndCanonicalDM(t *testing.T) {
	_, _, ts := setupAuditServer(t) // VoiceMode = "mesh"
	c := ts.Client()

	_, rA := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "mesh_alice", "password": "password123", "nickname": "Alice",
	})
	tokA := rA["token"].(string)
	uidA := int64(rA["user"].(map[string]any)["id"].(float64))

	_, rB := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "mesh_bob", "password": "password123", "nickname": "Bob",
	})
	tokB := rB["token"].(string)
	uidB := int64(rB["user"].(map[string]any)["id"].(float64))

	_, fr := doJSON(t, c, "POST", ts.URL+"/api/friends/requests", tokA, map[string]any{
		"to_user_id": uidB, "greeting": "hi",
	})
	reqID := int64(fr["request"].(map[string]any)["id"].(float64))
	_, _ = doJSON(t, c, "POST", ts.URL+"/api/friends/requests/"+strconv.FormatInt(reqID, 10)+"/handle", tokB, map[string]any{"accept": true})

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokA, map[string]string{"name": "MeshGroup"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))

	wsA := dialWS(t, ts.URL, tokA)
	defer wsA.Close()
	wsB := dialWS(t, ts.URL, tokB)
	defer wsB.Close()

	// Alice joins group voice room, then joins DM voice room using reversed ID -> MUST leave group room atomically
	_ = wsA.WriteJSON(map[string]any{"type": "rtc.join", "payload": map[string]any{"room_id": fmt.Sprintf("group:%d", gid)}})
	_ = readUntilType(t, wsA, "rtc.joined")

	canonDM := fmt.Sprintf("dm:%d-%d", uidA, uidB)
	revDM := fmt.Sprintf("dm:%d-%d", uidB, uidA)
	if uidA > uidB {
		canonDM, revDM = revDM, canonDM
	}

	_ = wsA.WriteJSON(map[string]any{"type": "rtc.join", "payload": map[string]any{"room_id": revDM}})
	jA := readUntilType(t, wsA, "rtc.joined")
	if jA["payload"].(map[string]any)["room_id"] != canonDM {
		t.Fatalf("expected canonical DM room %s, got %v", canonDM, jA["payload"])
	}
	_ = wsB.WriteJSON(map[string]any{"type": "rtc.join", "payload": map[string]any{"room_id": canonDM}})
	_ = readUntilType(t, wsB, "rtc.joined")

	_, roomsResp := doJSON(t, c, "GET", ts.URL+"/api/rtc/rooms", tokA, nil)
	rooms := roomsResp["rooms"].(map[string]any)
	if len(rooms) != 1 || len(rooms[canonDM].([]any)) != 2 {
		t.Fatalf("expected strictly 1 canonical mesh DM room with 2 peers (group room vacated), got %+v", rooms)
	}
}

func TestMultiGroupAnnouncementsCRUDAndBackwardSync(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	_, rOwner := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "ann_owner", "password": "password123", "nickname": "群主",
	})
	tokOwner := rOwner["token"].(string)

	_, rMem := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "ann_member", "password": "password123", "nickname": "群员",
	})
	tokMem := rMem["token"].(string)

	// Create group & join member
	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokOwner, map[string]string{"name": "公告测试群"})
	grp := cg["group"].(map[string]any)
	gid := int64(grp["id"].(float64))
	gidStr := strconv.FormatInt(gid, 10)
	inv := grp["invite_code"].(string)
	_, _ = doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokMem, map[string]string{"invite_code": inv})

	// 1. Member cannot publish announcement (403)
	st, _ := doJSON(t, c, "POST", ts.URL+"/api/groups/"+gidStr+"/announcements", tokMem, map[string]any{
		"title": "越权公告", "content": "不应允许",
	})
	if st != http.StatusForbidden {
		t.Fatalf("expected 403 for member creating announcement, got %d", st)
	}

	// 2. Owner creates two announcements: first unpinned, second pinned
	st, a1Resp := doJSON(t, c, "POST", ts.URL+"/api/groups/"+gidStr+"/announcements", tokOwner, map[string]any{
		"title": "日常通知", "content": "今晚八点开会", "pinned": false,
	})
	if st != http.StatusCreated {
		t.Fatalf("create ann1 failed: %d %+v", st, a1Resp)
	}
	ann1ID := int64(a1Resp["announcement"].(map[string]any)["id"].(float64))

	st, a2Resp := doJSON(t, c, "POST", ts.URL+"/api/groups/"+gidStr+"/announcements", tokOwner, map[string]any{
		"title": "群规必读", "content": "禁止发广告", "pinned": true,
	})
	if st != http.StatusCreated {
		t.Fatalf("create ann2 failed: %d %+v", st, a2Resp)
	}
	ann2ID := int64(a2Resp["announcement"].(map[string]any)["id"].(float64))

	// 3. Member lists announcements -> pinned announcement MUST come first; group.announcement synced!
	st, listResp := doJSON(t, c, "GET", ts.URL+"/api/groups/"+gidStr+"/announcements", tokMem, nil)
	if st != http.StatusOK {
		t.Fatalf("list announcements failed: %d", st)
	}
	list := listResp["announcements"].([]any)
	if len(list) != 2 {
		t.Fatalf("expected 2 announcements, got %d", len(list))
	}
	if int64(list[0].(map[string]any)["id"].(float64)) != ann2ID {
		t.Fatalf("expected pinned announcement %d first, got %+v", ann2ID, list[0])
	}

	// Verify GET /api/groups/{id} syncs announcement_count=2 and primary announcement text
	_, gResp := doJSON(t, c, "GET", ts.URL+"/api/groups/"+gidStr, tokMem, nil)
	gObj := gResp["group"].(map[string]any)
	if int(gObj["announcement_count"].(float64)) != 2 {
		t.Fatalf("expected announcement_count=2, got %v", gObj["announcement_count"])
	}
	if gObj["announcement"].(string) != "【群规必读】禁止发广告" {
		t.Fatalf("expected synced primary announcement, got %q", gObj["announcement"])
	}

	// 4. Update ann1 to pinned and edit content
	st, updResp := doJSON(t, c, "PATCH", ts.URL+"/api/groups/"+gidStr+"/announcements/"+strconv.FormatInt(ann1ID, 10), tokOwner, map[string]any{
		"content": "改到明晚九点开会", "pinned": true,
	})
	if st != http.StatusOK {
		t.Fatalf("update ann1 failed: %d %+v", st, updResp)
	}
	if updResp["announcement"].(map[string]any)["pinned"] != true {
		t.Fatalf("expected ann1 pinned=true")
	}

	// 5. Delete ann2 -> count drops to 1 and primary announcement falls back to ann1
	st, delResp := doJSON(t, c, "DELETE", ts.URL+"/api/groups/"+gidStr+"/announcements/"+strconv.FormatInt(ann2ID, 10), tokOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("delete ann2 failed: %d %+v", st, delResp)
	}
	gAfterDel := delResp["group"].(map[string]any)
	if int(gAfterDel["announcement_count"].(float64)) != 1 {
		t.Fatalf("expected announcement_count=1 after delete, got %v", gAfterDel["announcement_count"])
	}
	if gAfterDel["announcement"].(string) != "【日常通知】改到明晚九点开会" {
		t.Fatalf("expected fallback primary announcement, got %q", gAfterDel["announcement"])
	}

	// 6. Legacy PATCH /api/groups/{id} { announcement } also inserts into group_announcements
	st, _ = doJSON(t, c, "PATCH", ts.URL+"/api/groups/"+gidStr, tokOwner, map[string]any{
		"announcement": "旧接口发布的公告",
	})
	if st != http.StatusOK {
		t.Fatalf("legacy patch announcement failed: %d", st)
	}
	_, listAfterLegacy := doJSON(t, c, "GET", ts.URL+"/api/groups/"+gidStr+"/announcements", tokMem, nil)
	if len(listAfterLegacy["announcements"].([]any)) != 2 {
		t.Fatalf("expected legacy PATCH announcement to sync into multi-announcements list, got %d", len(listAfterLegacy["announcements"].([]any)))
	}
}
