package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"privatechat/internal/auth"
	"privatechat/internal/config"
	"privatechat/internal/store"
)

func (s *Server) handleListConversations(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	list, err := s.store.ListConversations(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取会话列表失败")
		return
	}
	for i := range list {
		if list[i].TargetType == "dm" {
			list[i].Online, list[i].Status = s.hub.UserStatus(list[i].TargetID, list[i].StatusPref)
		}
	}
	if list == nil {
		list = []store.ConversationSummary{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversations": list})
}

func (s *Server) handleUpdateConversationMeta(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		TargetType string `json:"target_type"`
		TargetID   int64  `json:"target_id"`
		Pinned     *bool  `json:"pinned"`
		Muted      *bool  `json:"muted"`
		Hidden     *bool  `json:"hidden"`
	}
	if err := readJSON(r, &req); err != nil || (req.TargetType != "dm" && req.TargetType != "group") || req.TargetID <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_PARAMS", "参数无效")
		return
	}
	if err := s.store.SetConversationMeta(u.ID, req.TargetType, req.TargetID, req.Pinned, req.Muted, req.Hidden); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "更新失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSearchMessages(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	targetType := r.URL.Query().Get("target_type")
	targetID, err := strconv.ParseInt(r.URL.Query().Get("target_id"), 10, 64)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if err != nil || targetID <= 0 || (targetType != "dm" && targetType != "group") || q == "" {
		writeError(w, http.StatusBadRequest, "BAD_PARAMS", "参数无效")
		return
	}
	if targetType == "group" {
		if _, err := s.requireGroupRole(targetID, u.ID); err != nil {
			writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
			return
		}
	} else {
		if ok, _, _ := s.store.AreFriends(u.ID, targetID); !ok {
			writeError(w, http.StatusForbidden, "NOT_FRIENDS", "对方不是你的好友")
			return
		}
	}
	msgs, err := s.store.SearchMessages(u.ID, targetType, targetID, q, 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "搜索失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	targetType := r.URL.Query().Get("target_type")
	targetID, err := strconv.ParseInt(r.URL.Query().Get("target_id"), 10, 64)
	beforeID, _ := strconv.ParseInt(r.URL.Query().Get("before_id"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || targetID <= 0 || (targetType != "dm" && targetType != "group") {
		writeError(w, http.StatusBadRequest, "BAD_PARAMS", "参数无效")
		return
	}
	if targetType == "group" {
		if _, err := s.requireGroupRole(targetID, u.ID); err != nil {
			writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
			return
		}
	} else {
		if ok, _, _ := s.store.AreFriends(u.ID, targetID); !ok {
			writeError(w, http.StatusForbidden, "NOT_FRIENDS", "对方不是你的好友")
			return
		}
	}
	msgs, err := s.store.ListMessages(u.ID, targetType, targetID, beforeID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取消息失败")
		return
	}
	if msgs == nil {
		msgs = []store.Message{}
	}
	// Personalize embedded anonymous poll metadata strictly for the requesting viewer so they
	// can see/toggle their own vote on reload while all other voters remain masked (-1).
	if targetType == "group" {
		for i := range msgs {
			if msgs[i].Kind != "poll" || msgs[i].Recalled || msgs[i].MetaJSON == "" {
				continue
			}
			var meta map[string]any
			if json.Unmarshal([]byte(msgs[i].MetaJSON), &meta) != nil {
				continue
			}
			pObj, ok := meta["poll"].(map[string]any)
			if !ok {
				continue
			}
			anon, _ := pObj["anonymous"].(bool)
			pid, _ := pObj["id"].(string)
			if !anon || pid == "" {
				continue
			}
			if poll, pErr := s.store.GetGroupPollByID(pid); pErr == nil && poll.GroupID == targetID {
				meta["poll"] = poll.SanitizeForViewer(u.ID)
				if b, mErr := json.Marshal(meta); mErr == nil {
					msgs[i].MetaJSON = string(b)
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

func (s *Server) handleMarkRead(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		TargetType    string `json:"target_type"`
		TargetID      int64  `json:"target_id"`
		LastReadMsgID int64  `json:"last_read_msg_id"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	if (req.TargetType != "dm" && req.TargetType != "group") || req.TargetID <= 0 || req.LastReadMsgID < 0 {
		writeError(w, http.StatusBadRequest, "BAD_TARGET", "目标参数无效")
		return
	}
	if req.TargetType == "group" {
		if _, err := s.requireGroupRole(req.TargetID, u.ID); err != nil {
			writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
			return
		}
	} else {
		if ok, _, _ := s.store.AreFriends(u.ID, req.TargetID); !ok {
			writeError(w, http.StatusForbidden, "NOT_FRIENDS", "对方不是你的好友")
			return
		}
	}
	_ = s.store.MarkRead(u.ID, req.TargetType, req.TargetID, req.LastReadMsgID)
	s.hub.SendToUser(u.ID, "self.read", "", map[string]any{
		"target_type":      req.TargetType,
		"target_id":        req.TargetID,
		"last_read_msg_id": req.LastReadMsgID,
	})
	if req.TargetType == "dm" {
		s.hub.SendToUser(req.TargetID, "chat.read", "", map[string]any{
			"user_id":          u.ID,
			"target_type":      "dm",
			"target_id":        u.ID,
			"last_read_msg_id": req.LastReadMsgID,
		})
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func sanitizeFilename(name string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	cleaned = filepath.Base(cleaned)
	cleaned = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '"' || r == '/' || r == '\\' {
			return '_'
		}
		return r
	}, cleaned)
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "file"
	}
	if len([]rune(cleaned)) > 120 {
		cleaned = string([]rune(cleaned)[:120])
	}
	return cleaned
}

// safeStorageExt only retains strict alphanumeric extensions (e.g. ".png", ".pdf") for on-disk filenames.
func safeStorageExt(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	if len(ext) < 2 || len(ext) > 10 || ext[0] != '.' {
		return ""
	}
	for i := 1; i < len(ext); i++ {
		c := ext[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return ""
		}
	}
	return ext
}

func sanitizeFolder(folder string) string {
	f := strings.ReplaceAll(strings.TrimSpace(folder), "\\", "/")
	f = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, f)
	if f == "" {
		return "/"
	}
	parts := strings.Split(f, "/")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." || p == ".." {
			continue
		}
		clean = append(clean, p)
	}
	if len(clean) == 0 {
		return "/"
	}
	out := "/" + strings.Join(clean, "/")
	if runes := []rune(out); len(runes) > 64 {
		out = string(runes[:64])
	}
	return out
}

func detectFileMime(filePath, headerMime, ext string) string {
	hMime := strings.ToLower(strings.TrimSpace(strings.Split(headerMime, ";")[0]))
	sniffed := "application/octet-stream"
	if fcheck, err := os.Open(filePath); err == nil {
		buf := make([]byte, 512)
		n, _ := fcheck.Read(buf)
		_ = fcheck.Close()
		if n > 0 {
			head := buf[:n]
			// Explicit magic checks for WebP and AVIF
			if n >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
				return "image/webp"
			}
			if n >= 12 && string(head[4:8]) == "ftyp" && (string(head[8:12]) == "avif" || string(head[8:12]) == "avis") {
				return "image/avif"
			}
			// Explicit check for SVG/HTML payloads masquerading as other types
			trimmed := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(string(head), "\xef\xbb\xbf")))
			if strings.HasPrefix(trimmed, "<svg") || strings.Contains(trimmed, "<svg ") {
				return "image/svg+xml"
			}
			if strings.HasPrefix(trimmed, "<!doctype html") || strings.HasPrefix(trimmed, "<html") || strings.HasPrefix(trimmed, "<script") {
				return "text/html"
			}
			sniffed = strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(head), ";")[0]))
		}
	}
	// Trust magic detection for images, PDFs, HTML/XML; only fall back to header for safe audio containers or JSON
	switch sniffed {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "application/pdf", "text/html", "text/xml":
		return sniffed
	case "application/octet-stream":
		switch hMime {
		case "audio/webm", "audio/ogg", "audio/mpeg", "audio/mp4", "audio/wav", "video/webm":
			return hMime
		}
		return sniffed
	case "text/plain":
		if strings.ToLower(ext) == ".json" || hMime == "application/json" {
			return "application/json"
		}
		return "text/plain"
	default:
		return sniffed
	}
}

func isSafeInlineMime(mime string) bool {
	m := strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	switch m {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif",
		"audio/webm", "audio/ogg", "audio/mpeg", "audio/mp4", "audio/wav",
		"application/pdf":
		return true
	default:
		return false
	}
}

func (s *Server) handleUploadFile(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	cfg := s.cfgSnapshot()
	maxBytes := cfg.MaxGroupFileMB * 1024 * 1024
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+2*1024*1024)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", fmt.Sprintf("文件大小超出限制（最大 %d MB）", cfg.MaxGroupFileMB))
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	scope := r.FormValue("scope") // chat_media | group_file | avatar
	targetType := r.FormValue("target_type")
	targetID, _ := strconv.ParseInt(r.FormValue("target_id"), 10, 64)
	folder := sanitizeFolder(r.FormValue("folder"))

	switch scope {
	case "avatar":
		targetType = "user"
		targetID = u.ID
	case "group_avatar", "bot_avatar":
		targetType = "group"
		mem, err := s.requireGroupRole(targetID, u.ID)
		if err != nil || !isAdminRole(mem.Role) {
			writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可上传群或机器人头像")
			return
		}
	case "chat_media", "group_file":
		if scope == "group_file" {
			targetType = "group"
		}
		if targetType == "group" {
			mem, err := s.requireGroupRole(targetID, u.ID)
			if err != nil {
				writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
				return
			}
			g, err := s.store.GetGroupByID(targetID)
			if err != nil {
				writeError(w, http.StatusNotFound, "GROUP_NOT_FOUND", "群不存在")
				return
			}
			if (g.MuteAll && !isAdminRole(mem.Role)) || (mem.MuteUntil > time.Now().Unix() && !isAdminRole(mem.Role)) {
				writeError(w, http.StatusForbidden, "MUTED", "当前处于禁言状态，无法上传")
				return
			}
			if scope == "group_file" && !isAdminRole(mem.Role) {
				gs := parseGroupSettings(g.SettingsJSON)
				if !gs["allow_member_file_upload"] {
					writeError(w, http.StatusForbidden, "FORBIDDEN", "当前仅群主/管理员可上传群文件")
					return
				}
			}
		} else if targetType == "dm" {
			if ok, blocked, _ := s.store.AreFriends(u.ID, targetID); !ok || blocked {
				writeError(w, http.StatusForbidden, "NOT_FRIENDS", "无法发送给非好友或已拉黑对象")
				return
			}
		} else {
			writeError(w, http.StatusBadRequest, "BAD_TARGET", "目标类型无效")
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "BAD_SCOPE", "scope 须为 chat_media / group_file / avatar / group_avatar / bot_avatar")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "MISSING_FILE", "请选择要上传的文件")
		return
	}
	defer file.Close()

	sizeLimit := cfg.MaxGroupFileMB * 1024 * 1024
	if scope == "chat_media" {
		sizeLimit = cfg.MaxChatMediaMB * 1024 * 1024
	} else if scope == "avatar" || scope == "group_avatar" || scope == "bot_avatar" {
		sizeLimit = 5 * 1024 * 1024
	}
	if header.Size > sizeLimit {
		writeError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", fmt.Sprintf("超出大小上限（%d MB）", sizeLimit/(1024*1024)))
		return
	}

	var groupTTLDays = cfg.GroupFileTTLDays
	if scope == "group_file" {
		g, _ := s.store.GetGroupByID(targetID)
		if g != nil {
			if g.FileTTLDays > 0 {
				groupTTLDays = g.FileTTLDays
			}
			usage, _ := s.store.GroupFilesUsageBytes(targetID)
			if usage+header.Size > g.FileQuotaBytes {
				writeError(w, http.StatusInsufficientStorage, "QUOTA_EXCEEDED", "群文件空间配额不足，请先清理旧文件")
				return
			}
		}
	}

	id := auth.RandomID("f_")
	origName := sanitizeFilename(header.Filename)
	ext := safeStorageExt(origName)
	storageName := id + ext
	if len(storageName) > 64 {
		storageName = id
	}
	dstPath := filepath.Join(s.store.FilesDir(), storageName)
	dst, err := os.Create(dstPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "WRITE_ERROR", "文件保存失败")
		return
	}

	hasher := sha256.New()
	limited := io.LimitReader(file, sizeLimit+1)
	written, err := io.Copy(io.MultiWriter(dst, hasher), limited)
	_ = dst.Close()
	if err != nil || written > sizeLimit {
		_ = os.Remove(dstPath)
		writeError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "文件写入失败或超出限制")
		return
	}
	if written == 0 {
		_ = os.Remove(dstPath)
		writeError(w, http.StatusBadRequest, "EMPTY_FILE", "文件内容不能为空")
		return
	}
	// Re-check actual written bytes against group file quota (protects against spoofed multipart header size)
	if scope == "group_file" {
		if g, err := s.store.GetGroupByID(targetID); err == nil && g != nil {
			usage, _ := s.store.GroupFilesUsageBytes(targetID)
			if usage+written > g.FileQuotaBytes {
				_ = os.Remove(dstPath)
				writeError(w, http.StatusInsufficientStorage, "QUOTA_EXCEEDED", "群文件空间配额不足，请先清理旧文件")
				return
			}
		}
	}

	mimeType := detectFileMime(dstPath, header.Header.Get("Content-Type"), ext)
	if scope == "avatar" || scope == "group_avatar" || scope == "bot_avatar" {
		lowerMime := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
		switch lowerMime {
		case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif":
		default:
			_ = os.Remove(dstPath)
			writeError(w, http.StatusBadRequest, "INVALID_IMAGE", "头像仅支持 PNG / JPG / GIF / WebP / AVIF 图片格式")
			return
		}
	}

	now := time.Now().Unix()
	var expiresAt *int64
	switch scope {
	case "chat_media":
		v := now + cfg.MediaTTLSeconds()
		expiresAt = &v
	case "group_file":
		v := now + int64(groupTTLDays)*86400
		expiresAt = &v
	}

	rec := &store.FileRecord{
		ID:          id,
		Scope:       scope,
		TargetType:  targetType,
		TargetID:    targetID,
		UploaderID:  u.ID,
		Filename:    origName,
		MimeType:    mimeType,
		SizeBytes:   written,
		SHA256:      hex.EncodeToString(hasher.Sum(nil)),
		StorageName: storageName,
		Folder:      folder,
		Pinned:      false,
		ExpiresAt:   expiresAt,
		CreatedAt:   now,
		URL:         "/api/files/" + id,
	}
	if err := s.store.InsertFile(rec); err != nil {
		_ = os.Remove(dstPath)
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "保存文件索引失败")
		return
	}

	if scope == "avatar" {
		oldAvatar := u.AvatarURL
		urlStr := rec.URL
		_, _ = s.store.UpdateUserProfile(u.ID, nil, &urlStr, nil, nil, nil)
		s.hub.UpdateUserMeta(u.ID, u.Nickname, urlStr, u.StatusPref)
		if oldAvatar != rec.URL {
			s.safeDeleteOwnedAvatarFile(oldAvatar, "avatar", u.ID)
		}
	}
	if scope == "group_file" {
		s.notifyGroupMembers(targetID, "group.event", map[string]any{"kind": "files_updated", "group_id": targetID})
		s.dispatchGroupBotEvent(targetID, "file.uploaded", map[string]any{
			"file_id":       rec.ID,
			"filename":      rec.Filename,
			"size_bytes":    rec.SizeBytes,
			"mime_type":     rec.MimeType,
			"folder":        rec.Folder,
			"uploader_id":   u.ID,
			"uploader_name": u.Nickname,
		})
	}
	rec.UploaderName = u.Nickname
	writeJSON(w, http.StatusCreated, map[string]any{"file": rec})
}

func (s *Server) handleListGroupFiles(w http.ResponseWriter, r *http.Request) {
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
	files, err := s.store.ListGroupFiles(gid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取群文件失败")
		return
	}
	usage, _ := s.store.GroupFilesUsageBytes(gid)
	g, _ := s.store.GetGroupByID(gid)
	var quota int64
	var ttlDays = s.cfgSnapshot().GroupFileTTLDays
	if g != nil {
		quota = g.FileQuotaBytes
		ttlDays = g.FileTTLDays
	}
	if files == nil {
		files = []store.FileRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"files":       files,
		"usage_bytes": usage,
		"quota_bytes": quota,
		"ttl_days":    ttlDays,
	})
}

// isPathWithinDir verifies that fullPath resolves strictly inside baseDir (blocks symlink & traversal escapes).
func isPathWithinDir(baseDir, fullPath string) bool {
	realBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		return false
	}
	realTarget, err := filepath.EvalSymlinks(fullPath)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(realBase, realTarget)
	if err != nil || rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}

func (s *Server) handleDownloadFile(w http.ResponseWriter, r *http.Request) {
	fid := r.PathValue("id")
	rec, err := s.store.GetFileByID(fid)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "文件不存在或已过期删除")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取失败")
		return
	}
	if !rec.Pinned && rec.ExpiresAt != nil && *rec.ExpiresAt <= time.Now().Unix() {
		_, _ = s.store.DeleteFile(rec.ID)
		writeError(w, http.StatusGone, "FILE_EXPIRED", "文件已超过留存时间并被自动删除")
		return
	}

	// Avatars (user, group & bot) can be viewed without strict membership checks; other files require strict authorization
	u, _, err := s.authenticate(r)
	if rec.Scope != "avatar" && rec.Scope != "group_avatar" && rec.Scope != "bot_avatar" {
		if err != nil {
			// Allow authorized Bot Console key sessions to preview group media (e.g. CardBuilder image_url)
			if rec.TargetType == "group" && s.cfgSnapshot().EnableBotConsole {
				if tok := extractToken(r); tok != "" {
					if sess, sErr := s.store.GetBotConsoleSessionByTokenHash(auth.HashToken(tok)); sErr == nil &&
						s.verifyActiveConsoleSession(sess) == nil &&
						s.authorizeConsoleGroup(sess, rec.TargetID, false) == nil {
						goto fileAuthorized
					}
				}
			}
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录后访问")
			return
		}
		switch rec.TargetType {
		case "group":
			if _, err := s.requireGroupRole(rec.TargetID, u.ID); err != nil {
				writeError(w, http.StatusForbidden, "FORBIDDEN", "你无权访问该群文件")
				return
			}
		case "dm":
			if u.ID != rec.UploaderID && u.ID != rec.TargetID {
				writeError(w, http.StatusForbidden, "FORBIDDEN", "你无权访问该私聊媒体")
				return
			}
		default:
			writeError(w, http.StatusForbidden, "FORBIDDEN", "无权访问该文件")
			return
		}
	}
fileAuthorized:

	fullPath := filepath.Join(s.store.FilesDir(), filepath.Base(rec.StorageName))
	if _, err := os.Stat(fullPath); err != nil {
		writeError(w, http.StatusNotFound, "FILE_MISSING", "磁盘文件已被清理")
		return
	}
	if !isPathWithinDir(s.store.FilesDir(), fullPath) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "非法文件路径")
		return
	}

	if r.Method == http.MethodGet && r.URL.Query().Get("download") == "1" {
		s.store.IncrementFileDownload(rec.ID)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Handle safe inline previews (images/audio/PDF/plain text; strictly force download for SVG/HTML/XML)
	mimeLower := strings.ToLower(strings.TrimSpace(strings.Split(rec.MimeType, ";")[0]))
	extLower := strings.ToLower(filepath.Ext(rec.Filename))
	isUnsafe := extLower == ".svg" || extLower == ".html" || extLower == ".htm" || extLower == ".xml" ||
		strings.Contains(mimeLower, "svg") || strings.Contains(mimeLower, "html") || strings.Contains(mimeLower, "xml")
	if !isUnsafe {
		// Allow Tauri desktop (http://tauri.localhost / tauri://localhost) to load avatars, chat images,
		// voice clips and inline PDFs across sites; non-avatar files remain strictly protected by auth + ACL checks above.
		w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	}
	isText := !isUnsafe && (strings.HasPrefix(mimeLower, "text/plain") || mimeLower == "application/json" || extLower == ".txt" || extLower == ".md" || extLower == ".log")
	isInlinePDF := !isUnsafe && mimeLower == "application/pdf" && r.URL.Query().Get("download") != "1" && r.URL.Query().Get("preview") != "text"
	if isInlinePDF {
		// Allow Chromium/WebView2's built-in PDF viewer inside <iframe> for Tauri/localhost while blocking third-party framing & scripting
		w.Header().Del("X-Frame-Options")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; object-src 'self'; frame-ancestors 'self' http://tauri.localhost https://tauri.localhost tauri://localhost http://localhost:* http://127.0.0.1:*")
	} else {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	}
	if !isUnsafe && r.URL.Query().Get("preview") == "text" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename*=UTF-8''%s", url.PathEscape(rec.Filename)))
	} else if !isUnsafe && isText && r.URL.Query().Get("download") != "1" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename*=UTF-8''%s", url.PathEscape(rec.Filename)))
	} else if !isUnsafe && isSafeInlineMime(rec.MimeType) && r.URL.Query().Get("download") != "1" {
		w.Header().Set("Content-Type", rec.MimeType)
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename*=UTF-8''%s", url.PathEscape(rec.Filename)))
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(rec.Filename)))
	}
	if rec.Scope == "avatar" || rec.Scope == "group_avatar" || rec.Scope == "bot_avatar" {
		w.Header().Set("Cache-Control", "private, max-age=3600")
	} else {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	http.ServeFile(w, r, fullPath)
}

func (s *Server) handleDeleteFile(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	fid := r.PathValue("id")
	rec, err := s.store.GetFileByID(fid)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "文件不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "查询文件失败")
		return
	}
	allowed := false
	if rec.TargetType == "group" {
		// Group files require active group membership (kicked/departed ex-members cannot delete group files)
		if mem, err := s.requireGroupRole(rec.TargetID, u.ID); err == nil {
			if rec.UploaderID == u.ID || isAdminRole(mem.Role) {
				allowed = true
			} else if g, err := s.store.GetGroupByID(rec.TargetID); err == nil {
				if parseGroupSettings(g.SettingsJSON)["allow_member_file_delete_any"] {
					allowed = true
				}
			}
		}
	} else {
		allowed = rec.UploaderID == u.ID
	}
	if !allowed {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅上传者或群管理员可删除")
		return
	}
	if _, err := s.store.DeleteFile(fid); err != nil {
		writeError(w, http.StatusInternalServerError, "DELETE_FAILED", "删除失败")
		return
	}
	if rec.Scope == "group_file" {
		s.notifyGroupMembers(rec.TargetID, "group.event", map[string]any{"kind": "files_updated", "group_id": rec.TargetID})
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePinFile(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	fid := r.PathValue("id")
	rec, err := s.store.GetFileByID(fid)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "文件不存在")
		return
	}
	if rec.Scope != "group_file" {
		writeError(w, http.StatusBadRequest, "INVALID_SCOPE", "仅群文件支持置顶")
		return
	}
	mem, err := s.requireGroupRole(rec.TargetID, u.ID)
	if err != nil || !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可置顶群文件")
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
	s.notifyGroupMembers(rec.TargetID, "group.event", map[string]any{"kind": "files_updated", "group_id": rec.TargetID})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfgSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":              "ok",
		"version":             config.AppVersion,
		"server_instance_id":  s.store.EnsureServerInstanceID(),
		"server_name":         cfg.ServerName,
		"registration_mode":   cfg.RegistrationMode,
		"online_users":        s.hub.OnlineCount(),
		"voice_mode":          cfg.VoiceMode,
		"web_client_enabled":  cfg.EnableWebClient,
		"msg_ttl_hours":       cfg.MsgTTLHours,
		"group_file_ttl_days": cfg.GroupFileTTLDays,
	})
}

func (s *Server) handleSystemStatus(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	cfg := s.cfgSnapshot()
	var stats any
	var dbSize int64
	if u.Role == "superadmin" {
		st, err := s.store.GetStorageStats()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取状态失败")
			return
		}
		stats = st
		if fi, err := os.Stat(cfg.DBPath()); err == nil {
			dbSize = fi.Size()
		}
	}
	filteredRooms := make(map[string]any)
	if cfg.VoiceMode == "sfu" {
		for rid, peers := range s.sfu.SnapshotRooms() {
			if u.Role == "superadmin" || s.canAccessVoiceRoom(rid, u.ID) {
				filteredRooms[rid] = peers
			}
		}
	} else {
		for rid, peers := range s.hub.ActiveVoiceRooms() {
			if u.Role == "superadmin" || s.canAccessVoiceRoom(rid, u.ID) {
				filteredRooms[rid] = peers
			}
		}
	}
	var rooms any = filteredRooms
	resp := map[string]any{
		"version":            config.AppVersion,
		"server_name":        cfg.ServerName,
		"registration_mode":  cfg.RegistrationMode,
		"online_users":       s.hub.OnlineCount(),
		"voice_mode":         cfg.VoiceMode,
		"web_client_enabled": cfg.EnableWebClient,
		"single_session":     cfg.SingleSession,
		"retention": map[string]any{
			"msg_ttl_hours":         cfg.MsgTTLHours,
			"media_ttl_hours":       cfg.MediaTTLHours,
			"group_file_ttl_days":   cfg.GroupFileTTLDays,
			"cleanup_interval_secs": cfg.CleanupIntervalSecs,
			"max_group_file_mb":     cfg.MaxGroupFileMB,
			"max_group_quota_mb":    cfg.MaxGroupQuotaMB,
		},
		"voice_rooms": rooms,
	}
	if u.Role == "superadmin" {
		resp["db_size_bytes"] = dbSize
		resp["stats"] = stats
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleManualCleanup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u.Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅超级管理员可执行手动清理")
		return
	}
	res, err := s.store.CleanupExpired()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CLEANUP_FAILED", "清理失败")
		return
	}
	relCleaned, _ := s.store.CleanupReleases(s.cfgSnapshot().KeepReleases)
	writeJSON(w, http.StatusOK, map[string]any{"result": res, "releases_cleaned": relCleaned})
}

func (s *Server) handleMoveFileFolder(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	fid := r.PathValue("id")
	rec, err := s.store.GetFileByID(fid)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "文件不存在")
		return
	}
	allowed := false
	if rec.TargetType == "group" {
		if mem, err := s.requireGroupRole(rec.TargetID, u.ID); err == nil {
			if rec.UploaderID == u.ID || isAdminRole(mem.Role) {
				allowed = true
			} else if g, err := s.store.GetGroupByID(rec.TargetID); err == nil {
				if parseGroupSettings(g.SettingsJSON)["allow_member_file_delete_any"] {
					allowed = true
				}
			}
		}
	} else {
		allowed = rec.UploaderID == u.ID
	}
	if !allowed {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "无权移动此文件")
		return
	}
	var req struct {
		Folder string `json:"folder"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "参数无效")
		return
	}
	if err := s.store.UpdateFileFolder(fid, sanitizeFolder(req.Folder)); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "更新失败")
		return
	}
	if rec.Scope == "group_file" {
		s.notifyGroupMembers(rec.TargetID, "group.event", map[string]any{"kind": "files_updated", "group_id": rec.TargetID})
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListVoiceRooms(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	cfg := s.cfgSnapshot()
	if cfg.VoiceMode == "sfu" {
		all := s.sfu.SnapshotRooms()
		filtered := make(map[string]any)
		for rid, peers := range all {
			if s.canAccessVoiceRoom(rid, u.ID) {
				filtered[rid] = peers
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"rooms": filtered, "mode": "sfu"})
		return
	}
	all := s.hub.ActiveVoiceRooms()
	filtered := make(map[string]any)
	for rid, peers := range all {
		if s.canAccessVoiceRoom(rid, u.ID) {
			filtered[rid] = peers
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"rooms": filtered, "mode": "mesh"})
}

func (s *Server) handleRTCConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfgSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":        cfg.VoiceMode,
		"ice_servers": cfg.ICEServers,
	})
}
