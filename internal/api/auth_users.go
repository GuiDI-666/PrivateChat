package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"privatechat/internal/auth"
	"privatechat/internal/store"
)

var accountRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,24}$`)

func (s *Server) enrichUserOwner(u *store.User) {
	if u == nil {
		return
	}
	u.IsServerOwner = u.ID > 0 && u.ID == s.store.EnsureServerOwnerID()
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	count, _ := s.store.CountUsers()
	s.cfgMu.RLock()
	cfg := s.cfg
	s.cfgMu.RUnlock()
	regMode := cfg.RegistrationMode
	if regMode == "" {
		if cfg.AllowPublicRegister {
			regMode = "open"
		} else {
			regMode = "invite"
		}
	}
	// Never disclose exact member count to unauthenticated callers (only 0 vs >=1 for first-user bootstrap)
	publicUserCount := int64(0)
	if count > 0 {
		publicUserCount = 1
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"server_instance_id":    s.store.EnsureServerInstanceID(),
		"server_name":           cfg.ServerName,
		"user_count":            publicUserCount,
		"is_first_user":         count == 0,
		"allow_public_register": regMode == "open",
		"registration_mode":     regMode,
		"single_session":        cfg.SingleSession,
		"msg_ttl_hours":         cfg.MsgTTLHours,
		"media_ttl_hours":       cfg.MediaTTLHours,
		"group_file_ttl_days":   cfg.GroupFileTTLDays,
		"max_group_file_mb":     cfg.MaxGroupFileMB,
		"max_chat_media_mb":     cfg.MaxChatMediaMB,
	})
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Account     string `json:"account"`
		Password    string `json:"password"`
		Nickname    string `json:"nickname"`
		InviteCode  string `json:"invite_code"`
		RecoveryKey string `json:"recovery_key"`
		ClientType  string `json:"client_type"`
		DeviceName  string `json:"device_name"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	account := strings.TrimSpace(req.Account)
	nickname := strings.TrimSpace(req.Nickname)
	if !accountRe.MatchString(account) {
		writeError(w, http.StatusBadRequest, "INVALID_ACCOUNT", "账号需为 3–24 位字母、数字、下划线或点")
		return
	}
	if len(req.Password) < 6 || len(req.Password) > 72 {
		writeError(w, http.StatusBadRequest, "INVALID_PASSWORD", "密码长度需在 6–72 位之间")
		return
	}
	if nickname == "" {
		nickname = account
	}
	if len([]rune(nickname)) > 24 {
		nickname = string([]rune(nickname)[:24])
	}

	regKey := "reg|" + clientIP(r)
	if s.isLoginBlocked(regKey) {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS", "注册尝试过于频繁，请 5 分钟后再试")
		return
	}

	s.regMu.Lock()
	defer s.regMu.Unlock()

	userCount, err := s.store.CountUsers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "数据库错误")
		return
	}
	s.cfgMu.RLock()
	regMode := s.cfg.RegistrationMode
	if regMode == "" {
		if s.cfg.AllowPublicRegister {
			regMode = "open"
		} else {
			regMode = "invite"
		}
	}
	s.cfgMu.RUnlock()

	role := "user"
	isFirst := userCount == 0
	needConsumeInvite := false
	if isFirst {
		role = "superadmin"
	} else if regMode == "closed" {
		s.recordLoginFail(regKey)
		writeError(w, http.StatusForbidden, "REGISTRATION_CLOSED", "服主已暂停新用户注册，请联系服主协助添加账号")
		return
	} else if regMode == "invite" {
		// Validate invite BEFORE checking account existence to block unauthenticated account enumeration
		if strings.TrimSpace(req.InviteCode) == "" {
			s.recordLoginFail(regKey)
			writeError(w, http.StatusForbidden, "INVITE_REQUIRED", "当前为邀请码注册模式，请填写注册邀请码")
			return
		}
		valid, err := s.store.IsInviteValid(req.InviteCode)
		if err != nil || !valid {
			s.recordLoginFail(regKey)
			writeError(w, http.StatusForbidden, "INVALID_INVITE", "邀请码无效、已用完或已过期")
			return
		}
		needConsumeInvite = true
	} else if strings.TrimSpace(req.InviteCode) != "" {
		valid, err := s.store.IsInviteValid(req.InviteCode)
		if err != nil || !valid {
			s.recordLoginFail(regKey)
			writeError(w, http.StatusForbidden, "INVALID_INVITE", "填写的邀请码无效、已用完或已过期")
			return
		}
		needConsumeInvite = true
	}

	if _, err := s.store.GetUserByAccount(account); err == nil {
		s.recordLoginFail(regKey)
		writeError(w, http.StatusConflict, "ACCOUNT_EXISTS", "该账号已被注册")
		return
	}

	recKey := strings.TrimSpace(req.RecoveryKey)
	if recKey != "" {
		if len(auth.NormalizeRecoveryKey(recKey)) < 8 {
			writeError(w, http.StatusBadRequest, "INVALID_RECOVERY_KEY", "自定义恢复密钥至少需 8 位有效字符")
			return
		}
	} else {
		recKey = auth.GenerateRecoveryKey()
	}

	if needConsumeInvite {
		ok, err := s.store.ConsumeInvite(req.InviteCode)
		if err != nil || !ok {
			s.recordLoginFail(regKey)
			writeError(w, http.StatusForbidden, "INVALID_INVITE", "邀请码无效、已用完或已过期")
			return
		}
	}

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "HASH_ERROR", "密码加密失败")
		return
	}
	user, err := s.store.CreateUser(account, hash, nickname, role)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CREATE_FAILED", "创建账号失败")
		return
	}
	if isFirst {
		_ = s.store.SetServerOwnerID(user.ID)
	}
	if recHash, err := auth.HashPassword(auth.NormalizeRecoveryKey(recKey)); err == nil {
		_ = s.store.UpdateUserRecoveryKeyHash(user.ID, recHash)
		user.HasRecoveryKey = true
	}

	token, err := auth.GenerateToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "TOKEN_ERROR", "会话生成失败")
		return
	}
	sessID := auth.RandomID("s_")
	cfg := s.cfgSnapshot()
	clientType := detectClientType(r, req.ClientType)
	devName := sanitizeDeviceName(req.DeviceName)
	if devName == "" {
		devName = friendlyDeviceName(r)
	}
	if err := s.store.CreateSessionWithType(sessID, user.ID, auth.HashToken(token), devName, clientType, int64(cfg.SessionTTLDays)*86400); err != nil {
		writeError(w, http.StatusInternalServerError, "SESSION_ERROR", "会话保存失败")
		return
	}
	s.clearLoginFails(regKey)
	s.store.UpdateUserLoginInfo(user.ID, clientIP(r))
	s.enrichUserOwner(user)
	setSessionCookie(w, r, token, cfg.SessionTTLDays)
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":              token,
		"user":               user,
		"recovery_key":       recKey,
		"server_instance_id": s.store.EnsureServerInstanceID(),
	})
}

func (s *Server) loginKey(r *http.Request, account string) string {
	return clientIP(r) + "|" + strings.ToLower(strings.TrimSpace(account))
}

func (s *Server) isRateExceeded(key string, limit int) bool {
	return s.loginFails.IsExceeded(key, limit)
}

func (s *Server) isLoginBlocked(key string) bool {
	return s.isRateExceeded(key, 10)
}

func (s *Server) recordLoginFail(key string) {
	s.loginFails.Record(key)
}

func (s *Server) clearLoginFails(key string) {
	s.loginFails.Clear(key)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Account    string `json:"account"`
		Password   string `json:"password"`
		ClientType string `json:"client_type"`
		DeviceName string `json:"device_name"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	account := strings.TrimSpace(req.Account)
	ip := clientIP(r)
	lKey := s.loginKey(r, account)
	ipKey := "ip|" + ip
	accKey := "acc|" + strings.ToLower(account)
	if s.isRateExceeded(lKey, 10) || s.isRateExceeded(ipKey, 25) || (account != "" && s.isRateExceeded(accKey, 20)) {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS", "尝试次数过多，请 5 分钟后再试")
		return
	}
	user, err := s.store.GetUserByAccount(account)
	if err != nil {
		// Equalize timing with real bcrypt verification to avoid username enumeration
		auth.DummyCheckPassword(req.Password)
		s.recordLoginFail(lKey)
		s.recordLoginFail(ipKey)
		if account != "" {
			s.recordLoginFail(accKey)
		}
		writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "账号或密码错误")
		return
	}
	if !auth.CheckPassword(user.PasswordHash, req.Password) {
		s.recordLoginFail(lKey)
		s.recordLoginFail(ipKey)
		if account != "" {
			s.recordLoginFail(accKey)
		}
		writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "账号或密码错误")
		return
	}
	s.clearLoginFails(lKey)
	if account != "" {
		s.clearLoginFails(accKey)
	}
	if user.IsBanned {
		writeError(w, http.StatusForbidden, "BANNED", "该账号已被封禁")
		return
	}
	token, err := auth.GenerateToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "TOKEN_ERROR", "会话生成失败")
		return
	}
	tokHash := auth.HashToken(token)
	cfg := s.cfgSnapshot()
	var kickedPrevious bool
	clientType := detectClientType(r, req.ClientType)
	devName := sanitizeDeviceName(req.DeviceName)
	if devName == "" {
		devName = friendlyDeviceName(r)
	}
	if cfg.SingleSession {
		removed, err := s.store.ReplaceUserSessionByClientType(auth.RandomID("s_"), user.ID, tokHash, devName, clientType, int64(cfg.SessionTTLDays)*86400)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "SESSION_ERROR", "会话保存失败")
			return
		}
		kickMsg := "账号已在其他电脑客户端登录，当前会话已下线"
		if clientType == "mobile" {
			kickMsg = "账号已在其他手机设备登录，当前会话已下线"
		}
		kickedLive := s.hub.KickOtherSessionsByClientType(user.ID, tokHash, clientType, kickMsg)
		kickedPrevious = removed > 0 || kickedLive > 0
	} else {
		if err := s.store.CreateSessionWithType(auth.RandomID("s_"), user.ID, tokHash, devName, clientType, int64(cfg.SessionTTLDays)*86400); err != nil {
			writeError(w, http.StatusInternalServerError, "SESSION_ERROR", "会话保存失败")
			return
		}
	}
	s.store.UpdateUserLoginInfo(user.ID, ip)
	s.enrichUserOwner(user)
	setSessionCookie(w, r, token, cfg.SessionTTLDays)
	writeJSON(w, http.StatusOK, map[string]any{
		"token":              token,
		"user":               user,
		"kicked_previous":    kickedPrevious,
		"server_instance_id": s.store.EnsureServerInstanceID(),
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if tok := extractToken(r); tok != "" {
		h := auth.HashToken(tok)
		if u, _, err := s.store.GetUserByTokenHash(h); err == nil {
			s.hub.KickBySessionHash(u.ID, h)
		}
		_ = s.store.DeleteSessionByTokenHash(h)
	}
	clearSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	s.enrichUserOwner(u)
	writeJSON(w, http.StatusOK, map[string]any{
		"user":               u,
		"server_instance_id": s.store.EnsureServerInstanceID(),
	})
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	tok, _ := r.Context().Value(tokenCtxKey).(string)
	curHash := auth.HashToken(tok)
	list, err := s.store.ListUserSessions(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取设备会话失败")
		return
	}
	type sessView struct {
		ID         string `json:"id"`
		DeviceName string `json:"device_name"`
		ClientType string `json:"client_type"`
		CreatedAt  int64  `json:"created_at"`
		ExpiresAt  int64  `json:"expires_at"`
		Current    bool   `json:"current"`
	}
	out := make([]sessView, 0, len(list))
	for _, sItem := range list {
		out = append(out, sessView{
			ID:         sItem.ID,
			DeviceName: sItem.DeviceName,
			ClientType: store.NormalizeClientType(sItem.ClientType),
			CreatedAt:  sItem.CreatedAt,
			ExpiresAt:  sItem.ExpiresAt,
			Current:    sItem.TokenHash == curHash,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": out})
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	sid := r.PathValue("id")
	tokHash, _ := s.store.GetSessionTokenHashByID(sid, u.ID)
	if err := s.store.DeleteSessionByID(sid, u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "踢出设备失败")
		return
	}
	if tokHash != "" {
		s.hub.KickBySessionHash(u.ID, tokHash)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	tok, _ := r.Context().Value(tokenCtxKey).(string)
	keepHash := auth.HashToken(tok)
	n, err := s.store.DeleteOtherSessions(u.ID, keepHash)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "操作失败")
		return
	}
	s.hub.KickOtherSessions(u.ID, keepHash)
	writeJSON(w, http.StatusOK, map[string]any{"revoked": n})
}

func (s *Server) handleRenameFriendGroup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		OldName string `json:"old_name"`
		NewName string `json:"new_name"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	if err := s.store.RenameFriendGroup(u.ID, req.OldName, req.NewName); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_NAME", "分组名不能为空")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		Nickname     *string `json:"nickname"`
		AvatarURL    *string `json:"avatar_url"`
		Signature    *string `json:"signature"`
		StatusPref   *string `json:"status_pref"`
		SettingsJSON *string `json:"settings_json"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	if req.Nickname != nil && len([]rune(strings.TrimSpace(*req.Nickname))) > 24 {
		v := string([]rune(strings.TrimSpace(*req.Nickname))[:24])
		req.Nickname = &v
	}
	if req.Signature != nil && len([]rune(*req.Signature)) > 120 {
		v := string([]rune(*req.Signature)[:120])
		req.Signature = &v
	}
	if req.AvatarURL != nil {
		av, ok := s.validateOwnedAvatarURL(*req.AvatarURL, "avatar", u.ID)
		if !ok {
			writeError(w, http.StatusBadRequest, "INVALID_AVATAR", "头像地址无效或不属于当前账号")
			return
		}
		req.AvatarURL = &av
	}
	if req.StatusPref != nil {
		switch *req.StatusPref {
		case "", "online", "busy", "away", "invisible":
		default:
			writeError(w, http.StatusBadRequest, "INVALID_STATUS", "在线状态偏好无效")
			return
		}
	}
	if req.SettingsJSON != nil {
		if len(*req.SettingsJSON) > 8192 {
			writeError(w, http.StatusBadRequest, "SETTINGS_TOO_LARGE", "设置数据过大")
			return
		}
		if trimmed := strings.TrimSpace(*req.SettingsJSON); trimmed != "" && !json.Valid([]byte(trimmed)) {
			writeError(w, http.StatusBadRequest, "INVALID_SETTINGS", "设置 JSON 格式无效")
			return
		}
	}
	prevAvatar := u.AvatarURL
	updated, err := s.store.UpdateUserProfile(u.ID, req.Nickname, req.AvatarURL, req.Signature, req.StatusPref, req.SettingsJSON)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "UPDATE_FAILED", "资料更新失败")
		return
	}
	if req.AvatarURL != nil && prevAvatar != updated.AvatarURL {
		s.safeDeleteOwnedAvatarFile(prevAvatar, "avatar", u.ID)
	}
	s.hub.UpdateUserMeta(updated.ID, updated.Nickname, updated.AvatarURL, updated.StatusPref)
	s.enrichUserOwner(updated)
	writeJSON(w, http.StatusOK, map[string]any{"user": updated})
}

func (s *Server) handleSearchUsers(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	q := r.URL.Query().Get("q")
	list, err := s.store.SearchUsers(q, u.ID, 30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "搜索失败")
		return
	}
	for i := range list {
		list[i].Account = ""
		list[i].Online, list[i].Status = s.hub.UserStatus(list[i].ID, list[i].StatusPref)
	}
	if list == nil {
		list = []store.PublicUser{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": list})
}

func (s *Server) handleGetUserProfile(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	targetID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || targetID <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效用户 ID")
		return
	}
	tu, err := s.store.GetUserByID(targetID)
	if errors.Is(err, store.ErrNotFound) || tu.IsBanned {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "用户不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取用户资料失败")
		return
	}
	pub := s.toPublicUser(tu)
	if tu.ID != me.ID {
		pub.Account = ""
	}
	isFriend, isBlocked, _ := s.store.AreFriends(me.ID, targetID)
	remark := ""
	if isFriend {
		if friends, ferr := s.store.ListFriends(me.ID); ferr == nil {
			for _, f := range friends {
				if f.UserID == targetID {
					remark = f.Remark
					break
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":          pub,
		"is_self":       tu.ID == me.ID,
		"is_friend":     isFriend,
		"is_blocked":    isBlocked,
		"friend_remark": remark,
	})
}

func (s *Server) handleUserDirectory(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u.Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅超级管理员可查看完整用户目录")
		return
	}
	list, err := s.store.ListAllUsers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取失败")
		return
	}
	for i := range list {
		list[i].Online, list[i].Status = s.hub.UserStatus(list[i].ID, list[i].StatusPref)
	}
	if list == nil {
		list = []store.PublicUser{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": list})
}

func (s *Server) handleListInvites(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u.Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅超级管理员可查看邀请码")
		return
	}
	list, err := s.store.ListInvites()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取邀请码失败")
		return
	}
	if list == nil {
		list = []store.Invite{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": list})
}

func (s *Server) handleCreateInvite(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u.Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅服主或超级管理员可创建邀请码")
		return
	}
	var req struct {
		MaxUses      int    `json:"max_uses"`
		ExpiresDays  int    `json:"expires_days"`
		ExpiresHours int    `json:"expires_hours"`
		Note         string `json:"note"`
	}
	_ = readJSON(r, &req)
	maxUses := req.MaxUses
	if maxUses < 0 {
		maxUses = 0
	} else if maxUses > 10000 {
		maxUses = 10000
	}
	note := strings.TrimSpace(req.Note)
	if len([]rune(note)) > 60 {
		note = string([]rune(note)[:60])
	}
	var exp *int64
	if req.ExpiresHours > 0 {
		hrs := req.ExpiresHours
		if hrs > 87600 {
			hrs = 87600
		}
		v := time.Now().Unix() + int64(hrs)*3600
		exp = &v
	} else if req.ExpiresDays > 0 {
		days := req.ExpiresDays
		if days > 3650 {
			days = 3650
		}
		v := time.Now().Unix() + int64(days)*86400
		exp = &v
	}
	var inv *store.Invite
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		inv, err = s.store.CreateInvite(auth.GenerateCode(8), u.ID, maxUses, exp, note)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "unique") {
			break
		}
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CREATE_FAILED", "生成邀请码失败")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"invite": inv})
}

func (s *Server) handleDeleteInvite(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u.Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅服主或超级管理员可删除邀请码")
		return
	}
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, "BAD_CODE", "邀请码无效")
		return
	}
	if err := s.store.DeleteInvite(code); err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "邀请码不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListFriends(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	list, err := s.store.ListFriends(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取好友列表失败")
		return
	}
	for i := range list {
		list[i].Account = ""
		list[i].Online, list[i].Status = s.hub.UserStatus(list[i].UserID, list[i].StatusPref)
	}
	if list == nil {
		list = []store.FriendEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"friends": list})
}

func (s *Server) handleCreateFriendRequest(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		ToUserID int64  `json:"to_user_id"`
		Account  string `json:"account"`
		Greeting string `json:"greeting"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	targetID := req.ToUserID
	if targetID == 0 && strings.TrimSpace(req.Account) != "" {
		tu, err := s.store.GetUserByAccount(strings.TrimSpace(req.Account))
		if err != nil {
			writeError(w, http.StatusNotFound, "USER_NOT_FOUND", "未找到该账号")
			return
		}
		targetID = tu.ID
	}
	if targetID == 0 || targetID == u.ID {
		writeError(w, http.StatusBadRequest, "INVALID_TARGET", "无效的好友目标")
		return
	}
	targetUser, err := s.store.GetUserByID(targetID)
	if err != nil {
		writeError(w, http.StatusNotFound, "USER_NOT_FOUND", "目标用户不存在")
		return
	}
	if targetUser.IsBanned {
		writeError(w, http.StatusForbidden, "USER_BANNED", "目标账号已停用")
		return
	}
	if ok, _, _ := s.store.AreFriends(u.ID, targetID); ok {
		writeError(w, http.StatusConflict, "ALREADY_FRIENDS", "你们已经是好友了")
		return
	}
	greeting := strings.TrimSpace(req.Greeting)
	if len([]rune(greeting)) > 120 {
		greeting = string([]rune(greeting)[:120])
	}
	fr, err := s.store.CreateFriendRequest(u.ID, targetID, greeting)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "发送好友申请失败")
		return
	}
	fr.FromUser.Account = ""
	s.hub.SendToUser(targetID, "friend.request", "", fr)
	writeJSON(w, http.StatusCreated, map[string]any{"request": fr})
}

func (s *Server) handleListFriendRequests(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	list, err := s.store.ListPendingFriendRequests(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取好友申请失败")
		return
	}
	for i := range list {
		list[i].FromUser.Account = ""
	}
	if list == nil {
		list = []store.FriendRequest{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": list})
}

func (s *Server) handleRespondFriendRequest(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效请求 ID")
		return
	}
	var req struct {
		Accept bool `json:"accept"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	fr, err := s.store.HandleFriendRequest(id, u.ID, req.Accept)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "申请不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "操作失败")
		return
	}
	if req.Accept {
		s.hub.SendToUser(fr.FromUserID, "friend.updated", "", map[string]any{"friend_id": u.ID})
		s.hub.SendToUser(u.ID, "friend.updated", "", map[string]any{"friend_id": fr.FromUserID})
	}
	fr.FromUser.Account = ""
	writeJSON(w, http.StatusOK, map[string]any{"request": fr})
}

func (s *Server) handleUpdateFriend(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	fid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效好友 ID")
		return
	}
	var req struct {
		Remark    *string `json:"remark"`
		GroupName *string `json:"group_name"`
		IsBlocked *bool   `json:"is_blocked"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	if err := s.store.UpdateFriendship(u.ID, fid, req.Remark, req.GroupName, req.IsBlocked); err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "好友关系不存在")
		return
	}
	if req.IsBlocked != nil && *req.IsBlocked {
		s.evictDMVoiceRoom(u.ID, fid)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) evictDMVoiceRoom(u1, u2 int64) {
	a, b := u1, u2
	if a > b {
		a, b = b, a
	}
	roomID := fmt.Sprintf("dm:%d-%d", a, b)
	s.sfu.Leave(roomID, u1)
	s.sfu.Leave(roomID, u2)
	s.hub.LeaveVoiceRoom(roomID, u1)
	s.hub.LeaveVoiceRoom(roomID, u2)
}

func (s *Server) handleDeleteFriend(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	fid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效好友 ID")
		return
	}
	if err := s.store.RemoveMutualFriends(u.ID, fid); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "删除好友失败")
		return
	}
	s.evictDMVoiceRoom(u.ID, fid)
	s.hub.SendToUser(fid, "friend.updated", "", map[string]any{"removed_id": u.ID})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
