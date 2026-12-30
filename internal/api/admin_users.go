package api

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"

	"privatechat/internal/auth"
	"privatechat/internal/store"
)

func remoteHostIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.Trim(strings.TrimSpace(remoteAddr), "[]")
}

func isTrustedProxy(remoteAddr string) bool {
	ip := net.ParseIP(remoteHostIP(remoteAddr))
	return ip != nil && ip.IsLoopback()
}

func clientIP(r *http.Request) string {
	remote := remoteHostIP(r.RemoteAddr)
	if isTrustedProxy(r.RemoteAddr) {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			cand := strings.TrimSpace(strings.Split(xff, ",")[0])
			if net.ParseIP(cand) != nil {
				return cand
			}
		}
		if xrip := strings.TrimSpace(r.Header.Get("X-Real-IP")); xrip != "" {
			if net.ParseIP(xrip) != nil {
				return xrip
			}
		}
	}
	return remote
}

func sanitizeDeviceName(raw string) string {
	clean := strings.Map(func(ch rune) rune {
		if ch < 32 || ch == 127 {
			return -1
		}
		return ch
	}, strings.TrimSpace(raw))
	if runes := []rune(clean); len(runes) > 64 {
		clean = string(runes[:64])
	}
	return strings.TrimSpace(clean)
}

func detectClientType(r *http.Request, explicit string) string {
	for _, candidate := range []string{explicit, r.Header.Get("X-Client-Type")} {
		switch strings.ToLower(strings.TrimSpace(candidate)) {
		case "mobile", "android", "ios":
			return "mobile"
		case "desktop", "windows", "macos", "linux":
			return "desktop"
		}
	}
	ua := strings.ToLower(r.UserAgent())
	if strings.Contains(ua, "privatechat-mobile") ||
		strings.Contains(ua, "android") ||
		strings.Contains(ua, "iphone") ||
		strings.Contains(ua, "ipad") ||
		strings.Contains(ua, "dart/") {
		return "mobile"
	}
	return "desktop"
}

func friendlyDeviceName(r *http.Request) string {
	if custom := strings.TrimSpace(r.Header.Get("X-Device-Name")); custom != "" {
		clean := strings.Map(func(ch rune) rune {
			if ch < 32 {
				return -1
			}
			return ch
		}, custom)
		if runes := []rune(clean); len(runes) > 48 {
			clean = string(runes[:48])
		}
		if clean != "" {
			return clean
		}
	}
	origin := strings.ToLower(strings.TrimSpace(r.Header.Get("Origin")))
	ua := strings.ToLower(r.UserAgent())
	osLabel := "桌面端"
	switch {
	case strings.Contains(ua, "windows"):
		osLabel = "Windows"
	case strings.Contains(ua, "mac os") || strings.Contains(ua, "macintosh"):
		osLabel = "macOS"
	case strings.Contains(ua, "android"):
		osLabel = "Android"
	case strings.Contains(ua, "iphone") || strings.Contains(ua, "ipad"):
		osLabel = "iOS"
	case strings.Contains(ua, "linux"):
		osLabel = "Linux"
	}
	if strings.HasPrefix(origin, "tauri://") || strings.Contains(origin, "tauri.localhost") {
		return "PrivateChat " + osLabel + " 桌面客户端"
	}
	browser := ""
	switch {
	case strings.Contains(ua, "edg/"):
		browser = "Edge"
	case strings.Contains(ua, "chrome/"):
		browser = "Chrome"
	case strings.Contains(ua, "firefox/"):
		browser = "Firefox"
	case strings.Contains(ua, "safari/"):
		browser = "Safari"
	case strings.Contains(ua, "go-http-client"):
		return "API 客户端"
	}
	if browser != "" {
		return osLabel + " · " + browser
	}
	return "PrivateChat " + osLabel
}

/* ---------------- Self-service Account Security ---------------- */

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	curTok, _ := r.Context().Value(tokenCtxKey).(string)
	pKey := "pwd|" + u.Account
	if s.isLoginBlocked(pKey) {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS", "密码验证失败次数过多，请 5 分钟后再试")
		return
	}
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	if !auth.CheckPassword(u.PasswordHash, req.OldPassword) {
		s.recordLoginFail(pKey)
		writeError(w, http.StatusUnauthorized, "WRONG_PASSWORD", "当前密码不正确")
		return
	}
	s.clearLoginFails(pKey)
	if len(req.NewPassword) < 6 || len(req.NewPassword) > 72 {
		writeError(w, http.StatusBadRequest, "INVALID_PASSWORD", "新密码长度需在 6–72 位之间")
		return
	}
	if req.NewPassword == req.OldPassword {
		writeError(w, http.StatusBadRequest, "SAME_PASSWORD", "新密码不能与旧密码相同")
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "HASH_ERROR", "密码加密失败")
		return
	}
	if err := s.store.UpdateUserPassword(u.ID, hash, false); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "修改密码失败")
		return
	}
	keepHash := auth.HashToken(curTok)
	_, _ = s.store.DeleteOtherSessions(u.ID, keepHash)
	s.hub.KickOtherSessionsWithReason(u.ID, keepHash, "密码已修改，其他设备会话已下线")
	updated, _ := s.store.GetUserByID(u.ID)
	s.enrichUserOwner(updated)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": updated})
}

func (s *Server) handleResetRecoveryKey(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	pKey := "pwd|" + u.Account
	if s.isLoginBlocked(pKey) {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS", "密码验证失败次数过多，请 5 分钟后再试")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	if !auth.CheckPassword(u.PasswordHash, req.Password) {
		s.recordLoginFail(pKey)
		writeError(w, http.StatusUnauthorized, "WRONG_PASSWORD", "当前密码不正确")
		return
	}
	s.clearLoginFails(pKey)
	key := auth.GenerateRecoveryKey()
	recHash, err := auth.HashPassword(auth.NormalizeRecoveryKey(key))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "HASH_ERROR", "生成恢复密钥失败")
		return
	}
	if err := s.store.UpdateUserRecoveryKeyHash(u.ID, recHash); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "保存恢复密钥失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recovery_key": key})
}

// Public password recovery via account + one-time recovery key (rate-limited).
func (s *Server) handleResetPasswordByRecoveryKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Account     string `json:"account"`
		RecoveryKey string `json:"recovery_key"`
		NewPassword string `json:"new_password"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	account := strings.TrimSpace(req.Account)
	ip := clientIP(r)
	lKey := "reset|" + s.loginKey(r, account)
	ipKey := "ip|" + ip
	accKey := "reset_acc|" + strings.ToLower(account)
	if s.isRateExceeded(lKey, 10) || s.isRateExceeded(ipKey, 25) || (account != "" && s.isRateExceeded(accKey, 20)) {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS", "尝试次数过多，请 5 分钟后再试")
		return
	}
	if len(req.NewPassword) < 6 || len(req.NewPassword) > 72 {
		writeError(w, http.StatusBadRequest, "INVALID_PASSWORD", "新密码长度需在 6–72 位之间")
		return
	}
	normKey := auth.NormalizeRecoveryKey(req.RecoveryKey)
	user, err := s.store.GetUserByAccount(account)
	if err != nil || user.RecoveryKeyHash == "" || normKey == "" {
		auth.DummyCheckPassword(normKey)
		s.recordLoginFail(lKey)
		s.recordLoginFail(ipKey)
		if account != "" {
			s.recordLoginFail(accKey)
		}
		writeError(w, http.StatusUnauthorized, "INVALID_RECOVERY", "账号或恢复密钥不正确")
		return
	}
	if !auth.CheckPassword(user.RecoveryKeyHash, normKey) {
		s.recordLoginFail(lKey)
		s.recordLoginFail(ipKey)
		s.recordLoginFail(accKey)
		writeError(w, http.StatusUnauthorized, "INVALID_RECOVERY", "账号或恢复密钥不正确")
		return
	}
	s.clearLoginFails(lKey)
	s.clearLoginFails(accKey)
	if user.IsBanned {
		writeError(w, http.StatusForbidden, "BANNED", "该账号已被封禁，无法重置密码")
		return
	}

	newHash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "HASH_ERROR", "密码加密失败")
		return
	}
	if err := s.store.UpdateUserPassword(user.ID, newHash, false); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "重置密码失败")
		return
	}
	// Rotate recovery key immediately after use so old key cannot be replayed
	nextKey := auth.GenerateRecoveryKey()
	nextRecHash, err := auth.HashPassword(auth.NormalizeRecoveryKey(nextKey))
	if err == nil {
		_ = s.store.UpdateUserRecoveryKeyHash(user.ID, nextRecHash)
	}
	_, _ = s.store.DeleteAllUserSessions(user.ID)
	_ = s.store.RevokeBotConsoleSessionsForUser(user.ID)
	s.sfu.LeaveAll(user.ID)
	s.hub.KickUser(user.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"new_recovery_key": nextKey,
	})
}

func (s *Server) handleDeleteSelfAccount(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	pKey := "pwd|" + u.Account
	if s.isLoginBlocked(pKey) {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS", "密码验证失败次数过多，请 5 分钟后再试")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	if !auth.CheckPassword(u.PasswordHash, req.Password) {
		s.recordLoginFail(pKey)
		writeError(w, http.StatusUnauthorized, "WRONG_PASSWORD", "当前密码不正确")
		return
	}
	s.clearLoginFails(pKey)
	if u.ID == s.store.EnsureServerOwnerID() {
		writeError(w, http.StatusConflict, "OWNER_PROTECTED", "服主账号不能直接注销，请先在服主管理中心转让服主身份")
		return
	}
	if u.Role == "superadmin" {
		if n, _ := s.store.CountSuperAdmins(); n <= 1 {
			writeError(w, http.StatusConflict, "LAST_ADMIN", "无法注销最后一个超级管理员账号")
			return
		}
	}
	if owned, _ := s.store.CountGroupsOwnedBy(u.ID); owned > 0 {
		writeError(w, http.StatusConflict, "OWNS_GROUPS", fmt.Sprintf("你仍是 %d 个群的群主，请先转让或解散群聊后再注销", owned))
		return
	}
	s.sfu.LeaveAll(u.ID)
	s.hub.KickUser(u.ID)
	_ = s.store.RevokeBotConsoleSessionsForUser(u.ID)
	s.safeDeleteOwnedAvatarFile(u.AvatarURL, "avatar", u.ID)
	if err := s.store.DeleteUser(u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "注销失败")
		return
	}
	clearSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

/* ---------------- Superadmin Account Management ---------------- */

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	if currentUser(r).Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅超级管理员可管理账号")
		return
	}
	list, err := s.store.ListAdminUsers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取账号列表失败")
		return
	}
	ownerID := s.store.EnsureServerOwnerID()
	for i := range list {
		list[i].Online, list[i].Status = s.hub.UserStatus(list[i].ID, "online")
		list[i].IsServerOwner = list[i].ID == ownerID
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": list, "owner_user_id": ownerID})
}

func (s *Server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	if currentUser(r).Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅超级管理员可添加账号")
		return
	}
	var req struct {
		Account            string `json:"account"`
		Nickname           string `json:"nickname"`
		Password           string `json:"password"`
		Role               string `json:"role"`
		MustChangePassword bool   `json:"must_change_password"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	account := strings.TrimSpace(req.Account)
	if !accountRe.MatchString(account) {
		writeError(w, http.StatusBadRequest, "INVALID_ACCOUNT", "账号需为 3–24 位字母、数字、下划线或点")
		return
	}
	if _, err := s.store.GetUserByAccount(account); err == nil {
		writeError(w, http.StatusConflict, "ACCOUNT_EXISTS", "该账号已存在")
		return
	}
	rawPwd := req.Password
	if rawPwd == "" {
		rawPwd = auth.GenerateCode(10)
	}
	if len(rawPwd) < 6 || len(rawPwd) > 72 {
		writeError(w, http.StatusBadRequest, "INVALID_PASSWORD", "密码长度需在 6–72 位之间")
		return
	}
	nickname := strings.TrimSpace(req.Nickname)
	if nickname == "" {
		nickname = account
	}
	if len([]rune(nickname)) > 24 {
		nickname = string([]rune(nickname)[:24])
	}
	role := "user"
	if req.Role == "superadmin" {
		role = "superadmin"
	}
	hash, err := auth.HashPassword(rawPwd)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "HASH_ERROR", "密码加密失败")
		return
	}
	user, err := s.store.CreateUser(account, hash, nickname, role)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CREATE_FAILED", "创建账号失败")
		return
	}
	if req.MustChangePassword {
		_ = s.store.UpdateUserPassword(user.ID, hash, true)
	}
	recKey := auth.GenerateRecoveryKey()
	if recHash, err := auth.HashPassword(auth.NormalizeRecoveryKey(recKey)); err == nil {
		_ = s.store.UpdateUserRecoveryKeyHash(user.ID, recHash)
	}
	user, _ = s.store.GetUserByID(user.ID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"user":          user,
		"temp_password": rawPwd,
		"recovery_key":  recKey,
	})
}

func (s *Server) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	actor := currentUser(r)
	if actor.Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅超级管理员可修改账号")
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效用户 ID")
		return
	}
	target, err := s.store.GetUserByID(uid)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "用户不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取用户失败")
		return
	}
	var req struct {
		Nickname *string `json:"nickname"`
		Role     *string `json:"role"`
		IsBanned *bool   `json:"is_banned"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	ownerID := s.store.EnsureServerOwnerID()
	if uid == ownerID && actor.ID != ownerID {
		writeError(w, http.StatusForbidden, "OWNER_PROTECTED", "不能修改服主账号")
		return
	}
	if target.Role == "superadmin" {
		demoting := req.Role != nil && *req.Role != "superadmin"
		banning := req.IsBanned != nil && *req.IsBanned
		if demoting || banning {
			if uid == ownerID && (demoting || banning) {
				writeError(w, http.StatusConflict, "OWNER_PROTECTED", "服主不能被封禁或降级，请先转让服主身份")
				return
			}
			if uid == actor.ID && banning {
				writeError(w, http.StatusConflict, "CANNOT_BAN_SELF", "不能封禁当前正在使用的管理员账号")
				return
			}
			if n, _ := s.store.CountSuperAdmins(); n <= 1 {
				writeError(w, http.StatusConflict, "LAST_ADMIN", "至少保留一个可用的超级管理员账号")
				return
			}
		}
	}
	if req.Role != nil && *req.Role != "user" && *req.Role != "superadmin" {
		writeError(w, http.StatusBadRequest, "INVALID_ROLE", "角色仅支持 user 或 superadmin")
		return
	}
	if req.Nickname != nil {
		trimmed := strings.TrimSpace(*req.Nickname)
		if trimmed == "" {
			writeError(w, http.StatusBadRequest, "INVALID_NICKNAME", "昵称不能为空")
			return
		}
		if len([]rune(trimmed)) > 24 {
			trimmed = string([]rune(trimmed)[:24])
		}
		req.Nickname = &trimmed
	}
	updated, err := s.store.UpdateUserByAdmin(uid, req.Nickname, req.Role, req.IsBanned)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "更新失败")
		return
	}
	if updated.IsBanned {
		_, _ = s.store.DeleteAllUserSessions(uid)
		_ = s.store.RevokeBotConsoleSessionsForUser(uid)
		s.sfu.LeaveAll(uid)
		s.hub.KickUser(uid)
	}
	s.hub.UpdateUserMeta(uid, updated.Nickname, updated.AvatarURL, updated.StatusPref)
	s.enrichUserOwner(updated)
	writeJSON(w, http.StatusOK, map[string]any{"user": updated})
}

func (s *Server) handleAdminResetPassword(w http.ResponseWriter, r *http.Request) {
	actor := currentUser(r)
	if actor.Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅超级管理员可重置他人密码")
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效用户 ID")
		return
	}
	if uid == s.store.EnsureServerOwnerID() && actor.ID != uid {
		writeError(w, http.StatusForbidden, "OWNER_PROTECTED", "不能重置服主密码")
		return
	}
	if _, err := s.store.GetUserByID(uid); err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "用户不存在")
		return
	}
	var req struct {
		NewPassword        string `json:"new_password"`
		MustChangePassword *bool  `json:"must_change_password"`
	}
	_ = readJSON(r, &req)
	rawPwd := req.NewPassword
	if rawPwd == "" {
		rawPwd = auth.GenerateCode(10)
	}
	if len(rawPwd) < 6 || len(rawPwd) > 72 {
		writeError(w, http.StatusBadRequest, "INVALID_PASSWORD", "密码长度需在 6–72 位之间")
		return
	}
	mustChange := true
	if req.MustChangePassword != nil {
		mustChange = *req.MustChangePassword
	}
	hash, err := auth.HashPassword(rawPwd)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "HASH_ERROR", "密码加密失败")
		return
	}
	if err := s.store.UpdateUserPassword(uid, hash, mustChange); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "重置密码失败")
		return
	}
	_, _ = s.store.DeleteAllUserSessions(uid)
	_ = s.store.RevokeBotConsoleSessionsForUser(uid)
	s.sfu.LeaveAll(uid)
	s.hub.KickUser(uid)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                   true,
		"temp_password":        rawPwd,
		"must_change_password": mustChange,
	})
}

func (s *Server) handleAdminKickUser(w http.ResponseWriter, r *http.Request) {
	actor := currentUser(r)
	if actor.Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅超级管理员可强制下线用户")
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效用户 ID")
		return
	}
	if uid == s.store.EnsureServerOwnerID() && actor.ID != uid {
		writeError(w, http.StatusForbidden, "OWNER_PROTECTED", "不能强制下线服主")
		return
	}
	n, _ := s.store.DeleteAllUserSessions(uid)
	_ = s.store.RevokeBotConsoleSessionsForUser(uid)
	s.sfu.LeaveAll(uid)
	s.hub.KickUser(uid)
	writeJSON(w, http.StatusOK, map[string]any{"kicked_sessions": n})
}

func (s *Server) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	actor := currentUser(r)
	if actor.Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅超级管理员可删除账号")
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效用户 ID")
		return
	}
	if uid == s.store.EnsureServerOwnerID() {
		writeError(w, http.StatusConflict, "OWNER_PROTECTED", "不能删除服主账号，请先转让服主身份")
		return
	}
	if uid == actor.ID {
		writeError(w, http.StatusConflict, "CANNOT_DELETE_SELF", "不能删除当前登录的管理员账号")
		return
	}
	target, err := s.store.GetUserByID(uid)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "用户不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取用户失败")
		return
	}
	if target.Role == "superadmin" {
		if n, _ := s.store.CountSuperAdmins(); n <= 1 {
			writeError(w, http.StatusConflict, "LAST_ADMIN", "不能删除最后一个超级管理员账号")
			return
		}
	}
	if owned, _ := s.store.CountGroupsOwnedBy(uid); owned > 0 {
		writeError(w, http.StatusConflict, "OWNS_GROUPS", fmt.Sprintf("该用户仍是 %d 个群的群主，请先转让或解散相关群聊后再删除", owned))
		return
	}
	s.sfu.LeaveAll(uid)
	s.hub.KickUser(uid)
	_ = s.store.RevokeBotConsoleSessionsForUser(uid)
	s.safeDeleteOwnedAvatarFile(target.AvatarURL, "avatar", uid)
	if err := s.store.DeleteUser(uid); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "删除账号失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

/* ---------------- Server Owner Dynamic Settings ---------------- */

func (s *Server) handleGetServerSettings(w http.ResponseWriter, r *http.Request) {
	if currentUser(r).Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅服主或管理员可查看服务器配置")
		return
	}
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
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": map[string]any{
			"server_name":         cfg.ServerName,
			"registration_mode":   regMode,
			"single_session":      cfg.SingleSession,
			"enable_web_client":   cfg.EnableWebClient,
			"enable_bot_console":  cfg.EnableBotConsole,
			"msg_ttl_hours":       cfg.MsgTTLHours,
			"media_ttl_hours":     cfg.MediaTTLHours,
			"group_file_ttl_days": cfg.GroupFileTTLDays,
			"keep_releases":       cfg.KeepReleases,
			"max_online_users":    cfg.MaxOnlineUsers,
			"owner_user_id":       s.store.EnsureServerOwnerID(),
		},
	})
}

func (s *Server) handleUpdateServerSettings(w http.ResponseWriter, r *http.Request) {
	if currentUser(r).Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅服主或管理员可修改服务器配置")
		return
	}
	var req struct {
		ServerName       *string `json:"server_name"`
		RegistrationMode *string `json:"registration_mode"`
		SingleSession    *bool   `json:"single_session"`
		EnableWebClient  *bool   `json:"enable_web_client"`
		EnableBotConsole *bool   `json:"enable_bot_console"`
		MsgTTLHours      *int    `json:"msg_ttl_hours"`
		MediaTTLHours    *int    `json:"media_ttl_hours"`
		GroupFileTTLDays *int    `json:"group_file_ttl_days"`
		KeepReleases     *int    `json:"keep_releases"`
		MaxOnlineUsers   *int    `json:"max_online_users"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	s.cfgMu.Lock()
	if req.ServerName != nil {
		name := strings.TrimSpace(*req.ServerName)
		if name != "" {
			if len([]rune(name)) > 32 {
				name = string([]rune(name)[:32])
			}
			s.cfg.ServerName = name
			_ = s.store.SetServerSetting("server_name", name)
		}
	}
	if req.RegistrationMode != nil {
		m := strings.TrimSpace(*req.RegistrationMode)
		if m != "open" && m != "invite" && m != "closed" {
			s.cfgMu.Unlock()
			writeError(w, http.StatusBadRequest, "INVALID_MODE", "注册模式仅支持 open / invite / closed")
			return
		}
		s.cfg.RegistrationMode = m
		s.cfg.AllowPublicRegister = m == "open"
		_ = s.store.SetServerSetting("registration_mode", m)
	}
	if req.SingleSession != nil {
		s.cfg.SingleSession = *req.SingleSession
		_ = s.store.SetServerSetting("single_session", strconv.FormatBool(*req.SingleSession))
	}
	if req.EnableWebClient != nil {
		s.cfg.EnableWebClient = *req.EnableWebClient
		_ = s.store.SetServerSetting("enable_web_client", strconv.FormatBool(*req.EnableWebClient))
	}
	if req.EnableBotConsole != nil {
		s.cfg.EnableBotConsole = *req.EnableBotConsole
		_ = s.store.SetServerSetting("enable_bot_console", strconv.FormatBool(*req.EnableBotConsole))
	}
	if req.MsgTTLHours != nil && *req.MsgTTLHours >= 1 && *req.MsgTTLHours <= 720 {
		s.cfg.MsgTTLHours = *req.MsgTTLHours
		_ = s.store.SetServerSetting("msg_ttl_hours", strconv.Itoa(*req.MsgTTLHours))
	}
	if req.MediaTTLHours != nil && *req.MediaTTLHours >= 1 && *req.MediaTTLHours <= 720 {
		s.cfg.MediaTTLHours = *req.MediaTTLHours
		_ = s.store.SetServerSetting("media_ttl_hours", strconv.Itoa(*req.MediaTTLHours))
	}
	if req.GroupFileTTLDays != nil && *req.GroupFileTTLDays >= 1 && *req.GroupFileTTLDays <= 365 {
		s.cfg.GroupFileTTLDays = *req.GroupFileTTLDays
		_ = s.store.SetServerSetting("group_file_ttl_days", strconv.Itoa(*req.GroupFileTTLDays))
	}
	if req.KeepReleases != nil && *req.KeepReleases >= 1 && *req.KeepReleases <= 20 {
		s.cfg.KeepReleases = *req.KeepReleases
		_ = s.store.SetServerSetting("keep_releases", strconv.Itoa(*req.KeepReleases))
	}
	if req.MaxOnlineUsers != nil && *req.MaxOnlineUsers >= 5 && *req.MaxOnlineUsers <= 2000 {
		s.cfg.MaxOnlineUsers = *req.MaxOnlineUsers
		_ = s.store.SetServerSetting("max_online_users", strconv.Itoa(*req.MaxOnlineUsers))
		s.hub.SetMaxUsers(*req.MaxOnlineUsers)
	}
	cfg := s.cfg
	s.cfgMu.Unlock()

	if req.KeepReleases != nil {
		go func(keep int) { _, _ = s.store.CleanupReleases(keep) }(cfg.KeepReleases)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"settings": map[string]any{
			"server_name":         cfg.ServerName,
			"registration_mode":   cfg.RegistrationMode,
			"single_session":      cfg.SingleSession,
			"enable_web_client":   cfg.EnableWebClient,
			"enable_bot_console":  cfg.EnableBotConsole,
			"msg_ttl_hours":       cfg.MsgTTLHours,
			"media_ttl_hours":     cfg.MediaTTLHours,
			"group_file_ttl_days": cfg.GroupFileTTLDays,
			"keep_releases":       cfg.KeepReleases,
			"max_online_users":    cfg.MaxOnlineUsers,
			"owner_user_id":       s.store.EnsureServerOwnerID(),
		},
	})
}

func (s *Server) handleTransferServerOwner(w http.ResponseWriter, r *http.Request) {
	actor := currentUser(r)
	if actor.ID != s.store.EnsureServerOwnerID() {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅当前服主可转让服主身份")
		return
	}
	var req struct {
		ToUserID int64 `json:"to_user_id"`
	}
	if err := readJSON(r, &req); err != nil || req.ToUserID <= 0 || req.ToUserID == actor.ID {
		writeError(w, http.StatusBadRequest, "BAD_TARGET", "请选择有效的目标用户")
		return
	}
	if err := s.store.SetServerOwnerID(req.ToUserID); err != nil {
		writeError(w, http.StatusBadRequest, "TRANSFER_FAILED", "转让失败：目标用户不存在或已被封禁")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "owner_user_id": req.ToUserID})
}
