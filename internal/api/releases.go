package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"privatechat/internal/auth"
	"privatechat/internal/store"
)

const maxInstallerBytes int64 = 200 << 20 // 200 MB

func safeReleaseFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == ".." {
		return "PrivateChat-setup.exe"
	}
	base = strings.Map(func(r rune) rune {
		if r < 32 || r == '"' || r == '\\' || r == '/' || r == ':' || r == '*' || r == '?' || r == '<' || r == '>' || r == '|' {
			return '_'
		}
		return r
	}, base)
	return base
}

func isValidInstallerExt(filename string) bool {
	ext := strings.ToLower(filepath.Ext(filename))
	return ext == ".exe" || ext == ".msi" || ext == ".apk"
}

func isValidPlatform(platform string) bool {
	if len(platform) == 0 || len(platform) > 32 {
		return false
	}
	for i := 0; i < len(platform); i++ {
		c := platform[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

func (s *Server) handleCheckAppUpdate(w http.ResponseWriter, r *http.Request) {
	current := strings.TrimSpace(r.URL.Query().Get("current"))
	platform := strings.TrimSpace(r.URL.Query().Get("platform"))
	if platform == "" {
		platform = "windows-x64"
	}
	if !isValidPlatform(platform) {
		writeError(w, http.StatusBadRequest, "INVALID_PLATFORM", "无效的平台标识")
		return
	}
	latest, err := s.store.GetLatestAppRelease(platform)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{
			"current":        current,
			"latest_version": current,
			"has_update":     false,
			"release":        nil,
		})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "检查更新失败")
		return
	}
	hasUpdate := false
	if current == "" {
		hasUpdate = true
	} else if store.CompareSemver(latest.Version, current) > 0 {
		hasUpdate = true
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"current":        current,
		"latest_version": latest.Version,
		"has_update":     hasUpdate,
		"release":        latest,
	})
}

func (s *Server) handleListAppReleases(w http.ResponseWriter, r *http.Request) {
	platform := strings.TrimSpace(r.URL.Query().Get("platform"))
	if platform == "" {
		platform = "windows-x64"
	}
	if !isValidPlatform(platform) {
		writeError(w, http.StatusBadRequest, "INVALID_PLATFORM", "无效的平台标识")
		return
	}
	list, err := s.store.ListAppReleases(platform, 20)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "读取版本历史失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"releases": list})
}

func (s *Server) handleDownloadAppRelease(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效版本 ID")
		return
	}
	rel, err := s.store.GetAppReleaseByID(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "版本安装包不存在")
		return
	}
	cleanBase := filepath.Base(rel.StorageName)
	fullPath := filepath.Join(s.store.ReleasesDir(), cleanBase)
	if !isPathWithinDir(s.store.ReleasesDir(), fullPath) {
		writeError(w, http.StatusNotFound, "FILE_MISSING", "安装包文件缺失")
		return
	}
	f, err := os.Open(fullPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "FILE_MISSING", "安装包文件缺失")
		return
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "STAT_ERROR", "读取文件失败")
		return
	}
	fname := safeReleaseFilename(rel.InstallerFilename)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(fname)))
	http.ServeContent(w, r, fname, fi.ModTime(), f)
}

func (s *Server) handleCreateAppRelease(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u.Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅超级管理员可发布新版本")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxInstallerBytes+(8<<20))
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_UPLOAD", "上传请求无效或超过 200 MB 上限")
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	rawVer := strings.TrimSpace(r.FormValue("version"))
	ver, ok := store.NormalizeSemver(rawVer)
	if !ok {
		writeError(w, http.StatusBadRequest, "INVALID_VERSION", "版本号格式需为 X.Y.Z（例如 2.8.1）")
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = "PrivateChat V" + ver
	}
	if len([]rune(title)) > 80 {
		title = string([]rune(title)[:80])
	}
	notes := strings.TrimSpace(r.FormValue("notes"))
	if len([]rune(notes)) > 4000 {
		notes = string([]rune(notes)[:4000])
	}
	platform := strings.TrimSpace(r.FormValue("platform"))
	if platform == "" {
		platform = "windows-x64"
	}
	if !isValidPlatform(platform) {
		writeError(w, http.StatusBadRequest, "INVALID_PLATFORM", "无效的平台标识")
		return
	}
	mandVal := strings.ToLower(strings.TrimSpace(r.FormValue("mandatory")))
	mandatory := mandVal == "1" || mandVal == "true" || mandVal == "on"

	file, header, err := r.FormFile("installer")
	if err != nil {
		writeError(w, http.StatusBadRequest, "MISSING_FILE", "请选择要上传的客户端安装包（.exe / .msi）")
		return
	}
	defer func() { _ = file.Close() }()

	origName := safeReleaseFilename(header.Filename)
	if !isValidInstallerExt(origName) {
		writeError(w, http.StatusBadRequest, "INVALID_EXT", "安装包仅支持 .exe、.msi 或 .apk 格式")
		return
	}

	relDir := s.store.ReleasesDir()
	if err := os.MkdirAll(relDir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "DIR_ERROR", "创建版本存储目录失败")
		return
	}
	ext := strings.ToLower(filepath.Ext(origName))
	storageName := auth.RandomID("rel_"+ver+"_") + ext
	tmpPath := filepath.Join(relDir, storageName+".tmp")
	finalPath := filepath.Join(relDir, storageName)

	out, err := os.Create(tmpPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "WRITE_ERROR", "创建临时安装包失败")
		return
	}
	h := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(out, h), io.LimitReader(file, maxInstallerBytes+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil || written == 0 || written > maxInstallerBytes {
		_ = os.Remove(tmpPath)
		if written > maxInstallerBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "安装包不能超过 200 MB")
			return
		}
		writeError(w, http.StatusInternalServerError, "WRITE_ERROR", "写入安装包失败")
		return
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		writeError(w, http.StatusInternalServerError, "RENAME_ERROR", "保存安装包失败")
		return
	}

	sumHex := hex.EncodeToString(h.Sum(nil))
	rel, err := s.store.CreateAppRelease(ver, title, notes, platform, origName, storageName, written, sumHex, mandatory, u.ID)
	if err != nil {
		_ = os.Remove(finalPath)
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			writeError(w, http.StatusConflict, "VERSION_EXISTS", fmt.Sprintf("版本号 V%s 已存在，请先删除旧版本或递增版本号", ver))
			return
		}
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "保存版本记录失败")
		return
	}

	// Auto-prune old release binaries & stale .tmp/orphan files
	cleaned, _ := s.store.CleanupReleases(s.cfgSnapshot().KeepReleases)

	// Real-time push to connected clients matching the target platform!
	targetClientType := "desktop"
	if strings.HasPrefix(strings.ToLower(platform), "android") || strings.HasPrefix(strings.ToLower(platform), "ios") {
		targetClientType = "mobile"
	}
	pushed := s.hub.BroadcastByClientType(targetClientType, "app.update", map[string]any{
		"release": rel,
	})
	writeJSON(w, http.StatusCreated, map[string]any{
		"release": rel,
		"pushed":  pushed,
		"cleaned": cleaned,
	})
}

func (s *Server) handleDeleteAppRelease(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u.Role != "superadmin" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅超级管理员可删除版本")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效版本 ID")
		return
	}
	deleted, err := s.store.DeleteAppRelease(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "版本不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "删除失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted})
}
