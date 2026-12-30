package api

import (
	"encoding/json"
	"strconv"
	"testing"
)

func TestDiceAndRPSWorkInDMAndGroupAndPreventSpoofing(t *testing.T) {
	_, _, ts := setupAuditServer(t)
	c := ts.Client()

	// Register Alice and Bob, become mutual friends, and create a group together
	_, rA := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "game_alice", "password": "password123", "nickname": "Alice",
	})
	tokA := rA["token"].(string)

	_, rB := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "game_bob", "password": "password123", "nickname": "Bob",
	})
	tokB := rB["token"].(string)
	uidB := int64(rB["user"].(map[string]any)["id"].(float64))

	// Make friends
	_, fr := doJSON(t, c, "POST", ts.URL+"/api/friends/requests", tokA, map[string]any{
		"to_user_id": uidB, "greeting": "hi",
	})
	reqID := int64(fr["request"].(map[string]any)["id"].(float64))
	_, _ = doJSON(t, c, "POST", ts.URL+"/api/friends/requests/"+strconv.FormatInt(reqID, 10)+"/handle", tokB, map[string]any{"accept": true})

	// Create group & join Bob
	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokA, map[string]string{"name": "GameGroup"})
	grp := cg["group"].(map[string]any)
	gid := int64(grp["id"].(float64))
	inv := grp["invite_code"].(string)
	_, _ = doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokB, map[string]string{"invite_code": inv})

	wsA := dialWS(t, ts.URL, tokA)
	defer wsA.Close()
	wsB := dialWS(t, ts.URL, tokB)
	defer wsB.Close()

	// 1. DM Dice: Alice tries to spoof value=99 & custom body; server MUST override with 1..6
	_ = wsA.WriteJSON(map[string]any{
		"type": "msg.send",
		"id":   "dm_dice_1",
		"payload": map[string]any{
			"client_msg_id": "cm_dm_dice_1",
			"target_type":   "dm",
			"target_id":     uidB,
			"kind":          "dice",
			"body":          "SPOOFED 99",
			"meta_json":     `{"game":{"type":"dice","value":99}}`,
		},
	})
	ack1 := readUntilType(t, wsA, "msg.ack")
	msg1 := ack1["payload"].(map[string]any)["message"].(map[string]any)
	if msg1["kind"] != "dice" {
		t.Fatalf("expected kind=dice, got %v", msg1["kind"])
	}
	var meta1 map[string]any
	if err := json.Unmarshal([]byte(msg1["meta_json"].(string)), &meta1); err != nil {
		t.Fatalf("bad meta_json: %v", err)
	}
	game1 := meta1["game"].(map[string]any)
	val1 := int(game1["value"].(float64))
	if game1["type"] != "dice" || val1 < 1 || val1 > 6 {
		t.Fatalf("server failed to enforce 1..6 dice roll, got %+v", game1)
	}
	// Bob MUST receive the identical DM dice message
	del1 := readUntilType(t, wsB, "msg.deliver")
	if int64(del1["payload"].(map[string]any)["id"].(float64)) != int64(msg1["id"].(float64)) {
		t.Fatalf("Bob did not receive matching DM dice message")
	}

	// Re-sending the same client_msg_id MUST return the exact same result (no reroll cheating)
	_ = wsA.WriteJSON(map[string]any{
		"type": "msg.send",
		"id":   "dm_dice_dup",
		"payload": map[string]any{
			"client_msg_id": "cm_dm_dice_1",
			"target_type":   "dm",
			"target_id":     uidB,
			"kind":          "dice",
			"body":          "",
			"meta_json":     "{}",
		},
	})
	ackDup := readUntilType(t, wsA, "msg.ack")
	if ackDup["payload"].(map[string]any)["duplicate"] != true {
		t.Fatalf("expected duplicate=true on resend")
	}
	var metaDup map[string]any
	_ = json.Unmarshal([]byte(ackDup["payload"].(map[string]any)["message"].(map[string]any)["meta_json"].(string)), &metaDup)
	if int(metaDup["game"].(map[string]any)["value"].(float64)) != val1 {
		t.Fatalf("idempotent retry changed dice value: want %d got %v", val1, metaDup["game"])
	}

	// 2. Group RPS: Bob sends rps in group trying to spoof choice="laser"
	_ = wsB.WriteJSON(map[string]any{
		"type": "msg.send",
		"id":   "grp_rps_1",
		"payload": map[string]any{
			"client_msg_id": "cm_grp_rps_1",
			"target_type":   "group",
			"target_id":     gid,
			"kind":          "rps",
			"body":          "SPOOFED LASER",
			"meta_json":     `{"game":{"type":"rps","choice":"laser"}}`,
		},
	})
	ack2 := readUntilType(t, wsB, "msg.ack")
	msg2 := ack2["payload"].(map[string]any)["message"].(map[string]any)
	if msg2["kind"] != "rps" {
		t.Fatalf("expected kind=rps, got %v", msg2["kind"])
	}
	var meta2 map[string]any
	_ = json.Unmarshal([]byte(msg2["meta_json"].(string)), &meta2)
	game2 := meta2["game"].(map[string]any)
	choice := game2["choice"].(string)
	if game2["type"] != "rps" || (choice != "rock" && choice != "scissors" && choice != "paper") {
		t.Fatalf("server failed to enforce valid rps choice, got %+v", game2)
	}
	// Alice receives group rps
	del2 := readUntilType(t, wsA, "msg.deliver")
	if del2["payload"].(map[string]any)["kind"] != "rps" {
		t.Fatalf("Alice did not receive group rps message: %v", del2)
	}

	// 3. Regular text message cannot smuggle meta_json.game
	_ = wsA.WriteJSON(map[string]any{
		"type": "msg.send",
		"id":   "txt_smuggle",
		"payload": map[string]any{
			"client_msg_id": "cm_txt_smuggle",
			"target_type":   "dm",
			"target_id":     uidB,
			"kind":          "text",
			"body":          "hi",
			"meta_json":     `{"game":{"type":"dice","value":6}}`,
		},
	})
	ack3 := readUntilType(t, wsA, "msg.ack")
	var meta3 map[string]any
	_ = json.Unmarshal([]byte(ack3["payload"].(map[string]any)["message"].(map[string]any)["meta_json"].(string)), &meta3)
	if _, exists := meta3["game"]; exists {
		t.Fatalf("expected meta_json.game stripped from text message, got %+v", meta3)
	}
}
