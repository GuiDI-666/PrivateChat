package rtc

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/webrtc/v4"

	"privatechat/internal/config"
)

var testLoopbackWebRTCAPI = func() *webrtc.API {
	m := &webrtc.MediaEngine{}
	_ = m.RegisterDefaultCodecs()
	se := webrtc.SettingEngine{}
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	se.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
	se.SetIncludeLoopbackCandidate(true)
	return webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithSettingEngine(se))
}()

func makeTestOffer(t *testing.T) (*webrtc.PeerConnection, webrtc.SessionDescription) {
	t.Helper()
	pc, err := testLoopbackWebRTCAPI.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("new client pc: %v", err)
	}
	if _, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio, webrtc.RTPTransceiverInit{
		Direction: webrtc.RTPTransceiverDirectionSendrecv,
	}); err != nil {
		_ = pc.Close()
		t.Fatalf("add transceiver: %v", err)
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		_ = pc.Close()
		t.Fatalf("create offer: %v", err)
	}
	if err := pc.SetLocalDescription(offer); err != nil {
		_ = pc.Close()
		t.Fatalf("set local desc: %v", err)
	}
	return pc, offer
}

func TestSFURejoinDoesNotEvictNewPeerOrDetachRoom(t *testing.T) {
	sfu := NewSFU(nil, nil, nil)
	roomID := "group:42"

	pc1, offer1 := makeTestOffer(t)
	defer func() { _ = pc1.Close() }()
	if _, err := sfu.Join(roomID, 1, "Alice", "", false, offer1); err != nil {
		t.Fatalf("first join failed: %v", err)
	}
	sfu.SyncPeerTracks(roomID, 1)

	// Simulate microphone switch / quick rejoin by the sole peer in the room.
	pc2, offer2 := makeTestOffer(t)
	defer func() { _ = pc2.Close() }()
	if _, err := sfu.Join(roomID, 1, "Alice", "", true, offer2); err != nil {
		t.Fatalf("rejoin failed: %v", err)
	}
	sfu.SyncPeerTracks(roomID, 1)

	// Wait briefly for any async OnConnectionStateChange(Closed) from pc1 to fire
	time.Sleep(120 * time.Millisecond)

	snap := sfu.SnapshotRooms()
	peers := snap[roomID]
	if len(peers) != 1 || peers[0].UserID != 1 || !peers[0].Muted {
		t.Fatalf("expected room %s to stay live with 1 muted peer after rejoin, got %+v", roomID, snap)
	}

	// Clean leave removes room completely
	sfu.Leave(roomID, 1)
	if snapAfter := sfu.SnapshotRooms(); len(snapAfter[roomID]) != 0 {
		t.Fatalf("expected empty room after Leave, got %+v", snapAfter)
	}
}

func TestSFUDMRoomCapAndOrderedRenegotiation(t *testing.T) {
	var sigMu sync.Mutex
	signals := map[int64][]string{}

	sfu := NewSFU(nil, func(toUserID int64, pktType string, payload any) {
		sigMu.Lock()
		signals[toUserID] = append(signals[toUserID], pktType)
		sigMu.Unlock()
	}, nil)

	roomID := "dm:1-2"

	// Peer 1 joins and simulates an already-published track in room
	pc1, offer1 := makeTestOffer(t)
	defer func() { _ = pc1.Close() }()
	ans1, err := sfu.Join(roomID, 1, "Alice", "", false, offer1)
	if err != nil || ans1 == nil {
		t.Fatalf("peer 1 join failed: %v", err)
	}
	sfu.SyncPeerTracks(roomID, 1)

	// Inject a relay track for user 1 as if RTP arrived
	tr1, err := webrtc.NewTrackLocalStaticRTP(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2},
		"audio-u1", "stream-u1",
	)
	if err != nil {
		t.Fatalf("create track: %v", err)
	}
	sfu.mu.RLock()
	rm := sfu.rooms[roomID]
	sfu.mu.RUnlock()
	rm.mu.Lock()
	rm.tracks[1] = tr1
	rm.mu.Unlock()

	// Peer 2 joins: Join() MUST NOT emit sfu.offer BEFORE SyncPeerTracks() is called!
	pc2, offer2 := makeTestOffer(t)
	defer func() { _ = pc2.Close() }()
	ans2, err := sfu.Join(roomID, 2, "Bob", "", false, offer2)
	if err != nil || ans2 == nil {
		t.Fatalf("peer 2 join failed: %v", err)
	}

	sigMu.Lock()
	for _, tp := range signals[2] {
		if tp == "sfu.offer" {
			sigMu.Unlock()
			t.Fatalf("sfu.offer was emitted prematurely during Join() before sfu.answer could be sent!")
		}
	}
	sigMu.Unlock()

	// Client 2 applies initial sfu.answer first, then server calls SyncPeerTracks
	if err := pc2.SetRemoteDescription(*ans2); err != nil {
		t.Fatalf("pc2 set initial answer failed: %v", err)
	}
	sfu.SyncPeerTracks(roomID, 2)

	// Now peer 2 MUST have received exactly 1 sfu.offer
	sigMu.Lock()
	offerCount := 0
	for _, tp := range signals[2] {
		if tp == "sfu.offer" {
			offerCount++
		}
	}
	sigMu.Unlock()
	if offerCount != 1 {
		t.Fatalf("expected exactly 1 sfu.offer after SyncPeerTracks, got %d", offerCount)
	}

	// Peer 3 attempting to join a DM room MUST fail with ErrRoomFull
	pc3, offer3 := makeTestOffer(t)
	defer func() { _ = pc3.Close() }()
	if _, err := sfu.Join(roomID, 3, "Eve", "", false, offer3); !errors.Is(err, ErrRoomFull) {
		t.Fatalf("expected ErrRoomFull for 3rd peer in DM room, got %v", err)
	}
}

func TestSFUNAT1To1PublicIPWithUDPMuxAndTCPMux(t *testing.T) {
	// Pick ephemeral free loopback ports for UDP & TCP mux test (never bind 0.0.0.0 in unit tests)
	uProbe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("alloc udp port: %v", err)
	}
	udpPort := uProbe.LocalAddr().(*net.UDPAddr).Port
	_ = uProbe.Close()

	tProbe, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("alloc tcp port: %v", err)
	}
	tcpPort := tProbe.Addr().(*net.TCPAddr).Port
	_ = tProbe.Close()

	var candMu sync.Mutex
	var candidates []string
	sfu := NewSFUWithConfig(config.Config{
		PublicIP:     "203.0.113.10",
		VoiceUDPPort: udpPort,
		VoiceTCPPort: tcpPort,
		ICEServers:   config.DefaultICEServers(),
	}, func(toUserID int64, pktType string, payload any) {
		if pktType != "sfu.ice" {
			return
		}
		if m, ok := payload.(map[string]any); ok {
			if ci, ok := m["data"].(webrtc.ICECandidateInit); ok {
				candMu.Lock()
				candidates = append(candidates, ci.Candidate)
				candMu.Unlock()
			}
		}
	}, nil)
	defer sfu.Close()

	pc, offer := makeTestOffer(t)
	defer func() { _ = pc.Close() }()
	ans, err := sfu.Join("dm:1-2", 1, "Alice", "", false, offer)
	if err != nil || ans == nil {
		t.Fatalf("SFU Join with NAT1To1 + STUN + UDP/TCP mux failed: %v", err)
	}
	sfu.SyncPeerTracks("dm:1-2", 1)

	// Wait up to 1.5s for ICE candidates to gather
	deadline := time.Now().Add(1500 * time.Millisecond)
	wantUDP := fmt.Sprintf("203.0.113.10 %d", udpPort)
	wantTCP := fmt.Sprintf("203.0.113.10 %d", tcpPort)
	var hasUDP, hasTCP bool
	for time.Now().Before(deadline) {
		candMu.Lock()
		all := strings.Join(candidates, "\n") + "\n" + ans.SDP
		candMu.Unlock()
		hasUDP = strings.Contains(strings.ToLower(all), "udp") && strings.Contains(all, wantUDP)
		hasTCP = strings.Contains(strings.ToLower(all), "tcp") && strings.Contains(all, wantTCP)
		if hasUDP && hasTCP {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !hasUDP || !hasTCP {
		candMu.Lock()
		got := append([]string(nil), candidates...)
		candMu.Unlock()
		t.Fatalf("expected public NAT 1:1 candidates for UDP (%s) and TCP (%s), hasUDP=%v hasTCP=%v candidates=%v",
			wantUDP, wantTCP, hasUDP, hasTCP, got)
	}
}

func TestSFULeaveBySessionMultiDeviceIsolationAndClose(t *testing.T) {
	sfu := NewSFU(nil, nil, nil)
	defer sfu.Close()

	pc, offer := makeTestOffer(t)
	defer func() { _ = pc.Close() }()
	if _, err := sfu.JoinWithSession("group:9", 1, "desktop-sess-hash", "Alice", "", false, offer); err != nil {
		t.Fatalf("join with session failed: %v", err)
	}
	sfu.SyncPeerTracks("group:9", 1)

	// Disconnecting the user's OTHER device (mobile) MUST NOT evict the active desktop voice peer
	sfu.LeaveBySession(1, "mobile-sess-hash")
	if peers := sfu.RoomPeers("group:9"); len(peers) != 1 || peers[0].UserID != 1 {
		t.Fatalf("expected desktop voice peer to remain when mobile disconnects, got %+v", peers)
	}

	// Disconnecting the owning desktop device MUST immediately evict the peer
	sfu.LeaveBySession(1, "desktop-sess-hash")
	if peers := sfu.RoomPeers("group:9"); len(peers) != 0 {
		t.Fatalf("expected voice peer to be evicted when owning session disconnects, got %+v", peers)
	}

	// Rejoin and verify Close() tears down all active rooms cleanly
	pc2, offer2 := makeTestOffer(t)
	defer func() { _ = pc2.Close() }()
	if _, err := sfu.JoinWithSession("group:9", 1, "desktop-sess-hash", "Alice", "", false, offer2); err != nil {
		t.Fatalf("rejoin failed: %v", err)
	}
	sfu.Close()
	if snap := sfu.SnapshotRooms(); len(snap) != 0 {
		t.Fatalf("expected SnapshotRooms empty after SFU.Close(), got %+v", snap)
	}
}

func TestSFUConcurrentJoinLeaveNeverDetachesRoom(t *testing.T) {
	sfu := NewSFU(nil, nil, nil)
	defer sfu.Close()

	// Pre-create client offers outside the race loop
	const rounds = 6
	for round := 0; round < rounds; round++ {
		pc1, off1 := makeTestOffer(t)
		pc2, off2 := makeTestOffer(t)
		if _, err := sfu.Join("group:77", 1, "Alice", "", false, off1); err != nil {
			_ = pc1.Close()
			_ = pc2.Close()
			t.Fatalf("round %d join1 failed: %v", round, err)
		}

		// Concurrently leave user 1 (which empties & deletes room) while user 2 joins the same room
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			sfu.Leave("group:77", 1)
		}()
		var join2Err error
		go func() {
			defer wg.Done()
			_, join2Err = sfu.Join("group:77", 2, "Bob", "", false, off2)
		}()
		wg.Wait()
		if join2Err != nil {
			_ = pc1.Close()
			_ = pc2.Close()
			t.Fatalf("round %d concurrent join2 failed: %v", round, join2Err)
		}

		// User 2 MUST be visible in the live registered room (never stranded in a detached room)
		peers := sfu.RoomPeers("group:77")
		if len(peers) != 1 || peers[0].UserID != 2 {
			_ = pc1.Close()
			_ = pc2.Close()
			t.Fatalf("round %d detached room bug: expected [Bob(2)] in live room, got %+v", round, peers)
		}
		sfu.Leave("group:77", 2)
		_ = pc1.Close()
		_ = pc2.Close()
	}
}

func TestIsGoTestProcessTrueInTests(t *testing.T) {
	if !isGoTestProcess() {
		t.Fatalf("expected isGoTestProcess() == true during go test")
	}
}
