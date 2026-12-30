package api

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"privatechat/internal/auth"
	"privatechat/internal/bot"
	"privatechat/internal/store"
)

var botKVKeyRe = regexp.MustCompile(`^[a-zA-Z0-9_.:/-]{1,64}$`)

const (
	maxBotWSConnsPerBot = 5
	maxBotWSConnsPerIP  = 16
	maxBotKVValueBytes  = 16 * 1024
)

func (s *Server) authenticateBot(r *http.Request) (*store.GroupBot, error) {
	tok := extractToken(r)
	if tok == "" {
		return nil, store.ErrNotFound
	}
	return s.store.GetGroupBotByTokenHash(auth.HashToken(tok))
}

func botHasPerm(b *store.GroupBot, perm string) bool {
	var perms []string
	if err := json.Unmarshal([]byte(b.PermissionsJSON), &perms); err != nil {
		return false
	}
	for _, p := range perms {
		if p == perm {
			return true
		}
	}
	return false
}

func botSubscribesEvent(b *store.GroupBot, eventName string) bool {
	raw := strings.TrimSpace(b.EventsJSON)
	if raw == "" {
		return eventName == "group.message" || eventName == "card.action"
	}
	var events []string
	if err := json.Unmarshal([]byte(raw), &events); err != nil {
		return eventName == "group.message" || eventName == "card.action"
	}
	for _, ev := range events {
		if ev == eventName {
			return true
		}
	}
	return false
}

func (s *Server) allowBotSend(botID int64, limit int) bool {
	if limit <= 0 {
		limit = 20
	}
	return s.botLimiter.Allow(strconv.FormatInt(botID, 10), limit)
}

func (s *Server) pushBotWSEvent(botID int64, payload any) {
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	s.botConnsMu.RLock()
	set := s.botConns[botID]
	conns := make([]*safeBotConn, 0, len(set))
	for c := range set {
		conns = append(conns, c)
	}
	s.botConnsMu.RUnlock()
	for _, c := range conns {
		_ = c.writeJSONBytes(b)
	}
}

func (s *Server) closeBotConns(botID int64) {
	s.botConnsMu.Lock()
	set := s.botConns[botID]
	delete(s.botConns, botID)
	s.botConnsMu.Unlock()
	for c := range set {
		c.close()
	}
}

// dispatchGroupBotEvent pushes non-message group governance/lifecycle events to all subscribed external bots.
func (s *Server) dispatchGroupBotEvent(groupID int64, eventName string, payload map[string]any) {
	s.dispatchGroupBotEventExcluding(groupID, 0, eventName, payload)
}

func (s *Server) dispatchGroupBotEventExcluding(groupID, excludeBotID int64, eventName string, payload map[string]any) {
	go func() {
		bots, err := s.store.ListGroupBots(groupID)
		if err != nil || len(bots) == 0 {
			return
		}
		allowHook := s.cfgSnapshot().AllowExternalHook
		now := time.Now().Unix()
		for _, b := range bots {
			if !b.Enabled || b.IsBuiltin || (excludeBotID > 0 && b.ID == excludeBotID) || !botSubscribesEvent(&b, eventName) {
				continue
			}
			ev := make(map[string]any, len(payload)+4)
			for k, v := range payload {
				ev[k] = v
			}
			ev["event"] = eventName
			ev["group_id"] = groupID
			ev["bot_id"] = b.ID
			if _, hasTS := ev["ts"]; !hasTS {
				ev["ts"] = now
			}
			s.pushBotWSEvent(b.ID, ev)
			if allowHook && b.WebhookURL != "" {
				s.bots.DispatchWebhookEvent(b.ID, eventName, b.WebhookURL, b.Secret, ev)
			}
		}
	}()
}

// sanitizeBotCardForGroup validates card schema and confirms any referenced image_url belongs to the target group.
func (s *Server) sanitizeBotCardForGroup(raw *bot.Card, botID, groupID int64, prevVersion int, prevID string) (*bot.Card, error) {
	card, err := bot.SanitizeCard(raw, botID, prevVersion, prevID)
	if err != nil {
		return nil, err
	}
	if card.ImageURL != "" {
		fid := strings.TrimPrefix(card.ImageURL, "/api/files/")
		rec, fErr := s.store.GetFileByID(fid)
		if fErr != nil || rec.TargetType != "group" || rec.TargetID != groupID {
			return nil, errors.New("卡片图片文件不存在或不属于当前群聊")
		}
	}
	return card, nil
}

type botSendMessageInput struct {
	ClientMsgID string    `json:"client_msg_id"`
	Kind        string    `json:"kind"` // text | image | file | card | dice | rps
	Message     string    `json:"message"`
	Body        string    `json:"body"`
	FileID      string    `json:"file_id"`
	ReplyToID   *int64    `json:"reply_to_id"`
	Card        *bot.Card `json:"card"`
}

func (s *Server) executeBotSendMessage(b *store.GroupBot, req botSendMessageInput) (*store.Message, int, string, string) {
	if !botHasPerm(b, "send_msg") {
		return nil, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 send_msg 权限"
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		return nil, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 发送频率超出每分钟限流阈值"
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind == "" {
		if req.Card != nil {
			kind = "card"
		} else {
			kind = "text"
		}
	}
	var replyID *int64
	if req.ReplyToID != nil && *req.ReplyToID > 0 {
		ref, err := s.store.GetMessageByID(*req.ReplyToID)
		if err != nil || ref.TargetType != "group" || ref.TargetID != b.GroupID {
			return nil, http.StatusBadRequest, "INVALID_REPLY", "引用的消息不存在或不属于当前群聊"
		}
		replyID = req.ReplyToID
	}

	clientMsgID := strings.TrimSpace(req.ClientMsgID)
	if clientMsgID == "" {
		clientMsgID = auth.RandomID("botm_")
	} else if len(clientMsgID) > 64 {
		return nil, http.StatusBadRequest, "BAD_CLIENT_MSG_ID", "client_msg_id 过长（最大 64 字符）"
	}

	var body, metaJSON string
	metaJSON = "{}"

	switch kind {
	case "text":
		text := strings.TrimSpace(req.Message)
		if text == "" {
			text = strings.TrimSpace(req.Body)
		}
		if text == "" {
			return nil, http.StatusBadRequest, "EMPTY_BODY", "消息内容不能为空"
		}
		if len(text) > 16*1024 {
			return nil, http.StatusBadRequest, "PAYLOAD_TOO_LARGE", "单条消息长度超出上限（16KB）"
		}
		body = text

	case "image":
		fid := strings.TrimSpace(req.FileID)
		if fid == "" {
			rawBody := strings.TrimSpace(req.Body)
			if strings.HasPrefix(rawBody, "/api/files/") {
				fid = strings.TrimPrefix(rawBody, "/api/files/")
			}
		}
		if fid == "" || strings.ContainsAny(fid, "/\\?&# \t\r\n") {
			return nil, http.StatusBadRequest, "INVALID_FILE", "发送图片消息需提供有效的 file_id 或 /api/files/... 地址"
		}
		rec, err := s.store.GetFileByID(fid)
		if err != nil || rec.TargetType != "group" || rec.TargetID != b.GroupID {
			return nil, http.StatusBadRequest, "INVALID_FILE", "图片文件不存在或不属于当前群聊"
		}
		if !strings.HasPrefix(strings.ToLower(rec.MimeType), "image/") {
			return nil, http.StatusBadRequest, "INVALID_IMAGE", "该文件不是图片格式"
		}
		body = "/api/files/" + rec.ID
		mb, _ := json.Marshal(map[string]any{
			"file_id":    rec.ID,
			"filename":   rec.Filename,
			"size_bytes": rec.SizeBytes,
			"mime_type":  rec.MimeType,
		})
		metaJSON = string(mb)

	case "file":
		fid := strings.TrimSpace(req.FileID)
		if fid == "" || strings.ContainsAny(fid, "/\\?&# \t\r\n") {
			return nil, http.StatusBadRequest, "INVALID_FILE", "发送文件消息需提供有效的 file_id"
		}
		rec, err := s.store.GetFileByID(fid)
		if err != nil || rec.TargetType != "group" || rec.TargetID != b.GroupID {
			return nil, http.StatusBadRequest, "INVALID_FILE", "文件不存在或不属于当前群聊"
		}
		body = rec.Filename
		mb, _ := json.Marshal(map[string]any{
			"file_id":    rec.ID,
			"url":        rec.URL,
			"filename":   rec.Filename,
			"size_bytes": rec.SizeBytes,
			"mime_type":  rec.MimeType,
			"expires_at": rec.ExpiresAt,
		})
		metaJSON = string(mb)

	case "card":
		card, err := s.sanitizeBotCardForGroup(req.Card, b.ID, b.GroupID, 0, "")
		if err != nil {
			return nil, http.StatusBadRequest, "INVALID_CARD", err.Error()
		}
		body = card.Title
		mb, _ := json.Marshal(map[string]any{"card": card})
		metaJSON = string(mb)

	case "dice":
		n, err := rand.Int(rand.Reader, big.NewInt(6))
		if err != nil {
			return nil, http.StatusInternalServerError, "RNG_ERROR", "随机数生成失败"
		}
		val := int(n.Int64()) + 1
		body = fmt.Sprintf("🎲 掷出了 %d 点", val)
		mb, _ := json.Marshal(map[string]any{"game": map[string]any{"type": "dice", "value": val}})
		metaJSON = string(mb)

	case "rps":
		choices := [3]struct{ key, label, emoji string }{
			{"rock", "石头", "✊"},
			{"scissors", "剪刀", "✌️"},
			{"paper", "布", "🖐️"},
		}
		n, err := rand.Int(rand.Reader, big.NewInt(3))
		if err != nil {
			return nil, http.StatusInternalServerError, "RNG_ERROR", "随机数生成失败"
		}
		pick := choices[n.Int64()]
		body = fmt.Sprintf("%s %s", pick.emoji, pick.label)
		mb, _ := json.Marshal(map[string]any{
			"game": map[string]any{"type": "rps", "choice": pick.key, "label": pick.label, "emoji": pick.emoji},
		})
		metaJSON = string(mb)

	default:
		return nil, http.StatusBadRequest, "BAD_KIND", "不支持的消息类型（支持 text / image / file / card / dice / rps）"
	}

	bid := b.ID
	msg, isDup, err := s.store.CreateMessage(
		clientMsgID, "group", b.GroupID, bid, "bot", &bid,
		kind, body, metaJSON, replyID, s.cfgSnapshot().MsgTTLSeconds(),
	)
	if err != nil {
		return nil, http.StatusInternalServerError, "DB_ERROR", "保存消息失败"
	}
	if !isDup {
		memberIDs, _ := s.store.ListGroupMemberIDs(b.GroupID)
		s.hub.SendToUsers(memberIDs, "msg.deliver", "", msg)
	}
	return msg, http.StatusOK, "", ""
}

func (s *Server) executeBotUpdateCard(b *store.GroupBot, messageID int64, rawCard *bot.Card) (*bot.Card, int, string, string) {
	if !botHasPerm(b, "send_msg") {
		return nil, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 send_msg 权限"
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		return nil, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出每分钟限流阈值"
	}
	msg, err := s.store.GetMessageByID(messageID)
	if err != nil || msg.TargetType != "group" || msg.TargetID != b.GroupID || msg.Kind != "card" || msg.Recalled {
		return nil, http.StatusNotFound, "CARD_NOT_FOUND", "卡片消息不存在、已撤回或已过期"
	}
	if msg.SenderKind != "bot" || msg.BotID == nil || *msg.BotID != b.ID {
		return nil, http.StatusForbidden, "FORBIDDEN", "只能更新本机器人发出的互动卡片"
	}
	var prevWrap struct {
		Card *bot.Card `json:"card"`
	}
	_ = json.Unmarshal([]byte(msg.MetaJSON), &prevWrap)
	prevVer := 1
	prevID := ""
	if prevWrap.Card != nil {
		prevVer = prevWrap.Card.Version
		prevID = prevWrap.Card.ID
	}
	san, err := s.sanitizeBotCardForGroup(rawCard, b.ID, b.GroupID, prevVer, prevID)
	if err != nil {
		return nil, http.StatusBadRequest, "INVALID_CARD", err.Error()
	}
	metaBytes, _ := json.Marshal(map[string]any{"card": san})
	if err := s.store.UpdateMessageBodyMeta(msg.ID, san.Title, string(metaBytes)); err != nil {
		return nil, http.StatusInternalServerError, "DB_ERROR", "更新卡片失败"
	}
	s.notifyGroupMembers(b.GroupID, "card.updated", map[string]any{
		"message_id": msg.ID,
		"group_id":   b.GroupID,
		"card":       san,
	})
	return san, http.StatusOK, "", ""
}

func (s *Server) executeBotRecallMessage(b *store.GroupBot, messageID int64) (int, string, string) {
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		return http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出每分钟限流阈值"
	}
	msg, err := s.store.GetMessageByID(messageID)
	if err != nil || msg.TargetType != "group" || msg.TargetID != b.GroupID {
		return http.StatusNotFound, "NOT_FOUND", "消息不存在或不属于当前群聊"
	}
	if msg.Recalled {
		return http.StatusOK, "", ""
	}
	isOwnBotMsg := msg.SenderKind == "bot" && msg.BotID != nil && *msg.BotID == b.ID
	if isOwnBotMsg {
		if !botHasPerm(b, "send_msg") && !botHasPerm(b, "recall_msg") {
			return http.StatusForbidden, "NO_PERMISSION", "该 Bot 无权撤回消息"
		}
	} else {
		if !botHasPerm(b, "recall_msg") {
			return http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 recall_msg 权限，仅可撤回自身消息"
		}
		if msg.SenderKind == "system" {
			return http.StatusForbidden, "FORBIDDEN", "无法撤回系统消息"
		}
		if msg.SenderKind == "user" {
			if senderMem, err := s.store.GetGroupMember(b.GroupID, msg.SenderID); err == nil && isAdminRole(senderMem.Role) {
				return http.StatusForbidden, "FORBIDDEN", "机器人无法撤回群主或管理员的消息"
			}
		}
	}
	recalledMediaID := ""
	if (msg.Kind == "image" || msg.Kind == "voice") && strings.HasPrefix(msg.Body, "/api/files/") {
		recalledMediaID = strings.TrimPrefix(msg.Body, "/api/files/")
	}
	recalled, err := s.store.RecallMessage(msg.ID)
	if err != nil {
		return http.StatusInternalServerError, "DB_ERROR", "撤回失败"
	}
	if recalledMediaID != "" && !strings.ContainsAny(recalledMediaID, "/\\?&#") {
		if rec, fErr := s.store.GetFileByID(recalledMediaID); fErr == nil && rec.Scope == "chat_media" {
			_, _ = s.store.DeleteFile(rec.ID)
		}
	}
	if !isOwnBotMsg {
		s.store.AddAuditLog(&b.GroupID, b.CreatedBy, "bot_recall_msg", &msg.ID, fmt.Sprintf(`{"bot_id":%d,"bot_name":%q}`, b.ID, b.Name))
	}
	ids, _ := s.store.ListGroupMemberIDs(b.GroupID)
	s.hub.SendToUsers(ids, "msg.recalled", "", map[string]any{
		"message_id":  recalled.ID,
		"target_type": "group",
		"target_id":   b.GroupID,
		"recalled_by": b.Name,
	})
	return http.StatusOK, "", ""
}

/* ---------------- Upgraded Bidirectional Bot WS Gateway ---------------- */

func (s *Server) handleBotWSUpgrade(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	s.botConnsMu.RLock()
	curCount := len(s.botConns[b.ID])
	s.botConnsMu.RUnlock()
	if curCount >= maxBotWSConnsPerBot {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_CONNECTIONS", "该机器人并发连接数已达上限")
		return
	}
	botIPKey := "botws|" + clientIP(r)
	if !s.wsConnLimiter.Acquire(botIPKey, maxBotWSConnsPerIP) {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_CONNECTIONS", "当前来源 Bot 并发连接数过多")
		return
	}
	up := s.wsUpgraderFor()
	conn, err := up.Upgrade(w, r, nil)
	if err != nil {
		s.wsConnLimiter.Release(botIPKey)
		return
	}
	defer s.wsConnLimiter.Release(botIPKey)
	conn.SetReadLimit(64 * 1024)
	_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	})
	sbc := &safeBotConn{conn: conn}
	s.botConnsMu.Lock()
	if len(s.botConns[b.ID]) >= maxBotWSConnsPerBot {
		s.botConnsMu.Unlock()
		sbc.close()
		return
	}
	if s.botConns[b.ID] == nil {
		s.botConns[b.ID] = make(map[*safeBotConn]struct{})
	}
	s.botConns[b.ID][sbc] = struct{}{}
	s.botConnsMu.Unlock()

	sendFrame := func(v any) {
		if raw, mErr := json.Marshal(v); mErr == nil {
			_ = sbc.writeJSONBytes(raw)
		}
	}

	// Opt-in welcome handshake (preserves 100% compatibility with legacy v1 clients reading first event)
	if r.URL.Query().Get("welcome") == "1" || r.URL.Query().Get("v") == "2" {
		var perms, events []string
		_ = json.Unmarshal([]byte(b.PermissionsJSON), &perms)
		_ = json.Unmarshal([]byte(b.EventsJSON), &events)
		sendFrame(map[string]any{
			"event":       "bot.welcome",
			"bot_id":      b.ID,
			"group_id":    b.GroupID,
			"name":        b.Name,
			"permissions": perms,
			"events":      events,
			"rate_limit":  b.RateLimitPerMin,
			"ts":          time.Now().Unix(),
		})
	}

	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if err := sbc.writePing(); err != nil {
					sbc.close()
					return
				}
			}
		}
	}()

	defer func() {
		close(done)
		s.botConnsMu.Lock()
		delete(s.botConns[b.ID], sbc)
		if len(s.botConns[b.ID]) == 0 {
			delete(s.botConns, b.ID)
		}
		s.botConnsMu.Unlock()
		sbc.close()
	}()

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		// Refresh live bot config on write actions so permission/disable changes apply immediately
		var req struct {
			ID          string    `json:"id"`
			Echo        string    `json:"echo"`
			Action      string    `json:"action"`
			Kind        string    `json:"kind"`
			Message     string    `json:"message"`
			Body        string    `json:"body"`
			FileID      string    `json:"file_id"`
			ClientMsgID string    `json:"client_msg_id"`
			ReplyToID   *int64    `json:"reply_to_id"`
			MessageID   int64     `json:"message_id"`
			Card        *bot.Card `json:"card"`
		}
		if err := json.Unmarshal(data, &req); err != nil {
			continue
		}
		refID := req.Echo
		if refID == "" {
			refID = req.ID
		}
		replyAck := func(extra map[string]any) {
			if refID == "" && req.Action == "send_msg" && req.Kind == "" && req.Card == nil && req.FileID == "" {
				return // Silent legacy v1 fire-and-forget send_msg
			}
			out := map[string]any{"event": "bot.ack", "action": req.Action, "ok": true, "ts": time.Now().Unix()}
			if refID != "" {
				out["echo"] = refID
			}
			for k, v := range extra {
				out[k] = v
			}
			sendFrame(out)
		}
		replyErr := func(code, msg string) {
			out := map[string]any{"event": "bot.error", "action": req.Action, "code": code, "message": msg, "ts": time.Now().Unix()}
			if refID != "" {
				out["echo"] = refID
			}
			sendFrame(out)
		}

		switch req.Action {
		case "ping":
			sendFrame(map[string]any{"event": "bot.pong", "echo": refID, "ts": time.Now().Unix()})
		case "hello":
			fresh, fErr := s.store.GetGroupBotByID(b.ID)
			if fErr != nil || !fresh.Enabled {
				return
			}
			var perms, events []string
			_ = json.Unmarshal([]byte(fresh.PermissionsJSON), &perms)
			_ = json.Unmarshal([]byte(fresh.EventsJSON), &events)
			sendFrame(map[string]any{
				"event":       "bot.welcome",
				"echo":        refID,
				"bot_id":      fresh.ID,
				"group_id":    fresh.GroupID,
				"name":        fresh.Name,
				"permissions": perms,
				"events":      events,
				"rate_limit":  fresh.RateLimitPerMin,
				"ts":          time.Now().Unix(),
			})
		case "send_msg", "send_card":
			fresh, fErr := s.store.GetGroupBotByID(b.ID)
			if fErr != nil || !fresh.Enabled {
				return
			}
			in := botSendMessageInput{
				ClientMsgID: req.ClientMsgID,
				Kind:        req.Kind,
				Message:     req.Message,
				Body:        req.Body,
				FileID:      req.FileID,
				ReplyToID:   req.ReplyToID,
				Card:        req.Card,
			}
			if req.Action == "send_card" {
				in.Kind = "card"
			}
			msg, st, code, errMsg := s.executeBotSendMessage(fresh, in)
			if st != http.StatusOK {
				replyErr(code, errMsg)
				continue
			}
			replyAck(map[string]any{"message": msg})
		case "update_card":
			fresh, fErr := s.store.GetGroupBotByID(b.ID)
			if fErr != nil || !fresh.Enabled {
				return
			}
			card, st, code, errMsg := s.executeBotUpdateCard(fresh, req.MessageID, req.Card)
			if st != http.StatusOK {
				replyErr(code, errMsg)
				continue
			}
			replyAck(map[string]any{"message_id": req.MessageID, "card": card})
		case "recall_msg":
			fresh, fErr := s.store.GetGroupBotByID(b.ID)
			if fErr != nil || !fresh.Enabled {
				return
			}
			st, code, errMsg := s.executeBotRecallMessage(fresh, req.MessageID)
			if st != http.StatusOK {
				replyErr(code, errMsg)
				continue
			}
			replyAck(map[string]any{"message_id": req.MessageID})
		default:
			if refID != "" {
				replyErr("UNKNOWN_ACTION", "不支持的 WS action: "+req.Action)
			}
		}
	}
}

/* ---------------- Bot Open API v1 HTTP Handlers ---------------- */
