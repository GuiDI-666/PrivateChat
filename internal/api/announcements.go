package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"privatechat/internal/store"
)

const maxAnnouncementsPerGroup = 50

func (s *Server) broadcastAnnouncementsUpdated(gid int64) *store.Group {
	g, err := s.store.GetGroupByID(gid)
	if err != nil {
		return nil
	}
	gPub := *g
	gPub.InviteCode = ""
	s.notifyGroupMembers(gid, "group.event", map[string]any{
		"kind":     "announcements_updated",
		"group_id": gid,
		"group":    &gPub,
	})
	s.dispatchGroupBotEvent(gid, "announcement.updated", map[string]any{
		"announcement": g.Announcement,
	})
	return g
}

func (s *Server) handleListGroupAnnouncements(w http.ResponseWriter, r *http.Request) {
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
	list, err := s.store.ListGroupAnnouncements(gid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取群公告列表失败")
		return
	}
	if list == nil {
		list = []store.GroupAnnouncement{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"announcements": list})
}

func (s *Server) handleCreateGroupAnnouncement(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可发布群公告")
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
	if content == "" {
		writeError(w, http.StatusBadRequest, "EMPTY_CONTENT", "请输入群公告内容")
		return
	}
	if len([]rune(content)) > 2000 {
		writeError(w, http.StatusBadRequest, "INVALID_CONTENT", "单条群公告不能超过 2000 字")
		return
	}
	count, err := s.store.CountGroupAnnouncements(gid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "检查公告数量失败")
		return
	}
	if count >= maxAnnouncementsPerGroup {
		writeError(w, http.StatusBadRequest, "ANNOUNCEMENT_LIMIT", fmt.Sprintf("每个群最多保留 %d 条公告，请先删除旧公告", maxAnnouncementsPerGroup))
		return
	}

	ann, err := s.store.CreateGroupAnnouncement(gid, u.ID, title, content, req.Pinned)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "发布群公告失败")
		return
	}
	s.store.AddAuditLog(&gid, u.ID, "create_announcement", &ann.ID, fmt.Sprintf(`{"title":%q,"pinned":%t}`, ann.Title, ann.Pinned))

	preview := content
	if title != "" {
		preview = fmt.Sprintf("【%s】%s", title, content)
	}
	if runes := []rune(preview); len(runes) > 120 {
		preview = string(runes[:120]) + "…"
	}
	s.sendSystemOrBotMessage(gid, nil, "系统", "system", fmt.Sprintf("%s 发布了群公告：%s", u.Nickname, preview), "{}")
	g := s.broadcastAnnouncementsUpdated(gid)
	if g != nil {
		g.MyRole = mem.Role
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"announcement": ann,
		"group":        g,
	})
}

func (s *Server) handleUpdateGroupAnnouncement(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	aid, err := strconv.ParseInt(r.PathValue("aid"), 10, 64)
	if err != nil || aid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效公告 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可修改群公告")
		return
	}
	var req struct {
		Title   *string `json:"title"`
		Content *string `json:"content"`
		Pinned  *bool   `json:"pinned"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	if req.Title != nil && len([]rune(strings.TrimSpace(*req.Title))) > 60 {
		writeError(w, http.StatusBadRequest, "INVALID_TITLE", "公告标题不能超过 60 字")
		return
	}
	if req.Content != nil {
		trimmed := strings.TrimSpace(*req.Content)
		if trimmed == "" {
			writeError(w, http.StatusBadRequest, "EMPTY_CONTENT", "群公告内容不能为空")
			return
		}
		if len([]rune(trimmed)) > 2000 {
			writeError(w, http.StatusBadRequest, "INVALID_CONTENT", "单条群公告不能超过 2000 字")
			return
		}
		req.Content = &trimmed
	}

	ann, err := s.store.UpdateGroupAnnouncement(gid, aid, req.Title, req.Content, req.Pinned)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "群公告不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "更新群公告失败")
		return
	}
	s.store.AddAuditLog(&gid, u.ID, "update_announcement", &ann.ID, fmt.Sprintf(`{"title":%q,"pinned":%t}`, ann.Title, ann.Pinned))
	g := s.broadcastAnnouncementsUpdated(gid)
	if g != nil {
		g.MyRole = mem.Role
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"announcement": ann,
		"group":        g,
	})
}

func (s *Server) handleDeleteGroupAnnouncement(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	aid, err := strconv.ParseInt(r.PathValue("aid"), 10, 64)
	if err != nil || aid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效公告 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可删除群公告")
		return
	}
	err = s.store.DeleteGroupAnnouncement(gid, aid)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "群公告不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "删除群公告失败")
		return
	}
	s.store.AddAuditLog(&gid, u.ID, "delete_announcement", &aid, "{}")
	g := s.broadcastAnnouncementsUpdated(gid)
	if g != nil {
		g.MyRole = mem.Role
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"group": g,
	})
}
