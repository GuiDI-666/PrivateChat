package bot

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestChooseAndRollBounds(t *testing.T) {
	eng := NewEngine(nil)
	rep := eng.HandleBuiltinCommand(1, 1, "Alice", "/choose 火锅 | 烧烤 | 披萨")
	if rep == nil || !strings.Contains(rep.Body, "帮 Alice 选好了") {
		t.Fatalf("unexpected /choose reply: %+v", rep)
	}
	bad := eng.HandleBuiltinCommand(1, 1, "Alice", "/choose 只有一个")
	if bad == nil || !strings.Contains(bad.Body, "格式示例") {
		t.Fatalf("expected /choose usage hint, got %+v", bad)
	}
	roll := eng.HandleBuiltinCommand(1, 1, "Alice", "/roll 99d6")
	if roll == nil || !strings.Contains(roll.Body, "20d6") {
		t.Fatalf("expected /roll count capped at 20d6, got %+v", roll)
	}
}

func TestWebhookSSRFGuard(t *testing.T) {
	blocked := []string{
		"",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"http://169.254.169.254/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://0.0.0.0:8080/hook",
		"http://127.0.0.1:9000/bot",
		"http://localhost:3002/admin",
		"http://[::1]:8090/api/system/health",
		"http://[::ffff:127.0.0.1]:8090/hook",
		"http://10.0.0.1/internal",
		"http://172.16.0.10/internal",
		"http://192.168.1.1/router",
		"http://100.64.0.1/cgnat",
		"http://user:pass@example.com/hook",
		"http://service.internal/hook",
	}
	for _, u := range blocked {
		if IsSafeWebhookURL(u) {
			t.Fatalf("expected SSRF/unsafe URL blocked: %s", u)
		}
	}
	allowed := []string{
		"https://example.com/webhook",
		"https://8.8.8.8/hook",
	}
	for _, u := range allowed {
		if !IsSafeWebhookURL(u) {
			t.Fatalf("expected valid webhook URL allowed: %s", u)
		}
	}
}

func TestRemindPerGroupQuota(t *testing.T) {
	eng := NewEngine(func(groupID, mentionUserID int64, text string) {})
	for i := 0; i < maxRemindersPerGroup; i++ {
		rep := eng.HandleBuiltinCommand(99, 1, "Alice", "/remind 10m test")
		if rep == nil || rep.Kind != "text" {
			t.Fatalf("expected reminder %d accepted, got %+v", i, rep)
		}
	}
	over := eng.HandleBuiltinCommand(99, 1, "Alice", "/remind 10m overflow")
	if over == nil || over.Body == "" || over.Body[0] != 0xe6 { // starts with 本群待触发提醒已达上限
		t.Fatalf("expected quota rejection message, got %+v", over)
	}
	eng.Close()
}

func TestRemindCancelGroupAndClose(t *testing.T) {
	var firedGroup1 atomic.Int32
	var firedGroup2 atomic.Int32
	eng := NewEngine(func(groupID, mentionUserID int64, text string) {
		if groupID == 1 {
			firedGroup1.Add(1)
		} else if groupID == 2 {
			firedGroup2.Add(1)
		}
	})
	defer eng.Close()

	if rep := eng.HandleBuiltinCommand(1, 10, "Alice", "/remind 1s cancelled"); rep == nil {
		t.Fatalf("expected group 1 reminder scheduled")
	}
	if rep := eng.HandleBuiltinCommand(2, 10, "Alice", "/remind 1s closed"); rep == nil {
		t.Fatalf("expected group 2 reminder scheduled")
	}
	eng.CancelGroupReminders(1)
	eng.mu.Lock()
	g1Left := len(eng.reminds[1])
	g2Left := len(eng.reminds[2])
	eng.mu.Unlock()
	if g1Left != 0 || g2Left != 1 {
		t.Fatalf("expected group 1 cleared and group 2 kept, got g1=%d g2=%d", g1Left, g2Left)
	}
	eng.Close()
	eng.mu.Lock()
	totalLeft := len(eng.reminds)
	eng.mu.Unlock()
	if totalLeft != 0 {
		t.Fatalf("expected all timers cleared on Close, got %d", totalLeft)
	}
	// Scheduling after Close must be ignored cleanly
	if rep := eng.HandleBuiltinCommand(2, 10, "Alice", "/remind 1s afterclose"); rep != nil {
		t.Fatalf("expected nil reply after Close, got %+v", rep)
	}
	time.Sleep(50 * time.Millisecond)
	if firedGroup1.Load() != 0 || firedGroup2.Load() != 0 {
		t.Fatalf("cancelled/closed timers fired unexpectedly: g1=%d g2=%d", firedGroup1.Load(), firedGroup2.Load())
	}
}
