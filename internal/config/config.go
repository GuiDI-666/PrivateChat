package config

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"gopkg.in/yaml.v3"
)

const AppVersion = "3.17.0"

type ICEServer struct {
	URLs       []string `yaml:"urls" json:"urls"`
	Username   string   `yaml:"username,omitempty" json:"username,omitempty"`
	Credential string   `yaml:"credential,omitempty" json:"credential,omitempty"`
}

type Config struct {
	ListenAddr          string      `yaml:"listen_addr" json:"listen_addr"`
	ServerName          string      `yaml:"server_name" json:"server_name"`
	DataDir             string      `yaml:"data_dir" json:"data_dir"`
	MsgTTLHours         int         `yaml:"msg_ttl_hours" json:"msg_ttl_hours"`
	MediaTTLHours       int         `yaml:"media_ttl_hours" json:"media_ttl_hours"`
	GroupFileTTLDays    int         `yaml:"group_file_ttl_days" json:"group_file_ttl_days"`
	CleanupIntervalSecs int         `yaml:"cleanup_interval_secs" json:"cleanup_interval_secs"`
	MaxGroupFileMB      int64       `yaml:"max_group_file_mb" json:"max_group_file_mb"`
	MaxChatMediaMB      int64       `yaml:"max_chat_media_mb" json:"max_chat_media_mb"`
	MaxGroupQuotaMB     int64       `yaml:"max_group_quota_mb" json:"max_group_quota_mb"`
	MaxOnlineUsers      int         `yaml:"max_online_users" json:"max_online_users"`
	KeepReleases        int         `yaml:"keep_releases" json:"keep_releases"`
	AllowPublicRegister bool        `yaml:"allow_public_register" json:"allow_public_register"`
	RegistrationMode    string      `yaml:"registration_mode" json:"registration_mode"` // open | invite | closed
	EnableWebClient     bool        `yaml:"enable_web_client" json:"enable_web_client"`
	EnableBotConsole    bool        `yaml:"enable_bot_console" json:"enable_bot_console"`
	BotConsoleKey       string      `yaml:"bot_console_key" json:"-"`
	SingleSession       bool        `yaml:"single_session" json:"single_session"`
	SessionTTLDays      int         `yaml:"session_ttl_days" json:"session_ttl_days"`
	RecallWindowSecs    int         `yaml:"recall_window_secs" json:"recall_window_secs"`
	AllowExternalHook   bool        `yaml:"allow_external_webhook" json:"allow_external_webhook"`
	WebhookAllowHosts   []string    `yaml:"webhook_allow_hosts" json:"webhook_allow_hosts"`
	LLMAllowHosts       []string    `yaml:"llm_allow_hosts" json:"llm_allow_hosts"`
	VoiceMode           string      `yaml:"voice_mode" json:"voice_mode"` // sfu | mesh
	PublicIP            string      `yaml:"public_ip" json:"public_ip"`
	VoiceUDPPort        int         `yaml:"voice_udp_port" json:"voice_udp_port"`
	VoiceTCPPort        int         `yaml:"voice_tcp_port" json:"voice_tcp_port"`
	VoiceUDPPortMin     int         `yaml:"voice_udp_port_min" json:"voice_udp_port_min"`
	VoiceUDPPortMax     int         `yaml:"voice_udp_port_max" json:"voice_udp_port_max"`
	ICEServers          []ICEServer `yaml:"ice_servers" json:"ice_servers"`
	CORSOrigins          []string    `yaml:"cors_origins" json:"cors_origins"`
	QQSpeedPatchAPIURL   string      `yaml:"qqspeed_patch_api_url" json:"qqspeed_patch_api_url"`
	QQSpeedMonitorWebURL string      `yaml:"qqspeed_monitor_web_url" json:"qqspeed_monitor_web_url"`
	QQSpeedPollSecs      int         `yaml:"qqspeed_poll_secs" json:"qqspeed_poll_secs"`
}

func DefaultICEServers() []ICEServer {
	return []ICEServer{
		{URLs: []string{
			"stun:stun.miwifi.com:3478",
			"stun:stun.qq.com:3478",
			"stun:stun.cloudflare.com:3478",
			"stun:stun.l.google.com:19302",
		}},
	}
}

func Default() Config {
	return Config{
		ListenAddr:          "127.0.0.1:8090",
		ServerName:          "PrivateChat",
		DataDir:             "./data",
		MsgTTLHours:         24,
		MediaTTLHours:       24,
		GroupFileTTLDays:    7,
		CleanupIntervalSecs: 60,
		MaxGroupFileMB:      100,
		MaxChatMediaMB:      15,
		MaxGroupQuotaMB:     2048,
		MaxOnlineUsers:      50,
		KeepReleases:        3,
		AllowPublicRegister: true,
		RegistrationMode:    "",
		EnableWebClient:     false,
		EnableBotConsole:    true,
		SingleSession:       true,
		SessionTTLDays:      30,
		RecallWindowSecs:    120,
		AllowExternalHook:   true,
		VoiceMode:           "sfu",
		ICEServers:          DefaultICEServers(),
		CORSOrigins:          nil,
		QQSpeedPatchAPIURL:   "",
		QQSpeedMonitorWebURL: "",
		QQSpeedPollSecs:      120,
	}
}

func Load(path string) (Config, error) {
	cfg := Default()
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return cfg, err
			}
		} else if err := yaml.Unmarshal(b, &cfg); err != nil {
			return cfg, err
		}
	}
	if v := os.Getenv("PC_LISTEN"); v != "" {
		cfg.ListenAddr = v
	}
	if v := os.Getenv("PC_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}
	if v := os.Getenv("PC_MSG_TTL_HOURS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.MsgTTLHours = n
		}
	}
	if v := os.Getenv("PC_GROUP_FILE_TTL_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.GroupFileTTLDays = n
		}
	}
	if v := os.Getenv("PC_SINGLE_SESSION"); v != "" {
		cfg.SingleSession = v != "0" && v != "false" && v != "FALSE"
	}
	if v := os.Getenv("PC_ENABLE_WEB_CLIENT"); v != "" {
		cfg.EnableWebClient = v == "1" || v == "true" || v == "TRUE"
	}
	if v := os.Getenv("PC_BOT_CONSOLE_KEY"); v != "" {
		cfg.BotConsoleKey = v
	}
	if v := os.Getenv("PC_KEEP_RELEASES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.KeepReleases = n
		}
	}
	if v := os.Getenv("PC_QQSPEED_PATCH_API"); v != "" {
		cfg.QQSpeedPatchAPIURL = v
	}
	if v := os.Getenv("PC_QQSPEED_MONITOR_URL"); v != "" {
		cfg.QQSpeedMonitorWebURL = v
	}
	if v := os.Getenv("PC_QQSPEED_POLL_SECS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 15 {
			cfg.QQSpeedPollSecs = n
		}
	}
	if v := os.Getenv("PC_PUBLIC_IP"); v != "" {
		cfg.PublicIP = v
	}
	if v := os.Getenv("PC_VOICE_UDP_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 65535 {
			cfg.VoiceUDPPort = n
		}
	}
	if v := os.Getenv("PC_VOICE_TCP_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 65535 {
			cfg.VoiceTCPPort = n
		}
	}
	if v := os.Getenv("PC_VOICE_UDP_MIN"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 65535 {
			cfg.VoiceUDPPortMin = n
		}
	}
	if v := os.Getenv("PC_VOICE_UDP_MAX"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 65535 {
			cfg.VoiceUDPPortMax = n
		}
	}
	if cfg.QQSpeedPollSecs < 15 {
		cfg.QQSpeedPollSecs = 120
	}
	if cfg.MsgTTLHours <= 0 {
		cfg.MsgTTLHours = 24
	}
	if cfg.MediaTTLHours <= 0 {
		cfg.MediaTTLHours = 24
	}
	if cfg.GroupFileTTLDays <= 0 {
		cfg.GroupFileTTLDays = 7
	}
	if cfg.CleanupIntervalSecs < 5 {
		cfg.CleanupIntervalSecs = 60
	}
	if cfg.MaxGroupFileMB <= 0 {
		cfg.MaxGroupFileMB = 100
	}
	if cfg.MaxChatMediaMB <= 0 {
		cfg.MaxChatMediaMB = 15
	}
	if cfg.MaxGroupQuotaMB <= 0 {
		cfg.MaxGroupQuotaMB = 2048
	}
	if cfg.SessionTTLDays <= 0 {
		cfg.SessionTTLDays = 30
	}
	if cfg.RecallWindowSecs <= 0 {
		cfg.RecallWindowSecs = 120
	}
	if cfg.MaxOnlineUsers <= 0 {
		cfg.MaxOnlineUsers = 50
	}
	if cfg.KeepReleases <= 0 {
		cfg.KeepReleases = 3
	}
	if cfg.ServerName == "" {
		cfg.ServerName = "PrivateChat"
	}
	if cfg.RegistrationMode != "open" && cfg.RegistrationMode != "invite" && cfg.RegistrationMode != "closed" {
		if cfg.AllowPublicRegister {
			cfg.RegistrationMode = "open"
		} else {
			cfg.RegistrationMode = "invite"
		}
	}
	cfg.AllowPublicRegister = cfg.RegistrationMode == "open"
	if cfg.VoiceMode != "mesh" && cfg.VoiceMode != "sfu" {
		cfg.VoiceMode = "sfu"
	}
	if len(cfg.ICEServers) == 0 ||
		(len(cfg.ICEServers) == 1 && len(cfg.ICEServers[0].URLs) == 1 && cfg.ICEServers[0].URLs[0] == "stun:stun.l.google.com:19302" && cfg.ICEServers[0].Username == "") {
		cfg.ICEServers = DefaultICEServers()
	}
	cfg.DataDir = filepath.Clean(cfg.DataDir)
	return cfg, nil
}

func (c Config) DBPath() string {
	return filepath.Join(c.DataDir, "privatechat.db")
}

func (c Config) FilesDir() string {
	return filepath.Join(c.DataDir, "files")
}

func (c Config) BotConsoleKeyPath() string {
	return filepath.Join(c.DataDir, ".bot-console-key")
}

func (c Config) LLMMasterKeyPath() string {
	return filepath.Join(c.DataDir, ".llm-master-key")
}

func (c Config) ReleasesDir() string {
	return filepath.Join(c.DataDir, "releases")
}

func (c Config) MsgTTLSeconds() int64 {
	return int64(c.MsgTTLHours) * 3600
}

func (c Config) MediaTTLSeconds() int64 {
	return int64(c.MediaTTLHours) * 3600
}

func (c Config) GroupFileTTLSeconds() int64 {
	return int64(c.GroupFileTTLDays) * 86400
}
