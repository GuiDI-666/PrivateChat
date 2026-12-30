package hub

import (
	"encoding/json"
	"log"
	"runtime/debug"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type Packet struct {
	Type    string          `json:"type"`
	ID      string          `json:"id,omitempty"`
	TS      int64           `json:"ts"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type VoicePeer struct {
	UserID      int64  `json:"user_id"`
	Nickname    string `json:"nickname"`
	Avatar      string `json:"avatar_url"`
	Muted       bool   `json:"muted"`
	Speaking    bool   `json:"speaking"`
	SessionHash string `json:"-"`
}

type Client struct {
	hub         *Hub
	conn        *websocket.Conn
	UserID      int64
	SessionHash string
	ClientType  string // desktop | mobile
	Account     string
	Nickname    string
	AvatarURL   string
	StatusPref  string
	send        chan []byte
	closed      bool
	kicked      bool
	mu          sync.Mutex
	msgTimes    []time.Time
	ctrlTimes   []time.Time
	voiceTimes  []time.Time
}

type EventHandler func(c *Client, pkt Packet)

type Hub struct {
	mu                 sync.RWMutex
	clients            map[int64]map[*Client]struct{}
	voiceRooms         map[string]map[int64]*VoicePeer
	onEvent            EventHandler
	onPresence         func(userID int64, online bool, status string)
	onClientDisconnect func(userID int64, sessionHash string)
	onVoiceState       func(roomID string, peers []VoicePeer)
	maxUsers           int
}

func New(maxUsers int, onEvent EventHandler) *Hub {
	if maxUsers <= 0 {
		maxUsers = 50
	}
	return &Hub{
		clients:    make(map[int64]map[*Client]struct{}),
		voiceRooms: make(map[string]map[int64]*VoicePeer),
		onEvent:    onEvent,
		maxUsers:   maxUsers,
	}
}

func (h *Hub) SetPresenceHook(fn func(userID int64, online bool, status string)) {
	h.mu.Lock()
	h.onPresence = fn
	h.mu.Unlock()
}

// SetClientDisconnectHook is invoked whenever an individual WebSocket session closes,
// allowing per-device cleanup (such as SFU voice peer eviction) even when the user's
// other device (e.g. mobile alongside desktop) remains online.
func (h *Hub) SetClientDisconnectHook(fn func(userID int64, sessionHash string)) {
	h.mu.Lock()
	h.onClientDisconnect = fn
	h.mu.Unlock()
}

// SetVoiceStateHook sets a permission-scoped broadcaster for voice room state updates.
func (h *Hub) SetVoiceStateHook(fn func(roomID string, peers []VoicePeer)) {
	h.mu.Lock()
	h.onVoiceState = fn
	h.mu.Unlock()
}

func (h *Hub) SetMaxUsers(maxUsers int) {
	if maxUsers <= 0 {
		return
	}
	h.mu.Lock()
	h.maxUsers = maxUsers
	h.mu.Unlock()
}

const maxConnsPerUser = 8

func (h *Hub) CanRegister(userID int64) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if set, alreadyOnline := h.clients[userID]; alreadyOnline {
		return len(set) < maxConnsPerUser
	}
	return len(h.clients) < h.maxUsers
}

func normalizeHubClientType(ct string) string {
	if ct == "mobile" {
		return "mobile"
	}
	return "desktop"
}

func (h *Hub) Register(conn *websocket.Conn, userID int64, sessionHash, account, nickname, avatarURL, statusPref string) *Client {
	return h.register(conn, userID, sessionHash, "desktop", account, nickname, avatarURL, statusPref, false, "")
}

func (h *Hub) RegisterForClientType(conn *websocket.Conn, userID int64, sessionHash, clientType, account, nickname, avatarURL, statusPref string) *Client {
	return h.register(conn, userID, sessionHash, clientType, account, nickname, avatarURL, statusPref, false, "")
}

// RegisterExclusive registers the new client and atomically evicts any prior WebSocket connections
// belonging to the same user (desktop) without offline flicker.
func (h *Hub) RegisterExclusive(conn *websocket.Conn, userID int64, sessionHash, account, nickname, avatarURL, statusPref, kickMsg string) *Client {
	return h.register(conn, userID, sessionHash, "desktop", account, nickname, avatarURL, statusPref, true, kickMsg)
}

// RegisterExclusiveForClientType evicts prior WebSocket connections of the SAME clientType (desktop or mobile)
// so desktop and mobile stay connected concurrently while enforcing single-device exclusivity per platform.
func (h *Hub) RegisterExclusiveForClientType(conn *websocket.Conn, userID int64, sessionHash, clientType, account, nickname, avatarURL, statusPref, kickMsg string) *Client {
	return h.register(conn, userID, sessionHash, clientType, account, nickname, avatarURL, statusPref, true, kickMsg)
}

func (h *Hub) register(conn *websocket.Conn, userID int64, sessionHash, clientType, account, nickname, avatarURL, statusPref string, exclusive bool, kickMsg string) *Client {
	ct := normalizeHubClientType(clientType)
	c := &Client{
		hub:         h,
		conn:        conn,
		UserID:      userID,
		SessionHash: sessionHash,
		ClientType:  ct,
		Account:     account,
		Nickname:    nickname,
		AvatarURL:   avatarURL,
		StatusPref:  statusPref,
		send:        make(chan []byte, 128),
	}
	var wasOffline bool
	var evicted []*Client
	var hook func(int64, bool, string)
	h.mu.Lock()
	if h.clients[userID] == nil {
		h.clients[userID] = make(map[*Client]struct{})
		wasOffline = true
	} else if exclusive {
		for old := range h.clients[userID] {
			if normalizeHubClientType(old.ClientType) == ct {
				evicted = append(evicted, old)
				delete(h.clients[userID], old)
			}
		}
	}
	h.clients[userID][c] = struct{}{}
	hook = h.onPresence
	h.mu.Unlock()

	if len(evicted) > 0 {
		h.kickClients(evicted, kickMsg)
	}
	if wasOffline && hook != nil {
		online, st := h.UserStatus(userID, statusPref)
		go hook(userID, online, st)
	}
	return c
}

func (h *Hub) Unregister(c *Client) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	close(c.send)
	c.mu.Unlock()

	var wasRegistered bool
	var nowOffline bool
	var leftRooms []string
	var hook func(int64, bool, string)
	var discHook func(int64, string)

	h.mu.Lock()
	if set, ok := h.clients[c.UserID]; ok {
		if _, exists := set[c]; exists {
			wasRegistered = true
			delete(set, c)
		}
		if len(set) == 0 {
			delete(h.clients, c.UserID)
			nowOffline = true
		}
	}
	for roomID, peers := range h.voiceRooms {
		if vp, in := peers[c.UserID]; in && (nowOffline || (c.SessionHash != "" && vp.SessionHash == c.SessionHash)) {
			delete(peers, c.UserID)
			leftRooms = append(leftRooms, roomID)
			if len(peers) == 0 {
				delete(h.voiceRooms, roomID)
			}
		}
	}
	hook = h.onPresence
	discHook = h.onClientDisconnect
	h.mu.Unlock()

	if c.conn != nil {
		_ = c.conn.Close()
	}

	if wasRegistered && discHook != nil && c.SessionHash != "" {
		go discHook(c.UserID, c.SessionHash)
	}
	if nowOffline && hook != nil {
		go hook(c.UserID, false, "offline")
	}
	for _, roomID := range leftRooms {
		h.BroadcastVoiceRoom(roomID)
	}
}

func (c *Client) Meta() (nickname, avatarURL, statusPref string) {
	c.mu.Lock()
	nickname = c.Nickname
	avatarURL = c.AvatarURL
	statusPref = c.StatusPref
	c.mu.Unlock()
	return
}

func (h *Hub) UpdateUserMeta(userID int64, nickname, avatarURL, statusPref string) {
	var hook func(int64, bool, string)
	var online bool
	h.mu.Lock()
	if set, ok := h.clients[userID]; ok {
		online = len(set) > 0
		for c := range set {
			c.mu.Lock()
			c.Nickname = nickname
			c.AvatarURL = avatarURL
			c.StatusPref = statusPref
			c.mu.Unlock()
		}
	}
	hook = h.onPresence
	h.mu.Unlock()

	if online && hook != nil {
		pubOnline, st := h.UserStatus(userID, statusPref)
		go hook(userID, pubOnline, st)
	}
}

func (h *Hub) IsOnline(userID int64) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients[userID]) > 0
}

func (h *Hub) OnlineCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

func (h *Hub) UserStatus(userID int64, statusPref string) (bool, string) {
	if !h.IsOnline(userID) {
		return false, "offline"
	}
	if statusPref == "invisible" {
		return false, "offline"
	}
	if statusPref == "" {
		statusPref = "online"
	}
	return true, statusPref
}

func (h *Hub) OnlineUserIDs() []int64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ids := make([]int64, 0, len(h.clients))
	for uid, set := range h.clients {
		for c := range set {
			_, _, st := c.Meta()
			if st != "invisible" {
				ids = append(ids, uid)
			}
			break
		}
	}
	return ids
}

func marshalPacket(pktType, id string, payload any) ([]byte, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		raw = b
	}
	pkt := Packet{
		Type:    pktType,
		ID:      id,
		TS:      time.Now().UnixMilli(),
		Payload: raw,
	}
	return json.Marshal(pkt)
}

func (c *Client) Send(pktType, id string, payload any) {
	b, err := marshalPacket(pktType, id, payload)
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	select {
	case c.send <- b:
	default:
		// Slow consumer; drop packet rather than blocking hub
	}
}

func (c *Client) SendError(id, code, message string) {
	c.Send("sys.error", id, map[string]string{
		"code":    code,
		"message": message,
	})
}

func (c *Client) AllowMessage() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-60 * time.Second)
	kept := c.msgTimes[:0]
	recent := 0
	oneSec := now.Add(-1 * time.Second)
	for _, t := range c.msgTimes {
		if t.After(cutoff) {
			kept = append(kept, t)
			if t.After(oneSec) {
				recent++
			}
		}
	}
	c.msgTimes = kept
	if recent >= 12 || len(c.msgTimes) >= 90 {
		return false
	}
	c.msgTimes = append(c.msgTimes, now)
	return true
}

func (c *Client) AllowControl() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-10 * time.Second)
	kept := c.ctrlTimes[:0]
	for _, t := range c.ctrlTimes {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	c.ctrlTimes = kept
	if len(c.ctrlTimes) >= 80 {
		return false
	}
	c.ctrlTimes = append(c.ctrlTimes, now)
	return true
}

func (c *Client) AllowVoiceOp() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-30 * time.Second)
	kept := c.voiceTimes[:0]
	for _, t := range c.voiceTimes {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	c.voiceTimes = kept
	if len(c.voiceTimes) >= 12 {
		return false
	}
	c.voiceTimes = append(c.voiceTimes, now)
	return true
}

func (h *Hub) SendToUser(userID int64, pktType, id string, payload any) int {
	b, err := marshalPacket(pktType, id, payload)
	if err != nil {
		return 0
	}
	h.mu.RLock()
	set := h.clients[userID]
	targets := make([]*Client, 0, len(set))
	for c := range set {
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	delivered := 0
	for _, c := range targets {
		c.mu.Lock()
		if !c.closed {
			select {
			case c.send <- b:
				delivered++
			default:
			}
		}
		c.mu.Unlock()
	}
	return delivered
}

func (h *Hub) SendToUsers(userIDs []int64, pktType, id string, payload any) int {
	b, err := marshalPacket(pktType, id, payload)
	if err != nil {
		return 0
	}
	seen := make(map[int64]bool, len(userIDs))
	var targets []*Client
	h.mu.RLock()
	for _, uid := range userIDs {
		if seen[uid] {
			continue
		}
		seen[uid] = true
		for c := range h.clients[uid] {
			targets = append(targets, c)
		}
	}
	h.mu.RUnlock()

	delivered := 0
	for _, c := range targets {
		c.mu.Lock()
		if !c.closed {
			select {
			case c.send <- b:
				delivered++
			default:
			}
		}
		c.mu.Unlock()
	}
	return delivered
}

func (h *Hub) BroadcastAll(pktType string, payload any) {
	b, err := marshalPacket(pktType, "", payload)
	if err != nil {
		return
	}
	h.mu.RLock()
	var targets []*Client
	for _, set := range h.clients {
		for c := range set {
			targets = append(targets, c)
		}
	}
	h.mu.RUnlock()
	for _, c := range targets {
		c.mu.Lock()
		if !c.closed {
			select {
			case c.send <- b:
			default:
			}
		}
		c.mu.Unlock()
	}
}

func (h *Hub) BroadcastByClientType(clientType, pktType string, payload any) int {
	ct := normalizeHubClientType(clientType)
	b, err := marshalPacket(pktType, "", payload)
	if err != nil {
		return 0
	}
	h.mu.RLock()
	var targets []*Client
	for _, set := range h.clients {
		for c := range set {
			if normalizeHubClientType(c.ClientType) == ct {
				targets = append(targets, c)
			}
		}
	}
	h.mu.RUnlock()
	sent := 0
	for _, c := range targets {
		c.mu.Lock()
		if !c.closed {
			select {
			case c.send <- b:
				sent++
			default:
			}
		}
		c.mu.Unlock()
	}
	return sent
}

func (h *Hub) kickClients(targets []*Client, message string) {
	for _, c := range targets {
		c.mu.Lock()
		if c.kicked || c.closed {
			c.mu.Unlock()
			continue
		}
		c.kicked = true
		c.mu.Unlock()
		c.Send("sys.kick", "", map[string]string{"message": message})
		var nowOffline bool
		var leftRooms []string
		var hook func(int64, bool, string)
		var discHook func(int64, string)
		// Remove from active routing immediately so kicked session receives no further events
		h.mu.Lock()
		if set, ok := h.clients[c.UserID]; ok {
			delete(set, c)
			if len(set) == 0 {
				delete(h.clients, c.UserID)
				nowOffline = true
			}
		}
		for roomID, peers := range h.voiceRooms {
			if vp, in := peers[c.UserID]; in && (nowOffline || (c.SessionHash != "" && vp.SessionHash == c.SessionHash)) {
				delete(peers, c.UserID)
				leftRooms = append(leftRooms, roomID)
				if len(peers) == 0 {
					delete(h.voiceRooms, roomID)
				}
			}
		}
		hook = h.onPresence
		discHook = h.onClientDisconnect
		h.mu.Unlock()
		if discHook != nil && c.SessionHash != "" {
			go discHook(c.UserID, c.SessionHash)
		}
		if nowOffline && hook != nil {
			go hook(c.UserID, false, "offline")
		}
		for _, roomID := range leftRooms {
			h.BroadcastVoiceRoom(roomID)
		}
		// Give WritePump a brief window to flush sys.kick frame before tearing down TCP socket
		go func(cl *Client) {
			time.Sleep(80 * time.Millisecond)
			h.Unregister(cl)
		}(c)
	}
}

func (h *Hub) KickUser(userID int64) {
	h.mu.RLock()
	var targets []*Client
	for c := range h.clients[userID] {
		targets = append(targets, c)
	}
	h.mu.RUnlock()
	h.kickClients(targets, "账号已退出或被下线")
}

func (h *Hub) KickBySessionHash(userID int64, sessionHash string) {
	if sessionHash == "" {
		return
	}
	h.mu.RLock()
	var targets []*Client
	for c := range h.clients[userID] {
		if c.SessionHash == sessionHash {
			targets = append(targets, c)
		}
	}
	h.mu.RUnlock()
	h.kickClients(targets, "该设备会话已被踢出下线")
}

func (h *Hub) KickOtherSessions(userID int64, keepSessionHash string) {
	h.KickOtherSessionsWithReason(userID, keepSessionHash, "当前设备已被其他端踢出下线")
}

func (h *Hub) KickOtherSessionsWithReason(userID int64, keepSessionHash, message string) int {
	h.mu.RLock()
	var targets []*Client
	for c := range h.clients[userID] {
		if c.SessionHash != keepSessionHash {
			targets = append(targets, c)
		}
	}
	h.mu.RUnlock()
	if len(targets) == 0 {
		return 0
	}
	h.kickClients(targets, message)
	return len(targets)
}

func (h *Hub) KickOtherSessionsByClientType(userID int64, keepSessionHash, clientType, message string) int {
	ct := normalizeHubClientType(clientType)
	h.mu.RLock()
	var targets []*Client
	for c := range h.clients[userID] {
		if c.SessionHash != keepSessionHash && normalizeHubClientType(c.ClientType) == ct {
			targets = append(targets, c)
		}
	}
	h.mu.RUnlock()
	if len(targets) == 0 {
		return 0
	}
	h.kickClients(targets, message)
	return len(targets)
}

// Voice rooms (enforces single-room exclusivity per user so one user never spawns multiple concurrent channels)
func (h *Hub) JoinVoiceRoom(roomID string, peer VoicePeer) []VoicePeer {
	var leftRooms []string
	h.mu.Lock()
	for otherID, peers := range h.voiceRooms {
		if otherID == roomID {
			continue
		}
		if _, in := peers[peer.UserID]; in {
			delete(peers, peer.UserID)
			leftRooms = append(leftRooms, otherID)
			if len(peers) == 0 {
				delete(h.voiceRooms, otherID)
			}
		}
	}
	if h.voiceRooms[roomID] == nil {
		h.voiceRooms[roomID] = make(map[int64]*VoicePeer)
	}
	cp := peer
	h.voiceRooms[roomID][peer.UserID] = &cp
	list := h.snapshotVoiceLocked(roomID)
	h.mu.Unlock()
	for _, oldID := range leftRooms {
		h.BroadcastVoiceRoom(oldID)
	}
	h.BroadcastVoiceRoom(roomID)
	return list
}

func (h *Hub) LeaveVoiceRoom(roomID string, userID int64) {
	removed := false
	h.mu.Lock()
	if peers, ok := h.voiceRooms[roomID]; ok {
		if _, exists := peers[userID]; exists {
			delete(peers, userID)
			removed = true
		}
		if len(peers) == 0 {
			delete(h.voiceRooms, roomID)
		}
	}
	h.mu.Unlock()
	if removed {
		h.BroadcastVoiceRoom(roomID)
	}
}

func (h *Hub) UpdateVoicePeerState(roomID string, userID int64, muted, speaking *bool) {
	changed := false
	h.mu.Lock()
	if peers, ok := h.voiceRooms[roomID]; ok {
		if p, ok := peers[userID]; ok {
			if muted != nil && p.Muted != *muted {
				p.Muted = *muted
				changed = true
			}
			if speaking != nil && p.Speaking != *speaking {
				p.Speaking = *speaking
				changed = true
			}
		}
	}
	h.mu.Unlock()
	if changed {
		h.BroadcastVoiceRoom(roomID)
	}
}

func (h *Hub) GetVoiceRoomPeers(roomID string) []VoicePeer {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.snapshotVoiceLocked(roomID)
}

func (h *Hub) snapshotVoiceLocked(roomID string) []VoicePeer {
	peers := h.voiceRooms[roomID]
	list := make([]VoicePeer, 0, len(peers))
	for _, p := range peers {
		list = append(list, *p)
	}
	return list
}

func (h *Hub) BroadcastVoiceRoom(roomID string) {
	h.mu.RLock()
	peers := h.snapshotVoiceLocked(roomID)
	hook := h.onVoiceState
	h.mu.RUnlock()
	if hook != nil {
		hook(roomID, peers)
		return
	}
	// Fallback: notify only current room participants rather than leaking private rooms globally
	ids := make([]int64, 0, len(peers))
	for _, p := range peers {
		ids = append(ids, p.UserID)
	}
	if len(ids) > 0 {
		h.SendToUsers(ids, "rtc.room_state", "", map[string]any{
			"room_id": roomID,
			"peers":   peers,
		})
	}
}

func (h *Hub) ActiveVoiceRooms() map[string][]VoicePeer {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make(map[string][]VoicePeer, len(h.voiceRooms))
	for k := range h.voiceRooms {
		out[k] = h.snapshotVoiceLocked(k)
	}
	return out
}

// CloseAll closes all active client WebSocket connections during graceful server shutdown.
func (h *Hub) CloseAll() {
	h.mu.Lock()
	var all []*Client
	for _, set := range h.clients {
		for c := range set {
			all = append(all, c)
		}
	}
	h.clients = make(map[int64]map[*Client]struct{})
	h.voiceRooms = make(map[string]map[int64]*VoicePeer)
	h.mu.Unlock()

	for _, c := range all {
		c.mu.Lock()
		if !c.closed {
			c.closed = true
			close(c.send)
		}
		c.mu.Unlock()
		if c.conn != nil {
			_ = c.conn.Close()
		}
	}
}

func (c *Client) ReadPump() {
	defer c.hub.Unregister(c)
	c.conn.SetReadLimit(64 * 1024)
	_ = c.conn.SetReadDeadline(time.Now().Add(70 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(70 * time.Second))
	})

	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			c.mu.Lock()
			intentional := c.kicked || c.closed
			c.mu.Unlock()
			if !intentional && websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure, websocket.CloseNoStatusReceived) {
				log.Printf("[ws] user=%d read error: %v", c.UserID, err)
			}
			return
		}
		_ = c.conn.SetReadDeadline(time.Now().Add(70 * time.Second))
		var pkt Packet
		if err := json.Unmarshal(data, &pkt); err != nil {
			c.SendError("", "BAD_JSON", "无效的消息封包")
			continue
		}
		if pkt.Type == "sys.ping" {
			c.Send("sys.pong", pkt.ID, map[string]int64{"ts": time.Now().UnixMilli()})
			continue
		}
		c.mu.Lock()
		isKicked := c.kicked
		c.mu.Unlock()
		if isKicked {
			return
		}
		if !c.AllowControl() {
			c.SendError(pkt.ID, "RATE_LIMITED", "请求过于频繁，请稍后再试")
			continue
		}
		if c.hub.onEvent != nil {
			c.safeDispatchEvent(pkt)
		}
	}
}

func (c *Client) safeDispatchEvent(pkt Packet) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[ws-panic] user=%d type=%s: %v\n%s", c.UserID, pkt.Type, rec, string(debug.Stack()))
			c.SendError(pkt.ID, "INTERNAL_ERROR", "消息处理异常，请稍后重试")
		}
	}()
	c.hub.onEvent(c, pkt)
}

func (c *Client) WritePump() {
	ticker := time.NewTicker(25 * time.Second)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
