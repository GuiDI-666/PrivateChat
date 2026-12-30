package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"privatechat/internal/store"
)

/* ---------------- Bot Persistent KV Storage ---------------- */

func (s *Server) handleBotKVList(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 请求频率超出限流阈值")
		return
	}
	prefix := strings.TrimSpace(r.URL.Query().Get("prefix"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.store.ListBotKV(b.ID, prefix, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取 KV 列表失败")
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]any{
			"key":        it.Key,
			"value":      json.RawMessage(it.ValueJSON),
			"updated_at": it.UpdatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "max_keys": store.MaxBotKVEntries})
}

func (s *Server) handleBotKVGet(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 请求频率超出限流阈值")
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if !isValidBotKVKey(key) {
		writeError(w, http.StatusBadRequest, "INVALID_KEY", "KV key 格式无效")
		return
	}
	entry, err := s.store.GetBotKV(b.ID, key)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "键不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"key":        entry.Key,
		"value":      json.RawMessage(entry.ValueJSON),
		"updated_at": entry.UpdatedAt,
	})
}

func (s *Server) handleBotKVSet(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if !isValidBotKVKey(key) {
		writeError(w, http.StatusBadRequest, "INVALID_KEY", "KV key 仅支持 1–64 位字母、数字或 _ . : / -")
		return
	}
	var req struct {
		Value json.RawMessage `json:"value"`
	}
	if err := readJSON(r, &req); err != nil || len(req.Value) == 0 || !json.Valid(req.Value) {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请传入合法的 JSON value 字段")
		return
	}
	if len(req.Value) > maxBotKVValueBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "VALUE_TOO_LARGE", "单个 KV 值不能超过 16KB")
		return
	}
	entry, err := s.store.SetBotKV(b.ID, key, string(req.Value))
	if errors.Is(err, store.ErrBotKVLimit) {
		writeError(w, http.StatusInsufficientStorage, "KV_LIMIT_REACHED", fmt.Sprintf("单个机器人最多保存 %d 个 KV 键", store.MaxBotKVEntries))
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "保存 KV 失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"key":        entry.Key,
		"value":      json.RawMessage(entry.ValueJSON),
		"updated_at": entry.UpdatedAt,
	})
}

func (s *Server) handleBotKVDelete(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if !isValidBotKVKey(key) {
		writeError(w, http.StatusBadRequest, "INVALID_KEY", "KV key 格式无效")
		return
	}
	if err := s.store.DeleteBotKV(b.ID, key); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "删除失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

/* ---------------- Bot Open API v1: Group Points System ---------------- */

func botCanReadPoints(b *store.GroupBot) bool {
	return botHasPerm(b, "manage_points") || botHasPerm(b, "read_members") || botHasPerm(b, "manage_activities")
}

func (s *Server) broadcastPointsUpdated(groupID, excludeBotID int64, entry *store.PointLogEntry) {
	if entry == nil {
		return
	}
	s.notifyGroupMembers(groupID, "group.event", map[string]any{
		"kind":          "points_updated",
		"group_id":      groupID,
		"user_id":       entry.UserID,
		"delta":         entry.Delta,
		"balance_after": entry.BalanceAfter,
		"reason":        entry.Reason,
		"source":        entry.Source,
	})
	s.dispatchGroupBotEventExcluding(groupID, excludeBotID, "points.updated", map[string]any{
		"user_id":       entry.UserID,
		"nickname":      entry.Nickname,
		"delta":         entry.Delta,
		"balance_after": entry.BalanceAfter,
		"reason":        entry.Reason,
		"source":        entry.Source,
		"operator_type": entry.OperatorType,
		"operator_id":   entry.OperatorID,
		"operator_name": entry.OperatorName,
		"log_id":        entry.ID,
	})
}

func (s *Server) handleBotPointsLeaderboard(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botCanReadPoints(b) {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 需要 manage_points、read_members 或 manage_activities 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 请求频率超出限流阈值")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 {
		limit = 50
	}
	list, totalMembers, err := s.store.ListGroupPointsLeaderboard(b.GroupID, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取群积分排行榜失败")
		return
	}
	totalPts, activeMembers, _ := s.store.GetGroupPointsSummary(b.GroupID)
	writeJSON(w, http.StatusOK, map[string]any{
		"group_id":       b.GroupID,
		"leaderboard":    list,
		"total_members":  totalMembers,
		"active_members": activeMembers,
		"total_points":   totalPts,
	})
}

func (s *Server) handleBotGetMemberPoints(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botCanReadPoints(b) {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 需要 manage_points、read_members 或 manage_activities 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 请求频率超出限流阈值")
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("user_id"), 10, 64)
	if err != nil || uid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效成员 ID")
		return
	}
	item, err := s.store.GetGroupMemberPoints(b.GroupID, uid)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_MEMBER", "该用户不是当前群成员")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "查询成员积分失败")
		return
	}
	logsLimit, _ := strconv.Atoi(r.URL.Query().Get("logs_limit"))
	if logsLimit <= 0 {
		logsLimit = 20
	}
	logs, _ := s.store.ListGroupPointLogs(b.GroupID, uid, "", logsLimit, 0)
	if logs == nil {
		logs = []store.PointLogEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"member": item,
		"logs":   logs,
	})
}

func (s *Server) handleBotAdjustMemberPoints(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_points") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_points 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("user_id"), 10, 64)
	if err != nil || uid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效成员 ID")
		return
	}
	var req struct {
		Delta          int    `json:"delta"`
		Reason         string `json:"reason"`
		AllowNegative  bool   `json:"allow_negative"`
		IdempotencyKey string `json:"idempotency_key"`
		Notify         bool   `json:"notify"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求参数格式无效")
		return
	}
	if req.Delta == 0 || req.Delta > store.MaxPointsDelta || req.Delta < -store.MaxPointsDelta {
		writeError(w, http.StatusBadRequest, "INVALID_DELTA", "delta 不能为 0，且绝对值不能超过 1,000,000")
		return
	}
	reason := clampRunesText(req.Reason, 120)
	if reason == "" {
		if req.Delta > 0 {
			reason = "机器人奖励积分"
		} else {
			reason = "机器人扣除积分"
		}
	}
	idem := strings.TrimSpace(req.IdempotencyKey)
	if len(idem) > 96 {
		writeError(w, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "idempotency_key 长度不能超过 96 字符")
		return
	}

	entry, dedup, err := s.store.AdjustGroupMemberPoints(
		b.GroupID, uid, req.Delta, reason, "bot", "bot", b.ID, b.Name, idem, req.AllowNegative,
	)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_MEMBER", "该用户不是当前群成员")
		return
	}
	if errors.Is(err, store.ErrInsufficientPoints) {
		writeError(w, http.StatusConflict, "INSUFFICIENT_POINTS", "该成员积分不足，无法扣除")
		return
	}
	if errors.Is(err, store.ErrPointsOutOfRange) {
		writeError(w, http.StatusBadRequest, "POINTS_OUT_OF_RANGE", "积分变动或变更后余额超出允许范围")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "调整积分失败")
		return
	}
	if !dedup {
		s.store.AddAuditLog(&b.GroupID, b.CreatedBy, "bot_adjust_points", &uid, fmt.Sprintf(`{"bot_id":%d,"delta":%d,"balance":%d,"reason":%q}`, b.ID, entry.Delta, entry.BalanceAfter, entry.Reason))
		s.broadcastPointsUpdated(b.GroupID, b.ID, entry)
		if req.Notify {
			sign := "+"
			if entry.Delta < 0 {
				sign = ""
			}
			s.sendSystemOrBotMessage(b.GroupID, nil, "系统", "system",
				fmt.Sprintf("🏅 机器人 %s 为 %s 调整积分 %s%d（当前 %d 分）· %s", b.Name, entry.Nickname, sign, entry.Delta, entry.BalanceAfter, entry.Reason), "{}")
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"deduplicated": dedup,
		"points":       entry.BalanceAfter,
		"entry":        entry,
	})
}

func (s *Server) handleBotSetMemberPoints(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_points") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_points 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("user_id"), 10, 64)
	if err != nil || uid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效成员 ID")
		return
	}
	var req struct {
		Points int    `json:"points"`
		Reason string `json:"reason"`
		Notify bool   `json:"notify"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求参数格式无效")
		return
	}
	reason := clampRunesText(req.Reason, 120)
	if reason == "" {
		reason = "机器人设置积分"
	}
	entry, err := s.store.SetGroupMemberPoints(b.GroupID, uid, req.Points, reason, "bot", "bot", b.ID, b.Name)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_MEMBER", "该用户不是当前群成员")
		return
	}
	if errors.Is(err, store.ErrPointsOutOfRange) {
		writeError(w, http.StatusBadRequest, "POINTS_OUT_OF_RANGE", "目标积分超出允许范围")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "设置积分失败")
		return
	}
	s.store.AddAuditLog(&b.GroupID, b.CreatedBy, "bot_set_points", &uid, fmt.Sprintf(`{"bot_id":%d,"points":%d,"delta":%d,"reason":%q}`, b.ID, entry.BalanceAfter, entry.Delta, entry.Reason))
	s.broadcastPointsUpdated(b.GroupID, b.ID, entry)
	if req.Notify {
		s.sendSystemOrBotMessage(b.GroupID, nil, "系统", "system",
			fmt.Sprintf("🏅 机器人 %s 将 %s 的群积分设置为 %d 分 · %s", b.Name, entry.Nickname, entry.BalanceAfter, entry.Reason), "{}")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"points": entry.BalanceAfter,
		"entry":  entry,
	})
}

func (s *Server) handleBotBatchAdjustPoints(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_points") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_points 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	type batchItem struct {
		UserID int64  `json:"user_id"`
		Delta  int    `json:"delta"`
		Reason string `json:"reason"`
	}
	var req struct {
		UserIDs        []int64     `json:"user_ids"`
		Delta          int         `json:"delta"`
		Reason         string      `json:"reason"`
		Items          []batchItem `json:"items"`
		AllowNegative  bool        `json:"allow_negative"`
		IdempotencyKey string      `json:"idempotency_key"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求参数格式无效")
		return
	}
	items := req.Items
	if len(items) == 0 && len(req.UserIDs) > 0 {
		for _, uid := range req.UserIDs {
			items = append(items, batchItem{UserID: uid, Delta: req.Delta, Reason: req.Reason})
		}
	}
	if len(items) == 0 || len(items) > 50 {
		writeError(w, http.StatusBadRequest, "INVALID_BATCH", "批量操作需提供 1–50 条成员积分项")
		return
	}
	baseIdem := strings.TrimSpace(req.IdempotencyKey)
	if len(baseIdem) > 72 {
		writeError(w, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "idempotency_key 过长")
		return
	}

	type batchResult struct {
		UserID       int64  `json:"user_id"`
		OK           bool   `json:"ok"`
		Deduplicated bool   `json:"deduplicated,omitempty"`
		Points       int    `json:"points,omitempty"`
		Delta        int    `json:"delta,omitempty"`
		Error        string `json:"error,omitempty"`
	}
	results := make([]batchResult, 0, len(items))
	succeeded, failed := 0, 0
	for idx, it := range items {
		if it.UserID <= 0 || it.Delta == 0 {
			failed++
			results = append(results, batchResult{UserID: it.UserID, OK: false, Error: "无效 user_id 或 delta"})
			continue
		}
		reason := clampRunesText(it.Reason, 120)
		if reason == "" {
			reason = clampRunesText(req.Reason, 120)
		}
		if reason == "" {
			reason = "机器人批量调整积分"
		}
		itemIdem := ""
		if baseIdem != "" {
			itemIdem = fmt.Sprintf("%s:%d:%d", baseIdem, idx, it.UserID)
		}
		entry, dedup, aErr := s.store.AdjustGroupMemberPoints(
			b.GroupID, it.UserID, it.Delta, reason, "bot", "bot", b.ID, b.Name, itemIdem, req.AllowNegative,
		)
		if aErr != nil {
			failed++
			results = append(results, batchResult{UserID: it.UserID, OK: false, Error: aErr.Error()})
			continue
		}
		succeeded++
		if !dedup {
			s.broadcastPointsUpdated(b.GroupID, b.ID, entry)
		}
		results = append(results, batchResult{
			UserID:       it.UserID,
			OK:           true,
			Deduplicated: dedup,
			Points:       entry.BalanceAfter,
			Delta:        entry.Delta,
		})
	}
	if succeeded > 0 {
		s.store.AddAuditLog(&b.GroupID, b.CreatedBy, "bot_batch_adjust_points", nil, fmt.Sprintf(`{"bot_id":%d,"succeeded":%d,"failed":%d}`, b.ID, succeeded, failed))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        failed == 0,
		"succeeded": succeeded,
		"failed":    failed,
		"results":   results,
	})
}

func (s *Server) handleBotListPointLogs(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botCanReadPoints(b) {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 需要 manage_points、read_members 或 manage_activities 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 请求频率超出限流阈值")
		return
	}
	uid, _ := strconv.ParseInt(r.URL.Query().Get("user_id"), 10, 64)
	beforeID, _ := strconv.ParseInt(r.URL.Query().Get("before_id"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	source := strings.TrimSpace(r.URL.Query().Get("source"))
	if source != "" && source != "checkin" && source != "bot" && source != "admin" {
		source = ""
	}
	logs, err := s.store.ListGroupPointLogs(b.GroupID, uid, source, limit, beforeID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "查询积分流水失败")
		return
	}
	if logs == nil {
		logs = []store.PointLogEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}
