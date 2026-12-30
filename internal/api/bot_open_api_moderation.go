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
	"privatechat/internal/store"
)

func (s *Server) handleBotGroupMembers(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "read_members") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 read_members 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 请求频率超出每分钟限流阈值")
		return
	}
	members, err := s.store.ListGroupMembers(b.GroupID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取成员失败")
		return
	}
	for i := range members {
		members[i].Account = ""
		members[i].Online, members[i].Status = s.hub.UserStatus(members[i].UserID, members[i].StatusPref)
	}
	if members == nil {
		members = []store.GroupMember{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (s *Server) handleBotMuteMember(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "mute") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 mute 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出每分钟限流阈值")
		return
	}
	var req struct {
		UserID   int64  `json:"user_id"`
		MuteMins int64  `json:"mute_mins"`
		Reason   string `json:"reason"`
	}
	if err := readJSON(r, &req); err != nil || req.UserID <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "参数无效")
		return
	}
	target, err := s.store.GetGroupMember(b.GroupID, req.UserID)
	if err != nil || isAdminRole(target.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无法禁言群主、管理员或非本群成员")
		return
	}
	if req.MuteMins < 0 || req.MuteMins > 43200 {
		writeError(w, http.StatusBadRequest, "INVALID_MUTE", "禁言时长须在 0 到 43200 分钟之间")
		return
	}
	var until int64
	if req.MuteMins > 0 {
		until = time.Now().Unix() + req.MuteMins*60
	}
	if _, err := s.store.UpdateGroupMember(b.GroupID, req.UserID, nil, nil, nil, nil, &until); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "操作失败")
		return
	}
	reason := clampRunesText(req.Reason, 100)
	action := "bot_unmute_member"
	sysMsg := fmt.Sprintf("机器人 %s 已解除 %s 的禁言", b.Name, target.Nickname)
	if req.MuteMins > 0 {
		action = "bot_mute_member"
		sysMsg = fmt.Sprintf("机器人 %s 将 %s 禁言了 %d 分钟%s", b.Name, target.Nickname, req.MuteMins, formatOptionalNote(reason))
	}
	s.store.AddAuditLog(&b.GroupID, b.CreatedBy, action, &req.UserID, fmt.Sprintf(`{"bot_id":%d,"mins":%d,"reason":%q}`, b.ID, req.MuteMins, reason))
	s.sendSystemOrBotMessage(b.GroupID, nil, "系统", "system", sysMsg, "{}")
	s.notifyGroupMembers(b.GroupID, "group.event", map[string]any{"kind": "members_updated", "group_id": b.GroupID})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mute_until": until})
}

func (s *Server) handleBotKickMember(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "kick") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 kick 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	var req struct {
		UserID int64  `json:"user_id"`
		Ban    bool   `json:"ban"`
		Reason string `json:"reason"`
	}
	if err := readJSON(r, &req); err != nil || req.UserID <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "参数无效")
		return
	}
	target, err := s.store.GetGroupMember(b.GroupID, req.UserID)
	if err != nil || isAdminRole(target.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无法移出群主、管理员或非本群成员")
		return
	}
	if req.Ban {
		_ = s.store.BanGroupMember(b.GroupID, req.UserID, b.CreatedBy)
	}
	roomID := fmt.Sprintf("group:%d", b.GroupID)
	s.sfu.Leave(roomID, req.UserID)
	s.hub.LeaveVoiceRoom(roomID, req.UserID)
	_ = s.store.RemoveGroupMember(b.GroupID, req.UserID)
	reason := clampRunesText(req.Reason, 100)
	s.store.AddAuditLog(&b.GroupID, b.CreatedBy, "bot_kick_member", &req.UserID, fmt.Sprintf(`{"bot_id":%d,"ban":%t,"reason":%q}`, b.ID, req.Ban, reason))
	s.hub.SendToUser(req.UserID, "group.event", "", map[string]any{"kind": "kicked", "group_id": b.GroupID})
	s.notifyGroupMembers(b.GroupID, "group.event", map[string]any{"kind": "members_updated", "group_id": b.GroupID})
	s.sendSystemOrBotMessage(b.GroupID, nil, "系统", "system", fmt.Sprintf("机器人 %s 将 %s 移出了群聊%s", b.Name, target.Nickname, formatOptionalNote(reason)), "{}")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleBotListBans(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "kick") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 kick 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 请求频率超出限流阈值")
		return
	}
	list, err := s.store.ListGroupBans(b.GroupID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取黑名单失败")
		return
	}
	for i := range list {
		list[i].Account = ""
	}
	if list == nil {
		list = []store.PublicUser{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"bans": list})
}

func (s *Server) handleBotUnbanMember(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "kick") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 kick 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	if err != nil || uid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效用户 ID")
		return
	}
	if err := s.store.UnbanGroupMember(b.GroupID, uid); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "解除拉黑失败")
		return
	}
	s.store.AddAuditLog(&b.GroupID, b.CreatedBy, "bot_unban_member", &uid, fmt.Sprintf(`{"bot_id":%d}`, b.ID))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleBotUpdateMember(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_members") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_members 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	var req struct {
		UserID   int64   `json:"user_id"`
		CardName *string `json:"card_name"`
		Title    *string `json:"title"`
	}
	if err := readJSON(r, &req); err != nil || req.UserID <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "参数无效")
		return
	}
	target, err := s.store.GetGroupMember(b.GroupID, req.UserID)
	if err != nil || isAdminRole(target.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无法修改群主、管理员或非本群成员的资料")
		return
	}
	if req.CardName != nil {
		v := clampRunesText(*req.CardName, 24)
		req.CardName = &v
	}
	if req.Title != nil {
		v := clampRunesText(*req.Title, 16)
		req.Title = &v
	}
	updated, err := s.store.UpdateGroupMember(b.GroupID, req.UserID, nil, req.CardName, req.Title, nil, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "更新成员失败")
		return
	}
	updated.Account = ""
	s.notifyGroupMembers(b.GroupID, "group.event", map[string]any{"kind": "members_updated", "group_id": b.GroupID})
	writeJSON(w, http.StatusOK, map[string]any{"member": updated})
}

func (s *Server) handleBotListJoinRequests(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_requests") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_requests 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 请求频率超出限流阈值")
		return
	}
	list, err := s.store.ListGroupJoinRequests(b.GroupID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取入群申请失败")
		return
	}
	for i := range list {
		list[i].User.Account = ""
	}
	if list == nil {
		list = []store.GroupJoinRequest{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": list})
}

func (s *Server) handleBotHandleJoinRequest(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_requests") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_requests 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	rid, err := strconv.ParseInt(r.PathValue("rid"), 10, 64)
	if err != nil || rid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效申请 ID")
		return
	}
	var req struct {
		Accept bool `json:"accept"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	uid, err := s.store.HandleGroupJoinRequest(rid, b.GroupID, b.CreatedBy, req.Accept)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "入群申请不存在")
		return
	}
	if errors.Is(err, store.ErrRequestAlreadyHandled) {
		writeError(w, http.StatusConflict, "ALREADY_HANDLED", "该入群申请已被处理")
		return
	}
	if errors.Is(err, store.ErrApplicantBanned) || errors.Is(err, store.ErrApplicantGroupBanned) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "申请人已被封禁或拉黑，已自动拒绝")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "审批处理失败")
		return
	}
	g, _ := s.store.GetGroupByID(b.GroupID)
	gName := ""
	if g != nil {
		gName = g.Name
	}
	s.store.AddAuditLog(&b.GroupID, b.CreatedBy, "bot_handle_join_request", &uid, fmt.Sprintf(`{"bot_id":%d,"accept":%t}`, b.ID, req.Accept))
	s.notifyGroupAdmins(b.GroupID, "group.event", map[string]any{"kind": "join_requests_updated", "group_id": b.GroupID})
	s.hub.SendToUser(uid, "group.event", "", map[string]any{
		"kind":       "join_request_handled",
		"group_id":   b.GroupID,
		"group_name": gName,
		"accepted":   req.Accept,
	})
	if req.Accept {
		s.notifyGroupMembers(b.GroupID, "group.event", map[string]any{"kind": "member_joined", "group_id": b.GroupID, "user_id": uid})
		if tu, uErr := s.store.GetUserByID(uid); uErr == nil {
			s.sendSystemOrBotMessage(b.GroupID, nil, "系统", "system", fmt.Sprintf("机器人 %s 同意了 %s 的入群申请", b.Name, tu.Nickname), "{}")
			s.dispatchGroupBotEvent(b.GroupID, "member.joined", map[string]any{
				"user_id":  tu.ID,
				"nickname": tu.Nickname,
				"via":      "bot_approval",
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user_id": uid, "accepted": req.Accept})
}

func (s *Server) handleBotListAnnouncements(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 请求频率超出限流阈值")
		return
	}
	list, err := s.store.ListGroupAnnouncements(b.GroupID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取公告失败")
		return
	}
	if list == nil {
		list = []store.GroupAnnouncement{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"announcements": list})
}

func (s *Server) handleBotCreateAnnouncement(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_announcements") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_announcements 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	var req struct {
		Title   string `json:"title"`
		Content string `json:"content"`
		Pinned  bool   `json:"pinned"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	title := strings.TrimSpace(req.Title)
	content := strings.TrimSpace(req.Content)
	if len([]rune(title)) > 60 {
		writeError(w, http.StatusBadRequest, "INVALID_TITLE", "公告标题不能超过 60 字")
		return
	}
	if content == "" || len([]rune(content)) > 2000 {
		writeError(w, http.StatusBadRequest, "INVALID_CONTENT", "公告内容须为 1–2000 字")
		return
	}
	if cnt, _ := s.store.CountGroupAnnouncements(b.GroupID); cnt >= maxAnnouncementsPerGroup {
		writeError(w, http.StatusBadRequest, "ANNOUNCEMENT_LIMIT", "群公告数量已达上限")
		return
	}
	ann, err := s.store.CreateGroupAnnouncement(b.GroupID, b.CreatedBy, title, content, req.Pinned)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "发布公告失败")
		return
	}
	s.store.AddAuditLog(&b.GroupID, b.CreatedBy, "bot_create_announcement", &ann.ID, fmt.Sprintf(`{"bot_id":%d,"title":%q}`, b.ID, ann.Title))
	preview := content
	if title != "" {
		preview = fmt.Sprintf("【%s】%s", title, content)
	}
	if runes := []rune(preview); len(runes) > 120 {
		preview = string(runes[:120]) + "…"
	}
	s.sendSystemOrBotMessage(b.GroupID, nil, "系统", "system", fmt.Sprintf("机器人 %s 发布了群公告：%s", b.Name, preview), "{}")
	s.broadcastAnnouncementsUpdated(b.GroupID)
	writeJSON(w, http.StatusCreated, map[string]any{"announcement": ann})
}

func (s *Server) handleBotDeleteAnnouncement(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_announcements") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_announcements 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	aid, err := strconv.ParseInt(r.PathValue("aid"), 10, 64)
	if err != nil || aid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效公告 ID")
		return
	}
	if err := s.store.DeleteGroupAnnouncement(b.GroupID, aid); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "群公告不存在")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "删除公告失败")
		return
	}
	s.store.AddAuditLog(&b.GroupID, b.CreatedBy, "bot_delete_announcement", &aid, fmt.Sprintf(`{"bot_id":%d}`, b.ID))
	s.broadcastAnnouncementsUpdated(b.GroupID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleBotListFiles(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 请求频率超出限流阈值")
		return
	}
	files, err := s.store.ListGroupFiles(b.GroupID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取群文件失败")
		return
	}
	usage, _ := s.store.GroupFilesUsageBytes(b.GroupID)
	if files == nil {
		files = []store.FileRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files, "usage_bytes": usage})
}

func (s *Server) handleBotPinFile(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_files") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_files 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	fid := r.PathValue("fid")
	rec, err := s.store.GetFileByID(fid)
	if err != nil || rec.Scope != "group_file" || rec.TargetType != "group" || rec.TargetID != b.GroupID {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "群文件不存在")
		return
	}
	var req struct {
		Pinned bool `json:"pinned"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "参数无效")
		return
	}
	if err := s.store.SetFilePinned(fid, req.Pinned); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "操作失败")
		return
	}
	s.notifyGroupMembers(b.GroupID, "group.event", map[string]any{"kind": "files_updated", "group_id": b.GroupID})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleBotDeleteFile(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_files") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_files 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	fid := r.PathValue("fid")
	rec, err := s.store.GetFileByID(fid)
	if err != nil || rec.Scope != "group_file" || rec.TargetType != "group" || rec.TargetID != b.GroupID {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "群文件不存在")
		return
	}
	if _, err := s.store.DeleteFile(fid); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "删除失败")
		return
	}
	s.store.AddAuditLog(&b.GroupID, b.CreatedBy, "bot_delete_file", nil, fmt.Sprintf(`{"bot_id":%d,"filename":%q}`, b.ID, rec.Filename))
	s.notifyGroupMembers(b.GroupID, "group.event", map[string]any{"kind": "files_updated", "group_id": b.GroupID})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleBotCheckinOverview(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_activities") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_activities 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 请求频率超出限流阈值")
		return
	}
	ov, err := s.store.GetGroupCheckinOverview(b.GroupID, 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取签到概况失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"checkin": ov})
}

func (s *Server) handleBotCreatePoll(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_activities") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_activities 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	var req struct {
		Question     string   `json:"question"`
		Options      []string `json:"options"`
		MultiSelect  bool     `json:"multi_select"`
		Anonymous    bool     `json:"anonymous"`
		DurationMins int      `json:"duration_mins"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "参数无效")
		return
	}
	q := clampRunesText(req.Question, 120)
	var cleanOpts []string
	for _, o := range req.Options {
		o = clampRunesText(o, 60)
		if o != "" {
			cleanOpts = append(cleanOpts, o)
		}
	}
	if q == "" || len(cleanOpts) < 2 || len(cleanOpts) > 10 {
		writeError(w, http.StatusBadRequest, "INVALID_POLL", "投票问题不能为空，且需提供 2–10 个有效选项")
		return
	}
	var expiresAt *int64
	if req.DurationMins > 0 {
		if req.DurationMins > 43200 {
			req.DurationMins = 43200
		}
		v := time.Now().Unix() + int64(req.DurationMins)*60
		expiresAt = &v
	}
	pid := auth.RandomID("gpoll_")
	poll, err := s.store.CreateGroupPoll(pid, b.GroupID, b.CreatedBy, q, cleanOpts, req.MultiSelect, req.Anonymous, expiresAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "创建投票失败")
		return
	}
	pubPoll := poll.SanitizeForViewer(0)
	metaBytes, _ := json.Marshal(map[string]any{"poll": pubPoll})
	msg := s.sendSystemOrBotMessage(b.GroupID, &b.ID, b.Name, "poll", poll.Question, string(metaBytes))
	if msg != nil {
		s.store.SetGroupPollMessageID(poll.ID, msg.ID)
		poll.MessageID = msg.ID
		pubPoll = poll.SanitizeForViewer(0)
		updatedMeta, _ := json.Marshal(map[string]any{"poll": pubPoll})
		_ = s.store.UpdateMessageBodyMeta(msg.ID, poll.Question, string(updatedMeta))
		msg.MetaJSON = string(updatedMeta)
	}
	s.notifyGroupMembers(b.GroupID, "poll.updated", map[string]any{"group_id": b.GroupID, "message_id": poll.MessageID, "poll": pubPoll})
	writeJSON(w, http.StatusCreated, map[string]any{"poll": pubPoll, "message": msg})
}

func (s *Server) handleBotCreateRaffle(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_activities") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_activities 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	var req struct {
		Title       string `json:"title"`
		Prize       string `json:"prize"`
		WinnerCount int    `json:"winner_count"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "参数无效")
		return
	}
	title := clampRunesText(req.Title, 80)
	prize := clampRunesText(req.Prize, 120)
	if title == "" || prize == "" {
		writeError(w, http.StatusBadRequest, "INVALID_RAFFLE", "抽奖标题与奖品描述不能为空")
		return
	}
	wc := req.WinnerCount
	if wc < 1 {
		wc = 1
	}
	if wc > 20 {
		wc = 20
	}
	rid := auth.RandomID("raffle_")
	raffle, err := s.store.CreateGroupRaffle(rid, b.GroupID, b.CreatedBy, title, prize, wc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "创建抽奖失败")
		return
	}
	metaBytes, _ := json.Marshal(map[string]any{"raffle": raffle})
	msg := s.sendSystemOrBotMessage(b.GroupID, &b.ID, b.Name, "raffle", raffle.Title, string(metaBytes))
	if msg != nil {
		s.store.SetGroupRaffleMessageID(raffle.ID, msg.ID)
		raffle.MessageID = msg.ID
		updatedMeta, _ := json.Marshal(map[string]any{"raffle": raffle})
		_ = s.store.UpdateMessageBodyMeta(msg.ID, raffle.Title, string(updatedMeta))
		msg.MetaJSON = string(updatedMeta)
	}
	s.notifyGroupMembers(b.GroupID, "raffle.updated", map[string]any{"group_id": b.GroupID, "message_id": raffle.MessageID, "raffle": raffle})
	writeJSON(w, http.StatusCreated, map[string]any{"raffle": raffle, "message": msg})
}

