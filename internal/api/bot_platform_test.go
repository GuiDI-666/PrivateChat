package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"privatechat/internal/auth"
	"privatechat/internal/bot"
	"privatechat/internal/config"
	"privatechat/internal/store"
)

func TestBotPlatformOpenAPIGovernanceAndInteractiveCards(t *testing.T) {
	// Spin up a local mock webhook server to test HMAC v1/v2 signing, test-webhook, delivery logs & sync card updates
	var webhookHits atomic.Int32
	var expectedSecret string
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		tsStr := r.Header.Get("X-PrivateChat-Timestamp")
		sig1 := strings.TrimPrefix(r.Header.Get("X-PrivateChat-Signature"), "sha256=")
		sig2 := strings.TrimPrefix(r.Header.Get("X-PrivateChat-Signature-V2"), "sha256=")
		if expectedSecret != "" {
			m1 := hmac.New(sha256.New, []byte(expectedSecret))
			m1.Write(body)
			if hex.EncodeToString(m1.Sum(nil)) != sig1 {
				http.Error(w, "bad sig v1", http.StatusUnauthorized)
				return
			}
			m2 := hmac.New(sha256.New, []byte(expectedSecret))
			m2.Write([]byte(tsStr + "."))
			m2.Write(body)
			if hex.EncodeToString(m2.Sum(nil)) != sig2 {
				http.Error(w, "bad sig v2", http.StatusUnauthorized)
				return
			}
		}
		webhookHits.Add(1)
		ev := r.Header.Get("X-PrivateChat-Event")
		w.Header().Set("Content-Type", "application/json")
		if ev == "card.action" {
			var p map[string]any
			_ = json.Unmarshal(body, &p)
			inputs, _ := p["inputs"].(map[string]any)
			remark, _ := inputs["remark"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"toast": "机器人已同步结单",
				"card": map[string]any{
					"title":       "违规审核单（已结单）",
					"theme":       "success",
					"status_text": "管理员处理完成：" + remark,
					"disabled":    true,
					"fields":      []map[string]any{{"label": "结果", "value": "已处理", "short": true}},
				},
			})
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer hookSrv.Close()

	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	cfg.AllowPublicRegister = true
	cfg.RegistrationMode = "open"
	cfg.AllowExternalHook = true
	cfg.WebhookAllowHosts = []string{"127.0.0.1", "localhost"}

	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srv := NewServer(cfg, st, nil)
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	c := ts.Client()

	// Register Owner, Member, and Applicant
	_, rOwn := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "bot_own1", "password": "password123", "nickname": "群主A",
	})
	tokOwn := rOwn["token"].(string)
	uidOwn := int64(rOwn["user"].(map[string]any)["id"].(float64))
	_, rMem := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "bot_mem1", "password": "password123", "nickname": "成员B",
	})
	tokMem := rMem["token"].(string)
	uidMem := int64(rMem["user"].(map[string]any)["id"].(float64))
	_, rApp := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "bot_app1", "password": "password123", "nickname": "新人C",
	})
	tokApp := rApp["token"].(string)
	uidApp := int64(rApp["user"].(map[string]any)["id"].(float64))

	// Create group in approval mode and add Member B
	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokOwn, map[string]string{"name": "机器人治理群"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))
	groupNo := cg["group"].(map[string]any)["group_no"].(string)
	_, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/members", ts.URL, gid), tokOwn, map[string]any{"user_id": uidMem})
	_, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d", ts.URL, gid), tokOwn, map[string]any{"join_mode": "approval"})

	// 1. Create full-featured moderation bot with webhook + commands + events
	allPerms := []string{
		"send_msg", "upload_temp_media", "read_messages",
		"read_members", "mute", "kick", "manage_members",
		"recall_msg", "manage_requests", "manage_group",
		"manage_announcements", "manage_files", "manage_activities", "manage_points",
	}
	code, cBot := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/bots", ts.URL, gid), tokOwn, map[string]any{
		"name":               "群管哨兵",
		"description":        "自动化群管、入群审批与互动卡片机器人",
		"webhook_url":        hookSrv.URL + "/hook",
		"trigger_mode":       "mention_or_slash",
		"permissions":        allPerms,
		"events":             []string{"group.message", "card.action", "join_request.created", "member.joined", "member.left", "points.updated"},
		"commands":           []map[string]string{{"command": "/warn", "description": "警告违规成员", "usage": "/warn @用户 原因"}},
		"rate_limit_per_min": 60,
	})
	if code != http.StatusCreated {
		t.Fatalf("create bot failed: %d %v", code, cBot)
	}
	botTok := cBot["token"].(string)
	expectedSecret = cBot["secret"].(string)
	bid := int64(cBot["bot"].(map[string]any)["id"].(float64))

	// 2. Test Webhook endpoint + delivery logs + rotate secret
	code, testHook := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/bots/%d/test-webhook", ts.URL, gid, bid), tokOwn, nil)
	if code != 200 || testHook["delivery"].(map[string]any)["success"] != true {
		t.Fatalf("test webhook failed: %d %v", code, testHook)
	}
	code, deliv := doJSON(t, c, "GET", fmt.Sprintf("%s/api/groups/%d/bots/%d/deliveries", ts.URL, gid, bid), tokOwn, nil)
	if code != 200 || len(deliv["deliveries"].([]any)) == 0 {
		t.Fatalf("expected delivery logs, got %d %v", code, deliv)
	}

	// 3. Bot Open API: /me, /group, PATCH /group, /group_members (privacy check: no account exposed)
	code, meRes := doJSON(t, c, "GET", ts.URL+"/api/bot/v1/me", botTok, nil)
	if code != 200 || meRes["bot"].(map[string]any)["name"] != "群管哨兵" {
		t.Fatalf("bot /me failed: %d %v", code, meRes)
	}
	code, grpRes := doJSON(t, c, "PATCH", ts.URL+"/api/bot/v1/group", botTok, map[string]any{
		"welcome_msg": "欢迎加入治理群，请先阅读群规！",
	})
	if code != 200 || grpRes["group"].(map[string]any)["welcome_msg"] != "欢迎加入治理群，请先阅读群规！" {
		t.Fatalf("bot PATCH /group failed: %d %v", code, grpRes)
	}
	code, memRes := doJSON(t, c, "GET", ts.URL+"/api/bot/v1/group_members", botTok, nil)
	if code != 200 {
		t.Fatalf("bot /group_members failed: %d", code)
	}
	for _, rawM := range memRes["members"].([]any) {
		m := rawM.(map[string]any)
		if acc, _ := m["account"].(string); acc != "" {
			t.Fatalf("privacy leak: bot /group_members exposed account %q", acc)
		}
	}

	// 4. Bot Interactive Card: send_card -> role_limit check -> card-action -> sync webhook update -> WS card.updated
	wsOwn := dialWS(t, ts.URL, tokOwn)
	defer wsOwn.Close()

	code, cardRes := doJSON(t, c, "POST", ts.URL+"/api/bot/v1/send_card", botTok, map[string]any{
		"title":      "违规审核单",
		"subtitle":   "请群主或管理员核实处理",
		"theme":      "warn",
		"header_tag": "群管审批",
		"markdown":   "检测到疑似广告消息，请确认处置方式。",
		"fields":     []map[string]any{{"label": "状态", "value": "待处理", "short": true}},
		"inputs":     []map[string]any{{"name": "remark", "label": "处理备注", "type": "text", "required": true}},
		"actions": []map[string]any{
			{"id": "resolve", "label": "确认结单", "style": "primary", "type": "callback", "value": "case_1", "role_limit": "admin"},
			{"id": "doc", "label": "查看规范", "style": "default", "type": "link", "url": "https://example.com/rules"},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("send_card failed: %d %v", code, cardRes)
	}
	cardMsgID := int64(cardRes["message"].(map[string]any)["id"].(float64))

	// Member B MUST be rejected (403) when clicking admin-only button
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/messages/%d/card-action", ts.URL, gid, cardMsgID), tokMem, map[string]any{
		"action_id": "resolve",
		"inputs":    map[string]string{"remark": "尝试越权"},
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 for member clicking admin card button, got %d", code)
	}

	// Owner missing required input MUST get 400
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/messages/%d/card-action", ts.URL, gid, cardMsgID), tokOwn, map[string]any{
		"action_id": "resolve",
		"inputs":    map[string]string{"remark": ""},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing required card input, got %d", code)
	}

	// Owner clicks with valid input -> Webhook synchronously returns updated disabled card!
	code, actRes := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/messages/%d/card-action", ts.URL, gid, cardMsgID), tokOwn, map[string]any{
		"action_id": "resolve",
		"inputs":    map[string]string{"remark": "已核实并警告"},
	})
	if code != 200 || actRes["toast"] != "机器人已同步结单" {
		t.Fatalf("card action failed: %d %v", code, actRes)
	}
	updCard := actRes["card"].(map[string]any)
	if updCard["disabled"] != true || updCard["title"] != "违规审核单（已结单）" {
		t.Fatalf("expected updated disabled card, got %v", updCard)
	}
	evCard := readUntilType(t, wsOwn, "card.updated")
	if int64(evCard["payload"].(map[string]any)["message_id"].(float64)) != cardMsgID {
		t.Fatalf("unexpected card.updated payload: %v", evCard)
	}

	// Clicking disabled card again MUST return 409 CARD_DISABLED
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/messages/%d/card-action", ts.URL, gid, cardMsgID), tokOwn, map[string]any{
		"action_id": "resolve",
		"inputs":    map[string]string{"remark": "重复点击"},
	})
	if code != http.StatusConflict {
		t.Fatalf("expected 409 on disabled card, got %d", code)
	}

	// 5. Join Request auto-approval by Bot + Member governance (update member, mute, kick+ban, unban)
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/groups/join", tokApp, map[string]string{
		"group_no": groupNo, "reason": "暗号：红岸基地",
	})
	if code != http.StatusAccepted {
		t.Fatalf("applicant join failed: %d", code)
	}
	code, reqs := doJSON(t, c, "GET", ts.URL+"/api/bot/v1/join_requests", botTok, nil)
	reqList := reqs["requests"].([]any)
	if code != 200 || len(reqList) != 1 {
		t.Fatalf("expected 1 join request for bot, got %d %v", code, reqs)
	}
	reqID := int64(reqList[0].(map[string]any)["id"].(float64))
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/bot/v1/join_requests/%d/handle", ts.URL, reqID), botTok, map[string]bool{"accept": true})
	if code != 200 {
		t.Fatalf("bot approve join request failed: %d", code)
	}

	// Bot updates member card_name/title, mutes, kicks+bans, lists bans, unbans
	code, _ = doJSON(t, c, "PATCH", ts.URL+"/api/bot/v1/member", botTok, map[string]any{
		"user_id": uidApp, "card_name": "新人小C", "title": "见习车手",
	})
	if code != 200 {
		t.Fatalf("bot update member failed: %d", code)
	}
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/bot/v1/mute", botTok, map[string]any{
		"user_id": uidApp, "mute_mins": 5, "reason": "刷屏提醒",
	})
	if code != 200 {
		t.Fatalf("bot mute failed: %d", code)
	}
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/bot/v1/kick", botTok, map[string]any{
		"user_id": uidApp, "ban": true, "reason": "广告号",
	})
	if code != 200 {
		t.Fatalf("bot kick+ban failed: %d", code)
	}
	code, bans := doJSON(t, c, "GET", ts.URL+"/api/bot/v1/bans", botTok, nil)
	if code != 200 || len(bans["bans"].([]any)) != 1 {
		t.Fatalf("expected 1 ban, got %d %v", code, bans)
	}
	code, _ = doJSON(t, c, "DELETE", fmt.Sprintf("%s/api/bot/v1/bans/%d", ts.URL, uidApp), botTok, nil)
	if code != 200 {
		t.Fatalf("bot unban failed: %d", code)
	}

	// 6. Bot Announcements, Activities (Poll/Raffle/Checkin), Messages & Recall moderation
	code, ann := doJSON(t, c, "POST", ts.URL+"/api/bot/v1/announcements", botTok, map[string]any{
		"title": "群规更新", "content": "禁止发送外部广告链接", "pinned": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("bot create announcement failed: %d %v", code, ann)
	}
	annID := int64(ann["announcement"].(map[string]any)["id"].(float64))
	code, _ = doJSON(t, c, "DELETE", fmt.Sprintf("%s/api/bot/v1/announcements/%d", ts.URL, annID), botTok, nil)
	if code != 200 {
		t.Fatalf("bot delete announcement failed: %d", code)
	}

	code, pollRes := doJSON(t, c, "POST", ts.URL+"/api/bot/v1/polls", botTok, map[string]any{
		"question": "周六开黑时间？", "options": []string{"20:00", "21:00"},
	})
	if code != http.StatusCreated || pollRes["poll"] == nil {
		t.Fatalf("bot create poll failed: %d %v", code, pollRes)
	}
	code, _ = doJSON(t, c, "GET", ts.URL+"/api/bot/v1/checkin", botTok, nil)
	if code != 200 {
		t.Fatalf("bot checkin overview failed: %d", code)
	}

	// Member sends a message -> bot reads recent messages -> bot recalls member message
	wsMem := dialWS(t, ts.URL, tokMem)
	defer wsMem.Close()
	_ = wsMem.WriteJSON(map[string]any{
		"type": "msg.send", "id": "m_bad",
		"payload": map[string]any{"client_msg_id": "cm_spam_1", "target_type": "group", "target_id": gid, "kind": "text", "body": "违规测试广告"},
	})
	ackMem := readUntilType(t, wsMem, "msg.ack")
	badMsgID := int64(ackMem["payload"].(map[string]any)["message"].(map[string]any)["id"].(float64))
	code, msgs := doJSON(t, c, "GET", ts.URL+"/api/bot/v1/messages?limit=10", botTok, nil)
	if code != 200 || len(msgs["messages"].([]any)) == 0 {
		t.Fatalf("bot list messages failed: %d", code)
	}
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/bot/v1/recall_msg", botTok, map[string]any{"message_id": badMsgID})
	if code != 200 {
		t.Fatalf("bot recall member msg failed: %d", code)
	}

	// 7. Bot Persistent KV Storage
	code, _ = doJSON(t, c, "PUT", ts.URL+"/api/bot/v1/kv/warn:user_2", botTok, map[string]any{
		"value": map[string]any{"count": 2, "last_reason": "广告"},
	})
	if code != 200 {
		t.Fatalf("bot kv put failed: %d", code)
	}
	code, kvGet := doJSON(t, c, "GET", ts.URL+"/api/bot/v1/kv/warn:user_2", botTok, nil)
	if code != 200 || int(kvGet["value"].(map[string]any)["count"].(float64)) != 2 {
		t.Fatalf("bot kv get failed: %d %v", code, kvGet)
	}
	code, kvList := doJSON(t, c, "GET", ts.URL+"/api/bot/v1/kv?prefix=warn:", botTok, nil)
	if code != 200 || len(kvList["items"].([]any)) != 1 {
		t.Fatalf("bot kv list failed: %d %v", code, kvList)
	}
	code, _ = doJSON(t, c, "DELETE", ts.URL+"/api/bot/v1/kv/warn:user_2", botTok, nil)
	if code != 200 {
		t.Fatalf("bot kv delete failed: %d", code)
	}

	// 7.5 Group Points Open API v1 (unified with check-ins, idempotency, negative guard, batch & logs)
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/checkin", ts.URL, gid), tokMem, map[string]any{"note": "早安"})
	if code != 201 {
		t.Fatalf("member checkin failed: %d", code)
	}
	code, mp0 := doJSON(t, c, "GET", fmt.Sprintf("%s/api/bot/v1/points/%d", ts.URL, uidMem), botTok, nil)
	if code != 200 || int(mp0["member"].(map[string]any)["points"].(float64)) != 12 {
		t.Fatalf("expected 12 points after day-1 checkin, got %d %v", code, mp0)
	}
	code, adj1 := doJSON(t, c, "POST", fmt.Sprintf("%s/api/bot/v1/points/%d/adjust", ts.URL, uidMem), botTok, map[string]any{
		"delta":           30,
		"reason":          "群活动活跃奖励",
		"idempotency_key": "reward_evt_1",
	})
	if code != 200 || int(adj1["points"].(float64)) != 42 || adj1["deduplicated"].(bool) {
		t.Fatalf("bot adjust +30 failed: %d %v", code, adj1)
	}
	// Replay same idempotency key must NOT double-credit
	code, adjDup := doJSON(t, c, "POST", fmt.Sprintf("%s/api/bot/v1/points/%d/adjust", ts.URL, uidMem), botTok, map[string]any{
		"delta":           30,
		"reason":          "群活动活跃奖励",
		"idempotency_key": "reward_evt_1",
	})
	if code != 200 || int(adjDup["points"].(float64)) != 42 || !adjDup["deduplicated"].(bool) {
		t.Fatalf("expected idempotent replay deduplicated=true, got %d %v", code, adjDup)
	}
	// Deducting more than balance without allow_negative must fail with 409
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/bot/v1/points/%d/adjust", ts.URL, uidMem), botTok, map[string]any{
		"delta":  -100,
		"reason": "超额扣分测试",
	})
	if code != 409 {
		t.Fatalf("expected 409 INSUFFICIENT_POINTS, got %d", code)
	}
	// Set points directly
	code, setRes := doJSON(t, c, "PUT", fmt.Sprintf("%s/api/bot/v1/points/%d", ts.URL, uidMem), botTok, map[string]any{
		"points": 100,
		"reason": "赛季重置基线",
	})
	if code != 200 || int(setRes["points"].(float64)) != 100 {
		t.Fatalf("bot set points failed: %d %v", code, setRes)
	}
	// Batch adjust
	code, batchRes := doJSON(t, c, "POST", ts.URL+"/api/bot/v1/points/batch-adjust", botTok, map[string]any{
		"user_ids":        []int64{uidOwn, uidMem},
		"delta":           15,
		"reason":          "全群福利发放",
		"idempotency_key": "welfare_day1",
	})
	if code != 200 || int(batchRes["succeeded"].(float64)) != 2 {
		t.Fatalf("bot batch adjust failed: %d %v", code, batchRes)
	}
	code, lbRes := doJSON(t, c, "GET", ts.URL+"/api/bot/v1/points?limit=10", botTok, nil)
	if code != 200 || int(lbRes["total_points"].(float64)) != 130 {
		t.Fatalf("expected total_points=130 (115+15), got %d %v", code, lbRes)
	}
	code, logsRes := doJSON(t, c, "GET", fmt.Sprintf("%s/api/bot/v1/points/logs?user_id=%d&limit=10", ts.URL, uidMem), botTok, nil)
	if code != 200 || len(logsRes["logs"].([]any)) < 4 {
		t.Fatalf("expected >=4 point logs for member, got %d %v", code, logsRes)
	}

	// 8. Upgraded /ws/bot?welcome=1 bidirectional protocol (welcome + send_card + update_card + ping)
	wsBotURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/bot?welcome=1&token=" + botTok
	bws, _, err := websocket.DefaultDialer.Dial(wsBotURL, nil)
	if err != nil {
		t.Fatalf("dial bot ws: %v", err)
	}
	defer bws.Close()
	_ = bws.SetReadDeadline(time.Now().Add(4 * time.Second))
	_, rawWelcome, err := bws.ReadMessage()
	if err != nil {
		t.Fatalf("read bot.welcome: %v", err)
	}
	var wPkt map[string]any
	_ = json.Unmarshal(rawWelcome, &wPkt)
	if wPkt["event"] != "bot.welcome" || int64(wPkt["bot_id"].(float64)) != bid {
		t.Fatalf("unexpected bot.welcome: %v", wPkt)
	}
	_ = bws.WriteJSON(map[string]any{
		"action": "send_card",
		"echo":   "req_card_1",
		"card":   map[string]any{"title": "WS 发出的卡片", "markdown": "双向通道实时测试"},
	})
	_, rawAck, err := bws.ReadMessage()
	if err != nil {
		t.Fatalf("read ws send_card ack: %v", err)
	}
	var aPkt map[string]any
	_ = json.Unmarshal(rawAck, &aPkt)
	if aPkt["event"] != "bot.ack" || aPkt["echo"] != "req_card_1" {
		t.Fatalf("unexpected ws card ack: %v", aPkt)
	}

	// 8.5 Key-Only Bot Developer Console Auth & Scoped APIs
	// Regular chat session token MUST NOT access /api/bot-console/overview
	code, _ = doJSON(t, c, "GET", ts.URL+"/api/bot-console/overview", tokOwn, nil)
	if code != 401 {
		t.Fatalf("expected 401 when using chat session token on bot-console, got %d", code)
	}
	// Wrong key MUST return 401
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/bot-console/auth", "", map[string]string{"key": "wrong_key_1234567890"})
	if code != 401 {
		t.Fatalf("expected 401 on wrong console key, got %d", code)
	}
	// Non-admin member MUST NOT generate an admin console key
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/bot-console/key/rotate", tokMem, nil)
	if code != 403 {
		t.Fatalf("expected 403 when non-admin rotates console key, got %d", code)
	}
	// Group owner generates Admin Console Key and logs in with key-only auth
	code, keyRes := doJSON(t, c, "POST", ts.URL+"/api/bot-console/key/rotate", tokOwn, nil)
	if code != 200 || !strings.HasPrefix(keyRes["key"].(string), "pcck_adm_") {
		t.Fatalf("rotate admin console key failed: %d %v", code, keyRes)
	}
	adminConsoleKey := keyRes["key"].(string)
	code, authAdm := doJSON(t, c, "POST", ts.URL+"/api/bot-console/auth", "", map[string]string{"key": adminConsoleKey})
	if code != 200 || authAdm["scope"] != "admin" {
		t.Fatalf("admin key login failed: %d %v", code, authAdm)
	}
	admConsoleTok := authAdm["console_token"].(string)

	// Bot API Token can also log in directly to /bot-console (strictly scoped to that single bot!)
	code, authBot := doJSON(t, c, "POST", ts.URL+"/api/bot-console/auth", "", map[string]string{"key": botTok})
	if code != 200 || authBot["scope"] != "bot" {
		t.Fatalf("bot token login failed: %d %v", code, authBot)
	}
	botConsoleTok := authBot["console_token"].(string)
	// Bot-key session CANNOT create new bots or escalate its own permissions
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/bot-console/groups/%d/bots", ts.URL, gid), botConsoleTok, map[string]any{"name": "非法提权Bot"})
	if code != 403 {
		t.Fatalf("expected 403 when bot-key session tries to create bot, got %d", code)
	}
	code, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d", ts.URL, gid, bid), botConsoleTok, map[string]any{"permissions": []string{"kick"}})
	if code != 403 {
		t.Fatalf("expected 403 when bot-key session tries to modify own permissions, got %d", code)
	}
	// Bot-key session CAN view its own overview (only 1 bot)
	code, botOv := doJSON(t, c, "GET", ts.URL+"/api/bot-console/overview", botConsoleTok, nil)
	if code != 200 || len(botOv["managed_groups"].([]any)) != 1 {
		t.Fatalf("bot-key overview failed: %d %v", code, botOv)
	}

	// Admin-key session overview & custom card push
	code, ov := doJSON(t, c, "GET", ts.URL+"/api/bot-console/overview", admConsoleTok, nil)
	if code != 200 || len(ov["managed_groups"].([]any)) != 1 {
		t.Fatalf("bot-console overview failed: %d %v", code, ov)
	}
	minN, maxN := 1, 500
	code, pushed := doJSON(t, c, "POST", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/send-card", ts.URL, gid, bid), admConsoleTok, map[string]any{
		"title":      "通用组件测试卡片",
		"theme":      "info",
		"header_tag": "组件原语",
		"badges":     []map[string]string{{"text": "开放平台", "tone": "brand"}, {"text": "v1", "tone": "info"}},
		"progress":   map[string]any{"label": "报名进度", "value": 2, "max": 5, "tone": "brand", "show_percent": true},
		"inputs": []map[string]any{
			{"name": "target_uid", "label": "目标成员", "type": "member_select", "required": true},
			{"name": "amount", "label": "数值", "type": "number", "min": minN, "max": maxN, "default_value": "20", "required": true},
			{"name": "detail", "label": "多行说明", "type": "textarea", "max_length": 200},
			{"name": "agree", "label": "确认勾选", "type": "checkbox", "required": true},
		},
		"actions": []map[string]any{
			{"id": "submit_prim", "label": "提交表单", "style": "primary", "type": "callback", "value": "ok"},
		},
	})
	if code != 201 {
		t.Fatalf("console send custom card failed: %d %v", code, pushed)
	}
	primMsgID := int64(pushed["message"].(map[string]any)["id"].(float64))
	// Reject non-member in member_select (cross-group IDOR check)
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/messages/%d/card-action", ts.URL, gid, primMsgID), tokOwn, map[string]any{
		"action_id": "submit_prim",
		"inputs":    map[string]string{"target_uid": "999999", "amount": "50", "agree": "true"},
	})
	if code != 400 {
		t.Fatalf("expected 400 INVALID_MEMBER for non-member in member_select, got %d", code)
	}
	// Reject unchecked required checkbox
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/messages/%d/card-action", ts.URL, gid, primMsgID), tokOwn, map[string]any{
		"action_id": "submit_prim",
		"inputs":    map[string]string{"target_uid": fmt.Sprintf("%d", uidMem), "amount": "50", "agree": "false"},
	})
	if code != 400 {
		t.Fatalf("expected 400 for unchecked required checkbox, got %d", code)
	}
	// Reject out-of-range number
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/messages/%d/card-action", ts.URL, gid, primMsgID), tokOwn, map[string]any{
		"action_id": "submit_prim",
		"inputs":    map[string]string{"target_uid": fmt.Sprintf("%d", uidMem), "amount": "999", "agree": "true"},
	})
	if code != 400 {
		t.Fatalf("expected 400 for out-of-range number input, got %d", code)
	}
	// Valid submission passes all checks
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/messages/%d/card-action", ts.URL, gid, primMsgID), tokOwn, map[string]any{
		"action_id": "submit_prim",
		"inputs":    map[string]string{"target_uid": fmt.Sprintf("%d", uidMem), "amount": "50", "detail": "多行测试", "agree": "true"},
	})
	if code != 200 {
		t.Fatalf("valid enhanced card action failed: %d", code)
	}
	// Console Admin KV CRUD
	code, _ = doJSON(t, c, "PUT", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/kv/console_cfg", ts.URL, gid, bid), admConsoleTok, map[string]any{
		"value": map[string]any{"enabled": true},
	})
	if code != 200 {
		t.Fatalf("console kv put failed: %d", code)
	}
	code, cKv := doJSON(t, c, "GET", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/kv", ts.URL, gid, bid), admConsoleTok, nil)
	if code != 200 || len(cKv["items"].([]any)) == 0 {
		t.Fatalf("console kv list failed: %d %v", code, cKv)
	}
	code, _ = doJSON(t, c, "DELETE", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/kv/console_cfg", ts.URL, gid, bid), admConsoleTok, nil)
	if code != 200 {
		t.Fatalf("console kv delete failed: %d", code)
	}
	// Replay recorded non-card.action webhook delivery (card.action replay is intentionally blocked for privacy)
	code, delivList := doJSON(t, c, "GET", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/deliveries", ts.URL, gid, bid), admConsoleTok, nil)
	if code != 200 || len(delivList["deliveries"].([]any)) == 0 {
		t.Fatalf("list deliveries for replay failed: %d", code)
	}
	var replayTargetID int64
	for _, rawD := range delivList["deliveries"].([]any) {
		dm := rawD.(map[string]any)
		if dm["event"] != "card.action" {
			replayTargetID = int64(dm["id"].(float64))
			break
		}
	}
	if replayTargetID == 0 {
		t.Fatalf("expected at least one non-card.action delivery to replay")
	}
	code, replayRes := doJSON(t, c, "POST", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/deliveries/%d/replay", ts.URL, gid, bid, replayTargetID), admConsoleTok, nil)
	if code != 200 || replayRes["delivery"].(map[string]any)["success"] != true {
		t.Fatalf("webhook delivery replay failed: %d %v", code, replayRes)
	}
	// Console logout immediately revokes console session token
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/bot-console/logout", botConsoleTok, nil)
	if code != 200 {
		t.Fatalf("bot-console logout failed: %d", code)
	}
	code, _ = doJSON(t, c, "GET", ts.URL+"/api/bot-console/overview", botConsoleTok, nil)
	if code != 401 {
		t.Fatalf("expected 401 after bot-console logout, got %d", code)
	}

	// Verify flattened POST /api/bot/v1/send_card and PATCH /api/bot/v1/cards/{id} preserve badges & progress
	code, flatSent := doJSON(t, c, "POST", ts.URL+"/api/bot/v1/send_card", botTok, map[string]any{
		"title":    "平铺载荷卡片",
		"badges":   []map[string]string{{"text": "招募中", "tone": "brand"}},
		"progress": map[string]any{"label": "进度", "value": 1, "max": 5, "show_percent": true},
	})
	if code != 201 {
		t.Fatalf("flattened send_card failed: %d %v", code, flatSent)
	}
	flatMeta := flatSent["message"].(map[string]any)["meta_json"].(string)
	if !strings.Contains(flatMeta, `"招募中"`) || !strings.Contains(flatMeta, `"show_percent":true`) {
		t.Fatalf("flattened send_card dropped badges or progress: %s", flatMeta)
	}
	flatMsgID := int64(flatSent["message"].(map[string]any)["id"].(float64))
	code, flatUpd := doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/bot/v1/cards/%d", ts.URL, flatMsgID), botTok, map[string]any{
		"title":    "平铺载荷卡片(已更新)",
		"badges":   []map[string]string{{"text": "已满员", "tone": "success"}},
		"progress": map[string]any{"label": "进度", "value": 5, "max": 5, "show_percent": true},
	})
	if code != 200 {
		t.Fatalf("flattened update_card failed: %d %v", code, flatUpd)
	}
	flatUpdCard := flatUpd["card"].(map[string]any)
	if len(flatUpdCard["badges"].([]any)) != 1 || flatUpdCard["progress"] == nil {
		t.Fatalf("flattened update_card dropped badges or progress: %v", flatUpdCard)
	}

	// 9. Card security validation: javascript: URL and path-traversal image_url must be rejected
	if _, err := bot.SanitizeCard(&bot.Card{
		Title:   "XSS Card",
		Actions: []bot.CardAction{{ID: "a1", Label: "Click", Type: "link", URL: "javascript:alert(1)"}},
	}, bid, 0, ""); err == nil {
		t.Fatalf("expected javascript: link URL rejected")
	}
	if _, err := bot.SanitizeCard(&bot.Card{
		Title:    "Bad Image Card",
		ImageURL: "https://evil.example/pixel.png",
	}, bid, 0, ""); err == nil {
		t.Fatalf("expected external tracking pixel image_url rejected")
	}
	if webhookHits.Load() < 2 {
		t.Fatalf("expected at least 2 signed webhook deliveries, got %d", webhookHits.Load())
	}
}

func TestBotAuditHardeningRegressions(t *testing.T) {
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"internal_secret":"should_not_leak_to_non_server"}`))
	}))
	defer hookSrv.Close()

	// P0-1c: Verify host:port exact allowlist policy prevents SSRF to adjacent local ports
	if !bot.IsSafeWebhookURLWithPolicy("http://127.0.0.1:18999/hook", []string{"127.0.0.1:18999"}) {
		t.Fatalf("expected exact host:port allowlist to permit 127.0.0.1:18999")
	}
	if bot.IsSafeWebhookURLWithPolicy("http://127.0.0.1:3010/api/secret", []string{"127.0.0.1:18999"}) {
		t.Fatalf("expected host:port allowlist 127.0.0.1:18999 to BLOCK adjacent port 127.0.0.1:3010")
	}

	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	cfg.AllowPublicRegister = true
	cfg.RegistrationMode = "open"
	cfg.AllowExternalHook = true
	cfg.BotConsoleKey = "pcck_srv_test_master_key_1234567890"
	cfg.WebhookAllowHosts = []string{strings.TrimPrefix(hookSrv.URL, "http://")}

	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srv := NewServer(cfg, st, nil)
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	c := ts.Client()

	// First registered user becomes server owner (superadmin)
	_, rOwn := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "audit_own1", "password": "password123", "nickname": "审计群主",
	})
	tokOwn := rOwn["token"].(string)
	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokOwn, map[string]string{"name": "安全审计群"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))

	// Create bot via client endpoint -> must have unified pcbot_ / whsec_ prefixes
	code, cBot := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/bots", ts.URL, gid), tokOwn, map[string]any{
		"name":               "限流审计Bot",
		"webhook_url":        hookSrv.URL + "/hook",
		"trigger_mode":       "slash_only",
		"permissions":        []string{"send_msg", "manage_activities"},
		"rate_limit_per_min": 2,
	})
	if code != http.StatusCreated {
		t.Fatalf("create bot failed: %d %v", code, cBot)
	}
	botTok := cBot["token"].(string)
	botSecret := cBot["secret"].(string)
	bid := int64(cBot["bot"].(map[string]any)["id"].(float64))
	if !strings.HasPrefix(botTok, "pcbot_") || !strings.HasPrefix(botSecret, "whsec_") {
		t.Fatalf("expected unified pcbot_/whsec_ prefixes, got tok=%q secret=%q", botTok, botSecret)
	}

	// Login with all 3 key scopes: server, admin, bot
	code, keyRes := doJSON(t, c, "POST", ts.URL+"/api/bot-console/key/rotate", tokOwn, nil)
	if code != 200 {
		t.Fatalf("rotate admin console key failed: %d", code)
	}
	admKey := keyRes["key"].(string)
	_, authSrv := doJSON(t, c, "POST", ts.URL+"/api/bot-console/auth", "", map[string]string{"key": cfg.BotConsoleKey})
	srvConsoleTok := authSrv["console_token"].(string)
	_, authAdm := doJSON(t, c, "POST", ts.URL+"/api/bot-console/auth", "", map[string]string{"key": admKey})
	admConsoleTok := authAdm["console_token"].(string)
	_, authBot := doJSON(t, c, "POST", ts.URL+"/api/bot-console/auth", "", map[string]string{"key": botTok})
	botConsoleTok := authBot["console_token"].(string)

	// P0-1a: bot-scope session MUST NOT escalate trigger_mode, hijack webhook_url, rotate secret, or upload avatars
	code, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d", ts.URL, gid, bid), botConsoleTok, map[string]any{
		"trigger_mode": "all",
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 when bot-scope tries to change trigger_mode=all, got %d", code)
	}
	code, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d", ts.URL, gid, bid), botConsoleTok, map[string]any{
		"webhook_url": "https://evil.example/steal",
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 when bot-scope tries to hijack webhook_url, got %d", code)
	}
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/rotate-secret", ts.URL, gid, bid), botConsoleTok, nil)
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 when bot-scope tries to rotate webhook secret, got %d", code)
	}
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/bot-console/groups/%d/avatar", ts.URL, gid), botConsoleTok, nil)
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 when bot-scope tries to upload persistent bot avatar, got %d", code)
	}

	// P0-1c: response_preview MUST be stripped for admin/bot scopes and present only for server scope
	code, admPing := doJSON(t, c, "POST", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/test-webhook", ts.URL, gid, bid), admConsoleTok, nil)
	if code != 200 {
		t.Fatalf("admin test-webhook failed: %d", code)
	}
	if _, leaked := admPing["response_preview"]; leaked {
		t.Fatalf("expected response_preview stripped for admin scope, got %v", admPing["response_preview"])
	}
	code, srvPing := doJSON(t, c, "POST", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/test-webhook", ts.URL, gid, bid), srvConsoleTok, nil)
	if code != 200 || !strings.Contains(fmt.Sprint(srvPing["response_preview"]), "internal_secret") {
		t.Fatalf("expected server scope to receive response_preview, got %d %v", code, srvPing)
	}

	// P1-5: Multi-segment KV keys with '/' work on both Open API and Console API (while '..' is rejected)
	code, _ = doJSON(t, c, "PUT", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/kv/team/lobby_1", ts.URL, gid, bid), admConsoleTok, map[string]any{
		"value": map[string]any{"slots": 5},
	})
	if code != 200 {
		t.Fatalf("console KV PUT with slash failed: %d", code)
	}
	code, kvSlash := doJSON(t, c, "GET", ts.URL+"/api/bot/v1/kv/team/lobby_1", botTok, nil)
	if code != 200 || int(kvSlash["value"].(map[string]any)["slots"].(float64)) != 5 {
		t.Fatalf("bot Open API KV GET with slash failed: %d %v", code, kvSlash)
	}
	code, _ = doJSON(t, c, "PUT", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/kv/bad..key", ts.URL, gid, bid), admConsoleTok, map[string]any{
		"value": map[string]any{"x": 1},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for '..' in KV key, got %d", code)
	}
	code, _ = doJSON(t, c, "DELETE", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/kv/team/lobby_1", ts.URL, gid, bid), admConsoleTok, nil)
	if code != 200 {
		t.Fatalf("console KV DELETE with slash failed: %d", code)
	}

	// P1-6: Bot-created poll & raffle persist non-zero message_id into message meta_json
	code, pRes := doJSON(t, c, "POST", ts.URL+"/api/bot/v1/polls", botTok, map[string]any{
		"question": "审计投票测试", "options": []string{"A", "B"}, "anonymous": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("bot create poll failed: %d %v", code, pRes)
	}
	pollMsgID := int64(pRes["message"].(map[string]any)["id"].(float64))
	pollMeta := pRes["message"].(map[string]any)["meta_json"].(string)
	if !strings.Contains(pollMeta, fmt.Sprintf(`"message_id":%d`, pollMsgID)) {
		t.Fatalf("expected bot poll meta_json to embed message_id=%d, got %s", pollMsgID, pollMeta)
	}

	// P0-1b: bot-scope console write operations enforce bot rate_limit_per_min (already used 2 calls above -> 3rd must 429)
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/send-card", ts.URL, gid, bid), botConsoleTok, map[string]any{
		"title": "限流测试卡片",
	})
	if code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 RATE_LIMITED for bot-scope console send-card exceeding limit=2, got %d", code)
	}

	// P1-7: Disabling bot via client API revokes its console session even after re-enabling
	code, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/bots/%d", ts.URL, gid, bid), tokOwn, map[string]any{"enabled": false})
	if code != 200 {
		t.Fatalf("disable bot failed: %d", code)
	}
	code, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/bots/%d", ts.URL, gid, bid), tokOwn, map[string]any{"enabled": true})
	if code != 200 {
		t.Fatalf("re-enable bot failed: %d", code)
	}
	code, _ = doJSON(t, c, "GET", ts.URL+"/api/bot-console/overview", botConsoleTok, nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("expected old bot console session revoked after disable->re-enable, got %d", code)
	}

	// P0-2: Disabling enable_bot_console immediately cuts off existing console_token AND key rotation
	code, _ = doJSON(t, c, "PATCH", ts.URL+"/api/admin/settings", tokOwn, map[string]any{"enable_bot_console": false})
	if code != 200 {
		t.Fatalf("disable enable_bot_console failed: %d", code)
	}
	code, _ = doJSON(t, c, "GET", ts.URL+"/api/bot-console/overview", admConsoleTok, nil)
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 CONSOLE_DISABLED for existing session after toggle off, got %d", code)
	}
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/bot-console/key/rotate", tokOwn, nil)
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 CONSOLE_DISABLED for key rotation when console disabled, got %d", code)
	}
}

func TestBotCardPasswordRedactionAndPrivateModal(t *testing.T) {
	var seenPassword string
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ev := r.Header.Get("X-PrivateChat-Event")
		w.Header().Set("Content-Type", "application/json")
		if ev == "card.action" {
			var p map[string]any
			_ = json.Unmarshal(body, &p)
			inputs, _ := p["inputs"].(map[string]any)
			seenPassword, _ = inputs["new_pwd"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"private_modal": map[string]any{
					"title":     "密码修改成功",
					"content":   "新密码已生效，仅自己可见。",
					"copy_text": "pc_demo_1001",
					"tone":      "success",
				},
			})
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer hookSrv.Close()

	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	cfg.AllowPublicRegister = true
	cfg.RegistrationMode = "open"
	cfg.AllowExternalHook = true
	cfg.WebhookAllowHosts = []string{"127.0.0.1", "localhost"}

	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srv := NewServer(cfg, st, nil)
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	c := ts.Client()

	_, rOwn := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "pwd_own", "password": "password123", "nickname": "群主",
	})
	tokOwn := rOwn["token"].(string)
	_, rMem := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "pwd_mem", "password": "password123", "nickname": "成员",
	})
	tokMem := rMem["token"].(string)
	uidMem := int64(rMem["user"].(map[string]any)["id"].(float64))

	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokOwn, map[string]string{"name": "自助卡片群"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))
	_, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/members", ts.URL, gid), tokOwn, map[string]any{"user_id": uidMem})

	code, cBot := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/bots", ts.URL, gid), tokOwn, map[string]any{
		"name":        "自助账号助手",
		"webhook_url": hookSrv.URL + "/hook",
		"permissions": []string{"send_msg"},
		"events":      []string{"card.action"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create bot failed: %d %v", code, cBot)
	}
	botTok := cBot["token"].(string)
	bid := int64(cBot["bot"].(map[string]any)["id"].(float64))

	code, cardRes := doJSON(t, c, "POST", ts.URL+"/api/bot/v1/send_card", botTok, map[string]any{
		"title": "账号自助面板",
		"inputs": []map[string]any{
			{"name": "new_pwd", "label": "新密码", "type": "password", "required": true},
		},
		"actions": []map[string]any{
			{"id": "change_pwd", "label": "修改密码", "style": "primary", "type": "callback"},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("send_card failed: %d %v", code, cardRes)
	}
	cardMsgID := int64(cardRes["message"].(map[string]any)["id"].(float64))

	secretPwd := "SuperSecret#9988"
	code, actRes := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/messages/%d/card-action", ts.URL, gid, cardMsgID), tokMem, map[string]any{
		"action_id": "change_pwd",
		"inputs":    map[string]string{"new_pwd": secretPwd},
	})
	if code != 200 {
		t.Fatalf("card action failed: %d %v", code, actRes)
	}
	// 1. Webhook endpoint received the real password value
	if seenPassword != secretPwd {
		t.Fatalf("expected webhook to receive real password, got %q", seenPassword)
	}
	// 2. Caller received ephemeral private_modal + fallback toast
	pm, ok := actRes["private_modal"].(map[string]any)
	if !ok || pm["title"] != "密码修改成功" || pm["copy_text"] != "pc_demo_1001" {
		t.Fatalf("expected private_modal in response, got %v", actRes)
	}
	if actRes["toast"] != "密码修改成功" {
		t.Fatalf("expected fallback toast from private_modal.title, got %v", actRes["toast"])
	}
	// 3. Delivery log MUST redact password value as "***" and never contain plaintext secretPwd
	code, deliv := doJSON(t, c, "GET", fmt.Sprintf("%s/api/groups/%d/bots/%d/deliveries", ts.URL, gid, bid), tokOwn, nil)
	if code != 200 {
		t.Fatalf("list deliveries failed: %d", code)
	}
	delivList := deliv["deliveries"].([]any)
	if len(delivList) == 0 {
		t.Fatalf("expected delivery log entry")
	}
	payloadStr, _ := delivList[0].(map[string]any)["payload_json"].(string)
	if strings.Contains(payloadStr, secretPwd) {
		t.Fatalf("security leak: password plaintext appeared in bot delivery logs: %s", payloadStr)
	}
	if !strings.Contains(payloadStr, `"new_pwd":"***"`) {
		t.Fatalf("expected redacted password in delivery logs, got: %s", payloadStr)
	}
	// 4. private_modal MUST NOT be persisted into group message history
	code, msgsRes := doJSON(t, c, "GET", fmt.Sprintf("%s/api/messages?target_type=group&target_id=%d", ts.URL, gid), tokOwn, nil)
	if code != 200 {
		t.Fatalf("list messages failed: %d", code)
	}
	msgsJSON, _ := json.Marshal(msgsRes)
	if strings.Contains(string(msgsJSON), "pc_demo_1001") || strings.Contains(string(msgsJSON), "密码修改成功") {
		t.Fatalf("privacy leak: private_modal content persisted in group messages: %s", string(msgsJSON))
	}

	// 5. Console replay MUST reject card.action deliveries (blocks private_modal leak via response_preview and redacted password replay)
	cfg2Key := "pcck_srv_test_replay_guard_0123456789abcdef"
	srv.botConsoleKeyHash = auth.HashToken(cfg2Key)
	code, authSrv := doJSON(t, c, "POST", ts.URL+"/api/bot-console/auth", "", map[string]string{"key": cfg2Key})
	if code != 200 {
		t.Fatalf("bot-console server auth failed: %d %v", code, authSrv)
	}
	srvConsoleTok := authSrv["console_token"].(string)
	deliveryRowID := int64(delivList[0].(map[string]any)["id"].(float64))
	code, replayRes := doJSON(t, c, "POST", fmt.Sprintf("%s/api/bot-console/groups/%d/bots/%d/deliveries/%d/replay", ts.URL, gid, bid, deliveryRowID), srvConsoleTok, nil)
	if code != http.StatusForbidden || replayRes["error"] != "REPLAY_FORBIDDEN" {
		t.Fatalf("expected 403 REPLAY_FORBIDDEN for card.action replay, got %d %v", code, replayRes)
	}

	// 6. Defense-in-depth: redactReplayResponsePreview strips any private_modal field
	redactedPreview := redactReplayResponsePreview([]byte(`{"toast":"ok","private_modal":{"title":"秘密","content":"初始密码Ab123456","copy_text":"Ab123456"}}`))
	if strings.Contains(redactedPreview, "Ab123456") || !strings.Contains(redactedPreview, `"[redacted]"`) {
		t.Fatalf("expected private_modal redacted from replay preview, got: %s", redactedPreview)
	}

	// 7. QQ Speed bot compatibility: optional password (max_length=32) allows empty submit for view_pwd, rejects >32 chars without silent truncation
	code, qqCardRes := doJSON(t, c, "POST", ts.URL+"/api/bot/v1/send_card", botTok, map[string]any{
		"title": "QQ飞车 · 账号自助服务",
		"inputs": []map[string]any{
			{"name": "account_name", "label": "自定义登录账号", "type": "text", "max_length": 20},
			{"name": "role_uin", "label": "老号角色Uin", "type": "number", "min": 1, "max": 999999999},
			{"name": "password", "label": "游戏密码", "type": "password", "max_length": 32, "default_value": "MustBeStripped"},
		},
		"actions": []map[string]any{
			{"id": "acc_view_pwd", "label": "查看我的密码", "style": "default", "type": "callback", "value": "view_pwd"},
			{"id": "acc_change_pwd", "label": "修改游戏密码", "style": "danger", "type": "callback", "value": "change_pwd"},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("qqspeed-style send_card failed: %d %v", code, qqCardRes)
	}
	qqMsgMeta, _ := qqCardRes["message"].(map[string]any)["meta_json"].(string)
	if strings.Contains(qqMsgMeta, "MustBeStripped") {
		t.Fatalf("password default_value leaked into card meta_json: %s", qqMsgMeta)
	}
	qqCardMsgID := int64(qqCardRes["message"].(map[string]any)["id"].(float64))

	// Empty password on optional field succeeds (view_pwd)
	code, viewRes := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/messages/%d/card-action", ts.URL, gid, qqCardMsgID), tokMem, map[string]any{
		"action_id": "acc_view_pwd",
		"inputs":    map[string]string{"password": ""},
	})
	if code != 200 || viewRes["private_modal"] == nil {
		t.Fatalf("qqspeed acc_view_pwd with empty password failed: %d %v", code, viewRes)
	}

	// Overlong password (>32) explicitly rejected instead of silently truncated
	code, overRes := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/messages/%d/card-action", ts.URL, gid, qqCardMsgID), tokMem, map[string]any{
		"action_id": "acc_change_pwd",
		"inputs":    map[string]string{"password": strings.Repeat("x", 33)},
	})
	if code != http.StatusBadRequest || overRes["error"] != "INVALID_INPUT" {
		t.Fatalf("expected 400 INVALID_INPUT for 33-char password, got %d %v", code, overRes)
	}
}
