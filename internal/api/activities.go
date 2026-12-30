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

/* ---------------- Group Check-in ---------------- */

func (s *Server) ensureDailyCheckinCard(gid int64) (*store.CheckinCardView, *store.Message, bool, error) {
	date, existingMsgID, shouldCreate, err := s.store.ClaimDailyCheckinCard(gid)
	if err != nil {
		return nil, nil, false, err
	}
	if !shouldCreate {
		card, err := s.store.GetDailyCheckinCard(gid, date)
		if err != nil {
			return nil, nil, false, err
		}
		var msg *store.Message
		if existingMsgID > 0 {
			if m, gErr := s.store.GetMessageByID(existingMsgID); gErr == nil {
				msg = m
			}
		}
		return card, msg, false, nil
	}

	card, err := s.store.GetDailyCheckinCard(gid, date)
	if err != nil {
		s.store.ReleaseDailyCheckinCard(gid, date)
		return nil, nil, false, err
	}
	title := fmt.Sprintf("每日群签到 · %s", date)
	metaBytes, _ := json.Marshal(map[string]any{"checkin": card})
	botID := s.store.GetBuiltinBotID(gid)
	msg := s.sendSystemOrBotMessage(gid, botID, "群小助手", "checkin", title, string(metaBytes))
	if msg == nil {
		s.store.ReleaseDailyCheckinCard(gid, date)
		return nil, nil, false, errors.New("failed to create check-in card message")
	}
	s.store.SetDailyCheckinCardMessageID(gid, date, msg.ID)
	card.MessageID = msg.ID
	updatedMeta, _ := json.Marshal(map[string]any{"checkin": card})
	_ = s.store.UpdateMessageBodyMeta(msg.ID, title, string(updatedMeta))
	msg.MetaJSON = string(updatedMeta)
	s.notifyGroupMembers(gid, "checkin.updated", map[string]any{
		"group_id":   gid,
		"message_id": msg.ID,
		"card":       card,
	})
	return card, msg, true, nil
}

func (s *Server) syncDailyCheckinCard(gid int64, entry *store.CheckinEntry) (*store.CheckinCardView, int64) {
	card, _, created, err := s.ensureDailyCheckinCard(gid)
	if err != nil || card == nil {
		card, _ = s.store.GetDailyCheckinCard(gid, "")
	}
	if card == nil {
		return nil, 0
	}
	if !created && card.MessageID > 0 {
		title := fmt.Sprintf("每日群签到 · %s", card.Date)
		metaBytes, _ := json.Marshal(map[string]any{"checkin": card})
		_ = s.store.UpdateMessageBodyMeta(card.MessageID, title, string(metaBytes))
	}
	s.notifyGroupMembers(gid, "checkin.updated", map[string]any{
		"group_id":   gid,
		"entry":      entry,
		"message_id": card.MessageID,
		"card":       card,
	})
	return card, card.MessageID
}

func (s *Server) publishCheckinUpdate(gid int64, displayName string, entry *store.CheckinEntry) *store.CheckinCardView {
	msg := fmt.Sprintf("📅 %s 今日签到成功！连续 %d 天 · +%d 积分（累计 %d）", displayName, entry.Streak, entry.EarnedPoints, entry.Points)
	if entry.Note != "" {
		msg += fmt.Sprintf(" · 「%s」", entry.Note)
	}
	card, _ := s.syncDailyCheckinCard(gid, entry)
	s.sendSystemOrBotMessage(gid, nil, "系统", "system", msg, "{}")
	return card
}

func (s *Server) handleEnsureCheckinCard(w http.ResponseWriter, r *http.Request) {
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
	card, msg, created, err := s.ensureDailyCheckinCard(gid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "检查每日签到卡片失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"created": created,
		"card":    card,
		"message": msg,
	})
}

func (s *Server) handleGetCheckin(w http.ResponseWriter, r *http.Request) {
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
	ov, err := s.store.GetGroupCheckinOverview(gid, u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取签到信息失败")
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleDoCheckin(w http.ResponseWriter, r *http.Request) {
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
	var req struct {
		Note string `json:"note"`
	}
	_ = readJSON(r, &req)
	note := strings.TrimSpace(req.Note)
	if len([]rune(note)) > 40 {
		note = string([]rune(note)[:40])
	}
	// Allow muted members to still check in, but strip free-form broadcast note so mute cannot be bypassed
	if note != "" && !isAdminRole(mem.Role) {
		if g, gErr := s.store.GetGroupByID(gid); gErr == nil && (g.MuteAll || mem.MuteUntil > time.Now().Unix()) {
			note = ""
		}
	}

	entry, err := s.store.DoGroupCheckin(gid, u.ID, note)
	if errors.Is(err, store.ErrAlreadyCheckedIn) {
		writeError(w, http.StatusConflict, "ALREADY_CHECKED_IN", "今天已经签到过啦")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "签到失败")
		return
	}

	card := s.publishCheckinUpdate(gid, u.Nickname, entry)
	s.dispatchGroupBotEvent(gid, "points.updated", map[string]any{
		"user_id":       u.ID,
		"nickname":      u.Nickname,
		"delta":         entry.EarnedPoints,
		"balance_after": entry.Points,
		"reason":        "每日群签到奖励",
		"source":        "checkin",
		"operator_type": "system",
		"operator_id":   0,
		"operator_name": "每日签到",
	})
	writeJSON(w, http.StatusCreated, map[string]any{"entry": entry, "card": card})
}

func (s *Server) handleGetGroupPoints(w http.ResponseWriter, r *http.Request) {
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
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	mine, _ := s.store.GetGroupMemberPoints(gid, u.ID)
	lb, totalMembers, err := s.store.ListGroupPointsLeaderboard(gid, limit, 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取群积分榜失败")
		return
	}
	totalPoints, activeMembers, _ := s.store.GetGroupPointsSummary(gid)
	logs, _ := s.store.ListGroupPointLogs(gid, 0, "", 30, 0)
	if logs == nil {
		logs = []store.PointLogEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"my_points":      mine,
		"leaderboard":    lb,
		"total_members":  totalMembers,
		"active_members": activeMembers,
		"total_points":   totalPoints,
		"logs":           logs,
	})
}

func (s *Server) handleAdminAdjustGroupPoints(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	uid, err2 := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	if err != nil || err2 != nil || gid <= 0 || uid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(me.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可手工调整积分")
		return
	}
	var req struct {
		Delta         int    `json:"delta"`
		Reason        string `json:"reason"`
		AllowNegative bool   `json:"allow_negative"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求参数无效")
		return
	}
	if req.Delta == 0 || req.Delta > store.MaxPointsDelta || req.Delta < -store.MaxPointsDelta {
		writeError(w, http.StatusBadRequest, "INVALID_DELTA", "delta 数值无效")
		return
	}
	reason := clampRunesText(req.Reason, 120)
	if reason == "" {
		reason = "群管理员调整积分"
	}
	entry, _, err := s.store.AdjustGroupMemberPoints(gid, uid, req.Delta, reason, "admin", "user", u.ID, u.Nickname, "", req.AllowNegative)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_MEMBER", "该用户不是当前群成员")
		return
	}
	if errors.Is(err, store.ErrInsufficientPoints) {
		writeError(w, http.StatusConflict, "INSUFFICIENT_POINTS", "该成员积分不足，无法扣除")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "调整积分失败")
		return
	}
	s.store.AddAuditLog(&gid, u.ID, "admin_adjust_points", &uid, fmt.Sprintf(`{"delta":%d,"balance":%d,"reason":%q}`, entry.Delta, entry.BalanceAfter, entry.Reason))
	s.broadcastPointsUpdated(gid, 0, entry)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "points": entry.BalanceAfter, "entry": entry})
}

/* ---------------- Persistent Group Polls ---------------- */

func (s *Server) handleListGroupPolls(w http.ResponseWriter, r *http.Request) {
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
	list, err := s.store.ListGroupPolls(gid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取投票失败")
		return
	}
	for i := range list {
		if sanitized := list[i].SanitizeForViewer(u.ID); sanitized != nil {
			list[i] = *sanitized
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"polls": list})
}

func (s *Server) createAndPublishPoll(gid, creatorID int64, question string, options []string, multiSelect, anonymous bool, expiresHours int) (*store.GroupPollView, error) {
	var expPtr *int64
	if expiresHours > 0 {
		if expiresHours > 720 {
			expiresHours = 720
		}
		v := time.Now().Unix() + int64(expiresHours)*3600
		expPtr = &v
	}
	poll, err := s.store.CreateGroupPoll(auth.RandomID("poll_"), gid, creatorID, question, options, multiSelect, anonymous, expPtr)
	if err != nil {
		return nil, err
	}
	pubPoll := poll.SanitizeForViewer(0)
	metaBytes, _ := json.Marshal(map[string]any{"poll": pubPoll})
	msg := s.sendSystemOrBotMessage(gid, nil, "群小助手", "poll", poll.Question, string(metaBytes))
	if msg != nil {
		s.store.SetGroupPollMessageID(poll.ID, msg.ID)
		poll.MessageID = msg.ID
		pubPoll = poll.SanitizeForViewer(0)
		updatedMeta, _ := json.Marshal(map[string]any{"poll": pubPoll})
		_ = s.store.UpdateMessageBodyMeta(msg.ID, poll.Question, string(updatedMeta))
		s.notifyGroupMembers(gid, "poll.updated", map[string]any{"group_id": gid, "message_id": msg.ID, "poll": pubPoll})
	}
	return poll, nil
}

func (s *Server) handleCreateGroupPoll(w http.ResponseWriter, r *http.Request) {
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
	if g, gErr := s.store.GetGroupByID(gid); gErr == nil && !isAdminRole(mem.Role) {
		if g.MuteAll || mem.MuteUntil > time.Now().Unix() {
			writeError(w, http.StatusForbidden, "MUTED", "当前处于禁言状态，无法发起投票")
			return
		}
	}
	var req struct {
		Question     string   `json:"question"`
		Options      []string `json:"options"`
		MultiSelect  bool     `json:"multi_select"`
		Anonymous    bool     `json:"anonymous"`
		ExpiresHours int      `json:"expires_hours"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	q := strings.TrimSpace(req.Question)
	if q == "" {
		writeError(w, http.StatusBadRequest, "EMPTY_QUESTION", "请输入投票主题")
		return
	}
	if len([]rune(q)) > 120 {
		q = string([]rune(q)[:120])
	}
	var cleanOpts []string
	for _, o := range req.Options {
		o = strings.TrimSpace(o)
		if o != "" {
			if len([]rune(o)) > 40 {
				o = string([]rune(o)[:40])
			}
			cleanOpts = append(cleanOpts, o)
		}
	}
	if len(cleanOpts) < 2 || len(cleanOpts) > 10 {
		writeError(w, http.StatusBadRequest, "INVALID_OPTIONS", "请填写 2–10 个有效选项")
		return
	}
	poll, err := s.createAndPublishPoll(gid, u.ID, q, cleanOpts, req.MultiSelect, req.Anonymous, req.ExpiresHours)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "创建投票失败")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"poll": poll})
}

func (s *Server) broadcastPollUpdated(gid, actorID int64, poll *store.GroupPollView) {
	if poll == nil {
		return
	}
	if !poll.Anonymous || actorID <= 0 {
		pub := poll.SanitizeForViewer(0)
		s.notifyGroupMembers(gid, "poll.updated", map[string]any{
			"group_id":   gid,
			"message_id": poll.MessageID,
			"poll":       pub,
		})
		return
	}
	// For anonymous polls, deliver viewer-personalized votes ONLY to the acting voter's devices
	// and fully masked (-1) votes to all other members so voter privacy stays strictly intact.
	s.hub.SendToUser(actorID, "poll.updated", "", map[string]any{
		"group_id":   gid,
		"message_id": poll.MessageID,
		"poll":       poll.SanitizeForViewer(actorID),
	})
	ids, err := s.store.ListGroupMemberIDs(gid)
	if err != nil {
		return
	}
	others := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id != actorID {
			others = append(others, id)
		}
	}
	if len(others) > 0 {
		s.hub.SendToUsers(others, "poll.updated", "", map[string]any{
			"group_id":   gid,
			"message_id": poll.MessageID,
			"poll":       poll.SanitizeForViewer(0),
		})
	}
}

func (s *Server) handleVoteGroupPoll(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	pid := r.PathValue("pid")
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	if _, err := s.requireGroupRole(gid, u.ID); err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}
	var req struct {
		OptionIndex   *int  `json:"option_index"`
		OptionIndices []int `json:"option_indices"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	indices := req.OptionIndices
	if len(indices) == 0 && req.OptionIndex != nil {
		indices = []int{*req.OptionIndex}
	}
	cur, err := s.store.GetGroupPollByID(pid)
	if err != nil || cur.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "投票不存在")
		return
	}
	updated, err := s.store.VoteGroupPoll(pid, u.ID, indices)
	if errors.Is(err, store.ErrPollClosed) {
		writeError(w, http.StatusBadRequest, "POLL_CLOSED", "该投票已结束")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "VOTE_FAILED", "投票失败")
		return
	}
	pubUpdated := updated.SanitizeForViewer(0)
	if updated.MessageID > 0 {
		metaBytes, _ := json.Marshal(map[string]any{"poll": pubUpdated})
		_ = s.store.UpdateMessageBodyMeta(updated.MessageID, updated.Question, string(metaBytes))
	}
	s.broadcastPollUpdated(gid, u.ID, updated)
	writeJSON(w, http.StatusOK, map[string]any{"poll": updated.SanitizeForViewer(u.ID)})
}

func (s *Server) handleCloseGroupPoll(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	pid := r.PathValue("pid")
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}
	cur, err := s.store.GetGroupPollByID(pid)
	if err != nil || cur.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "投票不存在")
		return
	}
	if cur.CreatorID != u.ID && !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅发起人或管理员可结束投票")
		return
	}
	updated, err := s.store.CloseGroupPoll(pid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "操作失败")
		return
	}
	pubUpdated := updated.SanitizeForViewer(0)
	if updated.MessageID > 0 {
		metaBytes, _ := json.Marshal(map[string]any{"poll": pubUpdated})
		_ = s.store.UpdateMessageBodyMeta(updated.MessageID, updated.Question, string(metaBytes))
	}
	s.broadcastPollUpdated(gid, u.ID, updated)
	writeJSON(w, http.StatusOK, map[string]any{"poll": updated.SanitizeForViewer(u.ID)})
}

/* ---------------- Group Raffles (Giveaways) ---------------- */

func (s *Server) handleListGroupRaffles(w http.ResponseWriter, r *http.Request) {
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
	list, err := s.store.ListGroupRaffles(gid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取抽奖失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"raffles": list})
}

func (s *Server) handleCreateGroupRaffle(w http.ResponseWriter, r *http.Request) {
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
	if g, gErr := s.store.GetGroupByID(gid); gErr == nil && !isAdminRole(mem.Role) {
		if g.MuteAll || mem.MuteUntil > time.Now().Unix() {
			writeError(w, http.StatusForbidden, "MUTED", "当前处于禁言状态，无法发起抽奖")
			return
		}
	}
	var req struct {
		Title       string `json:"title"`
		Prize       string `json:"prize"`
		WinnerCount int    `json:"winner_count"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	title := strings.TrimSpace(req.Title)
	prize := strings.TrimSpace(req.Prize)
	if title == "" || prize == "" {
		writeError(w, http.StatusBadRequest, "MISSING_FIELDS", "请填写抽奖标题和奖品说明")
		return
	}
	if len([]rune(title)) > 80 {
		title = string([]rune(title)[:80])
	}
	if len([]rune(prize)) > 120 {
		prize = string([]rune(prize)[:120])
	}
	raffle, err := s.store.CreateGroupRaffle(auth.RandomID("raf_"), gid, u.ID, title, prize, req.WinnerCount)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "创建抽奖失败")
		return
	}
	metaBytes, _ := json.Marshal(map[string]any{"raffle": raffle})
	msg := s.sendSystemOrBotMessage(gid, nil, "群小助手", "raffle", raffle.Title, string(metaBytes))
	if msg != nil {
		s.store.SetGroupRaffleMessageID(raffle.ID, msg.ID)
		raffle.MessageID = msg.ID
		updatedMeta, _ := json.Marshal(map[string]any{"raffle": raffle})
		_ = s.store.UpdateMessageBodyMeta(msg.ID, raffle.Title, string(updatedMeta))
		s.notifyGroupMembers(gid, "raffle.updated", map[string]any{"group_id": gid, "message_id": msg.ID, "raffle": raffle})
	}
	writeJSON(w, http.StatusCreated, map[string]any{"raffle": raffle})
}

func (s *Server) handleJoinGroupRaffle(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	rid := r.PathValue("rid")
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	if _, err := s.requireGroupRole(gid, u.ID); err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}
	cur, err := s.store.GetGroupRaffleByID(rid)
	if err != nil || cur.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "抽奖活动不存在")
		return
	}
	updated, err := s.store.JoinGroupRaffle(rid, u.ID)
	if errors.Is(err, store.ErrRaffleClosed) {
		writeError(w, http.StatusBadRequest, "RAFFLE_CLOSED", "抽奖已开奖或取消")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "参与失败")
		return
	}
	if updated.MessageID > 0 {
		metaBytes, _ := json.Marshal(map[string]any{"raffle": updated})
		_ = s.store.UpdateMessageBodyMeta(updated.MessageID, updated.Title, string(metaBytes))
	}
	s.notifyGroupMembers(gid, "raffle.updated", map[string]any{"group_id": gid, "message_id": updated.MessageID, "raffle": updated})
	writeJSON(w, http.StatusOK, map[string]any{"raffle": updated})
}

func (s *Server) handleDrawGroupRaffle(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	rid := r.PathValue("rid")
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}
	cur, err := s.store.GetGroupRaffleByID(rid)
	if err != nil || cur.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "抽奖活动不存在")
		return
	}
	if cur.CreatorID != u.ID && !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅发起人或管理员可开奖")
		return
	}
	updated, err := s.store.DrawGroupRaffle(rid)
	if err != nil {
		writeError(w, http.StatusBadRequest, "DRAW_FAILED", "开奖失败：暂无参与者或已开奖")
		return
	}
	if updated.MessageID > 0 {
		metaBytes, _ := json.Marshal(map[string]any{"raffle": updated})
		_ = s.store.UpdateMessageBodyMeta(updated.MessageID, updated.Title, string(metaBytes))
	}
	var names []string
	for _, wUser := range updated.Winners {
		names = append(names, "@"+wUser.Nickname)
	}
	s.sendSystemOrBotMessage(gid, nil, "系统", "system",
		fmt.Sprintf("🎉 抽奖「%s」（奖品：%s）已公平开奖！恭喜中奖：%s", updated.Title, updated.Prize, strings.Join(names, "、")), "{}")
	s.notifyGroupMembers(gid, "raffle.updated", map[string]any{"group_id": gid, "message_id": updated.MessageID, "raffle": updated})
	writeJSON(w, http.StatusOK, map[string]any{"raffle": updated})
}

func (s *Server) handleCancelGroupRaffle(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	rid := r.PathValue("rid")
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}
	cur, err := s.store.GetGroupRaffleByID(rid)
	if err != nil || cur.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "抽奖活动不存在")
		return
	}
	if cur.CreatorID != u.ID && !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅发起人或管理员可取消抽奖")
		return
	}
	updated, err := s.store.CancelGroupRaffle(rid)
	if err != nil {
		writeError(w, http.StatusBadRequest, "CANCEL_FAILED", "无法取消该抽奖")
		return
	}
	if updated.MessageID > 0 {
		metaBytes, _ := json.Marshal(map[string]any{"raffle": updated})
		_ = s.store.UpdateMessageBodyMeta(updated.MessageID, updated.Title, string(metaBytes))
	}
	s.notifyGroupMembers(gid, "raffle.updated", map[string]any{"group_id": gid, "message_id": updated.MessageID, "raffle": updated})
	writeJSON(w, http.StatusOK, map[string]any{"raffle": updated})
}
