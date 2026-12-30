package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaultsAndClamping(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	raw := `
listen_addr: "127.0.0.1:9999"
msg_ttl_hours: -5
group_file_ttl_days: 0
cleanup_interval_secs: 1
voice_mode: "invalid"
registration_mode: "unknown"
allow_public_register: false
qqspeed_poll_secs: 5
`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.ListenAddr != "127.0.0.1:9999" {
		t.Fatalf("expected listen_addr 127.0.0.1:9999, got %s", cfg.ListenAddr)
	}
	if cfg.MsgTTLHours != 24 || cfg.MsgTTLSeconds() != 24*3600 {
		t.Fatalf("expected msg TTL clamped to 24h, got %d", cfg.MsgTTLHours)
	}
	if cfg.GroupFileTTLDays != 7 || cfg.GroupFileTTLSeconds() != 7*86400 {
		t.Fatalf("expected group file TTL clamped to 7d, got %d", cfg.GroupFileTTLDays)
	}
	if cfg.CleanupIntervalSecs != 60 {
		t.Fatalf("expected cleanup interval clamped to 60s, got %d", cfg.CleanupIntervalSecs)
	}
	if cfg.VoiceMode != "sfu" {
		t.Fatalf("expected invalid voice_mode fallback to sfu, got %s", cfg.VoiceMode)
	}
	if cfg.RegistrationMode != "invite" || cfg.AllowPublicRegister {
		t.Fatalf("expected invite mode when allow_public_register=false, got %s", cfg.RegistrationMode)
	}
	if cfg.QQSpeedPollSecs != 120 {
		t.Fatalf("expected poll secs clamped to 120, got %d", cfg.QQSpeedPollSecs)
	}
}
