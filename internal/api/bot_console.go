package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"privatechat/internal/auth"
	"privatechat/internal/bot"
	"privatechat/internal/config"
	"privatechat/internal/store"
)

const botConsoleCtxKey ctxKey = "bot_console_session"
const botConsoleSessionTTL = 24 * time.Hour

func currentBotConsoleSession(r *http.Request) *store.BotConsoleSession {
	s, _ := r.Context().Value(botConsoleCtxKey).(*store.BotConsoleSession)
	return s
}

func randomSecretHex(prefix string, numBytes int) string {
	tok, err := auth.GenerateToken(numBytes)
	if err != nil {
		return auth.RandomID(prefix)
	}
	return prefix + tok
}

// initBotConsoleServerKey loads or generates the server-wide Bot Console master key without printing plaintext to logs.
func (s *Server) initBotConsoleServerKey() {
	cfg := s.cfgSnapshot()
	if raw := strings.TrimSpace(cfg.BotConsoleKey); raw != "" {
		s.botConsoleKeyHash = auth.HashToken(raw)
		return
	}
	if strings.TrimSpace(cfg.DataDir) == "" {
		return
	}
	keyPath := cfg.BotConsoleKeyPath()
	if b, err := os.ReadFile(keyPath); err == nil {
		if existing := strings.TrimSpace(string(b)); len(existing) >= 16 {
			s.botConsoleKeyHash = auth.HashToken(existing)
			return
		}
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o755); err != nil {
		return
	}
	generated := randomSecretHex("pcck_srv_", 24)
	if err := os.WriteFile(keyPath, []byte(generated+"\n"), 0o600); err != nil {
		log.Printf("[bot-console] failed to persist server key: %v", err)
		return
	}
	s.botConsoleKeyHash = auth.HashToken(generated)
	log.Printf("[bot-console] initialized server management key at %s", keyPath)
}

func (s *Server) verifyActiveConsoleSession(sess *store.BotConsoleSession) error {
	if sess == nil {
		return errors.New("unauthorized")
	}
	if sess.Scope == "bot" {
		b, err := s.store.GetGroupBotByID(sess.BotID)
		if err != nil || b.IsBuiltin || !b.Enabled || b.GroupID != sess.GroupID {
			_ = s.store.DeleteBotConsoleSessionByTokenHash(sess.TokenHash)
			return errors.New("bot unavailable")
		}
	} else if sess.Scope == "admin" {
		u, err := s.store.GetUserByID(sess.UserID)
		if err != nil || u.IsBanned {
			_ = s.store.DeleteBotConsoleSessionByTokenHash(sess.TokenHash)
			return errors.New("user unavailable")
		}
	}
	return nil
}

func (s *Server) requireBotConsoleAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.cfgSnapshot().EnableBotConsole {
			writeError(w, http.StatusForbidden, "CONSOLE_DISABLED", "机器人管理后台未启用")
			return
		}
		tok := extractToken(r)
		if tok == "" {
			writeError(w, http.StatusUnauthorized, "CONSOLE_UNAUTHORIZED", "请先使用密钥登录机器人管理后台")
			return
		}
		sess, err := s.store.GetBotConsoleSessionByTokenHash(auth.HashToken(tok))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "CONSOLE_UNAUTHORIZED", "控制台密钥会话已失效，请重新输入密钥登录")
			return
		}
		if err := s.verifyActiveConsoleSession(sess); err != nil {
			if sess.Scope == "bot" {
				writeError(w, http.StatusUnauthorized, "BOT_UNAVAILABLE", "关联的机器人已停用或已删除")
			} else {
				writeError(w, http.StatusUnauthorized, "CONSOLE_UNAUTHORIZED", "关联账号不可用，请重新登录")
			}
			return
		}
		ctx := context.WithValue(r.Context(), botConsoleCtxKey, sess)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) enforceConsoleBotRateLimit(w http.ResponseWriter, sess *store.BotConsoleSession, b *store.GroupBot) bool {
	if sess == nil || sess.Scope != "bot" {
		return true
	}
	if b == nil {
		var err error
		b, err = s.store.GetGroupBotByID(sess.BotID)
		if err != nil || b == nil {
			writeError(w, http.StatusUnauthorized, "BOT_UNAVAILABLE", "关联的机器人不可用")
			return false
		}
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出每分钟限流阈值")
		return false
	}
	return true
}

func (s *Server) consoleActorID(sess *store.BotConsoleSession, fallbackBot *store.GroupBot) int64 {
	if sess.UserID > 0 {
		return sess.UserID
	}
	if fallbackBot != nil && fallbackBot.CreatedBy > 0 {
		return fallbackBot.CreatedBy
	}
	return s.store.EnsureServerOwnerID()
}

func (s *Server) authorizeConsoleGroup(sess *store.BotConsoleSession, gid int64, requireAdminWrite bool) error {
	switch sess.Scope {
	case "server":
		if _, err := s.store.GetGroupByID(gid); err != nil {
			return store.ErrNotFound
		}
		return nil
	case "admin":
		me, err := s.requireGroupRole(gid, sess.UserID)
		if err != nil || !isAdminRole(me.Role) {
			return errors.New("forbidden")
		}
		return nil
	case "bot":
		if requireAdminWrite || sess.GroupID != gid {
			return errors.New("forbidden")
		}
		return nil
	default:
		return errors.New("forbidden")
	}
}

func (s *Server) authorizeConsoleBot(sess *store.BotConsoleSession, gid, bid int64, requireAdminWrite bool) (*store.GroupBot, error) {
	if err := s.authorizeConsoleGroup(sess, gid, requireAdminWrite); err != nil {
		return nil, err
	}
	if sess.Scope == "bot" && sess.BotID != bid {
		return nil, errors.New("forbidden")
	}
	cur, err := s.store.GetGroupBotByID(bid)
	if err != nil || cur.GroupID != gid {
		return nil, store.ErrNotFound
	}
	return cur, nil
}

/* ---------------- Public Info & Pure Key-Only Authentication ---------------- */

func (s *Server) handleBotConsoleInfo(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfgSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"server_name":        cfg.ServerName,
		"version":            config.AppVersion,
		"enable_bot_console": cfg.EnableBotConsole,
	})
}

func (s *Server) handleBotConsoleAuth(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfgSnapshot()
	if !cfg.EnableBotConsole {
		writeError(w, http.StatusForbidden, "CONSOLE_DISABLED", "机器人管理后台未启用")
		return
	}
	ip := clientIP(r)
	failKey := "bc_ip:" + ip
	if s.loginFails.IsExceeded(failKey, 10) {
		writeError(w, http.StatusTooManyRequests, "LOCKED", "密钥校验失败次数过多，请 5 分钟后再试")
		return
	}
	if !s.authLimiter.Allow(ip, 30) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后再试")
		return
	}

	var req struct {
		Key string `json:"key"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请提交合法的 JSON 参数")
		return
	}
	rawKey := strings.TrimSpace(req.Key)
	if len(rawKey) < 12 || len(rawKey) > 256 {
		s.loginFails.Record(failKey)
		writeError(w, http.StatusUnauthorized, "INVALID_KEY", "密钥无效或格式不正确")
		return
	}
	keyHash := auth.HashToken(rawKey)

	var sess store.BotConsoleSession
	now := time.Now().Unix()
	sess.ID = auth.RandomID("bcs_")
	sess.CreatedAt = now
	sess.ExpiresAt = now + int64(botConsoleSessionTTL.Seconds())

	matched := false
	// 1. Server-wide management key (config bot_console_key or data/.bot-console-key)
	if s.botConsoleKeyHash != "" && subtle.ConstantTimeCompare([]byte(keyHash), []byte(s.botConsoleKeyHash)) == 1 {
		matched = true
		sess.Scope = "server"
		sess.UserID = s.store.EnsureServerOwnerID()
		sess.Label = "服务器管理密钥"
	}
	// 2. Group owner/admin dedicated console key (generated from client Group Bots tab)
	if !matched {
		if u, err := s.store.LookupUserByBotConsoleKeyHash(keyHash); err == nil && u != nil {
			matched = true
			sess.Scope = "admin"
			sess.UserID = u.ID
			sess.Label = u.Nickname + " · 管理密钥"
		}
	}
	// 3. Single external bot API Token (isolated strictly to that bot & group)
	if !matched {
		if b, err := s.store.GetGroupBotByTokenHash(keyHash); err == nil && b != nil && !b.IsBuiltin && b.Enabled {
			matched = true
			sess.Scope = "bot"
			sess.BotID = b.ID
			sess.GroupID = b.GroupID
			sess.Label = b.Name + " · 机器人密钥"
		}
	}

	if !matched {
		s.loginFails.Record(failKey)
		writeError(w, http.StatusUnauthorized, "INVALID_KEY", "密钥无效、已停用或已过期")
		return
	}
	s.loginFails.Clear(failKey)

	consoleToken := randomSecretHex("pccs_", 24)
	sess.TokenHash = auth.HashToken(consoleToken)
	if err := s.store.CreateBotConsoleSession(sess); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "创建控制台会话失败")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"console_token": consoleToken,
		"scope":         sess.Scope,
		"label":         sess.Label,
		"user_id":       sess.UserID,
		"bot_id":        sess.BotID,
		"group_id":      sess.GroupID,
		"expires_at":    sess.ExpiresAt,
	})
}

func (s *Server) handleBotConsoleLogout(w http.ResponseWriter, r *http.Request) {
	if tok := extractToken(r); tok != "" {
		_ = s.store.DeleteBotConsoleSessionByTokenHash(auth.HashToken(tok))
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

/* ---------------- Client-Side Admin Console Key Generation ---------------- */

func (s *Server) handleGetMyBotConsoleKey(w http.ResponseWriter, r *http.Request) {
	if !s.cfgSnapshot().EnableBotConsole {
		writeError(w, http.StatusForbidden, "CONSOLE_DISABLED", "机器人管理后台未启用")
		return
	}
	u := currentUser(r)
	meta, err := s.store.GetUserBotConsoleKeyMeta(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "查询管理密钥状态失败")
		return
	}
	writeJSON(w, http.StatusOK, meta)
}

func (s *Server) handleRotateMyBotConsoleKey(w http.ResponseWriter, r *http.Request) {
	if !s.cfgSnapshot().EnableBotConsole {
		writeError(w, http.StatusForbidden, "CONSOLE_DISABLED", "机器人管理后台未启用")
		return
	}
	u := currentUser(r)
	managed, err := s.store.ListManagedGroupsForUser(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "检查管理权限失败")
		return
	}
	if len(managed) == 0 && u.Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主、群管理员或服主可生成机器人后台管理密钥")
		return
	}
	plainKey := randomSecretHex("pcck_adm_", 24)
	if err := s.store.SetUserBotConsoleKey(u.ID, auth.HashToken(plainKey)); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "生成管理密钥失败")
		return
	}
	_ = s.store.RevokeBotConsoleSessionsForUser(u.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"key":        plainKey,
		"created_at": time.Now().Unix(),
	})
}

/* ---------------- Scoped Bot Console Management Endpoints ---------------- */

func (s *Server) handleBotConsoleOverview(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	var groups []store.ManagedGroupSummary
	var err error
	switch sess.Scope {
	case "server":
		groups, err = s.store.ListAllGroupsSummary()
	case "admin":
		groups, err = s.store.ListManagedGroupsForUser(sess.UserID)
	case "bot":
		g, gErr := s.store.GetGroupByID(sess.GroupID)
		if gErr == nil && g != nil {
			groups = []store.ManagedGroupSummary{{
				ID:          g.ID,
				GroupNo:     g.GroupNo,
				Name:        g.Name,
				AvatarURL:   g.AvatarURL,
				Role:        "bot",
				MemberCount: g.MemberCount,
			}}
		}
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取群聊列表失败")
		return
	}

	type consoleGroup struct {
		store.ManagedGroupSummary
		Bots []store.GroupBot `json:"bots"`
	}
	out := make([]consoleGroup, 0, len(groups))
	totalBots, externalBots, wsOnlineBots, webhookBots := 0, 0, 0, 0
	for _, g := range groups {
		var bots []store.GroupBot
		if sess.Scope == "bot" {
			if b, bErr := s.store.GetGroupBotByID(sess.BotID); bErr == nil && b.GroupID == g.ID {
				bots = []store.GroupBot{*b}
			}
		} else {
			bots, _ = s.store.ListGroupBots(g.ID)
		}
		if bots == nil {
			bots = []store.GroupBot{}
		}
		for i := range bots {
			bots[i].WSOnline = s.botWSConnCount(bots[i].ID)
			totalBots++
			if !bots[i].IsBuiltin {
				externalBots++
				if bots[i].WSOnline > 0 {
					wsOnlineBots++
				}
				if strings.TrimSpace(bots[i].WebhookURL) != "" {
					webhookBots++
				}
			}
		}
		out = append(out, consoleGroup{
			ManagedGroupSummary: g,
			Bots:                bots,
		})
	}
	cfg := s.cfgSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"server_name":         cfg.ServerName,
		"version":             config.AppVersion,
		"allow_external_hook": cfg.AllowExternalHook,
		"webhook_allow_hosts": cfg.WebhookAllowHosts,
		"enable_bot_console":  cfg.EnableBotConsole,
		"session": map[string]any{
			"scope":      sess.Scope,
			"label":      sess.Label,
			"bot_id":     sess.BotID,
			"group_id":   sess.GroupID,
			"expires_at": sess.ExpiresAt,
		},
		"managed_groups": out,
		"summary": map[string]int{
			"group_count":    len(out),
			"bot_count":      totalBots,
			"external_bots":  externalBots,
			"ws_online_bots": wsOnlineBots,
			"webhook_bots":   webhookBots,
		},
	})
}

func (s *Server) handleBotConsoleListMembers(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || gid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	if err := s.authorizeConsoleGroup(sess, gid, false); err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无权访问该群成员列表")
		return
	}
	if sess.Scope == "bot" {
		b, bErr := s.store.GetGroupBotByID(sess.BotID)
		if bErr != nil || !botHasPerm(b, "read_members") {
			writeJSON(w, http.StatusOK, map[string]any{"members": []store.GroupMember{}})
			return
		}
		if !s.enforceConsoleBotRateLimit(w, sess, b) {
			return
		}
	}
	members, err := s.store.ListGroupMembers(gid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取成员失败")
		return
	}
	for i := range members {
		members[i].Account = ""
		members[i].Online, members[i].Status = s.hub.UserStatus(members[i].UserID, "online")
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (s *Server) isConsoleGroupOwner(sess *store.BotConsoleSession, gid int64) bool {
	if sess == nil {
		return false
	}
	if sess.Scope == "server" {
		return true
	}
	if sess.Scope == "admin" && sess.UserID > 0 {
		mem, err := s.requireGroupRole(gid, sess.UserID)
		return err == nil && mem.Role == "owner"
	}
	return false
}

func (s *Server) handleBotConsoleCreateBot(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || gid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	if err := s.authorizeConsoleGroup(sess, gid, true); err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅管理密钥可新建群机器人")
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
		writeError(w, http.StatusBadRequest, "BAD_JSON", "参数无效")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 32 {
		writeError(w, http.StatusBadRequest, "INVALID_NAME", "机器人名称须为 1–32 字")
		return
	}
	desc := clampRunesText(req.Description, 200)
	avatarURL, okAv := s.validateOwnedAvatarURL(req.AvatarURL, "bot_avatar", gid)
	if !okAv {
		writeError(w, http.StatusBadRequest, "INVALID_AVATAR", "机器人头像必须先上传到本群")
		return
	}
	webhookURL := strings.TrimSpace(req.WebhookURL)
	if webhookURL != "" && !bot.IsSafeWebhookURLWithPolicy(webhookURL, s.cfgSnapshot().WebhookAllowHosts) {
		writeError(w, http.StatusBadRequest, "INVALID_WEBHOOK", "Webhook URL 不合法或指向受限内网地址")
		return
	}
	if req.TriggerMode == "" {
		req.TriggerMode = "mention_or_slash"
	}
	if req.TriggerMode != "mention_or_slash" && req.TriggerMode != "slash_only" && req.TriggerMode != "all" {
		writeError(w, http.StatusBadRequest, "INVALID_TRIGGER", "无效触发模式")
		return
	}
	perms := req.Permissions
	if len(perms) == 0 {
		perms = []string{"send_msg"}
	}
	cleanPerms, okPerms := sanitizeBotPermissions(perms)
	if !okPerms {
		writeError(w, http.StatusBadRequest, "INVALID_PERMISSIONS", "包含无效的机器人权限项")
		return
	}
	if containsString(cleanPerms, "use_llm") && !s.isConsoleGroupOwner(sess, gid) {
		writeError(w, http.StatusForbidden, "OWNER_ONLY", "仅群主或服务器管理密钥可授予 use_llm 权限")
		return
	}
	events := req.Events
	if len(events) == 0 {
		events = []string{"group.message", "card.action"}
	}
	cleanEvents, okEvents := sanitizeBotEvents(events)
	if !okEvents {
		writeError(w, http.StatusBadRequest, "INVALID_EVENTS", "包含无效的订阅事件类型")
		return
	}
	cleanCmds, cmdErr := bot.SanitizeCommands(req.Commands)
	if cmdErr != nil {
		writeError(w, http.StatusBadRequest, "INVALID_COMMANDS", cmdErr.Error())
		return
	}
	rateLimit := req.RateLimitPerMin
	if rateLimit <= 0 {
		rateLimit = 20
	}
	if rateLimit > 120 {
		rateLimit = 120
	}

	rawToken, tokErr := generateBotToken()
	secret, secErr := generateBotSecret()
	if tokErr != nil || secErr != nil {
		writeError(w, http.StatusInternalServerError, "TOKEN_ERROR", "生成机器人凭证失败")
		return
	}
	permsBytes, _ := json.Marshal(cleanPerms)
	cmdsBytes, _ := json.Marshal(cleanCmds)
	eventsBytes, _ := json.Marshal(cleanEvents)
	actorID := s.consoleActorID(sess, nil)

	b, err := s.store.CreateGroupBotEx(gid, name, desc, avatarURL, auth.HashToken(rawToken), secret, webhookURL, req.TriggerMode, string(permsBytes), string(cmdsBytes), string(eventsBytes), rateLimit, false, actorID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "创建机器人失败")
		return
	}
	s.store.AddAuditLog(&gid, actorID, "console_create_bot", &b.ID, fmt.Sprintf(`{"name":%q,"scope":%q}`, b.Name, sess.Scope))
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "bots_updated", "group_id": gid})
	writeJSON(w, http.StatusCreated, map[string]any{"bot": b, "token": rawToken, "secret": secret})
}

func (s *Server) handleBotConsoleUpdateBot(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	cur, err := s.authorizeConsoleBot(sess, gid, bid, false)
	if err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无权修改该机器人")
		return
	}
	var req struct {
		Name            *string           `json:"name"`
		Description     *string           `json:"description"`
		AvatarURL       *string           `json:"avatar_url"`
		WebhookURL      *string           `json:"webhook_url"`
		TriggerMode     *string           `json:"trigger_mode"`
		Enabled         *bool             `json:"enabled"`
		Permissions     *[]string         `json:"permissions"`
		Events          *[]string         `json:"events"`
		Commands        *[]bot.CommandDef `json:"commands"`
		RateLimitPerMin *int              `json:"rate_limit_per_min"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "参数无效")
		return
	}
	// Security boundary: bot-key sessions must NOT escalate permissions, change trigger_mode (prevents silent eavesdropping),
	// hijack webhook_url, raise rate limits, or toggle enabled state.
	if sess.Scope == "bot" {
		if req.Permissions != nil || req.Events != nil || req.RateLimitPerMin != nil || req.Enabled != nil || req.TriggerMode != nil || req.WebhookURL != nil {
			writeError(w, http.StatusForbidden, "FORBIDDEN", "机器人密钥会话不允许自行修改权限、订阅事件、触发模式、Webhook 地址、限流或启停状态，请使用管理密钥操作")
			return
		}
	}

	name := cur.Name
	desc := cur.Description
	avatarURL := cur.AvatarURL
	oldAvatar := cur.AvatarURL
	hook := cur.WebhookURL
	trig := cur.TriggerMode
	enabled := cur.Enabled
	permsJSON := cur.PermissionsJSON
	cmdsJSON := cur.CommandsJSON
	eventsJSON := cur.EventsJSON
	rateLimit := cur.RateLimitPerMin

	if req.Name != nil {
		t := strings.TrimSpace(*req.Name)
		if t == "" || len([]rune(t)) > 32 {
			writeError(w, http.StatusBadRequest, "INVALID_NAME", "机器人名称须为 1–32 字")
			return
		}
		name = t
	}
	if req.Description != nil {
		desc = clampRunesText(*req.Description, 200)
	}
	if req.AvatarURL != nil {
		cleanAv, okAv := s.validateOwnedAvatarURL(*req.AvatarURL, "bot_avatar", gid)
		if !okAv {
			writeError(w, http.StatusBadRequest, "INVALID_AVATAR", "机器人头像无效")
			return
		}
		avatarURL = cleanAv
	}
	if req.WebhookURL != nil && !cur.IsBuiltin {
		h := strings.TrimSpace(*req.WebhookURL)
		if h != "" && !bot.IsSafeWebhookURLWithPolicy(h, s.cfgSnapshot().WebhookAllowHosts) {
			writeError(w, http.StatusBadRequest, "INVALID_WEBHOOK", "Webhook URL 不合法或指向受限内网地址")
			return
		}
		hook = h
	}
	if req.TriggerMode != nil {
		t := strings.TrimSpace(*req.TriggerMode)
		if t != "mention_or_slash" && t != "slash_only" && t != "all" {
			writeError(w, http.StatusBadRequest, "INVALID_TRIGGER", "无效触发模式")
			return
		}
		trig = t
	}
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.Permissions != nil && !cur.IsBuiltin {
		cleanPerms, okP := sanitizeBotPermissions(*req.Permissions)
		if !okP {
			writeError(w, http.StatusBadRequest, "INVALID_PERMISSIONS", "包含无效权限项")
			return
		}
		if containsString(cleanPerms, "use_llm") && !botHasPerm(cur, "use_llm") && !s.isConsoleGroupOwner(sess, gid) {
			writeError(w, http.StatusForbidden, "OWNER_ONLY", "仅群主或服务器管理密钥可授予 use_llm 权限")
			return
		}
		pb, _ := json.Marshal(cleanPerms)
		permsJSON = string(pb)
	}
	if req.Events != nil && !cur.IsBuiltin {
		cleanEvs, okE := sanitizeBotEvents(*req.Events)
		if !okE {
			writeError(w, http.StatusBadRequest, "INVALID_EVENTS", "包含无效事件类型")
			return
		}
		eb, _ := json.Marshal(cleanEvs)
		eventsJSON = string(eb)
	}
	if req.Commands != nil && !cur.IsBuiltin {
		cleanCmds, cmdErr := bot.SanitizeCommands(*req.Commands)
		if cmdErr != nil {
			writeError(w, http.StatusBadRequest, "INVALID_COMMANDS", cmdErr.Error())
			return
		}
		cb, _ := json.Marshal(cleanCmds)
		cmdsJSON = string(cb)
	}
	if req.RateLimitPerMin != nil {
		rl := *req.RateLimitPerMin
		if rl < 1 || rl > 120 {
			writeError(w, http.StatusBadRequest, "INVALID_RATE_LIMIT", "限流范围须为 1–120 次/分")
			return
		}
		rateLimit = rl
	}

	updated, err := s.store.UpdateGroupBotPatch(bid, store.GroupBotPatch{
		Name:            &name,
		Description:     &desc,
		AvatarURL:       &avatarURL,
		WebhookURL:      &hook,
		TriggerMode:     &trig,
		PermissionsJSON: &permsJSON,
		CommandsJSON:    &cmdsJSON,
		EventsJSON:      &eventsJSON,
		RateLimitPerMin: &rateLimit,
		Enabled:         &enabled,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "更新失败")
		return
	}
	if oldAvatar != "" && oldAvatar != avatarURL {
		s.safeDeleteOwnedAvatarFile(oldAvatar, "bot_avatar", gid)
	}
	if !enabled || req.Permissions != nil {
		s.closeBotConns(bid)
	}
	if !enabled {
		_ = s.store.RevokeBotConsoleSessionsForBot(bid)
	}
	if updated != nil {
		updated.WSOnline = s.botWSConnCount(bid)
	}
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "bots_updated", "group_id": gid})
	writeJSON(w, http.StatusOK, map[string]any{"bot": updated})
}

func (s *Server) handleBotConsoleDeleteBot(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	cur, err := s.authorizeConsoleBot(sess, gid, bid, true)
	if err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅管理密钥可删除机器人")
		return
	}
	if cur.IsBuiltin {
		writeError(w, http.StatusBadRequest, "CANNOT_DELETE_BUILTIN", "内置群小助手不能删除")
		return
	}
	if !s.isConsoleGroupOwner(sess, gid) {
		if _, llmErr := s.store.GetBotLLMConfigByBotID(bid); llmErr == nil {
			writeError(w, http.StatusForbidden, "OWNER_ONLY", "大模型机器人仅限群主删除")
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
	s.store.AddAuditLog(&gid, s.consoleActorID(sess, cur), "console_delete_bot", &bid, fmt.Sprintf(`{"name":%q}`, cur.Name))
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "bots_updated", "group_id": gid})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleBotConsoleRotateToken(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	cur, err := s.authorizeConsoleBot(sess, gid, bid, true)
	if err != nil || cur.IsBuiltin {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅管理密钥可重置外部机器人 Token")
		return
	}
	if !s.isConsoleGroupOwner(sess, gid) {
		if _, llmErr := s.store.GetBotLLMConfigByBotID(bid); llmErr == nil {
			writeError(w, http.StatusForbidden, "OWNER_ONLY", "大模型机器人凭证仅限群主重置")
			return
		}
	}
	rawToken, tokErr := generateBotToken()
	if tokErr != nil {
		writeError(w, http.StatusInternalServerError, "TOKEN_ERROR", "生成机器人凭证失败")
		return
	}
	tokHash := auth.HashToken(rawToken)
	if _, err := s.store.UpdateGroupBotPatch(bid, store.GroupBotPatch{NewTokenHash: &tokHash}); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "重置 Token 失败")
		return
	}
	s.closeBotConns(bid)
	_ = s.store.RevokeBotConsoleSessionsForBot(bid)
	s.store.AddAuditLog(&gid, s.consoleActorID(sess, cur), "console_rotate_bot_token", &bid, "{}")
	writeJSON(w, http.StatusOK, map[string]string{"token": rawToken})
}

func (s *Server) handleBotConsoleRotateSecret(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	cur, err := s.authorizeConsoleBot(sess, gid, bid, true)
	if err != nil || cur.IsBuiltin {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅管理密钥可重置 Webhook 签名密钥")
		return
	}
	secret, secErr := generateBotSecret()
	if secErr != nil {
		writeError(w, http.StatusInternalServerError, "TOKEN_ERROR", "生成签名密钥失败")
		return
	}
	if _, err := s.store.UpdateGroupBotPatch(bid, store.GroupBotPatch{NewSecret: &secret}); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "重置签名密钥失败")
		return
	}
	s.store.AddAuditLog(&gid, s.consoleActorID(sess, cur), "console_rotate_bot_secret", &bid, "{}")
	writeJSON(w, http.StatusOK, map[string]string{"secret": secret})
}

