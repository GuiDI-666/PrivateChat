package api

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"privatechat/internal/config"
	"privatechat/internal/store"
)

func TestGroupActivitiesCheckinPollRaffle(t *testing.T) {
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

	_, rA := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{"account": "act_alice", "password": "password123", "nickname": "Alice"})
	tokA := rA["token"].(string)
	_, rB := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{"account": "act_bob", "password": "password123", "nickname": "Bob"})
	tokB := rB["token"].(string)
	_, rC := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{"account": "act_stranger", "password": "password123", "nickname": "Stranger"})
	tokC := rC["token"].(string)

	_, gRes := doJSON(t, client, "POST", ts.URL+"/api/groups", tokA, map[string]string{"name": "互动测试群"})
	gObj := gRes["group"].(map[string]any)
	gid := int64(gObj["id"].(float64))
	inv := gObj["invite_code"].(string)
	doJSON(t, client, "POST", ts.URL+"/api/groups/join", tokB, map[string]string{"invite_code": inv})

	// 1. Check-in flow
	code, ciA := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/checkin", gid), tokA, map[string]string{"note": "早安"})
	if code != 201 {
		t.Fatalf("alice checkin: %d %v", code, ciA)
	}
	entry := ciA["entry"].(map[string]any)
	if int(entry["streak"].(float64)) != 1 || int(entry["earned_points"].(float64)) != 12 {
		t.Fatalf("unexpected checkin entry: %v", entry)
	}
	// Duplicate same-day check-in blocked
	code, _ = doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/checkin", gid), tokA, nil)
	if code != 409 {
		t.Fatalf("expected duplicate checkin 409, got %d", code)
	}
	// Stranger blocked
	code, _ = doJSON(t, client, "GET", ts.URL+fmt.Sprintf("/api/groups/%d/checkin", gid), tokC, nil)
	if code != 403 {
		t.Fatalf("expected stranger checkin overview 403, got %d", code)
	}
	doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/checkin", gid), tokB, nil)
	code, ov := doJSON(t, client, "GET", ts.URL+fmt.Sprintf("/api/groups/%d/checkin", gid), tokA, nil)
	if code != 200 || len(ov["leaderboard"].([]any)) != 2 || ov["checked_in"] != true {
		t.Fatalf("unexpected checkin overview: %d %v", code, ov)
	}

	// 2. Persistent Poll (multi-select + anonymous + close)
	code, pRes := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/polls", gid), tokA, map[string]any{
		"question":      "周末去哪玩？",
		"options":       []string{"露营", "桌游", "密室"},
		"multi_select":  true,
		"anonymous":     true,
		"expires_hours": 24,
	})
	if code != 201 {
		t.Fatalf("create poll: %d %v", code, pRes)
	}
	pid := pRes["poll"].(map[string]any)["id"].(string)

	code, vA := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/polls/%s/vote", gid, pid), tokA, map[string]any{"option_indices": []int{0, 2}})
	if code != 200 {
		t.Fatalf("alice vote: %d %v", code, vA)
	}
	doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/polls/%s/vote", gid, pid), tokB, map[string]any{"option_indices": []int{1}})
	code, listP := doJSON(t, client, "GET", ts.URL+fmt.Sprintf("/api/groups/%d/polls", gid), tokB, nil)
	if code != 200 {
		t.Fatalf("list polls: %d", code)
	}
	pObj := listP["polls"].([]any)[0].(map[string]any)
	if int(pObj["total_voters"].(float64)) != 2 {
		t.Fatalf("expected 2 total voters, got %v", pObj["total_voters"])
	}
	// Anonymous poll must omit voter_names
	if _, hasNames := pObj["options"].([]any)[0].(map[string]any)["voter_names"]; hasNames {
		t.Fatalf("expected anonymous poll to hide voter_names")
	}
	// Stranger cannot vote
	code, _ = doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/polls/%s/vote", gid, pid), tokC, map[string]any{"option_indices": []int{0}})
	if code != 403 {
		t.Fatalf("expected stranger vote 403, got %d", code)
	}
	// Non-creator member cannot close poll
	code, _ = doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/polls/%s/close", gid, pid), tokB, nil)
	if code != 403 {
		t.Fatalf("expected member close 403, got %d", code)
	}
	// Creator closes poll; subsequent vote rejected
	code, _ = doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/polls/%s/close", gid, pid), tokA, nil)
	if code != 200 {
		t.Fatalf("close poll: %d", code)
	}
	code, _ = doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/polls/%s/vote", gid, pid), tokB, map[string]any{"option_indices": []int{0}})
	if code != 400 {
		t.Fatalf("expected voting closed poll 400, got %d", code)
	}

	// 3. Cryptographic Raffle flow
	code, rafRes := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/raffles", gid), tokA, map[string]any{
		"title": "周五福利", "prize": "奶茶券", "winner_count": 1,
	})
	if code != 201 {
		t.Fatalf("create raffle: %d %v", code, rafRes)
	}
	rid := rafRes["raffle"].(map[string]any)["id"].(string)
	// Cannot draw with 0 participants
	code, _ = doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/raffles/%s/draw", gid, rid), tokA, nil)
	if code != 400 {
		t.Fatalf("expected empty draw 400, got %d", code)
	}
	doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/raffles/%s/join", gid, rid), tokA, nil)
	doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/raffles/%s/join", gid, rid), tokA, nil) // duplicate idempotent
	code, jr := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/raffles/%s/join", gid, rid), tokB, nil)
	if code != 200 || int(jr["raffle"].(map[string]any)["entry_count"].(float64)) != 2 {
		t.Fatalf("expected 2 unique participants, got %d %v", code, jr)
	}
	// Non-creator member cannot draw
	code, _ = doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/raffles/%s/draw", gid, rid), tokB, nil)
	if code != 403 {
		t.Fatalf("expected member draw 403, got %d", code)
	}
	// Fair draw
	code, dr := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/raffles/%s/draw", gid, rid), tokA, nil)
	if code != 200 {
		t.Fatalf("draw raffle: %d %v", code, dr)
	}
	drObj := dr["raffle"].(map[string]any)
	if drObj["status"] != "drawn" || len(drObj["winners"].([]any)) != 1 {
		t.Fatalf("unexpected draw result: %v", drObj)
	}
	// Subsequent join/draw blocked
	code, _ = doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/raffles/%s/join", gid, rid), tokB, nil)
	if code != 400 {
		t.Fatalf("expected join drawn raffle 400, got %d", code)
	}
}

func TestDailyCheckinCardAutoSendAndSync(t *testing.T) {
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

	_, rA := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{"account": "cc_alice", "password": "password123", "nickname": "Alice"})
	tokA := rA["token"].(string)
	uidA := int64(rA["user"].(map[string]any)["id"].(float64))
	_, rB := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{"account": "cc_bob", "password": "password123", "nickname": "Bob"})
	tokB := rB["token"].(string)
	_, rC := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{"account": "cc_stranger", "password": "password123", "nickname": "Stranger"})
	tokC := rC["token"].(string)

	_, gRes := doJSON(t, client, "POST", ts.URL+"/api/groups", tokA, map[string]string{"name": "每日签到测试群"})
	gObj := gRes["group"].(map[string]any)
	gid := int64(gObj["id"].(float64))
	inv := gObj["invite_code"].(string)
	doJSON(t, client, "POST", ts.URL+"/api/groups/join", tokB, map[string]string{"invite_code": inv})

	// Stranger cannot trigger check-in card
	code, _ := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/checkin/ensure", gid), tokC, nil)
	if code != 403 {
		t.Fatalf("expected stranger ensure 403, got %d", code)
	}

	// Concurrent first entry by A and B creates strictly ONE card
	type ensureRes struct {
		code int
		body map[string]any
	}
	ch := make(chan ensureRes, 4)
	for _, tok := range []string{tokA, tokB, tokA, tokB} {
		tokCopy := tok
		go func() {
			c, b := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/checkin/ensure", gid), tokCopy, nil)
			ch <- ensureRes{code: c, body: b}
		}()
	}
	createdCount := 0
	var cardMsgID int64
	for i := 0; i < 4; i++ {
		res := <-ch
		if res.code != 200 {
			t.Fatalf("concurrent ensure failed: %d %v", res.code, res.body)
		}
		if res.body["created"] == true {
			createdCount++
		}
		if msg, ok := res.body["message"].(map[string]any); ok && msg != nil {
			id := int64(msg["id"].(float64))
			if cardMsgID == 0 {
				cardMsgID = id
			} else if cardMsgID != id {
				t.Fatalf("expected same card message_id across calls, got %d vs %d", cardMsgID, id)
			}
		}
	}
	if createdCount != 1 {
		t.Fatalf("expected exactly 1 created=true card under concurrency, got %d", createdCount)
	}

	// Timeline contains strictly 1 checkin card message with bot sender_name 群小助手
	_, mRes := doJSON(t, client, "GET", ts.URL+fmt.Sprintf("/api/messages?target_type=group&target_id=%d", gid), tokA, nil)
	msgs := mRes["messages"].([]any)
	checkinCards := 0
	for _, raw := range msgs {
		m := raw.(map[string]any)
		if m["kind"] == "checkin" {
			checkinCards++
			if m["sender_name"] != "群小助手" {
				t.Fatalf("expected sender_name 群小助手, got %v", m["sender_name"])
			}
		}
	}
	if checkinCards != 1 {
		t.Fatalf("expected 1 checkin card in messages, got %d", checkinCards)
	}

	// Check-in updates card in DB and returns updated card snapshot
	code, ciRes := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/checkin", gid), tokA, map[string]string{"note": "早安打卡"})
	if code != 201 {
		t.Fatalf("checkin failed: %d %v", code, ciRes)
	}
	card := ciRes["card"].(map[string]any)
	if int(card["checked_in_count"].(float64)) != 1 || int64(card["message_id"].(float64)) != cardMsgID {
		t.Fatalf("unexpected synced card: %v", card)
	}
	reloaded, err := st.GetMessageByID(cardMsgID)
	if err != nil {
		t.Fatalf("reload card msg: %v", err)
	}
	if !containsSub(reloaded.MetaJSON, fmt.Sprintf(`"checked_in_user_ids":[%d]`, uidA)) || !containsSub(reloaded.MetaJSON, "早安打卡") {
		t.Fatalf("expected persisted card meta updated, got %s", reloaded.MetaJSON)
	}

	// Owner clears messages -> re-entering group creates a fresh check-in card for today
	code, _ = doJSON(t, client, "DELETE", ts.URL+fmt.Sprintf("/api/groups/%d/messages", gid), tokA, nil)
	if code != 200 {
		t.Fatalf("clear messages failed: %d", code)
	}
	code, reRes := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/checkin/ensure", gid), tokB, nil)
	if code != 200 || reRes["created"] != true {
		t.Fatalf("expected fresh card recreated after clear messages, got %d %v", code, reRes)
	}
}

func containsSub(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
