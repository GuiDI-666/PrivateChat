package ratelimit

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestWindowLimiterAllowAndExpire(t *testing.T) {
	l := NewWindowLimiter(60*time.Millisecond, 32)
	for i := 0; i < 3; i++ {
		if !l.Allow("ip1", 3) {
			t.Fatalf("attempt %d should be allowed", i+1)
		}
	}
	if l.Allow("ip1", 3) {
		t.Fatal("4th attempt within window should be rejected")
	}
	if !l.Allow("ip2", 3) {
		t.Fatal("independent key should be allowed")
	}
	time.Sleep(80 * time.Millisecond)
	if !l.Allow("ip1", 3) {
		t.Fatal("attempt after window expiry should be allowed")
	}
}

func TestFailTrackerRecordExceedClearAndCap(t *testing.T) {
	ft := NewFailTracker(80*time.Millisecond, 10)
	for i := 0; i < 5; i++ {
		ft.Record("alice")
	}
	if !ft.IsExceeded("alice", 5) {
		t.Fatal("expected alice to exceed limit 5")
	}
	if ft.IsExceeded("alice", 6) {
		t.Fatal("did not expect alice to exceed limit 6")
	}
	ft.Clear("alice")
	if ft.IsExceeded("alice", 1) {
		t.Fatal("cleared key should not be exceeded")
	}

	// Spray beyond maxKeys cap and ensure map stays bounded
	for i := 0; i < 25; i++ {
		ft.Record(fmt.Sprintf("spray_%d", i))
	}
	ft.mu.Lock()
	sz := len(ft.fails)
	ft.mu.Unlock()
	if sz > 10 {
		t.Fatalf("expected map bounded at 10, got %d", sz)
	}

	// Sustained single-key flood must keep per-key slice strictly bounded
	for i := 0; i < 400; i++ {
		ft.Record("flood_key")
	}
	ft.mu.Lock()
	perKey := len(ft.fails["flood_key"])
	ft.mu.Unlock()
	if perKey > 256 {
		t.Fatalf("expected per-key fail slice bounded at 256, got %d", perKey)
	}
}

func TestRateLimitConcurrency(t *testing.T) {
	l := NewWindowLimiter(time.Minute, 100)
	ft := NewFailTracker(time.Minute, 100)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			key := fmt.Sprintf("k_%d", id)
			for i := 0; i < 20; i++ {
				_ = l.Allow(key, 10)
				ft.Record(key)
				_ = ft.IsExceeded(key, 5)
			}
			ft.Clear(key)
		}(g)
	}
	wg.Wait()
}

func TestWindowLimiterSprayCannotResetActiveAttacker(t *testing.T) {
	l := NewWindowLimiter(time.Minute, 10)
	// Attacker exhausts limit=3
	for i := 0; i < 3; i++ {
		if !l.Allow("attacker_ip", 3) {
			t.Fatalf("attempt %d should pass", i+1)
		}
	}
	if l.Allow("attacker_ip", 3) {
		t.Fatal("attacker should now be rate-limited")
	}
	// Spray 50 distinct keys past maxKeys=10
	for i := 0; i < 50; i++ {
		_ = l.Allow(fmt.Sprintf("spray_%d", i), 3)
	}
	// Active high-hit attacker MUST still remain blocked (map must not be wiped!)
	if l.Allow("attacker_ip", 3) {
		t.Fatal("key spraying reset active attacker's rate-limit bucket!")
	}
}

func TestConnLimiterAcquireAndRelease(t *testing.T) {
	cl := NewConnLimiter()
	if !cl.Acquire("ipA", 2) || !cl.Acquire("ipA", 2) {
		t.Fatal("first 2 acquires should succeed")
	}
	if cl.Acquire("ipA", 2) {
		t.Fatal("3rd concurrent acquire should fail")
	}
	if cl.Count("ipA") != 2 {
		t.Fatalf("expected count=2, got %d", cl.Count("ipA"))
	}
	cl.Release("ipA")
	if !cl.Acquire("ipA", 2) {
		t.Fatal("acquire after release should succeed")
	}
	cl.Release("ipA")
	cl.Release("ipA")
	if cl.Count("ipA") != 0 {
		t.Fatalf("expected count=0 after full release, got %d", cl.Count("ipA"))
	}
}
