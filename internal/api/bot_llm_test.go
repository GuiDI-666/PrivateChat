package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"privatechat/internal/config"
	"privatechat/internal/store"
)

func TestGroupLLMBotOwnerCRUDProtocolsRealtimeAndOpenAPI(t *testing.T) {
	// Mock upstream server supporting OpenAI-compat, Anthropic, and Gemini protocols + controlled failure mode
	var failUpstream atomic.Bool
	var lastOpenAIBodyMu sync.Mutex
	var lastOpenAIBody string

	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if failUpstream.Load() {
			http.Error(w, `{"error":{"message":"mock upstream 500"}}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")

		switch {
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			if r.Header.Get("Authorization") != "Bearer sk-owner-secret-9999" {
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			lastOpenAIBodyMu.Lock()
			lastOpenAIBody = string(body)
			lastOpenAIBodyMu.Unlock()
			var req struct {
				Model    string              `json:"model"`
				Messages []map[string]string `json:"messages"`
			}
			_ = json.Unmarshal(body, &req)
			lastUser := ""
			if len(req.Messages) > 0 {
				lastUser = req.Messages[len(req.Messages)-1]["content"]
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": req.Model,
				"choices": []map[string]any{{
					"message": map[string]any{
						"role":    "assistant",
						"content": fmt.Sprintf("OpenAI回复(turns=%d): %s", len(req.Messages), lastUser),
					},
				}},
				"usage": map[string]int{"prompt_tokens": 20, "completion_tokens": 12},
			})

		case strings.HasSuffix(r.URL.Path, "/v1/messages"):
			if r.Header.Get("x-api-key") != "sk-ant-secret-8888" {
				http.Error(w, `{"error":{"message":"bad anthropic key"}}`, http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model":   "claude-3-5-sonnet-latest",
				"content": []map[string]any{{"type": "text", "text": "Anthropic连通正常"}},
				"usage":   map[string]int{"input_tokens": 10, "output_tokens": 8},
			})

		case strings.Contains(r.URL.Path, ":generateContent"):
			if r.URL.Query().Get("key") != "" {
				http.Error(w, `{"error":"key must not be passed in query string"}`, http.StatusBadRequest)
				return
			}
			if r.Header.Get("x-goog-api-key") != "AIza-secret-7777" {
				http.Error(w, `{"error":"bad gemini header key"}`, http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"candidates": []map[string]any{{
					"content": map[string]any{
						"parts": []map[string]any{{"text": "Gemini连通正常"}},
					},
				}},
				"usageMetadata": map[string]int{"promptTokenCount": 9, "candidatesTokenCount": 7},
			})

		default:
			http.NotFound(w, r)
		}
	}))
	defer llmSrv.Close()

	// Spin up a separate local server only in webhook_allow_hosts (NOT llm_allow_hosts) to verify allowlist isolation
	webhookOnlySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer webhookOnlySrv.Close()

	llmURL, _ := url.Parse(llmSrv.URL)
	hookOnlyURL, _ := url.Parse(webhookOnlySrv.URL)

	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	cfg.AllowPublicRegister = true
	cfg.RegistrationMode = "open"
	cfg.WebhookAllowHosts = []string{hookOnlyURL.Host}
	cfg.LLMAllowHosts = []string{llmURL.Host}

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

	// Register Owner, Admin (non-owner), and Member
	_, rOwn := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "llm_owner_secret_acct", "password": "password123", "nickname": "群主甲",
	})
	tokOwn := rOwn["token"].(string)
	_, rAdm := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "llm_admin_secret_acct", "password": "password123", "nickname": "管理乙",
	})
	tokAdm := rAdm["token"].(string)
	uidAdm := int64(rAdm["user"].(map[string]any)["id"].(float64))
	_, rMem := doJSON(t, c, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account": "llm_member_secret_acct", "password": "password123", "nickname": "成员丙",
	})
	tokMem := rMem["token"].(string)
	uidMem := int64(rMem["user"].(map[string]any)["id"].(float64))

	// Create group, add Admin and Member, promote Admin
	_, cg := doJSON(t, c, "POST", ts.URL+"/api/groups", tokOwn, map[string]string{"name": "大模型体验群"})
	gid := int64(cg["group"].(map[string]any)["id"].(float64))
	_, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/members", ts.URL, gid), tokOwn, map[string]any{"user_id": uidAdm})
	_, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/members", ts.URL, gid), tokOwn, map[string]any{"user_id": uidMem})
	_, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/members/%d", ts.URL, gid, uidAdm), tokOwn, map[string]any{"role": "admin"})

	// 1. SSRF isolation: webhook_allow_hosts port must be REJECTED by LLM endpoint
	code, _ := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/llm-bots/test", ts.URL, gid), tokOwn, map[string]any{
		"provider": "openai_compat",
		"base_url": webhookOnlySrv.URL + "/v1",
		"api_key":  "sk-any",
		"model":    "gpt-4o-mini",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected SSRF isolation 400 for webhook-only port, got %d", code)
	}

	// 2. Non-owner admin and regular member MUST be rejected (403 OWNER_ONLY) on create & test
	for label, tok := range map[string]string{"admin": tokAdm, "member": tokMem} {
		code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/llm-bots", ts.URL, gid), tok, map[string]any{
			"name":     "越权AI",
			"provider": "openai_compat",
			"base_url": llmSrv.URL + "/v1",
			"api_key":  "sk-owner-secret-9999",
			"model":    "deepseek-chat",
		})
		if code != http.StatusForbidden {
			t.Fatalf("%s create llm bot should be 403, got %d", label, code)
		}
		code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/llm-bots/test", ts.URL, gid), tok, map[string]any{
			"provider": "openai_compat",
			"base_url": llmSrv.URL + "/v1",
			"api_key":  "sk-owner-secret-9999",
			"model":    "deepseek-chat",
		})
		if code != http.StatusForbidden {
			t.Fatalf("%s test llm bot should be 403, got %d", label, code)
		}
	}

	// 3. Test all 3 protocols via /test endpoint as Group Owner
	for _, tc := range []struct {
		provider string
		baseURL  string
		apiKey   string
		model    string
		wantText string
	}{
		{"openai_compat", llmSrv.URL + "/v1", "sk-owner-secret-9999", "deepseek-chat", "OpenAI回复"},
		{"anthropic", llmSrv.URL, "sk-ant-secret-8888", "claude-3-5-sonnet-latest", "Anthropic连通正常"},
		{"gemini", llmSrv.URL, "AIza-secret-7777", "gemini-2.0-flash", "Gemini连通正常"},
	} {
		code, res := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/llm-bots/test", ts.URL, gid), tokOwn, map[string]any{
			"provider": tc.provider,
			"base_url": tc.baseURL,
			"api_key":  tc.apiKey,
			"model":    tc.model,
		})
		if code != http.StatusOK || res["ok"] != true {
			t.Fatalf("test %s failed: %d %v", tc.provider, code, res)
		}
		if preview, _ := res["reply_preview"].(string); !strings.Contains(preview, tc.wantText) {
			t.Fatalf("test %s unexpected reply_preview: %q", tc.provider, preview)
		}
	}

	// 4. Owner creates an OpenAI-compatible group LLM bot
	code, created := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/llm-bots", ts.URL, gid), tokOwn, map[string]any{
		"name":               "DeepSeek助手",
		"provider":           "openai_compat",
		"base_url":           llmSrv.URL + "/v1",
		"api_key":            "sk-owner-secret-9999",
		"model":              "deepseek-chat",
		"system_prompt":      "你是群内专业问答助手",
		"trigger_mode":       "mention_or_slash",
		"trigger_prefix":     "/ds",
		"context_messages":   6,
		"daily_limit":        3,
		"rate_limit_per_min": 20,
	})
	if code != http.StatusCreated {
		t.Fatalf("owner create llm bot failed: %d %v", code, created)
	}
	llmBot := created["llm_bot"].(map[string]any)
	llmBotID := int64(llmBot["bot_id"].(float64))
	if llmBot["api_key_masked"] != "sk-o****9999" || llmBot["has_api_key"] != true {
		t.Fatalf("unexpected masked key: %v", llmBot)
	}

	// Verify API key is encrypted at rest in DB (never plaintext)
	dbCfg, err := st.GetBotLLMConfigByBotID(llmBotID)
	if err != nil {
		t.Fatalf("load db llm cfg: %v", err)
	}
	if !strings.HasPrefix(dbCfg.APIKeyEnc, "enc:v1:") || strings.Contains(dbCfg.APIKeyEnc, "sk-owner-secret-9999") {
		t.Fatalf("expected encrypted api_key_enc, got %q", dbCfg.APIKeyEnc)
	}

	// 5. Verify GET redaction for non-owner admin/member vs owner
	code, admList := doJSON(t, c, "GET", fmt.Sprintf("%s/api/groups/%d/llm-bots", ts.URL, gid), tokAdm, nil)
	if code != http.StatusOK || admList["is_owner"] != false {
		t.Fatalf("admin list llm bots failed: %d %v", code, admList)
	}
	admItem := admList["llm_bots"].([]any)[0].(map[string]any)
	if _, hasURL := admItem["base_url"]; hasURL {
		t.Fatalf("non-owner should NOT see base_url: %v", admItem)
	}
	if _, hasKey := admItem["api_key_masked"]; hasKey {
		t.Fatalf("non-owner should NOT see api_key_masked: %v", admItem)
	}
	if _, hasPrompt := admItem["system_prompt"]; hasPrompt {
		t.Fatalf("non-owner should NOT see system_prompt: %v", admItem)
	}

	// Non-owner admin must NOT delete LLM bot or rotate its token or grant use_llm via /bots
	code, _ = doJSON(t, c, "DELETE", fmt.Sprintf("%s/api/groups/%d/bots/%d", ts.URL, gid, llmBotID), tokAdm, nil)
	if code != http.StatusForbidden {
		t.Fatalf("admin deleting llm bot via /bots must be 403, got %d", code)
	}
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/bots/%d/rotate", ts.URL, gid, llmBotID), tokAdm, nil)
	if code != http.StatusForbidden {
		t.Fatalf("admin rotating llm bot token must be 403, got %d", code)
	}
	code, _ = doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/bots", ts.URL, gid), tokAdm, map[string]any{
		"name":        "偷渡Bot",
		"permissions": []string{"send_msg", "use_llm"},
	})
	if code != http.StatusForbidden {
		t.Fatalf("admin granting use_llm must be 403, got %d", code)
	}

	// 6. PATCH with empty api_key preserves saved encrypted key, and /test with bot_id works without resending key
	code, _ = doJSON(t, c, "PATCH", fmt.Sprintf("%s/api/groups/%d/llm-bots/%d", ts.URL, gid, llmBotID), tokOwn, map[string]any{
		"description": "已更新简介",
		"api_key":     "",
	})
	if code != http.StatusOK {
		t.Fatalf("owner patch llm bot failed: %d", code)
	}
	code, testSaved := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/llm-bots/test", ts.URL, gid), tokOwn, map[string]any{
		"bot_id": llmBotID,
	})
	if code != http.StatusOK || testSaved["ok"] != true {
		t.Fatalf("test using saved encrypted key failed: %d %v", code, testSaved)
	}

	// 7. Real-time WS chat trigger: @BotName -> bot replies quoting user message; reply-to-bot -> multi-turn context without leaking user account
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws?token=" + tokMem
	wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial member ws: %v", err)
	}
	defer wsConn.Close()

	// Drain sys.welcome
	_ = wsConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _, _ = wsConn.ReadMessage()

	// Send @DeepSeek助手 message
	sendFrame := map[string]any{
		"type": "msg.send",
		"id":   "m1",
		"payload": map[string]any{
			"client_msg_id": "cm_llm_1",
			"target_type":   "group",
			"target_id":     gid,
			"kind":          "text",
			"body":          "@DeepSeek助手 帮我解释一下 Go channel",
		},
	}
	if err := wsConn.WriteJSON(sendFrame); err != nil {
		t.Fatalf("ws write: %v", err)
	}

	var firstUserMsgID, firstBotMsgID int64
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && firstBotMsgID == 0 {
		_ = wsConn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, raw, err := wsConn.ReadMessage()
		if err != nil {
			t.Fatalf("ws read waiting for bot reply: %v", err)
		}
		var pkt struct {
			Type    string         `json:"type"`
			Payload map[string]any `json:"payload"`
		}
		if json.Unmarshal(raw, &pkt) != nil || pkt.Type != "msg.deliver" {
			continue
		}
		sk, _ := pkt.Payload["sender_kind"].(string)
		mid := int64(pkt.Payload["id"].(float64))
		if sk == "user" {
			firstUserMsgID = mid
		} else if sk == "bot" {
			firstBotMsgID = mid
			body, _ := pkt.Payload["body"].(string)
			if !strings.Contains(body, "帮我解释一下 Go channel") {
				t.Fatalf("unexpected bot reply body: %q", body)
			}
			if rtid, ok := pkt.Payload["reply_to_id"].(float64); !ok || int64(rtid) != firstUserMsgID {
				t.Fatalf("expected bot reply to quote user msg %d, got %v", firstUserMsgID, pkt.Payload["reply_to_id"])
			}
		}
	}
	if firstBotMsgID == 0 {
		t.Fatalf("did not receive real-time LLM bot reply")
	}

	// Verify privacy: member login account NEVER sent to upstream LLM
	lastOpenAIBodyMu.Lock()
	capturedPayload := lastOpenAIBody
	lastOpenAIBodyMu.Unlock()
	if strings.Contains(capturedPayload, "llm_member_secret_acct") {
		t.Fatalf("PRIVACY VIOLATION: user login account leaked into LLM payload: %s", capturedPayload)
	}
	if !strings.Contains(capturedPayload, "成员丙：") {
		t.Fatalf("expected nickname in LLM payload, got: %s", capturedPayload)
	}

	// Reply directly to bot's message without @mention -> triggers multi-turn continuation (uses quota #2)
	if err := wsConn.WriteJSON(map[string]any{
		"type": "msg.send",
		"id":   "m2",
		"payload": map[string]any{
			"client_msg_id": "cm_llm_2",
			"target_type":   "group",
			"target_id":     gid,
			"kind":          "text",
			"body":          "那缓冲 channel 呢？",
			"reply_to_id":   firstBotMsgID,
		},
	}); err != nil {
		t.Fatalf("ws write followup: %v", err)
	}
	var secondBotBody string
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && secondBotBody == "" {
		_ = wsConn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, raw, err := wsConn.ReadMessage()
		if err != nil {
			t.Fatalf("ws read followup: %v", err)
		}
		var pkt struct {
			Type    string         `json:"type"`
			Payload map[string]any `json:"payload"`
		}
		if json.Unmarshal(raw, &pkt) == nil && pkt.Type == "msg.deliver" && pkt.Payload["sender_kind"] == "bot" {
			secondBotBody, _ = pkt.Payload["body"].(string)
		}
	}
	if !strings.Contains(secondBotBody, "那缓冲 channel 呢") {
		t.Fatalf("reply-to-bot continuation failed: %q", secondBotBody)
	}
	lastOpenAIBodyMu.Lock()
	followupPayload := lastOpenAIBody
	lastOpenAIBodyMu.Unlock()
	if !strings.Contains(followupPayload, `"role":"assistant"`) {
		t.Fatalf("expected prior assistant turn in multi-turn context, got: %s", followupPayload)
	}

	// 8. Bot Open API v1: POST /api/bot/v1/llm/chat (permission gate, quota refund on 500, and quota limit)
	code, cExtNoPerm := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/bots", ts.URL, gid), tokOwn, map[string]any{
		"name":        "无权限Bot",
		"permissions": []string{"send_msg"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create no-perm bot failed: %d", code)
	}
	noPermTok := cExtNoPerm["token"].(string)
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/bot/v1/llm/chat", noPermTok, map[string]any{"prompt": "hi"})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 without use_llm scope, got %d", code)
	}

	code, cExtPerm := doJSON(t, c, "POST", fmt.Sprintf("%s/api/groups/%d/bots", ts.URL, gid), tokOwn, map[string]any{
		"name":        "有LLM权限Bot",
		"permissions": []string{"send_msg", "use_llm"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create perm bot failed: %d", code)
	}
	permTok := cExtPerm["token"].(string)

	// Simulate upstream 500: must return 502 AND refund daily quota so quota #3 remains available!
	failUpstream.Store(true)
	code, _ = doJSON(t, c, "POST", ts.URL+"/api/bot/v1/llm/chat", permTok, map[string]any{
		"prompt": "触发失败回滚测试",
	})
	if code != http.StatusBadGateway {
		t.Fatalf("expected 502 on upstream 500, got %d", code)
	}
	failUpstream.Store(false)

	// Now quota #3 succeeds (proving refund worked!)
	code, chatRes := doJSON(t, c, "POST", ts.URL+"/api/bot/v1/llm/chat", permTok, map[string]any{
		"prompt":                "总结讨论要点",
		"include_group_context": true,
		"context_limit":         4,
	})
	if code != http.StatusOK || !strings.Contains(chatRes["reply"].(string), "总结讨论要点") {
		t.Fatalf("bot /llm/chat failed after refund: %d %v", code, chatRes)
	}

	// Quota #4 exceeds daily_limit=3 -> must return 429 DAILY_QUOTA_EXCEEDED
	code, quotaErr := doJSON(t, c, "POST", ts.URL+"/api/bot/v1/llm/chat", permTok, map[string]any{
		"prompt": "超额测试",
	})
	if code != http.StatusTooManyRequests || quotaErr["error"] != "DAILY_QUOTA_EXCEEDED" {
		t.Fatalf("expected 429 DAILY_QUOTA_EXCEEDED, got %d %v", code, quotaErr)
	}

	// 9. Owner deletes LLM bot cleanly
	code, _ = doJSON(t, c, "DELETE", fmt.Sprintf("%s/api/groups/%d/llm-bots/%d", ts.URL, gid, llmBotID), tokOwn, nil)
	if code != http.StatusOK {
		t.Fatalf("owner delete llm bot failed: %d", code)
	}
	code, afterDel := doJSON(t, c, "GET", fmt.Sprintf("%s/api/groups/%d/llm-bots", ts.URL, gid), tokOwn, nil)
	if code != http.StatusOK || len(afterDel["llm_bots"].([]any)) != 0 {
		t.Fatalf("expected 0 llm bots after delete, got %d %v", code, afterDel)
	}
}
