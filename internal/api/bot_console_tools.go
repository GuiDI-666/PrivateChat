package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"privatechat/internal/auth"
	"privatechat/internal/bot"
	"privatechat/internal/store"
)

func (s *Server) handleBotConsoleTestWebhook(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	cur, err := s.authorizeConsoleBot(sess, gid, bid, false)
	if err != nil || cur.IsBuiltin {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "外部机器人不存在或无权限")
		return
	}
	if !s.enforceConsoleBotRateLimit(w, sess, cur) {
		return
	}
	if !s.cfgSnapshot().AllowExternalHook {
		writeError(w, http.StatusForbidden, "WEBHOOK_DISABLED", "服务器已关闭外部 Webhook 功能")
		return
	}
	if strings.TrimSpace(cur.WebhookURL) == "" {
		writeError(w, http.StatusBadRequest, "NO_WEBHOOK", "该机器人未配置 Webhook 地址")
		return
	}
	payload := map[string]any{
		"event":    "bot.ping",
		"group_id": gid,
		"bot_id":   cur.ID,
		"bot_name": cur.Name,
		"message":  "PrivateChat Bot Console Webhook 连通性测试",
		"ts":       time.Now().Unix(),
	}
	res, respBody := s.bots.DispatchWebhookSync(r.Context(), cur.ID, "bot.ping", cur.WebhookURL, cur.Secret, payload)
	out := map[string]any{
		"delivery": map[string]any{
			"delivery_id": res.DeliveryID,
			"status_code": res.StatusCode,
			"latency_ms":  res.LatencyMs,
			"success":     res.Success,
			"error_msg":   res.ErrorMsg,
		},
	}
	// Restrict raw response body preview strictly to server-master key to prevent SSRF response exfiltration
	if sess.Scope == "server" {
		out["response_preview"] = clampRunesText(string(respBody), 400)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBotConsoleListDeliveries(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	if _, err := s.authorizeConsoleBot(sess, gid, bid, false); err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无权查看投递日志")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	list, err := s.store.ListBotDeliveries(bid, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取投递日志失败")
		return
	}
	if list == nil {
		list = []store.BotDeliveryLog{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"deliveries": list})
}

func (s *Server) handleBotConsoleReplayDelivery(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	did, err3 := strconv.ParseInt(r.PathValue("did"), 10, 64)
	if err != nil || err2 != nil || err3 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	cur, err := s.authorizeConsoleBot(sess, gid, bid, false)
	if err != nil || cur.IsBuiltin {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无权重放投递记录")
		return
	}
	if !s.enforceConsoleBotRateLimit(w, sess, cur) {
		return
	}
	if !s.cfgSnapshot().AllowExternalHook {
		writeError(w, http.StatusForbidden, "WEBHOOK_DISABLED", "服务器已关闭外部 Webhook 功能")
		return
	}
	if strings.TrimSpace(cur.WebhookURL) == "" {
		writeError(w, http.StatusBadRequest, "NO_WEBHOOK", "该机器人未配置 Webhook 地址")
		return
	}
	orig, err := s.store.GetBotDeliveryByID(cur.ID, did)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "未找到该条投递记录")
		return
	}
	if orig.Event == "card.action" {
		writeError(w, http.StatusForbidden, "REPLAY_FORBIDDEN", "出于安全与隐私保护，互动卡片回调（card.action）不支持从后台重放")
		return
	}
	payload := map[string]any{
		"event":    orig.Event,
		"group_id": gid,
		"bot_id":   cur.ID,
		"replayed": true,
		"ts":       time.Now().Unix(),
	}
	if strings.TrimSpace(orig.PayloadJSON) != "" {
		var parsed map[string]any
		if json.Unmarshal([]byte(orig.PayloadJSON), &parsed) == nil && parsed != nil {
			payload = parsed
			payload["replayed"] = true
			payload["replayed_from"] = orig.DeliveryID
			payload["ts"] = time.Now().Unix()
		}
	}
	res, respBody := s.bots.DispatchWebhookSync(r.Context(), cur.ID, orig.Event, cur.WebhookURL, cur.Secret, payload)
	out := map[string]any{
		"delivery": map[string]any{
			"delivery_id": res.DeliveryID,
			"event":       res.Event,
			"status_code": res.StatusCode,
			"latency_ms":  res.LatencyMs,
			"success":     res.Success,
			"error_msg":   res.ErrorMsg,
		},
	}
	if sess.Scope == "server" {
		out["response_preview"] = redactReplayResponsePreview(respBody)
	}
	writeJSON(w, http.StatusOK, out)
}

// redactReplayResponsePreview strips any ephemeral private_modal payload before returning
// a bounded response preview to server console operators.
func redactReplayResponsePreview(respBody []byte) string {
	trimmed := strings.TrimSpace(string(respBody))
	if trimmed == "" {
		return ""
	}
	var obj map[string]any
	if json.Unmarshal(respBody, &obj) == nil && obj != nil {
		if _, hasPM := obj["private_modal"]; hasPM {
			obj["private_modal"] = "[redacted]"
			if sanitized, err := json.Marshal(obj); err == nil {
				return clampRunesText(string(sanitized), 400)
			}
			return "[redacted]"
		}
	}
	return clampRunesText(trimmed, 400)
}

func (s *Server) handleBotConsoleSendTestCard(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	cur, err := s.authorizeConsoleBot(sess, gid, bid, false)
	if err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无权发送卡片")
		return
	}
	if sess.Scope == "bot" && !botHasPerm(cur, "send_msg") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该机器人无 send_msg 权限")
		return
	}
	if !s.enforceConsoleBotRateLimit(w, sess, cur) {
		return
	}
	rawCard := s.buildDiagnosticTestCard(cur, gid, "由 /bot-console 密钥管理后台下发")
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

func (s *Server) handleBotConsoleSendCard(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil || gid <= 0 || bid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	cur, err := s.authorizeConsoleBot(sess, gid, bid, false)
	if err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无权通过该机器人发送卡片")
		return
	}
	if sess.Scope == "bot" && !botHasPerm(cur, "send_msg") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该机器人无 send_msg 权限")
		return
	}
	if !s.enforceConsoleBotRateLimit(w, sess, cur) {
		return
	}
	var raw map[string]json.RawMessage
	if err := readJSON(r, &raw); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "卡片 JSON 格式无效")
		return
	}
	var cardPayload bot.Card
	if inner, ok := raw["card"]; ok && len(inner) > 0 {
		if err := json.Unmarshal(inner, &cardPayload); err != nil {
			writeError(w, http.StatusBadRequest, "BAD_CARD", "card 字段格式无效")
			return
		}
	} else {
		reBytes, _ := json.Marshal(raw)
		if err := json.Unmarshal(reBytes, &cardPayload); err != nil {
			writeError(w, http.StatusBadRequest, "BAD_CARD", "卡片结构解析失败")
			return
		}
	}
	card, cErr := s.sanitizeBotCardForGroup(&cardPayload, cur.ID, gid, 0, "")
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
	s.store.AddAuditLog(&gid, s.consoleActorID(sess, cur), "console_send_bot_card", &cur.ID, fmt.Sprintf(`{"message_id":%d,"title":%q}`, msg.ID, card.Title))
	writeJSON(w, http.StatusCreated, map[string]any{"message": msg, "card": card})
}

func (s *Server) handleBotConsoleListKV(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	cur, err := s.authorizeConsoleBot(sess, gid, bid, false)
	if err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无权查看该机器人 KV")
		return
	}
	if !s.enforceConsoleBotRateLimit(w, sess, cur) {
		return
	}
	prefix := strings.TrimSpace(r.URL.Query().Get("prefix"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.store.ListBotKV(cur.ID, prefix, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取 KV 失败")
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

func (s *Server) handleBotConsoleSetKV(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	key := strings.TrimSpace(r.PathValue("key"))
	if err != nil || err2 != nil || !isValidBotKVKey(key) {
		writeError(w, http.StatusBadRequest, "INVALID_KEY", "参数或 KV key 格式无效（1–64 位字母数字或 _ . : / -，不能含 .. 或首尾斜杠）")
		return
	}
	cur, err := s.authorizeConsoleBot(sess, gid, bid, false)
	if err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无权编辑该机器人 KV")
		return
	}
	if !s.enforceConsoleBotRateLimit(w, sess, cur) {
		return
	}
	var req struct {
		Value json.RawMessage `json:"value"`
	}
	if err := readJSON(r, &req); err != nil || len(req.Value) == 0 || !json.Valid(req.Value) {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请传入合法的 JSON value")
		return
	}
	if len(req.Value) > maxBotKVValueBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "VALUE_TOO_LARGE", "单个 KV 值不能超过 16KB")
		return
	}
	entry, err := s.store.SetBotKV(cur.ID, key, string(req.Value))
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

func (s *Server) handleBotConsoleDeleteKV(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	key := strings.TrimSpace(r.PathValue("key"))
	if err != nil || err2 != nil || !isValidBotKVKey(key) {
		writeError(w, http.StatusBadRequest, "INVALID_KEY", "参数或 KV key 格式无效")
		return
	}
	cur, err := s.authorizeConsoleBot(sess, gid, bid, false)
	if err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无权删除该机器人 KV")
		return
	}
	if !s.enforceConsoleBotRateLimit(w, sess, cur) {
		return
	}
	if err := s.store.DeleteBotKV(cur.ID, key); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "删除失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleBotConsoleGetPoints(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || gid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	if err := s.authorizeConsoleGroup(sess, gid, false); err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无权查看该群积分台账")
		return
	}
	canAdjust := sess.Scope == "server" || sess.Scope == "admin"
	if sess.Scope == "bot" {
		b, bErr := s.store.GetGroupBotByID(sess.BotID)
		if bErr != nil || !botCanReadPoints(b) {
			writeError(w, http.StatusForbidden, "NO_PERMISSION", "该机器人无积分查看权限（需要 manage_points / read_members / manage_activities）")
			return
		}
		if !s.enforceConsoleBotRateLimit(w, sess, b) {
			return
		}
		canAdjust = botHasPerm(b, "manage_points")
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 100
	}
	lb, totalMembers, err := s.store.ListGroupPointsLeaderboard(gid, limit, 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取群积分榜失败")
		return
	}
	totalPoints, activeMembers, _ := s.store.GetGroupPointsSummary(gid)
	logs, _ := s.store.ListGroupPointLogs(gid, 0, "", 50, 0)
	if logs == nil {
		logs = []store.PointLogEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"can_adjust":     canAdjust,
		"leaderboard":    lb,
		"total_members":  totalMembers,
		"active_members": activeMembers,
		"total_points":   totalPoints,
		"logs":           logs,
	})
}

func (s *Server) handleBotConsoleAdjustPoints(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	uid, err2 := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	if err != nil || err2 != nil || gid <= 0 || uid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	if err := s.authorizeConsoleGroup(sess, gid, false); err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无权操作该群积分")
		return
	}
	source := "admin"
	opType := "user"
	opID := s.consoleActorID(sess, nil)
	opName := sess.Label
	var excludeBotID int64
	if sess.Scope == "bot" {
		b, bErr := s.store.GetGroupBotByID(sess.BotID)
		if bErr != nil || !botHasPerm(b, "manage_points") {
			writeError(w, http.StatusForbidden, "NO_PERMISSION", "该机器人无 manage_points 权限")
			return
		}
		if !s.enforceConsoleBotRateLimit(w, sess, b) {
			return
		}
		source = "bot"
		opType = "bot"
		opID = b.ID
		opName = b.Name
		excludeBotID = b.ID
	}

	var req struct {
		Delta         int    `json:"delta"`
		Reason        string `json:"reason"`
		AllowNegative bool   `json:"allow_negative"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "参数无效")
		return
	}
	if req.Delta == 0 || req.Delta > store.MaxPointsDelta || req.Delta < -store.MaxPointsDelta {
		writeError(w, http.StatusBadRequest, "INVALID_DELTA", "delta 数值无效")
		return
	}
	reason := clampRunesText(req.Reason, 120)
	if reason == "" {
		reason = "后台控制台调整积分"
	}
	entry, _, err := s.store.AdjustGroupMemberPoints(gid, uid, req.Delta, reason, source, opType, opID, opName, "", req.AllowNegative)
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
	s.store.AddAuditLog(&gid, s.consoleActorID(sess, nil), "console_adjust_points", &uid, fmt.Sprintf(`{"delta":%d,"balance":%d,"reason":%q}`, entry.Delta, entry.BalanceAfter, entry.Reason))
	s.broadcastPointsUpdated(gid, excludeBotID, entry)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "points": entry.BalanceAfter, "entry": entry})
}

func (s *Server) handleBotConsoleUploadAvatar(w http.ResponseWriter, r *http.Request) {
	sess := currentBotConsoleSession(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || gid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	if err := s.authorizeConsoleGroup(sess, gid, true); err != nil {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅管理密钥可上传该群机器人头像")
		return
	}
	const maxAvatarBytes = 4 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxAvatarBytes+64*1024)
	if err := r.ParseMultipartForm(maxAvatarBytes); err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "头像不能超过 4MB")
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	f, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "NO_FILE", "缺少上传文件")
		return
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxAvatarBytes+1))
	if err != nil || int64(len(data)) > maxAvatarBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "头像不能超过 4MB")
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusBadRequest, "EMPTY_FILE", "头像文件内容不能为空")
		return
	}
	fid := auth.RandomID("f_")
	origName := sanitizeFilename(header.Filename)
	ext := safeStorageExt(origName)
	if ext == "" {
		ext = ".png"
	}
	storageName := fid + ext
	if len(storageName) > 64 {
		storageName = fid
	}
	dst := filepath.Join(s.store.FilesDir(), storageName)
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		writeError(w, http.StatusInternalServerError, "IO_ERROR", "保存头像失败")
		return
	}
	detectedMIME := detectFileMime(dst, header.Header.Get("Content-Type"), ext)
	lowerMime := strings.ToLower(strings.TrimSpace(strings.Split(detectedMIME, ";")[0]))
	switch lowerMime {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif":
	default:
		_ = os.Remove(dst)
		writeError(w, http.StatusBadRequest, "INVALID_IMAGE", "头像仅支持 PNG / JPG / GIF / WebP / AVIF 图片格式")
		return
	}
	rec := store.FileRecord{
		ID:          fid,
		Scope:       "bot_avatar",
		TargetType:  "group",
		TargetID:    gid,
		UploaderID:  s.consoleActorID(sess, nil),
		Filename:    origName,
		StorageName: storageName,
		MimeType:    detectedMIME,
		SizeBytes:   int64(len(data)),
		SHA256:      sha256Hex(data),
		Folder:      "/",
		ExpiresAt:   nil,
		CreatedAt:   time.Now().Unix(),
		URL:         "/api/files/" + fid,
	}
	if err := s.store.InsertFile(&rec); err != nil {
		_ = os.Remove(dst)
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "写入头像记录失败")
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}
