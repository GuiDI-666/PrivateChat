package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"privatechat/internal/auth"
	"privatechat/internal/bot"
	"privatechat/internal/store"
)

var validBotPermissions = map[string]bool{
	// 消息与互动
	"send_msg":          true,
	"upload_temp_media": true,
	"read_messages":     true,
	// 群治理核心
	"read_members":         true,
	"mute":                 true,
	"kick":                 true,
	"manage_members":       true,
	"recall_msg":           true,
	"manage_requests":      true,
	"manage_group":         true,
	"manage_announcements": true,
	"manage_files":         true,
	// 群活动与积分运营
	"manage_activities": true,
	"manage_points":     true,
	// 大模型对话能力（仅群主可授予）
	"use_llm": true,
}

const maxBotsPerGroup = 20

func generateBotToken() (string, error) {
	tok, err := auth.GenerateToken(24)
	if err != nil {
		return "", err
	}
	return "pcbot_" + tok, nil
}

func generateBotSecret() (string, error) {
	sec, err := auth.GenerateToken(20)
	if err != nil {
		return "", err
	}
	return "whsec_" + sec, nil
}

func isValidBotKVKey(key string) bool {
	if !botKVKeyRe.MatchString(key) {
		return false
	}
	if strings.HasPrefix(key, "/") || strings.HasSuffix(key, "/") || strings.Contains(key, "//") || strings.Contains(key, "..") {
		return false
	}
	return true
}

func (s *Server) buildDiagnosticTestCard(cur *store.GroupBot, gid int64, footer string) *bot.Card {
	g, _ := s.store.GetGroupByID(gid)
	gName := "本群"
	memberCnt := 0
	if g != nil {
		gName = g.Name
		memberCnt = g.MemberCount
	}
	actionPrefix := "test:"
	if cur.IsBuiltin {
		actionPrefix = "demo:"
	}
	return &bot.Card{
		Title:     fmt.Sprintf("%s · 互动卡片协议诊断样例", cur.Name),
		Subtitle:  "验证通用组件渲染、群成员选择、表单回传、管理员门禁与原地更新",
		Theme:     "brand",
		HeaderTag: "协议测试",
		Badges: []bot.CardBadge{
			{Text: "Card Protocol v1", Tone: "brand"},
			{Text: fmt.Sprintf("群成员 %d 人", memberCnt), Tone: "info"},
		},
		Markdown: fmt.Sprintf("此卡片用于调试 **%s** 的互动接口协议，点击回调按钮将触发 `card.action` 并将表单数据回传至机器人后端。", cur.Name),
		Progress: &bot.CardProgress{
			Label:       "协议连通性进度示例",
			Value:       1,
			Max:         3,
			Tone:        "brand",
			ShowPercent: true,
		},
		Fields: []bot.CardField{
			{Label: "目标群聊", Value: gName, Short: true},
			{Label: "触发模式", Value: cur.TriggerMode, Short: true},
		},
		Inputs: []bot.CardInput{
			{Name: "target_uid", Label: "示例：选择目标群成员（member_select）", Placeholder: "选择群成员（可选）", Type: "member_select"},
			{Name: "remark", Label: "示例：文本输入（text）", Placeholder: "输入任意调试参数后点击下方按钮…", Type: "text", MaxLength: 80},
		},
		Actions: []bot.CardAction{
			{ID: actionPrefix + "ping", Label: "触发回调测试", Style: "primary", Type: "callback", Value: "ping"},
			{ID: actionPrefix + "resolve", Label: "管理员结单锁定", Style: "success", Type: "callback", Value: "resolve", RoleLimit: "admin", Confirm: "确认将该测试卡片标记为已结单并锁定交互按钮？"},
		},
		Footer: footer,
	}
}

var validBotEvents = map[string]bool{
	"group.message":        true,
	"card.action":          true,
	"member.joined":        true,
	"member.left":          true,
	"join_request.created": true,
	"message.recalled":     true,
	"file.uploaded":        true,
	"announcement.updated": true,
	"points.updated":       true,
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func sanitizeBotPermissions(perms []string) ([]string, bool) {
	seen := make(map[string]struct{}, len(perms))
	out := make([]string, 0, len(perms))
	for _, p := range perms {
		p = strings.TrimSpace(p)
		if !validBotPermissions[p] {
			return nil, false
		}
		if _, dup := seen[p]; !dup {
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	return out, true
}

func sanitizeBotEvents(events []string) ([]string, bool) {
	seen := make(map[string]struct{}, len(events))
	out := make([]string, 0, len(events))
	for _, ev := range events {
		ev = strings.TrimSpace(ev)
		if !validBotEvents[ev] {
			return nil, false
		}
		if _, dup := seen[ev]; !dup {
			seen[ev] = struct{}{}
			out = append(out, ev)
		}
	}
	return out, true
}

func (s *Server) botWSConnCount(botID int64) int {
	s.botConnsMu.RLock()
	n := len(s.botConns[botID])
	s.botConnsMu.RUnlock()
	return n
}

func (s *Server) handleListGroupBots(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}
	list, err := s.store.ListGroupBots(gid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取机器人失败")
		return
	}
	for i := range list {
		list[i].WSOnline = s.botWSConnCount(list[i].ID)
		if !isAdminRole(me.Role) {
			list[i].Secret = ""
			list[i].WebhookURL = ""
		}
	}
	if list == nil {
		list = []store.GroupBot{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"bots": list})
}

func (s *Server) handleCreateGroupBot(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可添加机器人")
		return
	}
	if existingBots, err := s.store.ListGroupBots(gid); err == nil && len(existingBots) >= maxBotsPerGroup {
		writeError(w, http.StatusBadRequest, "BOT_LIMIT_REACHED", fmt.Sprintf("单个群最多可配置 %d 个机器人", maxBotsPerGroup))
		return
	}
	var req struct {
		Name            string           `json:"name"`
		Description     string           `json:"description"`
		AvatarURL       string           `json:"avatar_url"`
		WebhookURL      string           `json:"webhook_url"`
		TriggerMode     string           `json:"trigger_mode"`
		Permissions     []string         `json:"permissions"`
		Events          []string         `json:"events"`
		Commands        []bot.CommandDef `json:"commands"`
		RateLimitPerMin int              `json:"rate_limit_per_min"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "EMPTY_NAME", "请输入机器人名称")
		return
	}
	if runes := []rune(name); len(runes) > 32 {
		name = string(runes[:32])
	}
	desc := strings.TrimSpace(req.Description)
	if runes := []rune(desc); len(runes) > 200 {
		desc = string(runes[:200])
	}
	avatarURL := ""
	if strings.TrimSpace(req.AvatarURL) != "" {
		av, ok := s.validateOwnedAvatarURL(req.AvatarURL, "bot_avatar", gid)
		if !ok {
			writeError(w, http.StatusBadRequest, "INVALID_AVATAR", "机器人头像地址无效或不属于本群")
			return
		}
		avatarURL = av
	}
	if req.TriggerMode != "" && req.TriggerMode != "mention_or_slash" && req.TriggerMode != "slash_only" && req.TriggerMode != "all" {
		writeError(w, http.StatusBadRequest, "INVALID_TRIGGER_MODE", "触发模式无效")
		return
	}
	allowHosts := s.cfgSnapshot().WebhookAllowHosts
	hookURL := strings.TrimSpace(req.WebhookURL)
	if hookURL != "" && !bot.IsSafeWebhookURLWithPolicy(hookURL, allowHosts) {
		writeError(w, http.StatusBadRequest, "INVALID_WEBHOOK", "Webhook URL 不合法或命中受限内网地址（如需本机/内网回调，请在服务端 config.yaml 配置 webhook_allow_hosts）")
		return
	}
	if len(req.Permissions) == 0 {
		req.Permissions = []string{"send_msg", "read_members"}
	}
	cleanPerms, ok := sanitizeBotPermissions(req.Permissions)
	if !ok {
		writeError(w, http.StatusBadRequest, "INVALID_PERMISSIONS", "包含不支持的机器人权限项")
		return
	}
	if me.Role != "owner" && containsString(cleanPerms, "use_llm") {
		writeError(w, http.StatusForbidden, "OWNER_ONLY", "仅群主可为机器人授予大模型接口调用权限（use_llm）")
		return
	}
	if len(req.Events) == 0 {
		req.Events = []string{"group.message", "card.action"}
	}
	cleanEvents, ok := sanitizeBotEvents(req.Events)
	if !ok {
		writeError(w, http.StatusBadRequest, "INVALID_EVENTS", "包含不支持的订阅事件类型")
		return
	}
	cleanCmds, cmdErr := bot.SanitizeCommands(req.Commands)
	if cmdErr != nil {
		writeError(w, http.StatusBadRequest, "INVALID_COMMANDS", cmdErr.Error())
		return
	}
	rateLimit := req.RateLimitPerMin
	if rateLimit == 0 {
		rateLimit = 20
	}
	if rateLimit < 1 || rateLimit > 120 {
		writeError(w, http.StatusBadRequest, "INVALID_RATE_LIMIT", "每分钟限流阈值须在 1–120 之间")
		return
	}

	permsJSON, _ := json.Marshal(cleanPerms)
	eventsJSON, _ := json.Marshal(cleanEvents)
	cmdsJSON, _ := json.Marshal(cleanCmds)

	rawTok, tokErr := generateBotToken()
	secret, secErr := generateBotSecret()
	if tokErr != nil || secErr != nil {
		writeError(w, http.StatusInternalServerError, "TOKEN_ERROR", "生成机器人凭证失败")
		return
	}
	b, err := s.store.CreateGroupBotEx(
		gid, name, desc, avatarURL, auth.HashToken(rawTok), secret,
		hookURL, req.TriggerMode, string(permsJSON), string(cmdsJSON), string(eventsJSON),
		rateLimit, false, u.ID,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "创建机器人失败")
		return
	}
	s.store.AddAuditLog(&gid, u.ID, "create_bot", &b.ID, fmt.Sprintf(`{"name":%q}`, b.Name))
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "bots_updated", "group_id": gid})
	writeJSON(w, http.StatusCreated, map[string]any{
		"bot":    b,
		"token":  rawTok,
		"secret": secret,
	})
}

func (s *Server) handleUpdateGroupBot(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "权限不足")
		return
	}
	cur, err := s.store.GetGroupBotByID(bid)
	if err != nil || cur.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "机器人不存在")
		return
	}
	var req struct {
		Name            *string          `json:"name"`
		Description     *string          `json:"description"`
		AvatarURL       *string          `json:"avatar_url"`
		WebhookURL      *string          `json:"webhook_url"`
		TriggerMode     *string          `json:"trigger_mode"`
		Permissions     []string         `json:"permissions"`
		Events          []string         `json:"events"`
		Commands        []bot.CommandDef `json:"commands"`
		Enabled         *bool            `json:"enabled"`
		RateLimitPerMin *int             `json:"rate_limit_per_min"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	patch := store.GroupBotPatch{
		Enabled: req.Enabled,
	}
	if req.Name != nil {
		v := strings.TrimSpace(*req.Name)
		if v == "" {
			writeError(w, http.StatusBadRequest, "EMPTY_NAME", "机器人名称不能为空")
			return
		}
		if runes := []rune(v); len(runes) > 32 {
			v = string(runes[:32])
		}
		patch.Name = &v
	}
	if req.Description != nil {
		v := strings.TrimSpace(*req.Description)
		if runes := []rune(v); len(runes) > 200 {
			v = string(runes[:200])
		}
		patch.Description = &v
	}
	if req.AvatarURL != nil {
		av, ok := s.validateOwnedAvatarURL(*req.AvatarURL, "bot_avatar", gid)
		if !ok {
			writeError(w, http.StatusBadRequest, "INVALID_AVATAR", "机器人头像地址无效或不属于本群")
			return
		}
		patch.AvatarURL = &av
	}
	if req.TriggerMode != nil {
		if *req.TriggerMode != "mention_or_slash" && *req.TriggerMode != "slash_only" && *req.TriggerMode != "all" {
			writeError(w, http.StatusBadRequest, "INVALID_TRIGGER_MODE", "触发模式无效")
			return
		}
		patch.TriggerMode = req.TriggerMode
	}
	if req.WebhookURL != nil {
		trimmed := strings.TrimSpace(*req.WebhookURL)
		if trimmed != "" && !bot.IsSafeWebhookURLWithPolicy(trimmed, s.cfgSnapshot().WebhookAllowHosts) {
			writeError(w, http.StatusBadRequest, "INVALID_WEBHOOK", "Webhook URL 不合法或命中受限地址")
			return
		}
		patch.WebhookURL = &trimmed
	}
	if req.RateLimitPerMin != nil {
		if *req.RateLimitPerMin < 1 || *req.RateLimitPerMin > 120 {
			writeError(w, http.StatusBadRequest, "INVALID_RATE_LIMIT", "每分钟限流阈值须在 1–120 之间")
			return
		}
		patch.RateLimitPerMin = req.RateLimitPerMin
	}
	if req.Permissions != nil {
		cleanPerms, ok := sanitizeBotPermissions(req.Permissions)
		if !ok {
			writeError(w, http.StatusBadRequest, "INVALID_PERMISSIONS", "包含不支持的机器人权限项")
			return
		}
		if me.Role != "owner" && containsString(cleanPerms, "use_llm") && !botHasPerm(cur, "use_llm") {
			writeError(w, http.StatusForbidden, "OWNER_ONLY", "仅群主可为机器人授予大模型接口调用权限（use_llm）")
			return
		}
		pb, _ := json.Marshal(cleanPerms)
		ps := string(pb)
		patch.PermissionsJSON = &ps
	}
	if req.Events != nil {
		cleanEv, ok := sanitizeBotEvents(req.Events)
		if !ok {
			writeError(w, http.StatusBadRequest, "INVALID_EVENTS", "包含不支持的订阅事件类型")
			return
		}
		eb, _ := json.Marshal(cleanEv)
		es := string(eb)
		patch.EventsJSON = &es
	}
	if req.Commands != nil {
		cleanCmds, cmdErr := bot.SanitizeCommands(req.Commands)
		if cmdErr != nil {
			writeError(w, http.StatusBadRequest, "INVALID_COMMANDS", cmdErr.Error())
			return
		}
		cb, _ := json.Marshal(cleanCmds)
		cs := string(cb)
		patch.CommandsJSON = &cs
	}

	prevAvatar := cur.AvatarURL
	updated, err := s.store.UpdateGroupBotPatch(bid, patch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "更新失败")
		return
	}
	if patch.AvatarURL != nil && prevAvatar != "" && prevAvatar != *patch.AvatarURL {
		s.safeDeleteOwnedAvatarFile(prevAvatar, "bot_avatar", gid)
	}
	if (req.Enabled != nil && !*req.Enabled) || req.Permissions != nil {
		s.closeBotConns(bid)
	}
	if req.Enabled != nil && !*req.Enabled {
		_ = s.store.RevokeBotConsoleSessionsForBot(bid)
	}
	updated.WSOnline = s.botWSConnCount(bid)
	s.store.AddAuditLog(&gid, u.ID, "update_bot", &bid, "{}")
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "bots_updated", "group_id": gid})
	writeJSON(w, http.StatusOK, map[string]any{"bot": updated})
}

func (s *Server) handleRotateBotToken(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "权限不足")
		return
	}
	cur, err := s.store.GetGroupBotByID(bid)
	if err != nil || cur.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "机器人不存在")
		return
	}
	if me.Role != "owner" {
		if _, llmErr := s.store.GetBotLLMConfigByBotID(bid); llmErr == nil {
			writeError(w, http.StatusForbidden, "OWNER_ONLY", "大模型机器人凭证仅限群主重置")
			return
		}
	}
	rawTok, tokErr := generateBotToken()
	if tokErr != nil {
		writeError(w, http.StatusInternalServerError, "TOKEN_ERROR", "生成机器人凭证失败")
		return
	}
	h := auth.HashToken(rawTok)
	_, err = s.store.UpdateGroupBotPatch(bid, store.GroupBotPatch{NewTokenHash: &h})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "重置 Token 失败")
		return
	}
	s.closeBotConns(bid)
	_ = s.store.RevokeBotConsoleSessionsForBot(bid)
	s.store.AddAuditLog(&gid, u.ID, "rotate_bot_token", &bid, "{}")
	writeJSON(w, http.StatusOK, map[string]any{"token": rawTok})
}

func (s *Server) handleRotateBotSecret(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "权限不足")
		return
	}
	cur, err := s.store.GetGroupBotByID(bid)
	if err != nil || cur.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "机器人不存在")
		return
	}
	secret, secErr := generateBotSecret()
	if secErr != nil {
		writeError(w, http.StatusInternalServerError, "TOKEN_ERROR", "生成签名密钥失败")
		return
	}
	_, err = s.store.UpdateGroupBotPatch(bid, store.GroupBotPatch{NewSecret: &secret})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "重置签名密钥失败")
		return
	}
	s.store.AddAuditLog(&gid, u.ID, "rotate_bot_secret", &bid, "{}")
	writeJSON(w, http.StatusOK, map[string]any{"secret": secret})
}

func (s *Server) handleTestBotWebhook(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "权限不足")
		return
	}
	cur, err := s.store.GetGroupBotByID(bid)
	if err != nil || cur.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "机器人不存在")
		return
	}
	if strings.TrimSpace(cur.WebhookURL) == "" {
		writeError(w, http.StatusBadRequest, "NO_WEBHOOK", "该机器人未配置 Webhook URL")
		return
	}
	if !s.cfgSnapshot().AllowExternalHook {
		writeError(w, http.StatusForbidden, "WEBHOOK_DISABLED", "服务端已关闭外部 Webhook 回调")
		return
	}
	payload := map[string]any{
		"event":    "bot.ping",
		"group_id": gid,
		"bot_id":   bid,
		"bot_name": cur.Name,
		"ts":       time.Now().Unix(),
		"message":  "PrivateChat Webhook 连通性测试事件",
	}
	res, _ := s.bots.DispatchWebhookSync(r.Context(), bid, "bot.ping", cur.WebhookURL, cur.Secret, payload)
	writeJSON(w, http.StatusOK, map[string]any{
		"delivery": map[string]any{
			"delivery_id": res.DeliveryID,
			"event":       res.Event,
			"status_code": res.StatusCode,
			"latency_ms":  res.LatencyMs,
			"success":     res.Success,
			"error_msg":   res.ErrorMsg,
		},
	})
}

func (s *Server) handleListBotDeliveries(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "权限不足")
		return
	}
	cur, err := s.store.GetGroupBotByID(bid)
	if err != nil || cur.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "机器人不存在")
		return
	}
	logs, err := s.store.ListBotDeliveries(bid, 30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取派发日志失败")
		return
	}
	if logs == nil {
		logs = []store.BotDeliveryLog{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"deliveries": logs})
}

// handleSendBotTestCard sends an interactive group-governance demo card so admins can test
// interactive card rendering, inputs, role-gated buttons, and live card updates immediately.
func (s *Server) handleSendBotTestCard(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可发送测试卡片")
		return
	}
	cur, err := s.store.GetGroupBotByID(bid)
	if err != nil || cur.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "机器人不存在")
		return
	}
	rawCard := s.buildDiagnosticTestCard(cur, gid, "如需可视化搭建与调试自定义卡片，请打开 Web 机器人开放平台 /bot-console")
	card, cErr := bot.SanitizeCard(rawCard, cur.ID, 0, "")
	if cErr != nil {
		writeError(w, http.StatusBadRequest, "INVALID_CARD", cErr.Error())
		return
	}
	metaBytes, _ := json.Marshal(map[string]any{"card": card})
	msg := s.sendSystemOrBotMessage(gid, &cur.ID, cur.Name, "card", card.Title, string(metaBytes))
	if msg == nil {
		writeError(w, http.StatusInternalServerError, "SEND_FAILED", "发送卡片失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": msg, "card": card})
}

func (s *Server) handleDeleteGroupBot(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "权限不足")
		return
	}
	cur, err := s.store.GetGroupBotByID(bid)
	if err != nil || cur.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "机器人不存在")
		return
	}
	if cur.IsBuiltin {
		writeError(w, http.StatusBadRequest, "CANNOT_DELETE_BUILTIN", "内置群小助手不能删除，可通过开关停用")
		return
	}
	if me.Role != "owner" {
		if _, llmErr := s.store.GetBotLLMConfigByBotID(bid); llmErr == nil {
			writeError(w, http.StatusForbidden, "OWNER_ONLY", "大模型机器人仅限群主在群设置中删除")
			return
		}
	}
	if err := s.store.DeleteGroupBot(bid); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "删除失败")
		return
	}
	if cur.AvatarURL != "" {
		s.safeDeleteOwnedAvatarFile(cur.AvatarURL, "bot_avatar", gid)
	}
	s.closeBotConns(bid)
	_ = s.store.RevokeBotConsoleSessionsForBot(bid)
	s.store.AddAuditLog(&gid, u.ID, "delete_bot", &bid, fmt.Sprintf(`{"name":%q}`, cur.Name))
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "bots_updated", "group_id": gid})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleCardAction processes a user click/form submit on an interactive Bot Card message.
func (s *Server) handleCardAction(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	mid, err2 := strconv.ParseInt(r.PathValue("mid"), 10, 64)
	if err != nil || err2 != nil || gid <= 0 || mid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}
	if !s.cardActionLimiter.Allow(strconv.FormatInt(u.ID, 10), 30) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "操作过于频繁，请稍后再试")
		return
	}

	var req struct {
		ActionID string            `json:"action_id"`
		Inputs   map[string]string `json:"inputs"`
	}
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.ActionID) == "" {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "缺少 action_id")
		return
	}
	msg, err := s.store.GetMessageByID(mid)
	if err != nil || msg.TargetType != "group" || msg.TargetID != gid || msg.Kind != "card" || msg.Recalled {
		writeError(w, http.StatusNotFound, "CARD_NOT_FOUND", "互动卡片不存在、已撤回或已过期")
		return
	}
	var wrapper struct {
		Card *bot.Card `json:"card"`
	}
	if err := json.Unmarshal([]byte(msg.MetaJSON), &wrapper); err != nil || wrapper.Card == nil {
		writeError(w, http.StatusBadRequest, "INVALID_CARD", "卡片数据损坏")
		return
	}
	card := wrapper.Card
	if card.Disabled {
		writeError(w, http.StatusConflict, "CARD_DISABLED", "该互动卡片已结束交互")
		return
	}

	var matched *bot.CardAction
	for i := range card.Actions {
		if card.Actions[i].ID == req.ActionID {
			matched = &card.Actions[i]
			break
		}
	}
	if matched == nil {
		writeError(w, http.StatusNotFound, "ACTION_NOT_FOUND", "未找到对应的卡片按钮")
		return
	}
	if matched.Type != "callback" {
		writeError(w, http.StatusBadRequest, "INVALID_ACTION_TYPE", "该按钮不是回调型互动按钮")
		return
	}
	if matched.Disabled {
		writeError(w, http.StatusConflict, "ACTION_DISABLED", "该按钮已禁用")
		return
	}
	if matched.RoleLimit == "admin" && !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "该按钮仅限群主或管理员操作")
		return
	}

	cleanInputs, inpErr := bot.ValidateCardInputs(card, req.Inputs)
	if inpErr != nil {
		writeError(w, http.StatusBadRequest, "INVALID_INPUT", inpErr.Error())
		return
	}
	// Verify every member_select input actually belongs to this group (prevents cross-group IDOR)
	for _, inp := range card.Inputs {
		if inp.Type == "member_select" {
			if rawUID := cleanInputs[inp.Name]; rawUID != "" {
				uid, _ := strconv.ParseInt(rawUID, 10, 64)
				if _, mErr := s.store.GetGroupMember(gid, uid); mErr != nil {
					writeError(w, http.StatusBadRequest, "INVALID_MEMBER", "所选目标成员不在当前群聊中")
					return
				}
			}
		}
	}

	// Built-in demo interactive card: update in-place directly for immediate protocol diagnostic check
	if strings.HasPrefix(matched.ID, "demo:") {
		next := *card
		note := cleanInputs["remark"]
		targetSummary := ""
		if rawUID := cleanInputs["target_uid"]; rawUID != "" {
			if uid, err := strconv.ParseInt(rawUID, 10, 64); err == nil {
				if tu, uErr := s.store.GetUserByID(uid); uErr == nil {
					targetSummary = " · 选中成员：" + tu.Nickname
				}
			}
		}
		displayActor := me.CardName
		if displayActor == "" {
			displayActor = u.Nickname
		}
		toastMsg := "协议回调校验通过"
		if matched.ID == "demo:resolve" {
			next.Disabled = true
			next.Theme = "success"
			if next.Progress != nil {
				p := *next.Progress
				p.Value = p.Max
				p.Tone = "success"
				next.Progress = &p
			}
			next.StatusText = fmt.Sprintf("已由管理员 %s 结单锁定%s%s", displayActor, targetSummary, formatOptionalNote(note))
			toastMsg = "已结单并锁定卡片"
		} else {
			if next.Progress != nil {
				p := *next.Progress
				if p.Value < p.Max {
					p.Value++
				}
				next.Progress = &p
			}
			next.StatusText = fmt.Sprintf("%s 触发了回调「%s」%s%s（%s）", displayActor, matched.Label, targetSummary, formatOptionalNote(note), time.Now().Format("15:04:05"))
		}
		updatedCard, _ := bot.SanitizeCard(&next, card.BotID, card.Version, card.ID)
		metaBytes, _ := json.Marshal(map[string]any{"card": updatedCard})
		_ = s.store.UpdateMessageBodyMeta(msg.ID, updatedCard.Title, string(metaBytes))
		s.notifyGroupMembers(gid, "card.updated", map[string]any{
			"message_id": msg.ID,
			"group_id":   gid,
			"card":       updatedCard,
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"toast": toastMsg,
			"card":  updatedCard,
		})
		return
	}

	// External Bot card callback
	botID := card.BotID
	if botID == 0 && msg.BotID != nil {
		botID = *msg.BotID
	}
	if botID <= 0 {
		writeError(w, http.StatusBadRequest, "NO_BOT", "该卡片未绑定机器人")
		return
	}
	b, err := s.store.GetGroupBotByID(botID)
	if err != nil || b.GroupID != gid || !b.Enabled {
		writeError(w, http.StatusGone, "BOT_UNAVAILABLE", "关联的机器人已停用或已删除")
		return
	}

	actorName := me.CardName
	if actorName == "" {
		actorName = u.Nickname
	}
	ev := map[string]any{
		"event":        "card.action",
		"group_id":     gid,
		"bot_id":       b.ID,
		"message_id":   msg.ID,
		"card_id":      card.ID,
		"action_id":    matched.ID,
		"action_label": matched.Label,
		"action_value": matched.Value,
		"inputs":       cleanInputs,
		"user": map[string]any{
			"id":        u.ID,
			"nickname":  u.Nickname,
			"card_name": me.CardName,
			"role":      me.Role,
			"title":     me.Title,
		},
		"actor_name": actorName,
		"ts":         time.Now().Unix(),
	}

	// Always push real-time event to connected bot WebSockets
	if botSubscribesEvent(b, "card.action") {
		s.pushBotWSEvent(b.ID, ev)
	}

	var passwordKeys []string
	for _, inp := range card.Inputs {
		if inp.Type == "password" {
			passwordKeys = append(passwordKeys, inp.Name)
		}
	}

	toast := "已通知机器人处理"
	var updatedCard *bot.Card
	var privateModal *bot.PrivateModal
	if s.cfgSnapshot().AllowExternalHook && b.WebhookURL != "" && botSubscribesEvent(b, "card.action") {
		res, respBody := s.bots.DispatchWebhookSync(r.Context(), b.ID, "card.action", b.WebhookURL, b.Secret, ev, passwordKeys...)
		if res.Success && len(respBody) > 0 {
			var actionReply bot.WebhookActionReply
			if json.Unmarshal(respBody, &actionReply) == nil {
				if strings.TrimSpace(actionReply.Toast) != "" {
					toast = clampRunesText(actionReply.Toast, 120)
				}
				if pm := bot.SanitizePrivateModal(actionReply.PrivateModal); pm != nil {
					privateModal = pm
					if strings.TrimSpace(actionReply.Toast) == "" {
						toast = pm.Title
					}
				}
				if actionReply.Card != nil {
					if san, sErr := s.sanitizeBotCardForGroup(actionReply.Card, b.ID, gid, card.Version, card.ID); sErr == nil {
						metaBytes, _ := json.Marshal(map[string]any{"card": san})
						if s.store.UpdateMessageBodyMeta(msg.ID, san.Title, string(metaBytes)) == nil {
							updatedCard = san
							s.notifyGroupMembers(gid, "card.updated", map[string]any{
								"message_id": msg.ID,
								"group_id":   gid,
								"card":       san,
							})
						}
					}
				}
				if strings.TrimSpace(actionReply.Reply) != "" && botHasPerm(b, "send_msg") {
					replyText := clampRunesText(actionReply.Reply, 4000)
					s.sendSystemOrBotMessage(gid, &b.ID, b.Name, "text", replyText, "{}")
				}
			}
		} else if !res.Success && s.botWSConnCount(b.ID) == 0 {
			toast = "机器人回调暂未响应，请稍后重试"
		}
	} else if s.botWSConnCount(b.ID) == 0 && strings.TrimSpace(b.WebhookURL) == "" {
		toast = "该机器人当前离线且未配置 Webhook"
	}

	resp := map[string]any{
		"ok":    true,
		"toast": toast,
	}
	if updatedCard != nil {
		resp["card"] = updatedCard
	}
	if privateModal != nil {
		resp["private_modal"] = privateModal
	}
	writeJSON(w, http.StatusOK, resp)
}

func formatOptionalNote(note string) string {
	note = strings.TrimSpace(note)
	if note == "" {
		return ""
	}
	return "（" + note + "）"
}

func clampRunesText(s string, max int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > max {
		return string(r[:max])
	}
	return s
}

func (s *Server) handleVotePoll(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	pollID := r.PathValue("pollId")
	var req struct {
		OptionIndex int   `json:"option_index"`
		MessageID   int64 `json:"message_id"`
		GroupID     int64 `json:"group_id"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "参数无效")
		return
	}
	if _, err := s.requireGroupRole(req.GroupID, u.ID); err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}
	poll, err := s.bots.VotePoll(pollID, req.GroupID, req.OptionIndex, u.ID)
	if errors.Is(err, bot.ErrPollWrongGrp) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "投票不属于目标群聊")
		return
	}
	if errors.Is(err, bot.ErrInvalidOption) {
		writeError(w, http.StatusBadRequest, "INVALID_OPTION", "投票选项无效")
		return
	}
	if err != nil {
		writeError(w, http.StatusNotFound, "POLL_EXPIRED", "投票已过期或不存在")
		return
	}
	if req.MessageID > 0 {
		if targetMsg, err := s.store.GetMessageByID(req.MessageID); err == nil &&
			targetMsg.TargetType == "group" && targetMsg.TargetID == poll.GroupID && targetMsg.Kind == "poll" {
			metaBytes, _ := json.Marshal(map[string]any{"poll": poll})
			_ = s.store.UpdateMessageBodyMeta(req.MessageID, poll.Question, string(metaBytes))
		}
	}
	s.notifyGroupMembers(poll.GroupID, "poll.updated", map[string]any{
		"message_id": req.MessageID,
		"poll":       poll,
	})
	writeJSON(w, http.StatusOK, map[string]any{"poll": poll})
}
