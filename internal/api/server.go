package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"privatechat/internal/auth"
	"privatechat/internal/bot"
	"privatechat/internal/config"
	"privatechat/internal/hub"
	"privatechat/internal/modules"
	"privatechat/internal/ratelimit"
	"privatechat/internal/rtc"
	"privatechat/internal/store"
)

const sessionCookieName = "pc_session"

type ctxKey string

const userCtxKey ctxKey = "auth_user"
const tokenCtxKey ctxKey = "auth_token"

type safeBotConn struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (bc *safeBotConn) writeJSONBytes(b []byte) error {
	bc.mu.Lock()
	defer bc.mu.Unlock()
	_ = bc.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return bc.conn.WriteMessage(websocket.TextMessage, b)
}

func (bc *safeBotConn) writePing() error {
	bc.mu.Lock()
	defer bc.mu.Unlock()
	_ = bc.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return bc.conn.WriteMessage(websocket.PingMessage, nil)
}

func (bc *safeBotConn) close() {
	bc.mu.Lock()
	defer bc.mu.Unlock()
	_ = bc.conn.Close()
}

type Server struct {
	cfg      config.Config
	store    *store.Store
	hub      *hub.Hub
	bots     *bot.Engine
	sfu      *rtc.SFU
	modules  *modules.Registry
	staticFS fs.FS
	mux      *http.ServeMux

	regMu         sync.Mutex
	cfgMu         sync.RWMutex
	loginFails        *ratelimit.FailTracker
	ipLimiter         *ratelimit.WindowLimiter
	authLimiter       *ratelimit.WindowLimiter
	botLimiter        *ratelimit.WindowLimiter
	cardActionLimiter *ratelimit.WindowLimiter
	wsConnLimiter     *ratelimit.ConnLimiter

	botConnsMu        sync.RWMutex
	botConns          map[int64]map[*safeBotConn]struct{}
	botConsoleKeyHash string
	llmMasterKey      []byte
	llmSem            chan struct{}
}

func NewServer(cfg config.Config, st *store.Store, staticFS fs.FS) *Server {
	// Ensure consistent MIME types on Windows where registry .svg mapping can break <img> under nosniff
	_ = mime.AddExtensionType(".svg", "image/svg+xml")
	_ = mime.AddExtensionType(".js", "application/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".css", "text/css; charset=utf-8")

	s := &Server{
		cfg:        cfg,
		store:      st,
		staticFS:   staticFS,
		mux:        http.NewServeMux(),
		loginFails:        ratelimit.NewFailTracker(5*time.Minute, 4096),
		ipLimiter:         ratelimit.NewWindowLimiter(60*time.Second, 4096),
		authLimiter:       ratelimit.NewWindowLimiter(60*time.Second, 4096),
		botLimiter:        ratelimit.NewWindowLimiter(60*time.Second, 2048),
		cardActionLimiter: ratelimit.NewWindowLimiter(60*time.Second, 4096),
		wsConnLimiter:     ratelimit.NewConnLimiter(),
		botConns:          make(map[int64]map[*safeBotConn]struct{}),
		llmSem:            make(chan struct{}, maxLLMConcurrency),
	}
	s.loadPersistedSettings()
	s.initBotConsoleServerKey()
	s.initLLMMasterKey()
	s.modules = modules.NewRegistry(s.cfgSnapshot)
	s.bots = bot.NewEngineWithConfig(
		func(groupID, mentionUserID int64, text string) {
			s.sendSystemOrBotMessage(groupID, nil, "群小助手", "text", text, "{}")
		},
		func() []string {
			return s.cfgSnapshot().WebhookAllowHosts
		},
		func(res bot.DeliveryResult) {
			_ = s.store.InsertBotDelivery(store.BotDeliveryLog{
				BotID:      res.BotID,
				DeliveryID: res.DeliveryID,
				Event:      res.Event,
				TargetURL:  res.TargetURL,
				StatusCode: res.StatusCode,
				LatencyMs:  res.LatencyMs,
				Attempts:   res.Attempts,
				Success:     res.Success,
				ErrorMsg:    res.ErrorMsg,
				PayloadJSON: res.PayloadJSON,
				CreatedAt:   res.CreatedAt,
			})
		},
	)
	s.bots.SetLLMAllowHostsFn(func() []string {
		return s.cfgSnapshot().LLMAllowHosts
	})
	s.hub = hub.New(s.cfg.MaxOnlineUsers, s.handleWSEvent)
	s.sfu = rtc.NewSFUWithConfig(
		s.cfg,
		func(toUserID int64, pktType string, payload any) {
			s.hub.SendToUser(toUserID, pktType, "", payload)
		},
		func(roomID string, peers []rtc.PeerInfo) {
			s.broadcastVoiceRoomState(roomID, peers, len(peers))
		},
	)
	s.hub.SetPresenceHook(func(userID int64, online bool, status string) {
		if !online {
			s.sfu.LeaveAll(userID)
		}
		related, err := s.store.ListRelatedUserIDs(userID)
		if err != nil || len(related) == 0 {
			return
		}
		s.hub.SendToUsers(related, "presence.update", "", map[string]any{
			"user_id": userID,
			"online":  online,
			"status":  status,
		})
	})
	s.hub.SetClientDisconnectHook(func(userID int64, sessionHash string) {
		s.sfu.LeaveBySession(userID, sessionHash)
	})
	s.hub.SetVoiceStateHook(func(roomID string, peers []hub.VoicePeer) {
		s.broadcastVoiceRoomState(roomID, peers, len(peers))
	})
	s.routes()
	return s
}

func (s *Server) loadPersistedSettings() {
	vals, err := s.store.GetAllServerSettings()
	if err != nil || len(vals) == 0 {
		return
	}
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	if v, ok := vals["server_name"]; ok && strings.TrimSpace(v) != "" {
		s.cfg.ServerName = strings.TrimSpace(v)
	}
	if v, ok := vals["registration_mode"]; ok && (v == "open" || v == "invite" || v == "closed") {
		s.cfg.RegistrationMode = v
		s.cfg.AllowPublicRegister = v == "open"
	}
	if v, ok := vals["single_session"]; ok {
		s.cfg.SingleSession = v == "true" || v == "1"
	}
	if v, ok := vals["enable_web_client"]; ok {
		s.cfg.EnableWebClient = v == "true" || v == "1"
	}
	if v, ok := vals["enable_bot_console"]; ok {
		s.cfg.EnableBotConsole = v == "true" || v == "1"
	}
	if v, ok := vals["msg_ttl_hours"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 720 {
			s.cfg.MsgTTLHours = n
		}
	}
	if v, ok := vals["media_ttl_hours"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 720 {
			s.cfg.MediaTTLHours = n
		}
	}
	if v, ok := vals["group_file_ttl_days"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 365 {
			s.cfg.GroupFileTTLDays = n
		}
	}
	if v, ok := vals["keep_releases"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 20 {
			s.cfg.KeepReleases = n
		}
	}
	if v, ok := vals["max_online_users"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 5 && n <= 2000 {
			s.cfg.MaxOnlineUsers = n
		}
	}
}

func (s *Server) cfgSnapshot() config.Config {
	s.cfgMu.RLock()
	cfg := s.cfg
	s.cfgMu.RUnlock()
	return cfg
}

func (s *Server) KeepReleases() int {
	return s.cfgSnapshot().KeepReleases
}

func (s *Server) Hub() *hub.Hub {
	return s.hub
}

// Close releases active SFU voice connections/sockets, bot reminders/WebSockets, and client sockets on graceful shutdown.
func (s *Server) Close() {
	if s.bots != nil {
		s.bots.Close()
	}
	if s.sfu != nil {
		s.sfu.Close()
	}
	s.botConnsMu.Lock()
	allBots := s.botConns
	s.botConns = make(map[int64]map[*safeBotConn]struct{})
	s.botConnsMu.Unlock()
	for _, set := range allBots {
		for bc := range set {
			bc.close()
		}
	}
	if s.hub != nil {
		s.hub.CloseAll()
	}
}

func withPanicRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[panic] %s %s: %v\n%s", r.Method, r.URL.Path, rec, string(debug.Stack()))
				writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "服务器内部异常，请稍后重试")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) Handler() http.Handler {
	return withPanicRecovery(s.withSecurityHeaders(withGzip(s.mux)))
}

func (s *Server) isAllowedOrigin(origin, host string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	hostname := strings.ToLower(u.Hostname())
	if scheme == "tauri" && (hostname == "localhost" || hostname == "") {
		return true
	}
	if scheme == "http" || scheme == "https" {
		if hostname == "localhost" || hostname == "127.0.0.1" || hostname == "tauri.localhost" {
			return true
		}
		if host != "" && strings.EqualFold(u.Host, host) {
			return true
		}
		for _, allowed := range s.cfgSnapshot().CORSOrigins {
			trimmed := strings.TrimSpace(allowed)
			// Never allow wildcard "*" to reflect arbitrary origins alongside Allow-Credentials: true
			if trimmed != "" && trimmed != "*" && strings.EqualFold(trimmed, origin) {
				return true
			}
		}
	}
	return false
}

func (s *Server) allowIPRequest(ip string) bool {
	return s.ipLimiter.Allow(ip, 300)
}

func (s *Server) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-site")
		w.Header().Set("X-Permitted-Cross-Domain-Policies", "none")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(self), geolocation=()")
		origin := r.Header.Get("Origin")
		if origin != "" && s.isAllowedOrigin(origin, r.Host) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Client-Type, X-Device-Name")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		} else if origin != "" && r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		ip := clientIP(r)
		if r.URL.Path == "/api/auth/login" || r.URL.Path == "/api/auth/register" || r.URL.Path == "/api/auth/reset-password" {
			if !s.authLimiter.Allow(ip, 40) {
				writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "认证请求过于频繁，请稍后再试")
				return
			}
		}
		if (strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/ws" || r.URL.Path == "/ws/bot") &&
			!s.allowIPRequest(ip) {
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后再试")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// validateOwnedAvatarURL ensures an avatar URL is either empty or references an uploaded file
// strictly owned by the target user/group (prevents arbitrary file deletion IDOR and IP-tracking external URLs).
func (s *Server) validateOwnedAvatarURL(rawURL, expectedScope string, ownerTargetID int64) (string, bool) {
	av := strings.TrimSpace(rawURL)
	if av == "" {
		return "", true
	}
	if !strings.HasPrefix(av, "/api/files/") {
		return "", false
	}
	fid := strings.TrimPrefix(av, "/api/files/")
	if fid == "" || strings.ContainsAny(fid, "/\\?&#") {
		return "", false
	}
	rec, err := s.store.GetFileByID(fid)
	if err != nil || rec.Scope != expectedScope {
		return "", false
	}
	if expectedScope == "avatar" && rec.UploaderID != ownerTargetID {
		return "", false
	}
	if (expectedScope == "group_avatar" || expectedScope == "bot_avatar") && (rec.TargetType != "group" || rec.TargetID != ownerTargetID) {
		return "", false
	}
	return "/api/files/" + rec.ID, true
}

// safeDeleteOwnedAvatarFile deletes a previous avatar file only if it truly matches the expected scope and owner.
func (s *Server) safeDeleteOwnedAvatarFile(avatarURL, expectedScope string, ownerTargetID int64) {
	if !strings.HasPrefix(avatarURL, "/api/files/") {
		return
	}
	oldID := strings.TrimPrefix(avatarURL, "/api/files/")
	if oldID == "" || strings.ContainsAny(oldID, "/\\?&#") {
		return
	}
	rec, err := s.store.GetFileByID(oldID)
	if err != nil || rec.Scope != expectedScope {
		return
	}
	if expectedScope == "avatar" && rec.UploaderID != ownerTargetID {
		return
	}
	if (expectedScope == "group_avatar" || expectedScope == "bot_avatar") && (rec.TargetType != "group" || rec.TargetID != ownerTargetID) {
		return
	}
	_, _ = s.store.DeleteFile(oldID)
}

func (s *Server) broadcastVoiceRoomState(roomID string, peers any, peerCount int) {
	payload := map[string]any{
		"room_id": roomID,
		"peers":   peers,
	}
	if strings.HasPrefix(roomID, "group:") {
		var gid int64
		if _, err := parseRoomGroupID(roomID, &gid); err == nil && gid > 0 {
			if ids, err := s.store.ListGroupMemberIDs(gid); err == nil {
				s.hub.SendToUsers(ids, "rtc.room_state", "", payload)
				return
			}
		}
	} else if strings.HasPrefix(roomID, "dm:") {
		parts := strings.Split(strings.TrimPrefix(roomID, "dm:"), "-")
		if len(parts) == 2 {
			var u1, u2 int64
			if parseInt64(parts[0], &u1) && parseInt64(parts[1], &u2) {
				s.hub.SendToUsers([]int64{u1, u2}, "rtc.room_state", "", payload)
				if peerCount == 0 {
					// If caller hangs up or drops before callee answers, dismiss pending ring/invite immediately
					s.hub.SendToUsers([]int64{u1, u2}, "rtc.invite_dismiss", "", map[string]any{
						"room_id": roomID,
					})
				}
				return
			}
		}
	}
	// Never broadcast private room state to unrelated users if roomID format is unrecognized
	_ = payload
}

func parseRoomGroupID(roomID string, out *int64) (bool, error) {
	ok := parseInt64(strings.TrimPrefix(roomID, "group:"), out)
	return ok, nil
}

func parseInt64(s string, out *int64) bool {
	var v int64
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		v = v*10 + int64(s[i]-'0')
	}
	*out = v
	return true
}

func (s *Server) routes() {
	// Public auth & bootstrap
	s.mux.HandleFunc("GET /api/auth/bootstrap", s.handleBootstrap)
	s.mux.HandleFunc("POST /api/auth/register", s.handleRegister)
	s.mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	s.mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	s.mux.HandleFunc("POST /api/auth/reset-password", s.handleResetPasswordByRecoveryKey)

	// Authenticated user endpoints & device sessions
	s.mux.HandleFunc("GET /api/auth/me", s.requireAuth(s.handleMe))
	s.mux.HandleFunc("POST /api/auth/change-password", s.requireAuth(s.handleChangePassword))
	s.mux.HandleFunc("POST /api/auth/recovery-key/reset", s.requireAuth(s.handleResetRecoveryKey))
	s.mux.HandleFunc("POST /api/auth/delete-account", s.requireAuth(s.handleDeleteSelfAccount))
	s.mux.HandleFunc("GET /api/auth/sessions", s.requireAuth(s.handleListSessions))
	s.mux.HandleFunc("DELETE /api/auth/sessions/{id}", s.requireAuth(s.handleRevokeSession))
	s.mux.HandleFunc("POST /api/auth/sessions/revoke-others", s.requireAuth(s.handleRevokeOtherSessions))
	s.mux.HandleFunc("PATCH /api/users/me", s.requireAuth(s.handleUpdateMe))
	s.mux.HandleFunc("GET /api/users/search", s.requireAuth(s.handleSearchUsers))
	s.mux.HandleFunc("GET /api/users/directory", s.requireAuth(s.handleUserDirectory))
	s.mux.HandleFunc("GET /api/users/{id}", s.requireAuth(s.handleGetUserProfile))

	// Invites & Account management (server owner / superadmin)
	s.mux.HandleFunc("GET /api/admin/settings", s.requireAuth(s.handleGetServerSettings))
	s.mux.HandleFunc("PATCH /api/admin/settings", s.requireAuth(s.handleUpdateServerSettings))
	s.mux.HandleFunc("POST /api/admin/owner/transfer", s.requireAuth(s.handleTransferServerOwner))
	s.mux.HandleFunc("GET /api/admin/invites", s.requireAuth(s.handleListInvites))
	s.mux.HandleFunc("POST /api/admin/invites", s.requireAuth(s.handleCreateInvite))
	s.mux.HandleFunc("DELETE /api/admin/invites/{code}", s.requireAuth(s.handleDeleteInvite))
	s.mux.HandleFunc("POST /api/admin/cleanup", s.requireAuth(s.handleManualCleanup))
	s.mux.HandleFunc("GET /api/admin/users", s.requireAuth(s.handleAdminListUsers))
	s.mux.HandleFunc("POST /api/admin/users", s.requireAuth(s.handleAdminCreateUser))
	s.mux.HandleFunc("PATCH /api/admin/users/{id}", s.requireAuth(s.handleAdminUpdateUser))
	s.mux.HandleFunc("POST /api/admin/users/{id}/reset-password", s.requireAuth(s.handleAdminResetPassword))
	s.mux.HandleFunc("POST /api/admin/users/{id}/kick", s.requireAuth(s.handleAdminKickUser))
	s.mux.HandleFunc("DELETE /api/admin/users/{id}", s.requireAuth(s.handleAdminDeleteUser))

	// Friends
	s.mux.HandleFunc("GET /api/friends", s.requireAuth(s.handleListFriends))
	s.mux.HandleFunc("PATCH /api/friends/groups/rename", s.requireAuth(s.handleRenameFriendGroup))
	s.mux.HandleFunc("POST /api/friends/requests", s.requireAuth(s.handleCreateFriendRequest))
	s.mux.HandleFunc("GET /api/friends/requests", s.requireAuth(s.handleListFriendRequests))
	s.mux.HandleFunc("POST /api/friends/requests/{id}/handle", s.requireAuth(s.handleRespondFriendRequest))
	s.mux.HandleFunc("PATCH /api/friends/{id}", s.requireAuth(s.handleUpdateFriend))
	s.mux.HandleFunc("DELETE /api/friends/{id}", s.requireAuth(s.handleDeleteFriend))

	// Groups
	s.mux.HandleFunc("GET /api/groups", s.requireAuth(s.handleListGroups))
	s.mux.HandleFunc("POST /api/groups", s.requireAuth(s.handleCreateGroup))
	s.mux.HandleFunc("POST /api/groups/join", s.requireAuth(s.handleJoinGroup))
	s.mux.HandleFunc("GET /api/groups/requests/pending", s.requireAuth(s.handleListMyPendingGroupJoinRequests))
	s.mux.HandleFunc("GET /api/groups/{id}", s.requireAuth(s.handleGetGroup))
	s.mux.HandleFunc("PATCH /api/groups/{id}", s.requireAuth(s.handleUpdateGroup))
	s.mux.HandleFunc("DELETE /api/groups/{id}", s.requireAuth(s.handleDeleteGroup))
	s.mux.HandleFunc("POST /api/groups/{id}/leave", s.requireAuth(s.handleLeaveGroup))
	s.mux.HandleFunc("POST /api/groups/{id}/invite/reset", s.requireAuth(s.handleResetGroupInvite))
	s.mux.HandleFunc("POST /api/groups/{id}/transfer", s.requireAuth(s.handleTransferGroup))
	s.mux.HandleFunc("GET /api/groups/{id}/members", s.requireAuth(s.handleListGroupMembers))
	s.mux.HandleFunc("POST /api/groups/{id}/members", s.requireAuth(s.handleAddGroupMember))
	s.mux.HandleFunc("PATCH /api/groups/{id}/members/{uid}", s.requireAuth(s.handleUpdateGroupMember))
	s.mux.HandleFunc("DELETE /api/groups/{id}/members/{uid}", s.requireAuth(s.handleKickGroupMember))
	s.mux.HandleFunc("GET /api/groups/{id}/bans", s.requireAuth(s.handleListGroupBans))
	s.mux.HandleFunc("DELETE /api/groups/{id}/bans/{uid}", s.requireAuth(s.handleUnbanGroupMember))
	s.mux.HandleFunc("GET /api/groups/{id}/requests", s.requireAuth(s.handleListGroupJoinRequests))
	s.mux.HandleFunc("POST /api/groups/{id}/requests/{rid}/handle", s.requireAuth(s.handleRespondGroupJoinRequest))
	s.mux.HandleFunc("GET /api/groups/{id}/audit", s.requireAuth(s.handleListGroupAudit))
	s.mux.HandleFunc("GET /api/groups/{id}/announcements", s.requireAuth(s.handleListGroupAnnouncements))
	s.mux.HandleFunc("POST /api/groups/{id}/announcements", s.requireAuth(s.handleCreateGroupAnnouncement))
	s.mux.HandleFunc("PATCH /api/groups/{id}/announcements/{aid}", s.requireAuth(s.handleUpdateGroupAnnouncement))
	s.mux.HandleFunc("DELETE /api/groups/{id}/announcements/{aid}", s.requireAuth(s.handleDeleteGroupAnnouncement))
	s.mux.HandleFunc("GET /api/groups/{id}/files", s.requireAuth(s.handleListGroupFiles))
	s.mux.HandleFunc("POST /api/groups/{id}/unmute-all", s.requireAuth(s.handleUnmuteAllMembers))
	s.mux.HandleFunc("DELETE /api/groups/{id}/messages", s.requireAuth(s.handleClearGroupMessages))

	// Bots (in-app group drawer) & Independent Key-Only Web Bot Console (/bot-console)
	s.mux.HandleFunc("GET /api/bot-console/info", s.handleBotConsoleInfo)
	s.mux.HandleFunc("POST /api/bot-console/auth", s.handleBotConsoleAuth)
	s.mux.HandleFunc("POST /api/bot-console/logout", s.handleBotConsoleLogout)
	s.mux.HandleFunc("GET /api/bot-console/key", s.requireAuth(s.handleGetMyBotConsoleKey))
	s.mux.HandleFunc("POST /api/bot-console/key/rotate", s.requireAuth(s.handleRotateMyBotConsoleKey))
	s.mux.HandleFunc("GET /api/bot-console/overview", s.requireBotConsoleAuth(s.handleBotConsoleOverview))
	s.mux.HandleFunc("GET /api/bot-console/groups/{id}/members", s.requireBotConsoleAuth(s.handleBotConsoleListMembers))
	s.mux.HandleFunc("POST /api/bot-console/groups/{id}/avatar", s.requireBotConsoleAuth(s.handleBotConsoleUploadAvatar))
	s.mux.HandleFunc("POST /api/bot-console/groups/{id}/bots", s.requireBotConsoleAuth(s.handleBotConsoleCreateBot))
	s.mux.HandleFunc("PATCH /api/bot-console/groups/{id}/bots/{bid}", s.requireBotConsoleAuth(s.handleBotConsoleUpdateBot))
	s.mux.HandleFunc("DELETE /api/bot-console/groups/{id}/bots/{bid}", s.requireBotConsoleAuth(s.handleBotConsoleDeleteBot))
	s.mux.HandleFunc("POST /api/bot-console/groups/{id}/bots/{bid}/rotate", s.requireBotConsoleAuth(s.handleBotConsoleRotateToken))
	s.mux.HandleFunc("POST /api/bot-console/groups/{id}/bots/{bid}/rotate-secret", s.requireBotConsoleAuth(s.handleBotConsoleRotateSecret))
	s.mux.HandleFunc("POST /api/bot-console/groups/{id}/bots/{bid}/test-webhook", s.requireBotConsoleAuth(s.handleBotConsoleTestWebhook))
	s.mux.HandleFunc("GET /api/bot-console/groups/{id}/bots/{bid}/deliveries", s.requireBotConsoleAuth(s.handleBotConsoleListDeliveries))
	s.mux.HandleFunc("POST /api/bot-console/groups/{id}/bots/{bid}/deliveries/{did}/replay", s.requireBotConsoleAuth(s.handleBotConsoleReplayDelivery))
	s.mux.HandleFunc("POST /api/bot-console/groups/{id}/bots/{bid}/send-test-card", s.requireBotConsoleAuth(s.handleBotConsoleSendTestCard))
	s.mux.HandleFunc("POST /api/bot-console/groups/{id}/bots/{bid}/send-card", s.requireBotConsoleAuth(s.handleBotConsoleSendCard))
	s.mux.HandleFunc("GET /api/bot-console/groups/{id}/bots/{bid}/kv", s.requireBotConsoleAuth(s.handleBotConsoleListKV))
	s.mux.HandleFunc("PUT /api/bot-console/groups/{id}/bots/{bid}/kv/{key...}", s.requireBotConsoleAuth(s.handleBotConsoleSetKV))
	s.mux.HandleFunc("DELETE /api/bot-console/groups/{id}/bots/{bid}/kv/{key...}", s.requireBotConsoleAuth(s.handleBotConsoleDeleteKV))
	s.mux.HandleFunc("GET /api/bot-console/groups/{id}/points", s.requireBotConsoleAuth(s.handleBotConsoleGetPoints))
	s.mux.HandleFunc("POST /api/bot-console/groups/{id}/points/{uid}/adjust", s.requireBotConsoleAuth(s.handleBotConsoleAdjustPoints))

	s.mux.HandleFunc("GET /api/groups/{id}/bots", s.requireAuth(s.handleListGroupBots))
	s.mux.HandleFunc("POST /api/groups/{id}/bots", s.requireAuth(s.handleCreateGroupBot))
	s.mux.HandleFunc("PATCH /api/groups/{id}/bots/{bid}", s.requireAuth(s.handleUpdateGroupBot))
	s.mux.HandleFunc("DELETE /api/groups/{id}/bots/{bid}", s.requireAuth(s.handleDeleteGroupBot))
	s.mux.HandleFunc("POST /api/groups/{id}/bots/{bid}/rotate", s.requireAuth(s.handleRotateBotToken))
	s.mux.HandleFunc("POST /api/groups/{id}/bots/{bid}/rotate-secret", s.requireAuth(s.handleRotateBotSecret))
	s.mux.HandleFunc("POST /api/groups/{id}/bots/{bid}/test-webhook", s.requireAuth(s.handleTestBotWebhook))
	s.mux.HandleFunc("GET /api/groups/{id}/bots/{bid}/deliveries", s.requireAuth(s.handleListBotDeliveries))
	s.mux.HandleFunc("POST /api/groups/{id}/bots/{bid}/send-test-card", s.requireAuth(s.handleSendBotTestCard))
	s.mux.HandleFunc("POST /api/groups/{id}/messages/{mid}/card-action", s.requireAuth(s.handleCardAction))

	// Group Owner LLM Chat Bot configuration & connectivity test
	s.mux.HandleFunc("GET /api/groups/{id}/llm-bots", s.requireAuth(s.handleListGroupLLMBots))
	s.mux.HandleFunc("POST /api/groups/{id}/llm-bots", s.requireAuth(s.handleCreateGroupLLMBot))
	s.mux.HandleFunc("PATCH /api/groups/{id}/llm-bots/{bid}", s.requireAuth(s.handleUpdateGroupLLMBot))
	s.mux.HandleFunc("DELETE /api/groups/{id}/llm-bots/{bid}", s.requireAuth(s.handleDeleteGroupLLMBot))
	s.mux.HandleFunc("POST /api/groups/{id}/llm-bots/test", s.requireAuth(s.handleTestGroupLLMBot))

	// Group Modules (extensible per-group subscriptions such as QQ Speed patch monitor)
	s.mux.HandleFunc("GET /api/groups/{id}/modules", s.requireAuth(s.handleListGroupModules))
	s.mux.HandleFunc("POST /api/groups/{id}/modules", s.requireAuth(s.handleAddGroupModule))
	s.mux.HandleFunc("PATCH /api/groups/{id}/modules/{key}", s.requireAuth(s.handleUpdateGroupModule))
	s.mux.HandleFunc("DELETE /api/groups/{id}/modules/{key}", s.requireAuth(s.handleDeleteGroupModule))
	s.mux.HandleFunc("POST /api/groups/{id}/modules/{key}/push-latest", s.requireAuth(s.handlePushLatestGroupModule))

	// External Bot Open API v1 & WebSocket gateway (token authenticated)
	s.mux.HandleFunc("GET /api/bot/v1/me", s.handleBotMe)
	s.mux.HandleFunc("GET /api/bot/v1/group", s.handleBotGetGroup)
	s.mux.HandleFunc("PATCH /api/bot/v1/group", s.handleBotUpdateGroup)
	s.mux.HandleFunc("POST /api/bot/v1/send_msg", s.handleBotSendMsg)
	s.mux.HandleFunc("POST /api/bot/v1/send_card", s.handleBotSendCard)
	s.mux.HandleFunc("PATCH /api/bot/v1/cards/{message_id}", s.handleBotUpdateCard)
	s.mux.HandleFunc("POST /api/bot/v1/recall_msg", s.handleBotRecallMsg)
	s.mux.HandleFunc("GET /api/bot/v1/messages", s.handleBotListMessages)
	s.mux.HandleFunc("POST /api/bot/v1/upload_temp_media", s.handleBotUploadTempMedia)
	s.mux.HandleFunc("GET /api/bot/v1/group_members", s.handleBotGroupMembers)
	s.mux.HandleFunc("POST /api/bot/v1/mute", s.handleBotMuteMember)
	s.mux.HandleFunc("POST /api/bot/v1/kick", s.handleBotKickMember)
	s.mux.HandleFunc("GET /api/bot/v1/bans", s.handleBotListBans)
	s.mux.HandleFunc("DELETE /api/bot/v1/bans/{uid}", s.handleBotUnbanMember)
	s.mux.HandleFunc("PATCH /api/bot/v1/member", s.handleBotUpdateMember)
	s.mux.HandleFunc("GET /api/bot/v1/join_requests", s.handleBotListJoinRequests)
	s.mux.HandleFunc("POST /api/bot/v1/join_requests/{rid}/handle", s.handleBotHandleJoinRequest)
	s.mux.HandleFunc("GET /api/bot/v1/announcements", s.handleBotListAnnouncements)
	s.mux.HandleFunc("POST /api/bot/v1/announcements", s.handleBotCreateAnnouncement)
	s.mux.HandleFunc("DELETE /api/bot/v1/announcements/{aid}", s.handleBotDeleteAnnouncement)
	s.mux.HandleFunc("GET /api/bot/v1/files", s.handleBotListFiles)
	s.mux.HandleFunc("PATCH /api/bot/v1/files/{fid}/pin", s.handleBotPinFile)
	s.mux.HandleFunc("DELETE /api/bot/v1/files/{fid}", s.handleBotDeleteFile)
	s.mux.HandleFunc("GET /api/bot/v1/checkin", s.handleBotCheckinOverview)
	s.mux.HandleFunc("GET /api/bot/v1/points", s.handleBotPointsLeaderboard)
	s.mux.HandleFunc("GET /api/bot/v1/points/logs", s.handleBotListPointLogs)
	s.mux.HandleFunc("POST /api/bot/v1/points/batch-adjust", s.handleBotBatchAdjustPoints)
	s.mux.HandleFunc("GET /api/bot/v1/points/{user_id}", s.handleBotGetMemberPoints)
	s.mux.HandleFunc("POST /api/bot/v1/points/{user_id}/adjust", s.handleBotAdjustMemberPoints)
	s.mux.HandleFunc("PUT /api/bot/v1/points/{user_id}", s.handleBotSetMemberPoints)
	s.mux.HandleFunc("POST /api/bot/v1/polls", s.handleBotCreatePoll)
	s.mux.HandleFunc("POST /api/bot/v1/raffles", s.handleBotCreateRaffle)
	s.mux.HandleFunc("GET /api/bot/v1/kv", s.handleBotKVList)
	s.mux.HandleFunc("GET /api/bot/v1/kv/{key...}", s.handleBotKVGet)
	s.mux.HandleFunc("PUT /api/bot/v1/kv/{key...}", s.handleBotKVSet)
	s.mux.HandleFunc("DELETE /api/bot/v1/kv/{key...}", s.handleBotKVDelete)
	s.mux.HandleFunc("POST /api/bot/v1/llm/chat", s.handleBotLLMChat)
	s.mux.HandleFunc("GET /ws/bot", s.handleBotWSUpgrade)

	// Polls (legacy shortcut + persistent V2.5.0/V2.6.0 group activities)
	s.mux.HandleFunc("POST /api/polls/{pollId}/vote", s.requireAuth(s.handleVotePoll))
	s.mux.HandleFunc("GET /api/groups/{id}/checkin", s.requireAuth(s.handleGetCheckin))
	s.mux.HandleFunc("POST /api/groups/{id}/checkin", s.requireAuth(s.handleDoCheckin))
	s.mux.HandleFunc("POST /api/groups/{id}/checkin/ensure", s.requireAuth(s.handleEnsureCheckinCard))
	s.mux.HandleFunc("GET /api/groups/{id}/points", s.requireAuth(s.handleGetGroupPoints))
	s.mux.HandleFunc("POST /api/groups/{id}/points/{uid}/adjust", s.requireAuth(s.handleAdminAdjustGroupPoints))
	s.mux.HandleFunc("GET /api/groups/{id}/polls", s.requireAuth(s.handleListGroupPolls))
	s.mux.HandleFunc("POST /api/groups/{id}/polls", s.requireAuth(s.handleCreateGroupPoll))
	s.mux.HandleFunc("POST /api/groups/{id}/polls/{pid}/vote", s.requireAuth(s.handleVoteGroupPoll))
	s.mux.HandleFunc("POST /api/groups/{id}/polls/{pid}/close", s.requireAuth(s.handleCloseGroupPoll))
	s.mux.HandleFunc("GET /api/groups/{id}/raffles", s.requireAuth(s.handleListGroupRaffles))
	s.mux.HandleFunc("POST /api/groups/{id}/raffles", s.requireAuth(s.handleCreateGroupRaffle))
	s.mux.HandleFunc("POST /api/groups/{id}/raffles/{rid}/join", s.requireAuth(s.handleJoinGroupRaffle))
	s.mux.HandleFunc("POST /api/groups/{id}/raffles/{rid}/draw", s.requireAuth(s.handleDrawGroupRaffle))
	s.mux.HandleFunc("POST /api/groups/{id}/raffles/{rid}/cancel", s.requireAuth(s.handleCancelGroupRaffle))

	// Conversations & Messages (disk-stored 24h auto-delete)
	s.mux.HandleFunc("GET /api/conversations", s.requireAuth(s.handleListConversations))
	s.mux.HandleFunc("POST /api/conversations/meta", s.requireAuth(s.handleUpdateConversationMeta))
	s.mux.HandleFunc("GET /api/messages", s.requireAuth(s.handleListMessages))
	s.mux.HandleFunc("GET /api/messages/search", s.requireAuth(s.handleSearchMessages))
	s.mux.HandleFunc("POST /api/messages/read", s.requireAuth(s.handleMarkRead))

	// Files & Media
	s.mux.HandleFunc("POST /api/files/upload", s.requireAuth(s.handleUploadFile))
	s.mux.HandleFunc("GET /api/files/{id}", s.handleDownloadFile)
	s.mux.HandleFunc("DELETE /api/files/{id}", s.requireAuth(s.handleDeleteFile))
	s.mux.HandleFunc("PATCH /api/files/{id}/pin", s.requireAuth(s.handlePinFile))
	s.mux.HandleFunc("PATCH /api/files/{id}/folder", s.requireAuth(s.handleMoveFileFolder))

	// System status / TTL transparency & desktop auto-update release center
	s.mux.HandleFunc("GET /api/system/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/system/status", s.requireAuth(s.handleSystemStatus))
	s.mux.HandleFunc("GET /api/app/update", s.handleCheckAppUpdate)
	s.mux.HandleFunc("GET /api/app/releases", s.handleListAppReleases)
	s.mux.HandleFunc("GET /api/app/releases/{id}/download", s.handleDownloadAppRelease)
	s.mux.HandleFunc("POST /api/admin/releases", s.requireAuth(s.handleCreateAppRelease))
	s.mux.HandleFunc("DELETE /api/admin/releases/{id}", s.requireAuth(s.handleDeleteAppRelease))

	// Voice rooms snapshot & WebRTC ICE/SFU config
	s.mux.HandleFunc("GET /api/rtc/rooms", s.requireAuth(s.handleListVoiceRooms))
	s.mux.HandleFunc("GET /api/rtc/config", s.requireAuth(s.handleRTCConfig))

	// WebSocket
	s.mux.HandleFunc("GET /ws", s.handleWSUpgrade)

	// Static SPA fallback (dynamically controlled by cfg.EnableWebClient & cfg.EnableBotConsole)
	var fileServer http.Handler
	if s.staticFS != nil {
		fileServer = http.FileServer(http.FS(s.staticFS))
	}
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/ws" || r.URL.Path == "/ws/bot" {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "接口不存在")
			return
		}
		s.cfgMu.RLock()
		webEnabled := s.cfg.EnableWebClient
		botConsoleEnabled := s.cfg.EnableBotConsole
		s.cfgMu.RUnlock()

		// Dedicated independent Web Bot Developer Console (/bot-console), isolated from chat web client toggle
		if r.URL.Path == "/bot-console" || strings.HasPrefix(r.URL.Path, "/bot-console/") {
			if !botConsoleEnabled || s.staticFS == nil || fileServer == nil {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte("机器人开放平台 Web 控制台未启用。"))
				return
			}
			subPath := strings.TrimPrefix(r.URL.Path, "/bot-console")
			subPath = strings.TrimPrefix(subPath, "/")
			if strings.HasPrefix(subPath, "assets/") || subPath == "logo.svg" || subPath == "logo.png" || subPath == "favicon.png" {
				if _, err := fs.Stat(s.staticFS, subPath); err == nil {
					if strings.HasSuffix(strings.ToLower(subPath), ".svg") {
						w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
					}
					r2 := r.Clone(r.Context())
					r2.URL.Path = "/" + subPath
					fileServer.ServeHTTP(w, r2)
					return
				}
			}
			htmlBytes, err := fs.ReadFile(s.staticFS, "bot-console.html")
			if err != nil {
				htmlBytes, err = fs.ReadFile(s.staticFS, "index.html")
			}
			if err != nil {
				http.NotFound(w, r)
				return
			}
			// Scope static asset URLs under /bot-console/ so root /assets/* stays strictly 403 when EnableWebClient=false
			rewritten := strings.NewReplacer(
				`"/assets/`, `"/bot-console/assets/`,
				`"/logo.svg"`, `"/bot-console/logo.svg"`,
				`"/logo.png"`, `"/bot-console/logo.png"`,
				`"/favicon.png"`, `"/bot-console/favicon.png"`,
			).Replace(string(htmlBytes))
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(rewritten))
			return
		}

		if !webEnabled || s.staticFS == nil || fileServer == nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("聊天网页端已关闭，请使用 PrivateChat PC 桌面客户端；机器人管理请访问 /bot-console。"))
			return
		}
		cleanPath := strings.TrimPrefix(r.URL.Path, "/")
		if cleanPath == "" {
			cleanPath = "index.html"
		}
		if _, err := fs.Stat(s.staticFS, cleanPath); err == nil {
			if strings.HasSuffix(strings.ToLower(cleanPath), ".svg") {
				w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
			}
			fileServer.ServeHTTP(w, r)
			return
		}
		indexBytes, err := fs.ReadFile(s.staticFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(indexBytes)
	})
}

func extractToken(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		t := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
		if t != "" {
			return t
		}
	}
	if q := strings.TrimSpace(r.URL.Query().Get("token")); q != "" {
		return q
	}
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		return c.Value
	}
	return ""
}

func (s *Server) authenticate(r *http.Request) (*store.User, string, error) {
	u, _, tok, err := s.authenticateWithSession(r)
	return u, tok, err
}

func (s *Server) authenticateWithSession(r *http.Request) (*store.User, *store.Session, string, error) {
	token := extractToken(r)
	if token == "" {
		return nil, nil, "", store.ErrNotFound
	}
	hash := auth.HashToken(token)
	u, sess, err := s.store.GetUserByTokenHash(hash)
	if err != nil || u.IsBanned {
		return nil, nil, "", store.ErrNotFound
	}
	return u, sess, token, nil
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, tok, err := s.authenticate(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "请先登录")
			return
		}
		ctx := context.WithValue(r.Context(), userCtxKey, u)
		ctx = context.WithValue(ctx, tokenCtxKey, tok)
		next(w, r.WithContext(ctx))
	}
}

func currentUser(r *http.Request) *store.User {
	u, _ := r.Context().Value(userCtxKey).(*store.User)
	return u
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error":   code,
		"message": message,
	})
}

func readJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	return dec.Decode(dst)
}

func isSecureRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	if isTrustedProxy(r.RemoteAddr) && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		return true
	}
	return false
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, ttlDays int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   ttlDays * 86400,
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (s *Server) toPublicUser(u *store.User) store.PublicUser {
	online, st := s.hub.UserStatus(u.ID, u.StatusPref)
	return store.PublicUser{
		ID:         u.ID,
		Account:    u.Account,
		Nickname:   u.Nickname,
		AvatarURL:  u.AvatarURL,
		Signature:  u.Signature,
		Role:       u.Role,
		StatusPref: u.StatusPref,
		Online:     online,
		Status:     st,
	}
}
