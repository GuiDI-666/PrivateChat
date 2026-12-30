package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"privatechat/internal/store"
)

func (s *Server) handleListGroupMembers(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	if _, err := s.requireGroupRole(gid, u.ID); err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}
	members, err := s.store.ListGroupMembers(gid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取成员失败")
		return
	}
	for i := range members {
		if members[i].UserID != u.ID {
			members[i].Account = ""
		}
		members[i].Online, members[i].Status = s.hub.UserStatus(members[i].UserID, members[i].StatusPref)
	}
	if members == nil {
		members = []store.GroupMember{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (s *Server) handleAddGroupMember(w http.ResponseWriter, r *http.Request) {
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
	if g, err := s.store.GetGroupByID(gid); err == nil && !isAdminRole(mem.Role) {
		gs := parseGroupSettings(g.SettingsJSON)
		if !gs["allow_member_invite"] {
			writeError(w, http.StatusForbidden, "FORBIDDEN", "群主已关闭普通成员邀请权限")
			return
		}
	}
	var req struct {
		UserID int64 `json:"user_id"`
	}
	if err := readJSON(r, &req); err != nil || req.UserID == 0 {
		writeError(w, http.StatusBadRequest, "BAD_TARGET", "无效成员 ID")
		return
	}
	tu, err := s.store.GetUserByID(req.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "USER_NOT_FOUND", "用户不存在")
		return
	}
	if tu.IsBanned {
		writeError(w, http.StatusForbidden, "USER_BANNED", "该账号已被系统封禁，无法拉入群聊")
		return
	}
	if banned, _ := s.store.IsGroupBanned(gid, tu.ID); banned {
		writeError(w, http.StatusForbidden, "GROUP_BANNED", "该用户已被拉黑")
		return
	}
	if _, err := s.store.GetGroupMember(gid, tu.ID); err == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "already_member": true})
		return
	}
	if err := s.store.AddGroupMember(gid, tu.ID, "member"); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "邀请失败")
		return
	}
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "member_joined", "group_id": gid, "user_id": tu.ID})
	s.sendSystemOrBotMessage(gid, nil, "系统", "system", fmt.Sprintf("%s 邀请 %s 加入了群聊", u.Nickname, tu.Nickname), "{}")
	s.dispatchGroupBotEvent(gid, "member.joined", map[string]any{
		"user_id":    tu.ID,
		"nickname":   tu.Nickname,
		"inviter_id": u.ID,
		"via":        "invited",
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleUpdateGroupMember(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	targetUID, err2 := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}
	target, err := s.store.GetGroupMember(gid, targetUID)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "目标不是本群成员")
		return
	}
	var req struct {
		Role       *string `json:"role"`
		CardName   *string `json:"card_name"`
		Title      *string `json:"title"`
		NotifyPref *string `json:"notify_pref"`
		MuteMins   *int64  `json:"mute_mins"` // 0 = unmute, >0 = mute N minutes
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	if req.CardName != nil {
		v := strings.TrimSpace(*req.CardName)
		if runes := []rune(v); len(runes) > 24 {
			v = string(runes[:24])
		}
		req.CardName = &v
	}
	if req.Title != nil {
		v := strings.TrimSpace(*req.Title)
		if runes := []rune(v); len(runes) > 16 {
			v = string(runes[:16])
		}
		req.Title = &v
	}
	if req.NotifyPref != nil {
		switch *req.NotifyPref {
		case "all", "mention", "mute":
		default:
			writeError(w, http.StatusBadRequest, "INVALID_NOTIFY_PREF", "通知偏好无效")
			return
		}
	}
	// Enforce strict authorization before mutating any member field (never silently 200 on forbidden actions)
	if req.NotifyPref != nil && targetUID != u.ID {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "不能修改他人的群通知偏好")
		return
	}
	if !isAdminRole(me.Role) {
		if targetUID != u.ID || req.Title != nil || req.MuteMins != nil || req.Role != nil {
			writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可执行该成员管理操作")
			return
		}
	}
	// Self can update card_name & notify_pref
	var role, card, title, notify *string
	var muteUntil *int64
	if targetUID == u.ID {
		card = req.CardName
		notify = req.NotifyPref
	}
	canManageTarget := isAdminRole(me.Role) && (targetUID == u.ID || me.Role == "owner" || target.Role == "member")
	if isAdminRole(me.Role) {
		if req.CardName != nil && targetUID != u.ID {
			if !canManageTarget {
				writeError(w, http.StatusForbidden, "FORBIDDEN", "无法修改同级或群主的群名片")
				return
			}
			card = req.CardName
		}
		if req.Title != nil {
			if !canManageTarget {
				writeError(w, http.StatusForbidden, "FORBIDDEN", "无法修改同级或群主的头衔")
				return
			}
			title = req.Title
		}
		if req.MuteMins != nil {
			if target.Role == "owner" || (me.Role == "admin" && target.Role == "admin" && targetUID != u.ID) {
				writeError(w, http.StatusForbidden, "FORBIDDEN", "无法禁言同级或群主")
				return
			}
			mins := *req.MuteMins
			if mins < 0 || mins > 43200 {
				writeError(w, http.StatusBadRequest, "INVALID_MUTE", "禁言时长须在 0 到 43200 分钟（30 天）之间")
				return
			}
			v := int64(0)
			if mins > 0 {
				v = time.Now().Unix() + mins*60
			}
			muteUntil = &v
		}
	}
	if req.Role != nil {
		if *req.Role != "admin" && *req.Role != "member" {
			writeError(w, http.StatusBadRequest, "INVALID_ROLE", "仅支持设置 admin 或 member")
			return
		}
		if me.Role != "owner" || target.Role == "owner" {
			writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主可设置管理员")
			return
		}
		role = req.Role
	}

	updated, err := s.store.UpdateGroupMember(gid, targetUID, role, card, title, notify, muteUntil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "UPDATE_FAILED", "更新成员失败")
		return
	}
	if muteUntil != nil {
		action := "unmute_member"
		msg := fmt.Sprintf("%s 已解除 %s 的禁言", u.Nickname, target.Nickname)
		if *muteUntil > 0 {
			action = "mute_member"
			msg = fmt.Sprintf("%s 将 %s 禁言了 %d 分钟", u.Nickname, target.Nickname, *req.MuteMins)
		}
		s.store.AddAuditLog(&gid, u.ID, action, &targetUID, "{}")
		s.sendSystemOrBotMessage(gid, nil, "系统", "system", msg, "{}")
	}
	if targetUID != u.ID {
		updated.Account = ""
	}
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "members_updated", "group_id": gid})
	writeJSON(w, http.StatusOK, map[string]any{"member": updated})
}

func (s *Server) handleKickGroupMember(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	targetUID, err2 := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "权限不足")
		return
	}
	target, err := s.store.GetGroupMember(gid, targetUID)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "成员不存在")
		return
	}
	if target.Role == "owner" || (me.Role == "admin" && target.Role == "admin") {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无法移除同级或群主")
		return
	}
	ban := r.URL.Query().Get("ban") == "1"
	if ban {
		_ = s.store.BanGroupMember(gid, targetUID, u.ID)
	}
	roomID := fmt.Sprintf("group:%d", gid)
	s.sfu.Leave(roomID, targetUID)
	s.hub.LeaveVoiceRoom(roomID, targetUID)
	_ = s.store.RemoveGroupMember(gid, targetUID)
	s.store.AddAuditLog(&gid, u.ID, "kick_member", &targetUID, fmt.Sprintf(`{"ban":%v}`, ban))
	s.hub.SendToUser(targetUID, "group.event", "", map[string]any{"kind": "kicked", "group_id": gid})
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "members_updated", "group_id": gid})
	s.sendSystemOrBotMessage(gid, nil, "系统", "system", fmt.Sprintf("%s 将 %s 移出了群聊", u.Nickname, target.Nickname), "{}")
	s.dispatchGroupBotEvent(gid, "member.left", map[string]any{
		"user_id":  targetUID,
		"nickname": target.Nickname,
		"actor_id": u.ID,
		"banned":   ban,
		"reason":   "kicked",
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListGroupBans(w http.ResponseWriter, r *http.Request) {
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
	list, err := s.store.ListGroupBans(gid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取黑名单失败")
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

func (s *Server) handleUnbanGroupMember(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	uid, err2 := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "权限不足")
		return
	}
	if err := s.store.UnbanGroupMember(gid, uid); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "解除拉黑失败")
		return
	}
	s.store.AddAuditLog(&gid, u.ID, "unban_member", &uid, "{}")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListGroupJoinRequests(w http.ResponseWriter, r *http.Request) {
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
	list, err := s.store.ListGroupJoinRequests(gid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取申请失败")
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

func (s *Server) handleListMyPendingGroupJoinRequests(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	list, err := s.store.ListPendingGroupJoinRequestsForAdmin(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取待审批入群申请失败")
		return
	}
	for i := range list {
		list[i].User.Account = ""
		list[i].User.Online, list[i].User.Status = s.hub.UserStatus(list[i].User.ID, list[i].User.StatusPref)
	}
	if list == nil {
		list = []store.GroupJoinRequest{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": list})
}

func (s *Server) handleRespondGroupJoinRequest(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	rid, err2 := strconv.ParseInt(r.PathValue("rid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "权限不足")
		return
	}
	var req struct {
		Accept bool `json:"accept"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	uid, err := s.store.HandleGroupJoinRequest(rid, gid, u.ID, req.Accept)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "申请不存在")
		return
	}
	if errors.Is(err, store.ErrRequestAlreadyHandled) {
		writeError(w, http.StatusConflict, "ALREADY_HANDLED", "该入群申请已被处理")
		return
	}
	if errors.Is(err, store.ErrApplicantBanned) {
		writeError(w, http.StatusForbidden, "USER_BANNED", "申请人账号已被系统封禁，申请已自动拒绝")
		return
	}
	if errors.Is(err, store.ErrApplicantGroupBanned) {
		writeError(w, http.StatusForbidden, "GROUP_BANNED", "申请人已在群黑名单中，申请已自动拒绝")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "处理失败")
		return
	}
	groupName := ""
	if grp, gerr := s.store.GetGroupByID(gid); gerr == nil {
		groupName = grp.Name
	}
	s.notifyGroupAdmins(gid, "group.event", map[string]any{
		"kind":     "join_requests_updated",
		"group_id": gid,
	})
	s.hub.SendToUser(uid, "group.event", "", map[string]any{
		"kind":       "join_request_handled",
		"group_id":   gid,
		"group_name": groupName,
		"accepted":   req.Accept,
	})
	if req.Accept {
		s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "member_joined", "group_id": gid, "user_id": uid})
		if tu, err := s.store.GetUserByID(uid); err == nil {
			s.sendSystemOrBotMessage(gid, nil, "系统", "system", fmt.Sprintf("%s 已通过审批加入群聊", tu.Nickname), "{}")
			s.dispatchGroupBotEvent(gid, "member.joined", map[string]any{
				"user_id":  tu.ID,
				"nickname": tu.Nickname,
				"via":      "approval",
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
