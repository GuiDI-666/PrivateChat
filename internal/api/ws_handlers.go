package api

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"

	"privatechat/internal/auth"
	"privatechat/internal/bot"
	"privatechat/internal/hub"
	"privatechat/internal/rtc"
	"privatechat/internal/store"
)

func (s *Server) wsUpgraderFor() websocket.Upgrader {
	return websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin: func(r *http.Request) bool {
			return s.isAllowedOrigin(r.Header.Get("Origin"), r.Host)
		},
	}
}

// canonicalVoiceRoomID normalizes room IDs so DM voice rooms always resolve to "dm:<min>-<max>".
// This guarantees two users always share one unique DM voice channel instead of spawning two channels.
func canonicalVoiceRoomID(roomID string) (string, bool) {
	roomID = strings.TrimSpace(roomID)
	if strings.HasPrefix(roomID, "group:") {
		var gid int64
		if !parseInt64(strings.TrimPrefix(roomID, "group:"), &gid) || gid <= 0 {
			return "", false
		}
		return fmt.Sprintf("group:%d", gid), true
	}
	if strings.HasPrefix(roomID, "dm:") {
		parts := strings.Split(strings.TrimPrefix(roomID, "dm:"), "-")
		if len(parts) != 2 {
			return "", false
		}
		var u1, u2 int64
		if !parseInt64(parts[0], &u1) || !parseInt64(parts[1], &u2) || u1 <= 0 || u2 <= 0 || u1 == u2 {
			return "", false
		}
		if u1 > u2 {
			u1, u2 = u2, u1
		}
		return fmt.Sprintf("dm:%d-%d", u1, u2), true
	}
	return "", false
}

func dmVoicePeerID(canonicalRoomID string, selfID int64) (int64, bool) {
	if !strings.HasPrefix(canonicalRoomID, "dm:") {
		return 0, false
	}
	parts := strings.Split(strings.TrimPrefix(canonicalRoomID, "dm:"), "-")
	if len(parts) != 2 {
		return 0, false
	}
	var u1, u2 int64
	if !parseInt64(parts[0], &u1) || !parseInt64(parts[1], &u2) {
		return 0, false
	}
	if selfID == u1 {
		return u2, true
	}
	if selfID == u2 {
		return u1, true
	}
	return 0, false
}

func (s *Server) canAccessVoiceRoom(roomID string, userID int64) bool {
	canon, ok := canonicalVoiceRoomID(roomID)
	if !ok {
		return false
	}
	if strings.HasPrefix(canon, "group:") {
		var gid int64
		if !parseInt64(strings.TrimPrefix(canon, "group:"), &gid) || gid <= 0 {
			return false
		}
		_, err := s.requireGroupRole(gid, userID)
		return err == nil
	}
	if peer, isDM := dmVoicePeerID(canon, userID); isDM {
		ok, blocked, _ := s.store.AreFriends(userID, peer)
		return ok && !blocked
	}
	return false
}

const maxWSConnsPerIP = 32

func (s *Server) handleWSUpgrade(w http.ResponseWriter, r *http.Request) {
	u, sess, tok, err := s.authenticateWithSession(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
		return
	}
	if !s.hub.CanRegister(u.ID) {
		writeError(w, http.StatusServiceUnavailable, "SERVER_FULL", "当前在线人数已达上限")
		return
	}
	wsIPKey := "ws|" + clientIP(r)
	if !s.wsConnLimiter.Acquire(wsIPKey, maxWSConnsPerIP) {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_CONNECTIONS", "当前网络并发连接数过多，请稍后再试")
		return
	}
	up := s.wsUpgraderFor()
	conn, err := up.Upgrade(w, r, nil)
	if err != nil {
		s.wsConnLimiter.Release(wsIPKey)
		return
	}
	defer s.wsConnLimiter.Release(wsIPKey)
	cfg := s.cfgSnapshot()
	clientType := "desktop"
	if sess != nil && sess.ClientType != "" {
		clientType = store.NormalizeClientType(sess.ClientType)
	}
	var client *hub.Client
	if cfg.SingleSession {
		kickMsg := "账号已在其他电脑窗口登录，当前连接已下线"
		if clientType == "mobile" {
			kickMsg = "账号已在其他手机设备登录，当前连接已下线"
		}
		client = s.hub.RegisterExclusiveForClientType(conn, u.ID, auth.HashToken(tok), clientType, u.Account, u.Nickname, u.AvatarURL, u.StatusPref, kickMsg)
	} else {
		client = s.hub.RegisterForClientType(conn, u.ID, auth.HashToken(tok), clientType, u.Account, u.Nickname, u.AvatarURL, u.StatusPref)
	}
	roomsSnap := map[string][]hub.VoicePeer{}
	if cfg.VoiceMode == "sfu" {
		for rid, peers := range s.sfu.SnapshotRooms() {
			if !s.canAccessVoiceRoom(rid, u.ID) {
				continue
			}
			hp := make([]hub.VoicePeer, 0, len(peers))
			for _, p := range peers {
				hp = append(hp, hub.VoicePeer{UserID: p.UserID, Nickname: p.Nickname, Avatar: p.Avatar, Muted: p.Muted, Speaking: p.Speaking})
			}
			roomsSnap[rid] = hp
		}
	} else {
		for rid, peers := range s.hub.ActiveVoiceRooms() {
			if s.canAccessVoiceRoom(rid, u.ID) {
				roomsSnap[rid] = peers
			}
		}
	}
	client.Send("sys.welcome", "", map[string]any{
		"user_id":             u.ID,
		"online_users":        s.hub.OnlineCount(),
		"msg_ttl_hours":       cfg.MsgTTLHours,
		"group_file_ttl_days": cfg.GroupFileTTLDays,
		"voice_mode":          cfg.VoiceMode,
		"active_voice_rooms":  roomsSnap,
	})
	releasePlatform := "windows-x64"
	if clientType == "mobile" {
		releasePlatform = "android-arm64"
	}
	if latestRel, err := s.store.GetLatestAppRelease(releasePlatform); err == nil && latestRel != nil {
		client.Send("app.update", "", map[string]any{
			"release": latestRel,
		})
	}
	go client.WritePump()
	client.ReadPump()
}

func (s *Server) handleWSEvent(c *hub.Client, pkt hub.Packet) {
	switch pkt.Type {
	case "msg.send":
		s.handleWSMsgSend(c, pkt)
	case "msg.recall":
		s.handleWSMsgRecall(c, pkt)
	case "chat.typing":
		s.handleWSTyping(c, pkt)
	case "chat.read":
		s.handleWSRead(c, pkt)
	case "rtc.join":
		s.handleWSRTCJoin(c, pkt)
	case "rtc.leave":
		s.handleWSRTCLeave(c, pkt)
	case "rtc.state":
		s.handleWSRTCState(c, pkt)
	case "rtc.reject":
		s.handleWSRTCReject(c, pkt)
	case "rtc.offer", "rtc.answer", "rtc.ice":
		s.handleWSRTCSignal(c, pkt)
	case "sfu.join":
		s.handleWSSFUJoin(c, pkt)
	case "sfu.answer":
		s.handleWSSFUAnswer(c, pkt)
	case "sfu.ice":
		s.handleWSSFUICE(c, pkt)
	case "sfu.leave":
		s.handleWSSFULeave(c, pkt)
	case "sfu.state":
		s.handleWSSFUState(c, pkt)
	default:
		c.SendError(pkt.ID, "UNKNOWN_EVENT", "未知事件类型: "+pkt.Type)
	}
}

func (s *Server) handleWSMsgSend(c *hub.Client, pkt hub.Packet) {
	if !c.AllowMessage() {
		c.SendError(pkt.ID, "RATE_LIMITED", "发送太快了，请稍后再试")
		return
	}
	var req struct {
		ClientMsgID string `json:"client_msg_id"`
		TargetType  string `json:"target_type"` // dm | group
		TargetID    int64  `json:"target_id"`
		Kind        string `json:"kind"` // text | image | voice | file
		Body        string `json:"body"`
		MetaJSON    string `json:"meta_json"`
		ReplyToID   *int64 `json:"reply_to_id"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil {
		c.SendError(pkt.ID, "BAD_PAYLOAD", "消息格式错误")
		return
	}
	if req.TargetType != "dm" && req.TargetType != "group" || req.TargetID <= 0 {
		c.SendError(pkt.ID, "BAD_TARGET", "无效的会话目标")
		return
	}
	if req.Kind == "" {
		req.Kind = "text"
	}
	switch req.Kind {
	case "text", "image", "voice", "file", "dice", "rps":
	default:
		c.SendError(pkt.ID, "BAD_KIND", "不支持的消息类型")
		return
	}
	if len(req.Body) > 16*1024 {
		c.SendError(pkt.ID, "PAYLOAD_TOO_LARGE", "单条消息长度超出上限（16KB）")
		return
	}
	if req.Kind == "text" && strings.TrimSpace(req.Body) == "" {
		c.SendError(pkt.ID, "EMPTY_BODY", "消息内容不能为空")
		return
	}
	if req.Kind == "image" || req.Kind == "voice" {
		mediaURL := strings.TrimSpace(req.Body)
		if !strings.HasPrefix(mediaURL, "/api/files/") || strings.ContainsAny(mediaURL, " \t\r\n?&#") || strings.Contains(mediaURL, "..") {
			c.SendError(pkt.ID, "INVALID_MEDIA_URL", "媒体地址无效，仅允许站内已上传文件")
			return
		}
		fid := strings.TrimPrefix(mediaURL, "/api/files/")
		if !s.fileBelongsToConversation(fid, c.UserID, req.TargetType, req.TargetID) {
			c.SendError(pkt.ID, "INVALID_MEDIA_URL", "媒体文件不存在或不属于当前会话")
			return
		}
		req.Body = "/api/files/" + fid
	}
	if strings.TrimSpace(req.ClientMsgID) == "" {
		req.ClientMsgID = auth.RandomID("cm_")
	} else if len(req.ClientMsgID) > 64 {
		c.SendError(pkt.ID, "BAD_CLIENT_MSG_ID", "消息 ID 过长")
		return
	}

	if req.TargetType == "group" {
		mem, err := s.requireGroupRole(req.TargetID, c.UserID)
		if err != nil {
			c.SendError(pkt.ID, "NOT_MEMBER", "你不是该群成员")
			return
		}
		g, err := s.store.GetGroupByID(req.TargetID)
		if err != nil {
			c.SendError(pkt.ID, "GROUP_NOT_FOUND", "群聊不存在")
			return
		}
		now := time.Now().Unix()
		if g.MuteAll && !isAdminRole(mem.Role) {
			c.SendError(pkt.ID, "GROUP_MUTED", "当前群已开启全员禁言")
			return
		}
		if mem.MuteUntil > now && !isAdminRole(mem.Role) {
			c.SendError(pkt.ID, "MUTED", "你正在禁言中")
			return
		}
		if req.Kind == "text" && strings.Contains(req.Body, "@全体成员") && !isAdminRole(mem.Role) {
			if !parseGroupSettings(g.SettingsJSON)["allow_at_all"] {
				c.SendError(pkt.ID, "FORBIDDEN", "群主已关闭普通成员 @全体成员 权限")
				return
			}
		}
	} else {
		ok, blocked, err := s.store.AreFriends(c.UserID, req.TargetID)
		if err != nil || !ok {
			c.SendError(pkt.ID, "NOT_FRIENDS", "对方不是你的好友")
			return
		}
		if blocked {
			c.SendError(pkt.ID, "BLOCKED", "消息已被拒收（存在拉黑关系）")
			return
		}
	}

	if req.ReplyToID != nil && *req.ReplyToID > 0 {
		ref, err := s.store.GetMessageByID(*req.ReplyToID)
		sameConv := err == nil && ref.TargetType == req.TargetType &&
			((req.TargetType == "group" && ref.TargetID == req.TargetID) ||
				(req.TargetType == "dm" && ((ref.SenderID == c.UserID && ref.TargetID == req.TargetID) || (ref.SenderID == req.TargetID && ref.TargetID == c.UserID))))
		if !sameConv {
			c.SendError(pkt.ID, "INVALID_REPLY", "引用的消息不存在或不属于当前会话")
			return
		}
	}

	metaJSON := strings.TrimSpace(req.MetaJSON)
	if metaJSON == "" {
		metaJSON = "{}"
	} else if len(metaJSON) > 8192 || !json.Valid([]byte(metaJSON)) {
		c.SendError(pkt.ID, "INVALID_META", "消息扩展数据无效或超过上限")
		return
	}
	var metaMap map[string]any
	if err := json.Unmarshal([]byte(metaJSON), &metaMap); err != nil {
		c.SendError(pkt.ID, "INVALID_META", "消息扩展数据必须是 JSON 对象")
		return
	}
	if metaMap == nil {
		metaMap = map[string]any{}
	}
	// Strip server-reserved interactive card keys so regular clients cannot spoof system cards or game results
	delete(metaMap, "checkin")
	delete(metaMap, "poll")
	delete(metaMap, "raffle")
	delete(metaMap, "game")
	if req.Kind == "dice" {
		n, err := rand.Int(rand.Reader, big.NewInt(6))
		if err != nil {
			c.SendError(pkt.ID, "RNG_ERROR", "随机数生成失败，请重试")
			return
		}
		val := int(n.Int64()) + 1
		req.Body = fmt.Sprintf("🎲 掷出了 %d 点", val)
		metaMap["game"] = map[string]any{
			"type":  "dice",
			"value": val,
		}
	} else if req.Kind == "rps" {
		choices := [3]struct {
			key   string
			label string
			emoji string
		}{
			{"rock", "石头", "✊"},
			{"scissors", "剪刀", "✌️"},
			{"paper", "布", "🖐️"},
		}
		n, err := rand.Int(rand.Reader, big.NewInt(3))
		if err != nil {
			c.SendError(pkt.ID, "RNG_ERROR", "随机数生成失败，请重试")
			return
		}
		pick := choices[n.Int64()]
		req.Body = fmt.Sprintf("%s %s", pick.emoji, pick.label)
		metaMap["game"] = map[string]any{
			"type":   "rps",
			"choice": pick.key,
			"label":  pick.label,
			"emoji":  pick.emoji,
		}
	}
	if req.Kind == "file" {
		if rawVal, exists := metaMap["url"]; exists && rawVal != nil {
			rawURL, ok := rawVal.(string)
			if !ok {
				c.SendError(pkt.ID, "INVALID_MEDIA_URL", "文件下载地址格式无效")
				return
			}
			if uStr := strings.TrimSpace(rawURL); uStr != "" {
				if !strings.HasPrefix(uStr, "/api/files/") || strings.ContainsAny(uStr, " \t\r\n?&#") || strings.Contains(uStr, "..") {
					c.SendError(pkt.ID, "INVALID_MEDIA_URL", "文件下载地址仅允许站内已上传文件")
					return
				}
				fid := strings.TrimPrefix(uStr, "/api/files/")
				if !s.fileBelongsToConversation(fid, c.UserID, req.TargetType, req.TargetID) {
					c.SendError(pkt.ID, "INVALID_MEDIA_URL", "文件不存在或不属于当前会话")
					return
				}
			}
		}
		if rawVal, exists := metaMap["file_id"]; exists && rawVal != nil {
			rawID, ok := rawVal.(string)
			if !ok {
				c.SendError(pkt.ID, "INVALID_MEDIA_URL", "文件 ID 格式无效")
				return
			}
			if fid := strings.TrimSpace(rawID); fid != "" {
				if len(fid) > 64 || strings.ContainsAny(fid, "/\\?&# \t\r\n") || strings.Contains(fid, "..") {
					c.SendError(pkt.ID, "INVALID_MEDIA_URL", "文件 ID 格式无效")
					return
				}
				if !s.fileBelongsToConversation(fid, c.UserID, req.TargetType, req.TargetID) {
					c.SendError(pkt.ID, "INVALID_MEDIA_URL", "文件不存在或不属于当前会话")
					return
				}
			}
		}
	}
	if cleaned, err := json.Marshal(metaMap); err == nil {
		metaJSON = string(cleaned)
	}

	msg, isDup, err := s.store.CreateMessage(
		req.ClientMsgID, req.TargetType, req.TargetID, c.UserID, "user", nil,
		req.Kind, req.Body, metaJSON, req.ReplyToID, s.cfgSnapshot().MsgTTLSeconds(),
	)
	if err != nil {
		c.SendError(pkt.ID, "DB_ERROR", "消息保存失败")
		return
	}

	c.Send("msg.ack", pkt.ID, map[string]any{
		"client_msg_id": msg.ClientMsgID,
		"message":       msg,
		"duplicate":     isDup,
	})
	if isDup {
		return
	}

	if req.TargetType == "group" {
		memberIDs, _ := s.store.ListGroupMemberIDs(req.TargetID)
		s.hub.SendToUsers(memberIDs, "msg.deliver", "", msg)
		if req.Kind == "text" || req.Kind == "image" || req.Kind == "file" {
			go s.processGroupBots(req.TargetID, c.UserID, msg)
		}
	} else {
		// Deliver to both receiver and sender's other open tabs/devices
		s.hub.SendToUsers([]int64{req.TargetID, c.UserID}, "msg.deliver", "", msg)
	}
}

func (s *Server) fileBelongsToConversation(fileID string, userID int64, targetType string, targetID int64) bool {
	if fileID == "" || len(fileID) > 64 || strings.ContainsAny(fileID, "/\\?&# \t\r\n") {
		return false
	}
	rec, err := s.store.GetFileByID(fileID)
	if err != nil {
		return false
	}
	if rec.TargetType != targetType {
		return false
	}
	if targetType == "group" {
		return rec.TargetID == targetID
	}
	return (rec.UploaderID == userID && rec.TargetID == targetID) || (rec.UploaderID == targetID && rec.TargetID == userID)
}

func (s *Server) sendSystemOrBotMessage(groupID int64, botID *int64, botName, kind, body, metaJSON string) *store.Message {
	senderKind := "system"
	var senderID int64 = 0
	if botName != "系统" || botID != nil {
		senderKind = "bot"
		if botID != nil {
			senderID = *botID
		}
	}
	msg, _, err := s.store.CreateMessage(
		auth.RandomID("sys_"), "group", groupID, senderID, senderKind, botID,
		kind, body, metaJSON, nil, s.cfgSnapshot().MsgTTLSeconds(),
	)
	if err != nil {
		return nil
	}
	if botID == nil && senderKind == "bot" && botName != "" {
		msg.SenderName = botName
		msg.SenderTitle = "BOT"
	}
	memberIDs, _ := s.store.ListGroupMemberIDs(groupID)
	s.hub.SendToUsers(memberIDs, "msg.deliver", "", msg)
	return msg
}

func (s *Server) processGroupBots(groupID, senderID int64, msg *store.Message) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[panic] processGroupBots group=%d sender=%d: %v", groupID, senderID, rec)
		}
	}()
	bots, err := s.store.ListGroupBots(groupID)
	if err != nil || len(bots) == 0 {
		return
	}
	text := strings.TrimSpace(msg.Body)
	for _, b := range bots {
		if !b.Enabled {
			continue
		}
		if b.IsBuiltin {
			if msg.Kind != "text" {
				continue
			}
			cmdText := text
			if strings.HasPrefix(cmdText, "@"+b.Name) {
				cmdText = strings.TrimSpace(strings.TrimPrefix(cmdText, "@"+b.Name))
				if cmdText == "" {
					cmdText = "/help"
				}
			}
			// Keep group UI features (check-in, polls, raffles, group modules) strictly separated from bot commands.
			// Built-in bot only handles pure utility slash commands (/help, /ping, /roll, /choose, /remind, /whoami).
			if strings.HasPrefix(cmdText, "/") {
				firstWord := strings.ToLower(strings.Fields(cmdText)[0])
				if firstWord == "/poll" {
					continue
				}
				reply := s.bots.HandleBuiltinCommand(groupID, senderID, msg.SenderName, cmdText)
				if reply != nil {
					bid := b.ID
					s.sendSystemOrBotMessage(groupID, &bid, b.Name, reply.Kind, reply.Body, reply.MetaJSON)
				}
			}
			continue
		}
		if msg.Kind == "text" {
			s.tryHandleGroupBotLLM(groupID, senderID, msg, b)
		}
		if !botSubscribesEvent(&b, "group.message") {
			continue
		}
		var mentioned bool
		var command, args string
		trigger := false
		if msg.Kind == "text" {
			mentioned, command, args = bot.ParseCommandTrigger(text, b.Name)
			switch b.TriggerMode {
			case "all":
				trigger = true
			case "slash_only":
				trigger = strings.HasPrefix(text, "/")
			default: // mention_or_slash
				trigger = strings.HasPrefix(text, "/") || mentioned
			}
		} else {
			// Image / file messages only trigger bots explicitly configured with trigger_mode == "all"
			trigger = b.TriggerMode == "all"
		}
		if trigger {
			ev := map[string]any{
				"event":       "group.message",
				"group_id":    groupID,
				"bot_id":      b.ID,
				"sender_id":   senderID,
				"sender_name": msg.SenderName,
				"message_id":  msg.ID,
				"kind":        msg.Kind,
				"body":        msg.Body,
				"meta_json":   msg.MetaJSON,
				"reply_to_id": msg.ReplyToID,
				"mentioned":   mentioned,
				"command":     command,
				"args":        args,
				"ts":          msg.CreatedAt,
			}
			s.pushBotWSEvent(b.ID, ev)
			if s.cfgSnapshot().AllowExternalHook && b.WebhookURL != "" {
				s.bots.DispatchWebhookEvent(b.ID, "group.message", b.WebhookURL, b.Secret, ev)
			}
		}
	}
}

func (s *Server) handleWSMsgRecall(c *hub.Client, pkt hub.Packet) {
	var req struct {
		MessageID int64 `json:"message_id"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil || req.MessageID <= 0 {
		c.SendError(pkt.ID, "BAD_PAYLOAD", "无效的撤回请求")
		return
	}
	msg, err := s.store.GetMessageByID(req.MessageID)
	if err != nil {
		c.SendError(pkt.ID, "NOT_FOUND", "消息不存在或已过期删除")
		return
	}
	if msg.Recalled {
		return
	}
	allowed := false
	if msg.TargetType == "group" {
		mem, err := s.requireGroupRole(msg.TargetID, c.UserID)
		if err != nil {
			c.SendError(pkt.ID, "NOT_MEMBER", "你不是该群成员")
			return
		}
		if msg.SenderKind == "user" && msg.SenderID == c.UserID {
			if time.Now().Unix()-msg.CreatedAt <= int64(s.cfgSnapshot().RecallWindowSecs) || isAdminRole(mem.Role) {
				allowed = true
			} else {
				c.SendError(pkt.ID, "RECALL_TIMEOUT", "已超过撤回时限")
				return
			}
		} else if isAdminRole(mem.Role) {
			if mem.Role == "owner" {
				allowed = true
			} else if msg.SenderKind != "user" {
				allowed = true
			} else if senderMem, err := s.store.GetGroupMember(msg.TargetID, msg.SenderID); err != nil || senderMem.Role == "member" {
				// Group admins can recall member/bot/departed-user messages, but cannot recall owner or peer admin messages
				allowed = true
			}
		}
	} else if msg.SenderKind == "user" && msg.SenderID == c.UserID {
		if time.Now().Unix()-msg.CreatedAt <= int64(s.cfgSnapshot().RecallWindowSecs) {
			allowed = true
		} else {
			c.SendError(pkt.ID, "RECALL_TIMEOUT", "已超过撤回时限")
			return
		}
	}
	if !allowed {
		c.SendError(pkt.ID, "FORBIDDEN", "无权撤回此消息")
		return
	}
	// Extract any chat_media file ID before RecallMessage blanks body/meta_json
	recalledMediaID := ""
	if msg.Kind == "image" || msg.Kind == "voice" {
		if strings.HasPrefix(msg.Body, "/api/files/") {
			recalledMediaID = strings.TrimPrefix(msg.Body, "/api/files/")
		}
	} else if msg.Kind == "file" && msg.MetaJSON != "" {
		var mm map[string]any
		if json.Unmarshal([]byte(msg.MetaJSON), &mm) == nil {
			if fid, ok := mm["file_id"].(string); ok {
				recalledMediaID = strings.TrimSpace(fid)
			}
		}
	}
	recalled, err := s.store.RecallMessage(msg.ID)
	if err != nil {
		c.SendError(pkt.ID, "DB_ERROR", "撤回失败")
		return
	}
	// Immediately purge ephemeral chat_media backing recalled photos/voice clips (never delete shared group_file)
	if recalledMediaID != "" && !strings.ContainsAny(recalledMediaID, "/\\?&#") {
		if rec, fErr := s.store.GetFileByID(recalledMediaID); fErr == nil && rec.Scope == "chat_media" {
			_, _ = s.store.DeleteFile(rec.ID)
		}
	}
	nick, _, _ := c.Meta()
	ev := map[string]any{
		"message_id":  recalled.ID,
		"target_type": recalled.TargetType,
		"target_id":   recalled.TargetID,
		"recalled_by": nick,
	}
	if recalled.TargetType == "group" {
		ids, _ := s.store.ListGroupMemberIDs(recalled.TargetID)
		s.hub.SendToUsers(ids, "msg.recalled", "", ev)
		s.dispatchGroupBotEvent(recalled.TargetID, "message.recalled", map[string]any{
			"message_id":  recalled.ID,
			"recalled_by": nick,
			"actor_id":    c.UserID,
		})
	} else {
		s.hub.SendToUsers([]int64{recalled.SenderID, recalled.TargetID}, "msg.recalled", "", ev)
	}
}

func (s *Server) handleWSTyping(c *hub.Client, pkt hub.Packet) {
	var req struct {
		TargetType string `json:"target_type"`
		TargetID   int64  `json:"target_id"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil {
		return
	}
	nick, _, _ := c.Meta()
	payload := map[string]any{
		"user_id":     c.UserID,
		"nickname":    nick,
		"target_type": req.TargetType,
		"target_id":   req.TargetID,
	}
	if req.TargetType == "group" {
		if _, err := s.requireGroupRole(req.TargetID, c.UserID); err != nil {
			return
		}
		ids, _ := s.store.ListGroupMemberIDs(req.TargetID)
		filtered := ids[:0]
		for _, id := range ids {
			if id != c.UserID {
				filtered = append(filtered, id)
			}
		}
		s.hub.SendToUsers(filtered, "chat.typing", "", payload)
	} else if req.TargetType == "dm" {
		if ok, blocked, _ := s.store.AreFriends(c.UserID, req.TargetID); !ok || blocked {
			return
		}
		payload["target_id"] = c.UserID
		s.hub.SendToUser(req.TargetID, "chat.typing", "", payload)
	}
}

func (s *Server) handleWSRead(c *hub.Client, pkt hub.Packet) {
	var req struct {
		TargetType    string `json:"target_type"`
		TargetID      int64  `json:"target_id"`
		LastReadMsgID int64  `json:"last_read_msg_id"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil {
		return
	}
	if req.TargetType == "group" {
		if _, err := s.requireGroupRole(req.TargetID, c.UserID); err != nil {
			return
		}
		_ = s.store.MarkRead(c.UserID, req.TargetType, req.TargetID, req.LastReadMsgID)
		s.hub.SendToUser(c.UserID, "self.read", "", map[string]any{
			"target_type":      "group",
			"target_id":        req.TargetID,
			"last_read_msg_id": req.LastReadMsgID,
		})
	} else if req.TargetType == "dm" {
		if ok, _, _ := s.store.AreFriends(c.UserID, req.TargetID); !ok {
			return
		}
		_ = s.store.MarkRead(c.UserID, req.TargetType, req.TargetID, req.LastReadMsgID)
		s.hub.SendToUser(c.UserID, "self.read", "", map[string]any{
			"target_type":      "dm",
			"target_id":        req.TargetID,
			"last_read_msg_id": req.LastReadMsgID,
		})
		s.hub.SendToUser(req.TargetID, "chat.read", "", map[string]any{
			"user_id":          c.UserID,
			"target_type":      "dm",
			"target_id":        c.UserID,
			"last_read_msg_id": req.LastReadMsgID,
		})
	}
}

// emitDMVoiceInvite notifies the DM peer when a user starts a new 1-on-1 voice call (0 -> 1 peers)
// and dismisses any pending call invite banner on the caller's own other devices.
func (s *Server) notifyDMVoiceJoined(c *hub.Client, canonicalRoomID, nick, avatar string, peerCount int) {
	peerID, isDM := dmVoicePeerID(canonicalRoomID, c.UserID)
	if !isDM {
		return
	}
	// Dismiss any incoming call banner on the joining user's devices
	s.hub.SendToUser(c.UserID, "rtc.invite_dismiss", "", map[string]any{
		"room_id": canonicalRoomID,
	})
	if peerCount == 1 {
		s.hub.SendToUser(peerID, "rtc.invite", "", map[string]any{
			"room_id":    canonicalRoomID,
			"voice_mode": s.cfgSnapshot().VoiceMode,
			"from_user": map[string]any{
				"id":         c.UserID,
				"nickname":   nick,
				"avatar_url": avatar,
			},
		})
	}
}

// WebRTC Voice Room Signaling (strictly authorized & canonicalized per room)
func (s *Server) handleWSRTCJoin(c *hub.Client, pkt hub.Packet) {
	if !c.AllowVoiceOp() {
		c.SendError(pkt.ID, "RATE_LIMITED", "语音房间操作过于频繁，请稍后再试")
		return
	}
	var req struct {
		RoomID string `json:"room_id"`
		Muted  bool   `json:"muted"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil || req.RoomID == "" {
		return
	}
	roomID, ok := canonicalVoiceRoomID(req.RoomID)
	if !ok || !s.canAccessVoiceRoom(roomID, c.UserID) {
		c.SendError(pkt.ID, "FORBIDDEN", "你无权加入该语音频道")
		return
	}
	nick, avatar, _ := c.Meta()
	peers := s.hub.JoinVoiceRoom(roomID, hub.VoicePeer{
		UserID:      c.UserID,
		Nickname:    nick,
		Avatar:      avatar,
		Muted:       req.Muted,
		Speaking:    false,
		SessionHash: c.SessionHash,
	})
	c.Send("rtc.joined", pkt.ID, map[string]any{
		"room_id": roomID,
		"peers":   peers,
	})
	s.notifyDMVoiceJoined(c, roomID, nick, avatar, len(peers))
}

func (s *Server) handleWSRTCLeave(c *hub.Client, pkt hub.Packet) {
	var req struct {
		RoomID string `json:"room_id"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil || req.RoomID == "" {
		return
	}
	roomID, ok := canonicalVoiceRoomID(req.RoomID)
	if !ok || !s.canAccessVoiceRoom(roomID, c.UserID) {
		return
	}
	s.hub.LeaveVoiceRoom(roomID, c.UserID)
}

func (s *Server) handleWSRTCState(c *hub.Client, pkt hub.Packet) {
	var req struct {
		RoomID   string `json:"room_id"`
		Muted    *bool  `json:"muted"`
		Speaking *bool  `json:"speaking"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil || req.RoomID == "" {
		return
	}
	roomID, ok := canonicalVoiceRoomID(req.RoomID)
	if !ok || !s.canAccessVoiceRoom(roomID, c.UserID) {
		return
	}
	s.hub.UpdateVoicePeerState(roomID, c.UserID, req.Muted, req.Speaking)
}

func (s *Server) handleWSRTCReject(c *hub.Client, pkt hub.Packet) {
	var req struct {
		RoomID string `json:"room_id"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil || req.RoomID == "" {
		return
	}
	roomID, ok := canonicalVoiceRoomID(req.RoomID)
	if !ok || !s.canAccessVoiceRoom(roomID, c.UserID) {
		return
	}
	peerID, isDM := dmVoicePeerID(roomID, c.UserID)
	if !isDM {
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "declined"
	}
	nick, _, _ := c.Meta()
	s.hub.SendToUser(c.UserID, "rtc.invite_dismiss", "", map[string]any{
		"room_id": roomID,
	})
	s.hub.SendToUser(peerID, "rtc.reject", "", map[string]any{
		"room_id":      roomID,
		"from_user_id": c.UserID,
		"from_name":    nick,
		"reason":       reason,
	})
}

func (s *Server) handleWSRTCSignal(c *hub.Client, pkt hub.Packet) {
	var req struct {
		RoomID   string          `json:"room_id"`
		ToUserID int64           `json:"to_user_id"`
		Data     json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil || req.ToUserID <= 0 || req.RoomID == "" {
		return
	}
	roomID, ok := canonicalVoiceRoomID(req.RoomID)
	if !ok || !s.canAccessVoiceRoom(roomID, c.UserID) || !s.canAccessVoiceRoom(roomID, req.ToUserID) {
		return
	}
	nick, _, _ := c.Meta()
	s.hub.SendToUser(req.ToUserID, pkt.Type, pkt.ID, map[string]any{
		"room_id":      roomID,
		"from_user_id": c.UserID,
		"from_name":    nick,
		"data":         req.Data,
	})
}

// Pure-Go Pion WebRTC SFU handlers (strictly authorized & canonicalized per room)
func (s *Server) handleWSSFUJoin(c *hub.Client, pkt hub.Packet) {
	if !c.AllowVoiceOp() {
		c.SendError(pkt.ID, "RATE_LIMITED", "语音房间操作过于频繁，请稍后再试")
		return
	}
	var req struct {
		RoomID string                    `json:"room_id"`
		Muted  bool                      `json:"muted"`
		Offer  webrtc.SessionDescription `json:"offer"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil || req.RoomID == "" {
		c.SendError(pkt.ID, "BAD_PAYLOAD", "SFU 加入参数无效")
		return
	}
	roomID, ok := canonicalVoiceRoomID(req.RoomID)
	if !ok || !s.canAccessVoiceRoom(roomID, c.UserID) {
		c.SendError(pkt.ID, "FORBIDDEN", "你无权加入该语音频道")
		return
	}
	nick, avatar, _ := c.Meta()
	ans, err := s.sfu.JoinWithSession(roomID, c.UserID, c.SessionHash, nick, avatar, req.Muted, req.Offer)
	if err != nil {
		msg := "语音频道接入失败，请稍后重试"
		if errors.Is(err, rtc.ErrRoomFull) || strings.Contains(err.Error(), "人数已达上限") {
			msg = "当前语音频道人数已满"
		}
		c.SendError(pkt.ID, "SFU_JOIN_FAILED", msg)
		return
	}
	// CRITICAL: Queue sfu.answer onto the FIFO WS send channel FIRST, then trigger SyncPeerTracks
	// so any server-initiated sfu.offer strictly arrives AFTER the client processes sfu.answer.
	c.Send("sfu.answer", pkt.ID, map[string]any{
		"room_id": roomID,
		"data":    ans,
	})
	s.sfu.SyncPeerTracks(roomID, c.UserID)
	s.notifyDMVoiceJoined(c, roomID, nick, avatar, len(s.sfu.RoomPeers(roomID)))
}

func (s *Server) handleWSSFUAnswer(c *hub.Client, pkt hub.Packet) {
	var req struct {
		RoomID string                    `json:"room_id"`
		Data   webrtc.SessionDescription `json:"data"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil || req.RoomID == "" {
		return
	}
	roomID, ok := canonicalVoiceRoomID(req.RoomID)
	if !ok || !s.canAccessVoiceRoom(roomID, c.UserID) {
		return
	}
	_ = s.sfu.HandleAnswer(roomID, c.UserID, req.Data)
}

func (s *Server) handleWSSFUICE(c *hub.Client, pkt hub.Packet) {
	var req struct {
		RoomID string          `json:"room_id"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil || req.RoomID == "" {
		return
	}
	roomID, ok := canonicalVoiceRoomID(req.RoomID)
	if !ok || !s.canAccessVoiceRoom(roomID, c.UserID) {
		return
	}
	_ = s.sfu.AddICECandidate(roomID, c.UserID, req.Data)
}

func (s *Server) handleWSSFULeave(c *hub.Client, pkt hub.Packet) {
	var req struct {
		RoomID string `json:"room_id"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil || req.RoomID == "" {
		return
	}
	roomID, ok := canonicalVoiceRoomID(req.RoomID)
	if !ok || !s.canAccessVoiceRoom(roomID, c.UserID) {
		return
	}
	s.sfu.Leave(roomID, c.UserID)
}

func (s *Server) handleWSSFUState(c *hub.Client, pkt hub.Packet) {
	var req struct {
		RoomID   string `json:"room_id"`
		Muted    *bool  `json:"muted"`
		Speaking *bool  `json:"speaking"`
	}
	if err := json.Unmarshal(pkt.Payload, &req); err != nil || req.RoomID == "" {
		return
	}
	roomID, ok := canonicalVoiceRoomID(req.RoomID)
	if !ok || !s.canAccessVoiceRoom(roomID, c.UserID) {
		return
	}
	s.sfu.UpdateState(roomID, c.UserID, req.Muted, req.Speaking)
}
