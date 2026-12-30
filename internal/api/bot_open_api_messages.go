package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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


func (s *Server) handleBotMe(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效或已停用")
		return
	}
	var perms, events []string
	var cmds []bot.CommandDef
	_ = json.Unmarshal([]byte(b.PermissionsJSON), &perms)
	_ = json.Unmarshal([]byte(b.EventsJSON), &events)
	_ = json.Unmarshal([]byte(b.CommandsJSON), &cmds)
	writeJSON(w, http.StatusOK, map[string]any{
		"bot": map[string]any{
			"id":                 b.ID,
			"group_id":           b.GroupID,
			"name":               b.Name,
			"description":        b.Description,
			"avatar_url":         b.AvatarURL,
			"trigger_mode":       b.TriggerMode,
			"permissions":        perms,
			"events":             events,
			"commands":           cmds,
			"rate_limit_per_min": b.RateLimitPerMin,
			"ws_online":          s.botWSConnCount(b.ID),
			"enabled":            b.Enabled,
		},
	})
}

func (s *Server) handleBotGetGroup(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 请求频率超出限流阈值")
		return
	}
	g, err := s.store.GetGroupByID(b.GroupID)
	if err != nil {
		writeError(w, http.StatusNotFound, "GROUP_NOT_FOUND", "群不存在")
		return
	}
	gPub := *g
	gPub.InviteCode = ""
	writeJSON(w, http.StatusOK, map[string]any{"group": gPub})
}

func (s *Server) handleBotUpdateGroup(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "manage_group") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 manage_group 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出限流阈值")
		return
	}
	var req struct {
		Description *string `json:"description"`
		WelcomeMsg  *string `json:"welcome_msg"`
		JoinMode    *string `json:"join_mode"`
		MuteAll     *bool   `json:"mute_all"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	if req.Description != nil && len([]rune(*req.Description)) > 500 {
		writeError(w, http.StatusBadRequest, "INVALID_DESC", "群简介不能超过 500 字")
		return
	}
	if req.WelcomeMsg != nil && len([]rune(*req.WelcomeMsg)) > 500 {
		writeError(w, http.StatusBadRequest, "INVALID_WELCOME", "入群欢迎语不能超过 500 字")
		return
	}
	if req.JoinMode != nil && *req.JoinMode != "open" && *req.JoinMode != "approval" && *req.JoinMode != "invite" {
		writeError(w, http.StatusBadRequest, "INVALID_JOIN_MODE", "入群模式仅支持 open / approval / invite")
		return
	}
	prev, err := s.store.GetGroupByID(b.GroupID)
	if err != nil {
		writeError(w, http.StatusNotFound, "GROUP_NOT_FOUND", "群不存在")
		return
	}
	g, err := s.store.UpdateGroup(b.GroupID, nil, nil, req.Description, nil, req.JoinMode, nil, req.WelcomeMsg, req.MuteAll, nil, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "更新群设置失败")
		return
	}
	if req.MuteAll != nil && *req.MuteAll != prev.MuteAll {
		notice := "已开启全员禁言"
		if !*req.MuteAll {
			notice = "已解除全员禁言"
		}
		s.sendSystemOrBotMessage(b.GroupID, nil, "系统", "system", fmt.Sprintf("机器人 %s %s", b.Name, notice), "{}")
	}
	s.store.AddAuditLog(&b.GroupID, b.CreatedBy, "bot_update_group", nil, fmt.Sprintf(`{"bot_id":%d,"bot_name":%q}`, b.ID, b.Name))
	gPub := *g
	gPub.InviteCode = ""
	gPub.MyRole = ""
	s.notifyGroupMembers(b.GroupID, "group.event", map[string]any{"kind": "updated", "group_id": b.GroupID, "group": &gPub})
	writeJSON(w, http.StatusOK, map[string]any{"group": gPub})
}

func (s *Server) handleBotSendMsg(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效或已停用")
		return
	}
	var req botSendMessageInput
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	msg, st, code, errMsg := s.executeBotSendMessage(b, req)
	if st != http.StatusOK {
		writeError(w, st, code, errMsg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": msg})
}

func (s *Server) handleBotSendCard(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效或已停用")
		return
	}
	var req struct {
		ClientMsgID string    `json:"client_msg_id"`
		ReplyToID   *int64    `json:"reply_to_id"`
		WrappedCard *bot.Card `json:"card"`
		// Embed bot.Card directly so all flattened card fields (including badges/progress/future fields) stay in sync
		bot.Card
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	card := req.WrappedCard
	if card == nil && strings.TrimSpace(req.Card.Title) != "" {
		cp := req.Card
		card = &cp
	}
	msg, st, code, errMsg := s.executeBotSendMessage(b, botSendMessageInput{
		ClientMsgID: req.ClientMsgID,
		Kind:        "card",
		ReplyToID:   req.ReplyToID,
		Card:        card,
	})
	if st != http.StatusOK {
		writeError(w, st, code, errMsg)
		return
	}
	var wrap struct {
		Card *bot.Card `json:"card"`
	}
	_ = json.Unmarshal([]byte(msg.MetaJSON), &wrap)
	writeJSON(w, http.StatusCreated, map[string]any{"message": msg, "card": wrap.Card})
}

func (s *Server) handleBotUpdateCard(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效或已停用")
		return
	}
	mid, err := strconv.ParseInt(r.PathValue("message_id"), 10, 64)
	if err != nil || mid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效的卡片消息 ID")
		return
	}
	var req struct {
		WrappedCard *bot.Card `json:"card"`
		// Embed bot.Card directly so all flattened card fields stay in sync
		bot.Card
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	card := req.WrappedCard
	if card == nil && strings.TrimSpace(req.Card.Title) != "" {
		cp := req.Card
		card = &cp
	}
	updated, st, code, errMsg := s.executeBotUpdateCard(b, mid, card)
	if st != http.StatusOK {
		writeError(w, st, code, errMsg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message_id": mid, "card": updated})
}

func (s *Server) handleBotRecallMsg(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	var req struct {
		MessageID int64 `json:"message_id"`
	}
	if err := readJSON(r, &req); err != nil || req.MessageID <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效消息 ID")
		return
	}
	st, code, errMsg := s.executeBotRecallMessage(b, req.MessageID)
	if st != http.StatusOK {
		writeError(w, st, code, errMsg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleBotListMessages(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "read_messages") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 read_messages 权限")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 请求频率超出限流阈值")
		return
	}
	beforeID, _ := strconv.ParseInt(r.URL.Query().Get("before_id"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	msgs, err := s.store.ListMessages(0, "group", b.GroupID, beforeID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取群消息失败")
		return
	}
	if msgs == nil {
		msgs = []store.Message{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

func (s *Server) handleBotUploadTempMedia(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 操作频率超出每分钟限流阈值")
		return
	}
	cfg := s.cfgSnapshot()
	maxLimit := cfg.MaxGroupFileMB * 1024 * 1024
	r.Body = http.MaxBytesReader(w, r.Body, maxLimit+1024*1024)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "上传文件过大")
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	scope := strings.TrimSpace(r.FormValue("scope"))
	if scope == "" {
		scope = "chat_media"
	}
	if scope != "chat_media" && scope != "group_file" {
		writeError(w, http.StatusBadRequest, "BAD_SCOPE", "scope 仅支持 chat_media 或 group_file")
		return
	}
	if scope == "group_file" {
		if !botHasPerm(b, "manage_files") {
			writeError(w, http.StatusForbidden, "NO_PERMISSION", "上传群文件需开启 manage_files 权限")
			return
		}
	} else if !botHasPerm(b, "upload_temp_media") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 upload_temp_media 权限")
		return
	}
	maxBytes := cfg.MaxChatMediaMB * 1024 * 1024
	if scope == "group_file" {
		maxBytes = cfg.MaxGroupFileMB * 1024 * 1024
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "MISSING_FILE", "请选择文件")
		return
	}
	defer file.Close()
	id := auth.RandomID("f_")
	orig := sanitizeFilename(header.Filename)
	ext := safeStorageExt(orig)
	storage := id + ext
	if len(storage) > 64 {
		storage = id
	}
	dstPath := filepath.Join(s.store.FilesDir(), storage)
	dst, err := os.Create(dstPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "WRITE_ERROR", "写入失败")
		return
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(file, maxBytes+1))
	_ = dst.Close()
	if err != nil || n == 0 || n > maxBytes {
		_ = os.Remove(dstPath)
		if n == 0 && err == nil {
			writeError(w, http.StatusBadRequest, "EMPTY_FILE", "文件内容不能为空")
			return
		}
		writeError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "超出文件大小限制")
		return
	}
	var ttlSecs = cfg.MediaTTLSeconds()
	folder := "/"
	if scope == "group_file" {
		folder = sanitizeFolder(r.FormValue("folder"))
		if g, gErr := s.store.GetGroupByID(b.GroupID); gErr == nil && g != nil {
			if g.FileTTLDays > 0 {
				ttlSecs = int64(g.FileTTLDays) * 86400
			}
			usage, _ := s.store.GroupFilesUsageBytes(b.GroupID)
			if usage+n > g.FileQuotaBytes {
				_ = os.Remove(dstPath)
				writeError(w, http.StatusInsufficientStorage, "QUOTA_EXCEEDED", "群文件空间配额不足")
				return
			}
		}
	}
	mimeType := detectFileMime(dstPath, header.Header.Get("Content-Type"), ext)
	if scope == "chat_media" && (mimeType == "text/html" || mimeType == "image/svg+xml" || mimeType == "text/xml") {
		_ = os.Remove(dstPath)
		writeError(w, http.StatusBadRequest, "UNSUPPORTED_MEDIA", "不支持上传 HTML / SVG / XML 类型媒体")
		return
	}
	now := time.Now().Unix()
	exp := now + ttlSecs
	rec := &store.FileRecord{
		ID:          id,
		Scope:       scope,
		TargetType:  "group",
		TargetID:    b.GroupID,
		UploaderID:  b.CreatedBy,
		Filename:    orig,
		MimeType:    mimeType,
		SizeBytes:   n,
		SHA256:      hex.EncodeToString(h.Sum(nil)),
		StorageName: storage,
		Folder:      folder,
		ExpiresAt:   &exp,
		CreatedAt:   now,
		URL:         "/api/files/" + id,
	}
	if err := s.store.InsertFile(rec); err != nil {
		_ = os.Remove(dstPath)
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "索引保存失败")
		return
	}
	if scope == "group_file" {
		s.notifyGroupMembers(b.GroupID, "group.event", map[string]any{"kind": "files_updated", "group_id": b.GroupID})
	}
	writeJSON(w, http.StatusCreated, map[string]any{"file": rec})
}

