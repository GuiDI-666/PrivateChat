package rtc

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/webrtc/v4"

	"privatechat/internal/config"
)

// ErrRoomFull is returned when a voice room has reached its peer capacity (2 for DM, 32 for group).
var ErrRoomFull = errors.New("语音频道人数已达上限")

// SignalFunc sends a JSON signaling packet to a specific user ID.
type SignalFunc func(toUserID int64, pktType string, payload any)

// RoomStateFunc notifies clients that a voice room's peer list changed.
type RoomStateFunc func(roomID string, peers []PeerInfo)

type PeerInfo struct {
	UserID   int64  `json:"user_id"`
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatar_url"`
	Muted    bool   `json:"muted"`
	Speaking bool   `json:"speaking"`
}

type peerConn struct {
	userID      int64
	sessionHash string
	nickname    string
	avatar      string
	muted       bool
	speaking    bool
	pc          *webrtc.PeerConnection
	// tracks published by OTHER peers that we subscribe to on this pc
	senders          map[int64]*webrtc.RTPSender
	ready            bool // true only after initial sfu.answer has been queued to client
	renegotiating    bool // true while a server-initiated sfu.offer awaits sfu.answer
	needsRenegotiate bool // coalesces track add/remove changes while negotiating
	published        atomic.Bool
	mu               sync.Mutex
}

const (
	maxPeersPerGroupRoom = 32
	maxPeersPerDMRoom    = 2
)

func maxPeersForRoom(roomID string) int {
	if strings.HasPrefix(roomID, "dm:") {
		return maxPeersPerDMRoom
	}
	return maxPeersPerGroupRoom
}

// isGoTestProcess returns true when running under `go test`, without importing the `testing`
// package (which would otherwise link test flags into production `privatechat-server.exe`).
func isGoTestProcess() bool {
	if flag.Lookup("test.v") != nil {
		return true
	}
	if len(os.Args) > 0 {
		exe := strings.ToLower(os.Args[0])
		if strings.HasSuffix(exe, ".test") || strings.HasSuffix(exe, ".test.exe") {
			return true
		}
	}
	return false
}

type room struct {
	id     string
	peers  map[int64]*peerConn
	tracks map[int64]*webrtc.TrackLocalStaticRTP // publisher userID -> local relay track
	mu     sync.RWMutex
}

// SFU is a lightweight pure-Go audio Selective Forwarding Unit powered by pion/webrtc v4.
// Each participant uploads 1 Opus audio track; the server relays RTP packets to all other peers in the room.
type SFU struct {
	api        *webrtc.API
	iceServers []webrtc.ICEServer
	rooms      map[string]*room
	mu         sync.RWMutex
	onSignal   SignalFunc
	onState    RoomStateFunc
	udpCloser  io.Closer
	tcpCloser  io.Closer
}

func NewSFU(iceCfg []config.ICEServer, onSignal SignalFunc, onState RoomStateFunc) *SFU {
	return NewSFUWithConfig(config.Config{ICEServers: iceCfg}, onSignal, onState)
}

func NewSFUWithConfig(cfg config.Config, onSignal SignalFunc, onState RoomStateFunc) *SFU {
	m := &webrtc.MediaEngine{}
	if err := m.RegisterDefaultCodecs(); err != nil {
		log.Printf("[sfu] codec register warning: %v", err)
	}
	se := webrtc.SettingEngine{}
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeTCP4})
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	se.SetICETimeouts(15*time.Second, 30*time.Second, 5*time.Second)

	// In `go test`, restrict all ICE/mux sockets strictly to loopback (127.0.0.1) so Windows Defender
	// Firewall never prompts on ephemeral test binaries (`rtc.test.exe` / `api.test.exe`).
	// Detected via `flag.Lookup("test.v")` / `.test` executable suffix instead of importing `testing`
	// so production `privatechat-server.exe` never links `testing` or exposes `-test.*` CLI flags.
	inTest := isGoTestProcess()
	var bindIP net.IP
	if inTest {
		bindIP = net.IPv4(127, 0, 0, 1)
		se.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
		se.SetIncludeLoopbackCandidate(true)
	}

	hasPublicIP := false
	if pubIP := strings.TrimSpace(cfg.PublicIP); pubIP != "" {
		if net.ParseIP(pubIP) != nil {
			// Replace private VPC host candidates directly with the 1:1 public IPv4.
			// Note: pion/ice forbids combining ICECandidateTypeSrflx NAT1To1 with STUN URLs;
			// ICECandidateTypeHost advertises the public IP immediately with zero STUN dependency.
			se.SetNAT1To1IPs([]string{pubIP}, webrtc.ICECandidateTypeHost)
			hasPublicIP = true
			log.Printf("[sfu] configured NAT 1:1 public host IP: %s", pubIP)
		} else {
			log.Printf("[sfu] ignoring invalid public_ip: %q", pubIP)
		}
	}
	if !hasPublicIP {
		se.SetIncludeLoopbackCandidate(true)
	}

	var udpCloser, tcpCloser io.Closer
	if cfg.VoiceUDPPort > 0 && cfg.VoiceUDPPort <= 65535 {
		udpAddr := &net.UDPAddr{IP: bindIP, Port: cfg.VoiceUDPPort}
		if udpConn, err := net.ListenUDP("udp4", udpAddr); err != nil {
			log.Printf("[sfu] listen udp :%d failed (falling back to ephemeral ports): %v", cfg.VoiceUDPPort, err)
		} else {
			mux := webrtc.NewICEUDPMux(nil, udpConn)
			se.SetICEUDPMux(mux)
			udpCloser = mux
			log.Printf("[sfu] listening multiplexed UDP voice port :%d", cfg.VoiceUDPPort)
		}
	} else if cfg.VoiceUDPPortMin > 0 && cfg.VoiceUDPPortMax >= cfg.VoiceUDPPortMin && cfg.VoiceUDPPortMax <= 65535 {
		if err := se.SetEphemeralUDPPortRange(uint16(cfg.VoiceUDPPortMin), uint16(cfg.VoiceUDPPortMax)); err != nil {
			log.Printf("[sfu] set ephemeral UDP range %d-%d failed: %v", cfg.VoiceUDPPortMin, cfg.VoiceUDPPortMax, err)
		} else {
			log.Printf("[sfu] configured UDP port range %d-%d", cfg.VoiceUDPPortMin, cfg.VoiceUDPPortMax)
		}
	}

	if cfg.VoiceTCPPort > 0 && cfg.VoiceTCPPort <= 65535 {
		tcpAddr := &net.TCPAddr{IP: bindIP, Port: cfg.VoiceTCPPort}
		if tcpLn, err := net.ListenTCP("tcp4", tcpAddr); err != nil {
			log.Printf("[sfu] listen ice-tcp :%d failed: %v", cfg.VoiceTCPPort, err)
		} else {
			mux := webrtc.NewICETCPMux(nil, tcpLn, 64*1024)
			se.SetICETCPMux(mux)
			tcpCloser = mux
			log.Printf("[sfu] listening multiplexed ICE-TCP voice port :%d", cfg.VoiceTCPPort)
		}
	}

	api := webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithSettingEngine(se))

	// When the cloud server's public IP is explicitly configured via NAT 1:1 host mapping,
	// the SFU itself does not need external STUN servers (clients still receive cfg.ICEServers via /api/rtc/config).
	var iceServers []webrtc.ICEServer
	if !hasPublicIP {
		for _, s := range cfg.ICEServers {
			if len(s.URLs) == 0 {
				continue
			}
			iceServers = append(iceServers, webrtc.ICEServer{
				URLs:           s.URLs,
				Username:       s.Username,
				Credential:     s.Credential,
				CredentialType: webrtc.ICECredentialTypePassword,
			})
		}
	}
	return &SFU{
		api:        api,
		iceServers: iceServers,
		rooms:      make(map[string]*room),
		onSignal:   onSignal,
		onState:    onState,
		udpCloser:  udpCloser,
		tcpCloser:  tcpCloser,
	}
}

// Close cleanly terminates all active voice PeerConnections and releases multiplexed UDP/TCP sockets.
func (s *SFU) Close() {
	s.mu.Lock()
	rooms := s.rooms
	s.rooms = make(map[string]*room)
	s.mu.Unlock()

	for _, r := range rooms {
		r.mu.Lock()
		peers := make([]*peerConn, 0, len(r.peers))
		for _, p := range r.peers {
			peers = append(peers, p)
		}
		r.peers = make(map[int64]*peerConn)
		r.tracks = make(map[int64]*webrtc.TrackLocalStaticRTP)
		r.mu.Unlock()
		for _, p := range peers {
			p.mu.Lock()
			if p.pc != nil {
				_ = p.pc.Close()
			}
			p.mu.Unlock()
		}
	}

	if s.udpCloser != nil {
		_ = s.udpCloser.Close()
	}
	if s.tcpCloser != nil {
		_ = s.tcpCloser.Close()
	}
}

func (s *SFU) SnapshotRooms() map[string][]PeerInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string][]PeerInfo, len(s.rooms))
	for id, r := range s.rooms {
		out[id] = s.snapshotRoom(r)
	}
	return out
}

func (s *SFU) RoomPeers(roomID string) []PeerInfo {
	s.mu.RLock()
	r := s.rooms[roomID]
	s.mu.RUnlock()
	if r == nil {
		return nil
	}
	return s.snapshotRoom(r)
}

func (s *SFU) snapshotRoom(r *room) []PeerInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	list := make([]PeerInfo, 0, len(r.peers))
	for _, p := range r.peers {
		list = append(list, PeerInfo{
			UserID:   p.userID,
			Nickname: p.nickname,
			Avatar:   p.avatar,
			Muted:    p.muted,
			Speaking: p.speaking,
		})
	}
	return list
}

func (s *SFU) emitState(r *room) {
	if s.onState != nil {
		s.onState(r.id, s.snapshotRoom(r))
	}
}

// Join creates a PeerConnection for the user and returns the initial SDP answer.
// Callers MUST send sfu.answer to the client FIRST and then call SyncPeerTracks(roomID, userID)
// so any server-initiated sfu.offer is strictly ordered AFTER sfu.answer (avoiding InvalidStateError).
func (s *SFU) Join(roomID string, userID int64, nickname, avatar string, muted bool, offerSDP webrtc.SessionDescription) (*webrtc.SessionDescription, error) {
	return s.JoinWithSession(roomID, userID, "", nickname, avatar, muted, offerSDP)
}

// JoinWithSession tags the voice peer with its originating device sessionHash so that
// disconnecting one device in a multi-device setup (desktop + mobile) only evicts that device's call.
func (s *SFU) JoinWithSession(roomID string, userID int64, sessionHash, nickname, avatar string, muted bool, offerSDP webrtc.SessionDescription) (*webrtc.SessionDescription, error) {
	// Ensure a user only occupies one active voice room at a time (prevents multi-room PC/UDP exhaustion
	// and prevents a user from opening duplicate DM voice channels).
	s.LeaveAll(userID)
	capLimit := maxPeersForRoom(roomID)

	// Fast capacity pre-check before allocating a PeerConnection
	s.mu.RLock()
	if existing := s.rooms[roomID]; existing != nil {
		existing.mu.RLock()
		full := len(existing.peers) >= capLimit
		existing.mu.RUnlock()
		if full {
			s.mu.RUnlock()
			return nil, ErrRoomFull
		}
	}
	s.mu.RUnlock()

	pc, err := s.api.NewPeerConnection(webrtc.Configuration{
		ICEServers: s.iceServers,
	})
	if err != nil {
		return nil, err
	}

	p := &peerConn{
		userID:      userID,
		sessionHash: sessionHash,
		nickname:    nickname,
		avatar:      avatar,
		muted:       muted,
		pc:          pc,
		senders:     make(map[int64]*webrtc.RTPSender),
		ready:       false,
	}

	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil || s.onSignal == nil {
			return
		}
		s.onSignal(userID, "sfu.ice", map[string]any{
			"room_id": roomID,
			"data":    c.ToJSON(),
		})
	})

	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		switch st {
		case webrtc.PeerConnectionStateConnected:
			log.Printf("[sfu] peer connected user=%d room=%s", userID, roomID)
		case webrtc.PeerConnectionStateDisconnected:
			log.Printf("[sfu] peer disconnected user=%d room=%s", userID, roomID)
		case webrtc.PeerConnectionStateFailed:
			log.Printf("[sfu] peer ICE/DTLS failed user=%d room=%s", userID, roomID)
			s.leavePeer(roomID, userID, p)
		case webrtc.PeerConnectionStateClosed:
			s.leavePeer(roomID, userID, p)
		}
	})

	// Receive client's audio track and relay to all other peers in room (strictly 1 track per peer)
	pc.OnTrack(func(remote *webrtc.TrackRemote, receiver *webrtc.RTPReceiver) {
		if remote.Kind() != webrtc.RTPCodecTypeAudio {
			return
		}
		if !p.published.CompareAndSwap(false, true) {
			return
		}
		trackID := fmt.Sprintf("audio-u%d-%d", userID, time.Now().UnixNano())
		streamID := fmt.Sprintf("stream-u%d", userID)
		localTrack, err := webrtc.NewTrackLocalStaticRTP(
			remote.Codec().RTPCodecCapability,
			trackID,
			streamID,
		)
		if err != nil {
			log.Printf("[sfu] create local relay track failed: %v", err)
			return
		}

		s.mu.RLock()
		r := s.rooms[roomID]
		s.mu.RUnlock()
		if r == nil {
			return
		}

		r.mu.Lock()
		// Verify this peerConn is still the active registration for userID
		if cur, ok := r.peers[userID]; !ok || cur != p {
			r.mu.Unlock()
			return
		}
		r.tracks[userID] = localTrack
		others := make([]*peerConn, 0, len(r.peers))
		for uid, op := range r.peers {
			if uid != userID {
				others = append(others, op)
			}
		}
		r.mu.Unlock()

		// Attach this publisher's track to all existing peers & trigger serialized renegotiation
		for _, op := range others {
			s.attachTrackAndRenegotiate(r.id, op, userID, localTrack)
		}

		// Pump RTP packets
		buf := make([]byte, 1500)
		for {
			n, _, err := remote.Read(buf)
			if err != nil {
				if !errors.Is(err, io.EOF) {
					log.Printf("[sfu] read rtp user=%d stopped: %v", userID, err)
				}
				return
			}
			if _, werr := localTrack.Write(buf[:n]); werr != nil && !errors.Is(werr, io.ErrClosedPipe) {
				return
			}
		}
	})

	// Complete initial SDP negotiation BEFORE exposing peer in s.rooms so incoming sfu.ice candidates
	// can never race ahead of SetRemoteDescription.
	if err := pc.SetRemoteDescription(offerSDP); err != nil {
		_ = pc.Close()
		return nil, err
	}
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		_ = pc.Close()
		return nil, err
	}
	if err := pc.SetLocalDescription(answer); err != nil {
		_ = pc.Close()
		return nil, err
	}

	// Atomically look up or create the live room and register peer under s.mu -> r.mu,
	// eliminating any detached-room race with concurrent leavePeer cleanup.
	s.mu.Lock()
	r, ok := s.rooms[roomID]
	if !ok {
		r = &room{
			id:     roomID,
			peers:  make(map[int64]*peerConn),
			tracks: make(map[int64]*webrtc.TrackLocalStaticRTP),
		}
		s.rooms[roomID] = r
	}
	r.mu.Lock()
	if len(r.peers) >= capLimit {
		r.mu.Unlock()
		s.mu.Unlock()
		_ = pc.Close()
		return nil, ErrRoomFull
	}
	r.peers[userID] = p
	r.mu.Unlock()
	s.mu.Unlock()

	s.emitState(r)

	local := pc.LocalDescription()
	return local, nil
}

// SyncPeerTracks marks the peer ready to receive server-initiated offers (must be invoked
// immediately AFTER sfu.answer has been enqueued to the client), attaches all currently published
// tracks from other peers in one batch, and fires at most one serialized sfu.offer.
func (s *SFU) SyncPeerTracks(roomID string, userID int64) {
	s.mu.RLock()
	r := s.rooms[roomID]
	s.mu.RUnlock()
	if r == nil {
		return
	}
	r.mu.RLock()
	p := r.peers[userID]
	if p == nil {
		r.mu.RUnlock()
		return
	}
	existingTracks := make(map[int64]*webrtc.TrackLocalStaticRTP, len(r.tracks))
	for uid, tr := range r.tracks {
		if uid != userID {
			existingTracks[uid] = tr
		}
	}
	r.mu.RUnlock()

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pc.ConnectionState() == webrtc.PeerConnectionStateClosed {
		return
	}
	p.ready = true
	for pubUID, tr := range existingTracks {
		if s.addTrackLocked(p, pubUID, tr) {
			p.needsRenegotiate = true
		}
	}
	if p.needsRenegotiate {
		s.renegotiateLocked(roomID, p)
	}
}

// addTrackLocked attaches a publisher track to target if not already attached. Caller holds target.mu.
func (s *SFU) addTrackLocked(target *peerConn, publisherID int64, track *webrtc.TrackLocalStaticRTP) bool {
	if target.pc.ConnectionState() == webrtc.PeerConnectionStateClosed {
		return false
	}
	if _, exists := target.senders[publisherID]; exists {
		return false
	}
	sender, err := target.pc.AddTrack(track)
	if err != nil {
		log.Printf("[sfu] add track failed target=%d pub=%d: %v", target.userID, publisherID, err)
		return false
	}
	target.senders[publisherID] = sender

	// Drain RTCP feedback so buffers don't stall
	go func() {
		buf := make([]byte, 1500)
		for {
			if _, _, err := sender.Read(buf); err != nil {
				return
			}
		}
	}()
	return true
}

func (s *SFU) attachTrackAndRenegotiate(roomID string, target *peerConn, publisherID int64, track *webrtc.TrackLocalStaticRTP) {
	target.mu.Lock()
	defer target.mu.Unlock()
	if !s.addTrackLocked(target, publisherID, track) {
		return
	}
	target.needsRenegotiate = true
	s.renegotiateLocked(roomID, target)
}

// renegotiateLocked sends a single serialized sfu.offer when target is ready and stable.
// Caller MUST hold target.mu.
func (s *SFU) renegotiateLocked(roomID string, target *peerConn) {
	if !target.ready || target.pc.ConnectionState() == webrtc.PeerConnectionStateClosed {
		return
	}
	if target.renegotiating || target.pc.SignalingState() != webrtc.SignalingStateStable {
		target.needsRenegotiate = true
		return
	}
	target.renegotiating = true
	target.needsRenegotiate = false

	offer, err := target.pc.CreateOffer(nil)
	if err != nil {
		target.renegotiating = false
		log.Printf("[sfu] create offer failed target=%d room=%s: %v", target.userID, roomID, err)
		return
	}
	if err := target.pc.SetLocalDescription(offer); err != nil {
		target.renegotiating = false
		log.Printf("[sfu] set local offer failed target=%d room=%s: %v", target.userID, roomID, err)
		return
	}
	if s.onSignal != nil {
		s.onSignal(target.userID, "sfu.offer", map[string]any{
			"room_id": roomID,
			"data":    offer,
		})
	}
}

func (s *SFU) HandleAnswer(roomID string, userID int64, answerSDP webrtc.SessionDescription) error {
	s.mu.RLock()
	r := s.rooms[roomID]
	s.mu.RUnlock()
	if r == nil {
		return nil
	}
	r.mu.RLock()
	p := r.peers[userID]
	r.mu.RUnlock()
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pc.ConnectionState() == webrtc.PeerConnectionStateClosed {
		return nil
	}
	if p.pc.SignalingState() != webrtc.SignalingStateHaveLocalOffer {
		return nil
	}
	err := p.pc.SetRemoteDescription(answerSDP)
	p.renegotiating = false
	if err == nil && p.needsRenegotiate {
		s.renegotiateLocked(roomID, p)
	}
	return err
}

func (s *SFU) AddICECandidate(roomID string, userID int64, raw json.RawMessage) error {
	var init webrtc.ICECandidateInit
	if err := json.Unmarshal(raw, &init); err != nil {
		return err
	}
	s.mu.RLock()
	r := s.rooms[roomID]
	s.mu.RUnlock()
	if r == nil {
		return nil
	}
	r.mu.RLock()
	p := r.peers[userID]
	r.mu.RUnlock()
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pc.ConnectionState() == webrtc.PeerConnectionStateClosed {
		return nil
	}
	return p.pc.AddICECandidate(init)
}

func (s *SFU) UpdateState(roomID string, userID int64, muted, speaking *bool) {
	s.mu.RLock()
	r := s.rooms[roomID]
	s.mu.RUnlock()
	if r == nil {
		return
	}
	changed := false
	r.mu.Lock()
	if p, ok := r.peers[userID]; ok {
		if muted != nil && p.muted != *muted {
			p.muted = *muted
			changed = true
		}
		if speaking != nil && p.speaking != *speaking {
			p.speaking = *speaking
			changed = true
		}
	}
	r.mu.Unlock()
	if changed {
		s.emitState(r)
	}
}

func (s *SFU) Leave(roomID string, userID int64) {
	s.leavePeer(roomID, userID, nil)
}

func (s *SFU) leavePeer(roomID string, userID int64, target *peerConn) {
	s.mu.RLock()
	r := s.rooms[roomID]
	s.mu.RUnlock()
	if r == nil {
		return
	}
	r.mu.Lock()
	p, ok := r.peers[userID]
	if !ok || (target != nil && p != target) {
		r.mu.Unlock()
		return
	}
	delete(r.peers, userID)
	delete(r.tracks, userID)
	remaining := make([]*peerConn, 0, len(r.peers))
	for _, op := range r.peers {
		remaining = append(remaining, op)
	}
	r.mu.Unlock()

	_ = p.pc.Close()

	// Remove this user's sender from remaining peers and renegotiate cleanly
	for _, op := range remaining {
		op.mu.Lock()
		if sender, exists := op.senders[userID]; exists {
			_ = op.pc.RemoveTrack(sender)
			delete(op.senders, userID)
			op.needsRenegotiate = true
			s.renegotiateLocked(roomID, op)
		}
		op.mu.Unlock()
	}

	// Re-check emptiness atomically under s.mu + r.mu so a concurrent Join never loses its room
	deletedRoom := false
	s.mu.Lock()
	if cur, exists := s.rooms[roomID]; exists && cur == r {
		r.mu.RLock()
		if len(r.peers) == 0 {
			delete(s.rooms, roomID)
			deletedRoom = true
		}
		r.mu.RUnlock()
	}
	s.mu.Unlock()

	if deletedRoom {
		if s.onState != nil {
			s.onState(roomID, []PeerInfo{})
		}
	} else {
		s.emitState(r)
	}
}

func (s *SFU) LeaveAll(userID int64) {
	s.mu.RLock()
	var ids []string
	for id, r := range s.rooms {
		r.mu.RLock()
		if _, ok := r.peers[userID]; ok {
			ids = append(ids, id)
		}
		r.mu.RUnlock()
	}
	s.mu.RUnlock()
	for _, id := range ids {
		s.Leave(id, userID)
	}
}

// LeaveBySession removes a user's voice peer only if it was created by the given device sessionHash.
func (s *SFU) LeaveBySession(userID int64, sessionHash string) {
	if sessionHash == "" {
		return
	}
	type match struct {
		roomID string
		peer   *peerConn
	}
	s.mu.RLock()
	var matches []match
	for id, r := range s.rooms {
		r.mu.RLock()
		if p, ok := r.peers[userID]; ok && p.sessionHash == sessionHash {
			matches = append(matches, match{roomID: id, peer: p})
		}
		r.mu.RUnlock()
	}
	s.mu.RUnlock()
	for _, m := range matches {
		s.leavePeer(m.roomID, userID, m.peer)
	}
}
