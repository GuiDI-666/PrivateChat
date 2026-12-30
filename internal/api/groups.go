package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"privatechat/internal/auth"
	"privatechat/internal/store"
)

func (s *Server) requireGroupRole(groupID, userID int64) (*store.GroupMember, error) {
	return s.store.GetGroupMember(groupID, userID)
}

func isAdminRole(role string) bool {
	return role == "owner" || role == "admin"
}

func (s *Server) notifyGroupMembers(groupID int64, eventType string, payload any) {
	ids, err := s.store.ListGroupMemberIDs(groupID)
	if err != nil {
		return
	}
	s.hub.SendToUsers(ids, eventType, "", payload)
}

func (s *Server) notifyGroupAdmins(groupID int64, eventType string, payload any) {
	ids, err := s.store.ListGroupAdminIDs(groupID)
	if err != nil || len(ids) == 0 {
		return
	}
	s.hub.SendToUsers(ids, eventType, "", payload)
}

func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	groups, err := s.store.ListUserGroups(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取群列表失败")
		return
	}
	if groups == nil {
		groups = []store.Group{}
	}
	for i := range groups {
		if !isAdminRole(groups[i].MyRole) {
			groups[i].InviteCode = ""
			groups[i].PendingRequestsCount = 0
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "EMPTY_NAME", "请输入群名称")
		return
	}
	if len([]rune(name)) > 32 {
		name = string([]rune(name)[:32])
	}
	desc := strings.TrimSpace(req.Description)
	if len([]rune(desc)) > 500 {
		desc = string([]rune(desc)[:500])
	}

	cfg := s.cfgSnapshot()
	var g *store.Group
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		g, err = s.store.CreateGroup(
			auth.GenerateNumericNo(7),
			name,
			desc,
			auth.GenerateCode(8),
			u.ID,
			cfg.MaxGroupQuotaMB*1024*1024,
			cfg.GroupFileTTLDays,
		)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "unique") {
			break
		}
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CREATE_FAILED", "创建群失败")
		return
	}
	// Auto-create built-in group helper bot
	rawTok, _ := auth.GenerateToken(24)
	secret, _ := auth.GenerateToken(24)
	_, _ = s.store.CreateGroupBot(g.ID, "群小助手", auth.HashToken(rawTok), secret, "", "slash_only", `["send_msg"]`, true, u.ID)
	s.store.AddAuditLog(&g.ID, u.ID, "create_group", nil, fmt.Sprintf(`{"name":%q}`, g.Name))
	g.MyRole = "owner"
	s.sendSystemOrBotMessage(g.ID, nil, "系统", "system", fmt.Sprintf("%s 创建了群聊「%s」· 聊天消息 24 小时后自动删除，群文件 %d 天后自动删除。", u.Nickname, g.Name, g.FileTTLDays), "{}")
	writeJSON(w, http.StatusCreated, map[string]any{"group": g})
}

func (s *Server) handleJoinGroup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	joinKey := fmt.Sprintf("join|%s|%d", clientIP(r), u.ID)
	if s.isRateExceeded(joinKey, 15) {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS", "加群尝试过于频繁，请 5 分钟后再试")
		return
	}
	var req struct {
		InviteCode string `json:"invite_code"`
		GroupNo    string `json:"group_no"`
		Reason     string `json:"reason"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	var g *store.Group
	var err error
	viaInvite := false
	if strings.TrimSpace(req.InviteCode) != "" {
		g, err = s.store.GetGroupByInviteCode(req.InviteCode)
		viaInvite = true
	} else if strings.TrimSpace(req.GroupNo) != "" {
		g, err = s.store.GetGroupByNo(req.GroupNo)
	} else {
		writeError(w, http.StatusBadRequest, "MISSING_TARGET", "请输入群号或邀请码")
		return
	}
	if err != nil {
		s.recordLoginFail(joinKey)
		writeError(w, http.StatusNotFound, "GROUP_NOT_FOUND", "未找到对应的群聊")
		return
	}
	s.clearLoginFails(joinKey)
	if banned, _ := s.store.IsGroupBanned(g.ID, u.ID); banned {
		writeError(w, http.StatusForbidden, "GROUP_BANNED", "你已被该群拉黑，无法加入")
		return
	}
	if mem, err := s.store.GetGroupMember(g.ID, u.ID); err == nil {
		g.MyRole = mem.Role
		if !isAdminRole(mem.Role) {
			g.InviteCode = ""
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "already_member", "group": g})
		return
	}
	if viaInvite || g.JoinMode == "open" {
		if err := s.store.AddGroupMember(g.ID, u.ID, "member"); err != nil {
			writeError(w, http.StatusInternalServerError, "DB_ERROR", "加群失败")
			return
		}
		g, _ = s.store.GetGroupByID(g.ID)
		g.MyRole = "member"
		g.InviteCode = ""
		s.notifyGroupMembers(g.ID, "group.event", map[string]any{"kind": "member_joined", "group_id": g.ID, "user_id": u.ID})
		s.sendSystemOrBotMessage(g.ID, nil, "系统", "system", fmt.Sprintf("%s 加入了群聊", u.Nickname), "{}")
		if strings.TrimSpace(g.WelcomeMsg) != "" {
			s.sendSystemOrBotMessage(g.ID, nil, "群小助手", "text", fmt.Sprintf("@%s %s", u.Nickname, g.WelcomeMsg), "{}")
		}
		via := "open"
		if viaInvite {
			via = "invite"
		}
		s.dispatchGroupBotEvent(g.ID, "member.joined", map[string]any{
			"user_id":  u.ID,
			"nickname": u.Nickname,
			"via":      via,
		})
		writeJSON(w, http.StatusOK, map[string]any{"status": "joined", "group": g})
		return
	}
	if g.JoinMode == "invite" {
		writeError(w, http.StatusForbidden, "INVITE_ONLY", "该群仅允许通过邀请码加入")
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if len([]rune(reason)) > 120 {
		reason = string([]rune(reason)[:120])
	}
	if err := s.store.CreateGroupJoinRequest(g.ID, u.ID, reason); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "提交加群申请失败")
		return
	}
	s.notifyGroupAdmins(g.ID, "group.event", map[string]any{
		"kind":           "join_request",
		"group_id":       g.ID,
		"group_name":     g.Name,
		"group_no":       g.GroupNo,
		"applicant_id":   u.ID,
		"applicant_name": u.Nickname,
		"reason":         reason,
	})
	s.dispatchGroupBotEvent(g.ID, "join_request.created", map[string]any{
		"applicant_id":   u.ID,
		"applicant_name": u.Nickname,
		"reason":         reason,
	})
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "pending", "group_id": g.ID})
}

func (s *Server) handleGetGroup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}
	g, err := s.store.GetGroupByID(gid)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "群不存在")
		return
	}
	g.MyRole = mem.Role
	if !isAdminRole(mem.Role) {
		g.InviteCode = ""
		g.PendingRequestsCount = 0
	}
	usage, _ := s.store.GroupFilesUsageBytes(gid)
	writeJSON(w, http.StatusOK, map[string]any{
		"group":      g,
		"file_usage": usage,
	})
}

func (s *Server) handleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可修改群设置")
		return
	}
	var req struct {
		Name           *string `json:"name"`
		AvatarURL      *string `json:"avatar_url"`
		Description    *string `json:"description"`
		Announcement   *string `json:"announcement"`
		JoinMode       *string `json:"join_mode"`
		WelcomeMsg     *string `json:"welcome_msg"`
		MuteAll        *bool   `json:"mute_all"`
		FileTTLDays    *int    `json:"file_ttl_days"`
		FileQuotaBytes *int64  `json:"file_quota_bytes"`
		SettingsJSON   *string `json:"settings_json"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	prev, err := s.store.GetGroupByID(gid)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "群不存在")
		return
	}
	if req.AvatarURL != nil {
		av, ok := s.validateOwnedAvatarURL(*req.AvatarURL, "group_avatar", gid)
		if !ok {
			writeError(w, http.StatusBadRequest, "INVALID_AVATAR", "群头像地址无效或不属于本群")
			return
		}
		req.AvatarURL = &av
	}
	if req.Description != nil && len([]rune(*req.Description)) > 500 {
		writeError(w, http.StatusBadRequest, "INVALID_DESC", "群简介不能超过 500 字")
		return
	}
	if req.Announcement != nil && len([]rune(*req.Announcement)) > 2000 {
		writeError(w, http.StatusBadRequest, "INVALID_ANNOUNCEMENT", "群公告不能超过 2000 字")
		return
	}
	if req.WelcomeMsg != nil && len([]rune(*req.WelcomeMsg)) > 500 {
		writeError(w, http.StatusBadRequest, "INVALID_WELCOME", "入群欢迎语不能超过 500 字")
		return
	}
	if req.SettingsJSON != nil && strings.TrimSpace(*req.SettingsJSON) != "" {
		raw := strings.TrimSpace(*req.SettingsJSON)
		var check map[string]any
		if len(raw) > 4096 || json.Unmarshal([]byte(raw), &check) != nil {
			writeError(w, http.StatusBadRequest, "INVALID_SETTINGS", "群配置格式无效")
			return
		}
	}
	if req.FileQuotaBytes != nil {
		maxQuota := s.cfgSnapshot().MaxGroupQuotaMB * 1024 * 1024
		if maxQuota < 2048*1024*1024 {
			maxQuota = 2048 * 1024 * 1024
		}
		if *req.FileQuotaBytes < 10*1024*1024 || *req.FileQuotaBytes > maxQuota {
			writeError(w, http.StatusBadRequest, "INVALID_QUOTA", "群文件配额超出允许范围")
			return
		}
	}
	g, err := s.store.UpdateGroup(gid, req.Name, req.AvatarURL, req.Description, req.Announcement, req.JoinMode, nil, req.WelcomeMsg, req.MuteAll, req.FileTTLDays, req.FileQuotaBytes)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "UPDATE_FAILED", "更新群设置失败")
		return
	}
	if req.AvatarURL != nil && prev.AvatarURL != *req.AvatarURL {
		s.safeDeleteOwnedAvatarFile(prev.AvatarURL, "group_avatar", gid)
	}
	if req.SettingsJSON != nil && strings.TrimSpace(*req.SettingsJSON) != "" {
		_ = s.store.UpdateGroupSettingsJSON(gid, *req.SettingsJSON)
		g.SettingsJSON = *req.SettingsJSON
	}

	// Only record & broadcast system notices for fields that actually changed
	var changed []string
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" && strings.TrimSpace(*req.Name) != prev.Name {
		changed = append(changed, "name")
		s.sendSystemOrBotMessage(gid, nil, "系统", "system", fmt.Sprintf("%s 将群名称修改为「%s」", u.Nickname, g.Name), "{}")
	}
	if req.MuteAll != nil && *req.MuteAll != prev.MuteAll {
		changed = append(changed, "mute_all")
		msg := "已开启全员禁言"
		if !*req.MuteAll {
			msg = "已解除全员禁言"
		}
		s.sendSystemOrBotMessage(gid, nil, "系统", "system", fmt.Sprintf("%s %s", u.Nickname, msg), "{}")
	}
	if req.Announcement != nil && strings.TrimSpace(*req.Announcement) != strings.TrimSpace(prev.Announcement) {
		changed = append(changed, "announcement")
		ann := strings.TrimSpace(*req.Announcement)
		if ann == "" {
			_ = s.store.ClearGroupAnnouncements(gid)
			s.sendSystemOrBotMessage(gid, nil, "系统", "system", fmt.Sprintf("%s 清空了群公告", u.Nickname), "{}")
		} else {
			_, _ = s.store.CreateGroupAnnouncement(gid, u.ID, "", ann, true)
			s.sendSystemOrBotMessage(gid, nil, "系统", "system", fmt.Sprintf("%s 发布了新群公告：%s", u.Nickname, ann), "{}")
		}
		if refreshed, rerr := s.store.GetGroupByID(gid); rerr == nil {
			refreshed.MyRole = mem.Role
			g = refreshed
		}
	}
	if req.Description != nil && *req.Description != prev.Description {
		changed = append(changed, "description")
	}
	if req.WelcomeMsg != nil && *req.WelcomeMsg != prev.WelcomeMsg {
		changed = append(changed, "welcome_msg")
	}
	if req.JoinMode != nil && *req.JoinMode != prev.JoinMode {
		changed = append(changed, "join_mode")
	}
	if req.FileTTLDays != nil && *req.FileTTLDays != prev.FileTTLDays {
		changed = append(changed, "file_ttl_days")
	}
	if req.FileQuotaBytes != nil && *req.FileQuotaBytes != prev.FileQuotaBytes {
		changed = append(changed, "file_quota_bytes")
	}
	if req.SettingsJSON != nil && *req.SettingsJSON != prev.SettingsJSON {
		changed = append(changed, "settings")
	}
	if req.AvatarURL != nil && *req.AvatarURL != prev.AvatarURL {
		changed = append(changed, "avatar")
	}
	metaChanged, _ := json.Marshal(map[string]any{"fields": changed})
	s.store.AddAuditLog(&gid, u.ID, "update_group", nil, string(metaChanged))
	// Strip admin-only InviteCode before broadcasting group snapshot to all members
	gPub := *g
	gPub.InviteCode = ""
	gPub.MyRole = ""
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "updated", "group_id": gid, "group": &gPub})
	g.MyRole = mem.Role
	writeJSON(w, http.StatusOK, map[string]any{"group": g})
}

func parseGroupSettings(raw string) map[string]bool {
	out := map[string]bool{
		"allow_member_invite":          true,
		"allow_at_all":                 false,
		"allow_member_file_upload":     true,
		"allow_member_file_delete_any": false,
	}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	var m map[string]bool
	if err := json.Unmarshal([]byte(raw), &m); err == nil {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func (s *Server) handleUnmuteAllMembers(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可操作")
		return
	}
	_ = s.store.UnmuteAllGroupMembers(gid)
	off := false
	_, _ = s.store.UpdateGroup(gid, nil, nil, nil, nil, nil, nil, nil, &off, nil, nil)
	s.store.AddAuditLog(&gid, u.ID, "unmute_all", nil, "{}")
	s.sendSystemOrBotMessage(gid, nil, "系统", "system", fmt.Sprintf("%s 解除了全群及所有成员禁言", u.Nickname), "{}")
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "members_updated", "group_id": gid})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleClearGroupMessages(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil || mem.Role != "owner" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主可清空服务端群聊天记录")
		return
	}
	n, err := s.store.ClearGroupMessages(gid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "清空失败")
		return
	}
	s.store.ClearDailyCheckinCards(gid)
	s.store.AddAuditLog(&gid, u.ID, "clear_messages", nil, fmt.Sprintf(`{"deleted":%d}`, n))
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "messages_cleared", "group_id": gid})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
}

func (s *Server) handleResetGroupInvite(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可重置邀请码")
		return
	}
	code := auth.GenerateCode(8)
	g, err := s.store.UpdateGroup(gid, nil, nil, nil, nil, nil, &code, nil, nil, nil, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "重置邀请码失败")
		return
	}
	s.store.AddAuditLog(&gid, u.ID, "reset_invite_code", nil, "{}")
	writeJSON(w, http.StatusOK, map[string]any{"invite_code": g.InviteCode})
}

func (s *Server) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil || mem.Role != "owner" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主可解散群聊")
		return
	}
	memberIDs, _ := s.store.ListGroupMemberIDs(gid)
	groupBots, _ := s.store.ListGroupBots(gid)
	// Cleanly kick members from dissolved group's voice room, stop pending reminders, and disconnect group bots
	roomID := fmt.Sprintf("group:%d", gid)
	for _, mid := range memberIDs {
		s.sfu.Leave(roomID, mid)
		s.hub.LeaveVoiceRoom(roomID, mid)
	}
	if s.bots != nil {
		s.bots.CancelGroupReminders(gid)
	}
	for _, gb := range groupBots {
		s.closeBotConns(gb.ID)
	}
	_ = s.store.RevokeBotConsoleSessionsForGroup(gid)
	if err := s.store.DeleteGroup(gid); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "解散群失败")
		return
	}
	s.hub.SendToUsers(memberIDs, "group.event", "", map[string]any{"kind": "dissolved", "group_id": gid})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleLeaveGroup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}
	if mem.Role == "owner" {
		writeError(w, http.StatusBadRequest, "OWNER_CANNOT_LEAVE", "群主请先转让群主身份或解散群聊")
		return
	}
	roomID := fmt.Sprintf("group:%d", gid)
	s.sfu.Leave(roomID, u.ID)
	s.hub.LeaveVoiceRoom(roomID, u.ID)
	_ = s.store.RemoveGroupMember(gid, u.ID)
	// Sync leaving user's other concurrent devices (e.g. desktop alongside mobile)
	s.hub.SendToUser(u.ID, "group.event", "", map[string]any{"kind": "left", "group_id": gid})
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "member_left", "group_id": gid, "user_id": u.ID})
	s.sendSystemOrBotMessage(gid, nil, "系统", "system", fmt.Sprintf("%s 退出了群聊", u.Nickname), "{}")
	s.dispatchGroupBotEvent(gid, "member.left", map[string]any{
		"user_id":  u.ID,
		"nickname": u.Nickname,
		"reason":   "left",
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTransferGroup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil || mem.Role != "owner" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主可转让群")
		return
	}
	var req struct {
		ToUserID int64 `json:"to_user_id"`
	}
	if err := readJSON(r, &req); err != nil || req.ToUserID == 0 || req.ToUserID == u.ID {
		writeError(w, http.StatusBadRequest, "INVALID_TARGET", "请选择有效的群成员")
		return
	}
	if _, err := s.store.GetGroupMember(gid, req.ToUserID); err != nil {
		writeError(w, http.StatusNotFound, "NOT_MEMBER", "目标不是本群成员")
		return
	}
	if err := s.store.TransferGroupOwner(gid, u.ID, req.ToUserID); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "转让失败")
		return
	}
	s.store.AddAuditLog(&gid, u.ID, "transfer_owner", &req.ToUserID, "{}")
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "members_updated", "group_id": gid})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListGroupAudit(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "权限不足")
		return
	}
	logs, err := s.store.ListAuditLogs(gid, 40)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取日志失败")
		return
	}
	if logs == nil {
		logs = []store.AuditLog{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}
