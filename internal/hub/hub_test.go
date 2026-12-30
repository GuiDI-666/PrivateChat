package hub

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHubStatusAndVoiceRoomLifecycle(t *testing.T) {
	h := New(2, nil)
	if !h.CanRegister(1) {
		t.Fatal("empty hub should accept user 1")
	}
	online, st := h.UserStatus(1, "online")
	if online || st != "offline" {
		t.Fatalf("expected offline user, got online=%v status=%s", online, st)
	}

	var observedRoom string
	var observedPeers []VoicePeer
	h.SetVoiceStateHook(func(roomID string, peers []VoicePeer) {
		observedRoom = roomID
		observedPeers = peers
	})

	peers := h.JoinVoiceRoom("group:7", VoicePeer{UserID: 1, Nickname: "Alice"})
	if len(peers) != 1 || observedRoom != "group:7" || len(observedPeers) != 1 {
		t.Fatalf("unexpected join state: peers=%d hookRoom=%s hookPeers=%d", len(peers), observedRoom, len(observedPeers))
	}

	muted := true
	h.UpdateVoicePeerState("group:7", 1, &muted, nil)
	snap := h.ActiveVoiceRooms()
	if len(snap["group:7"]) != 1 || !snap["group:7"][0].Muted {
		t.Fatalf("expected muted peer in snapshot: %+v", snap)
	}

	h.LeaveVoiceRoom("group:7", 1)
	if len(h.ActiveVoiceRooms()) != 0 {
		t.Fatalf("expected empty voice rooms after last peer left")
	}

	// No-op leave or state update for non-member MUST NOT emit spurious broadcasts
	broadcasts := 0
	h.SetVoiceStateHook(func(roomID string, peers []VoicePeer) {
		broadcasts++
	})
	h.LeaveVoiceRoom("group:7", 999)
	h.UpdateVoicePeerState("group:7", 999, &muted, nil)
	if broadcasts != 0 {
		t.Fatalf("expected 0 broadcasts for no-op leave/state update, got %d", broadcasts)
	}
}

func TestNormalizeClientType(t *testing.T) {
	if normalizeHubClientType("mobile") != "mobile" {
		t.Fatal("expected mobile")
	}
	if normalizeHubClientType("desktop") != "desktop" || normalizeHubClientType("other") != "desktop" {
		t.Fatal("expected desktop fallback")
	}
}

func TestSafeDispatchEventRecoversPanic(t *testing.T) {
	h := New(5, func(c *Client, pkt Packet) {
		panic("boom in ws handler")
	})
	c := &Client{
		hub:    h,
		UserID: 42,
		send:   make(chan []byte, 4),
	}
	// Must recover cleanly and enqueue a sys.error frame instead of crashing the goroutine
	c.safeDispatchEvent(Packet{Type: "msg.send", ID: "req_1"})
	select {
	case raw := <-c.send:
		if len(raw) == 0 {
			t.Fatal("expected non-empty error packet after panic recovery")
		}
	default:
		t.Fatal("expected sys.error packet enqueued on panic recovery")
	}
}

func TestHubConcurrentKickIsIdempotent(t *testing.T) {
	h := New(10, nil)
	var discCalls atomic.Int32
	h.SetClientDisconnectHook(func(userID int64, sessionHash string) {
		discCalls.Add(1)
	})
	c := h.Register(nil, 7, "sess_hash_7", "u7", "U7", "", "online")
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.kickClients([]*Client{c}, "kicked")
		}()
	}
	wg.Wait()
	time.Sleep(120 * time.Millisecond)
	if got := discCalls.Load(); got != 1 {
		t.Fatalf("expected onClientDisconnect invoked exactly once across concurrent kicks, got %d", got)
	}
}
