package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db       *sql.DB
	filesDir string
}

func Open(dbPath, filesDir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-16000)", filepath.ToSlash(dbPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite single writer safety
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	s := &Store{db: db, filesDir: filesDir}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	_, _ = s.db.Exec(`PRAGMA optimize`)
	return s.db.Close()
}

func (s *Store) FilesDir() string {
	return s.filesDir
}

func (s *Store) DB() *sql.DB {
	return s.db
}

func nowSec() int64 {
	return time.Now().Unix()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account TEXT UNIQUE NOT NULL,
	password_hash TEXT NOT NULL,
	nickname TEXT NOT NULL,
	avatar_url TEXT NOT NULL DEFAULT '',
	signature TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL DEFAULT 'user',
	status_pref TEXT NOT NULL DEFAULT 'online',
	settings_json TEXT NOT NULL DEFAULT '{}',
	is_banned INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
	id TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL,
	token_hash TEXT UNIQUE NOT NULL,
	device_name TEXT NOT NULL DEFAULT '',
	expires_at INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS invites (
	code TEXT PRIMARY KEY,
	created_by INTEGER NOT NULL,
	max_uses INTEGER NOT NULL DEFAULT 1,
	used_count INTEGER NOT NULL DEFAULT 0,
	expires_at INTEGER,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS friendships (
	user_id INTEGER NOT NULL,
	friend_id INTEGER NOT NULL,
	group_name TEXT NOT NULL DEFAULT '默认好友',
	remark TEXT NOT NULL DEFAULT '',
	is_blocked INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, friend_id),
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE,
	FOREIGN KEY(friend_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS friend_requests (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	from_user_id INTEGER NOT NULL,
	to_user_id INTEGER NOT NULL,
	greeting TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	created_at INTEGER NOT NULL,
	FOREIGN KEY(from_user_id) REFERENCES users(id) ON DELETE CASCADE,
	FOREIGN KEY(to_user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_friend_requests_to ON friend_requests(to_user_id, status);

CREATE TABLE IF NOT EXISTS groups (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	group_no TEXT UNIQUE NOT NULL,
	name TEXT NOT NULL,
	avatar_url TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	announcement TEXT NOT NULL DEFAULT '',
	announcement_updated_at INTEGER,
	owner_id INTEGER NOT NULL,
	join_mode TEXT NOT NULL DEFAULT 'invite',
	invite_code TEXT UNIQUE,
	mute_all INTEGER NOT NULL DEFAULT 0,
	file_quota_bytes INTEGER NOT NULL DEFAULT 2147483648,
	file_ttl_days INTEGER NOT NULL DEFAULT 7,
	welcome_msg TEXT NOT NULL DEFAULT '',
	settings_json TEXT NOT NULL DEFAULT '{}',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	FOREIGN KEY(owner_id) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS group_members (
	group_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	role TEXT NOT NULL DEFAULT 'member',
	card_name TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	mute_until INTEGER NOT NULL DEFAULT 0,
	notify_pref TEXT NOT NULL DEFAULT 'all',
	joined_at INTEGER NOT NULL,
	PRIMARY KEY (group_id, user_id),
	FOREIGN KEY(group_id) REFERENCES groups(id) ON DELETE CASCADE,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_group_members_user ON group_members(user_id);

CREATE TABLE IF NOT EXISTS group_join_requests (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	group_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	reason TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	handled_by INTEGER,
	created_at INTEGER NOT NULL,
	FOREIGN KEY(group_id) REFERENCES groups(id) ON DELETE CASCADE,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_group_join_req_group ON group_join_requests(group_id, status);

CREATE TABLE IF NOT EXISTS group_bans (
	group_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	banned_by INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (group_id, user_id),
	FOREIGN KEY(group_id) REFERENCES groups(id) ON DELETE CASCADE,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS group_bots (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	group_id INTEGER NOT NULL,
	name TEXT NOT NULL,
	avatar_url TEXT NOT NULL DEFAULT '',
	token_hash TEXT UNIQUE NOT NULL,
	secret TEXT NOT NULL,
	webhook_url TEXT NOT NULL DEFAULT '',
	trigger_mode TEXT NOT NULL DEFAULT 'mention_or_slash',
	permissions_json TEXT NOT NULL DEFAULT '["send_msg"]',
	is_builtin INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	rate_limit_per_min INTEGER NOT NULL DEFAULT 20,
	created_by INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	FOREIGN KEY(group_id) REFERENCES groups(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_group_bots_group ON group_bots(group_id);

CREATE TABLE IF NOT EXISTS group_modules (
	group_id INTEGER NOT NULL,
	module_key TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	config_json TEXT NOT NULL DEFAULT '{}',
	pushed_ids_json TEXT NOT NULL DEFAULT '[]',
	added_by INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (group_id, module_key),
	FOREIGN KEY(group_id) REFERENCES groups(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_group_modules_key ON group_modules(module_key, enabled);

-- 用户会话偏好（置顶 / 免打扰 / 隐藏）
CREATE TABLE IF NOT EXISTS user_conversations (
	user_id INTEGER NOT NULL,
	target_type TEXT NOT NULL,
	target_id INTEGER NOT NULL,
	pinned INTEGER NOT NULL DEFAULT 0,
	muted INTEGER NOT NULL DEFAULT 0,
	hidden INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, target_type, target_id),
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);

-- 聊天消息存磁盘，24h 后自动删除（通过 expires_at 索引与后台 sweeper 清理）
CREATE TABLE IF NOT EXISTS messages (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	client_msg_id TEXT NOT NULL,
	target_type TEXT NOT NULL,
	target_id INTEGER NOT NULL,
	sender_id INTEGER NOT NULL,
	sender_kind TEXT NOT NULL DEFAULT 'user',
	bot_id INTEGER,
	kind TEXT NOT NULL DEFAULT 'text',
	body TEXT NOT NULL DEFAULT '',
	meta_json TEXT NOT NULL DEFAULT '{}',
	reply_to_id INTEGER,
	recalled INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_messages_idem ON messages(sender_kind, sender_id, client_msg_id);
CREATE INDEX IF NOT EXISTS idx_messages_target ON messages(target_type, target_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_messages_dm_sender ON messages(target_type, sender_id, target_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_messages_dm_receiver ON messages(target_type, target_id, sender_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_messages_expires ON messages(expires_at);

-- 已读游标（仅记录各会话最后已读消息 ID，纯元数据）
CREATE TABLE IF NOT EXISTS read_cursors (
	user_id INTEGER NOT NULL,
	target_type TEXT NOT NULL,
	target_id INTEGER NOT NULL,
	last_read_msg_id INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, target_type, target_id),
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_read_cursors_dm_peer ON read_cursors(target_type, target_id, user_id);

-- 临时文件/媒体元数据索引（群文件默认 7 天自删，聊天图片/语音 24 小时自删，头像永久）
CREATE TABLE IF NOT EXISTS files (
	id TEXT PRIMARY KEY,
	scope TEXT NOT NULL,
	target_type TEXT NOT NULL,
	target_id INTEGER NOT NULL,
	uploader_id INTEGER NOT NULL,
	filename TEXT NOT NULL,
	mime_type TEXT NOT NULL,
	size_bytes INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	storage_name TEXT NOT NULL,
	folder TEXT NOT NULL DEFAULT '/',
	pinned INTEGER NOT NULL DEFAULT 0,
	downloads INTEGER NOT NULL DEFAULT 0,
	expires_at INTEGER,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_files_target ON files(scope, target_type, target_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_files_expires ON files(expires_at);
CREATE INDEX IF NOT EXISTS idx_files_uploader ON files(uploader_id);

CREATE TABLE IF NOT EXISTS audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	group_id INTEGER,
	actor_id INTEGER NOT NULL,
	action TEXT NOT NULL,
	target_id INTEGER,
	meta_json TEXT NOT NULL DEFAULT '{}',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_audit_logs_group ON audit_logs(group_id, id DESC);
`
	_, err := s.db.Exec(schema)
	if err != nil {
		return err
	}
	// Idempotent column migrations for existing V1 databases
	_, _ = s.db.Exec(`ALTER TABLE group_bots ADD COLUMN rate_limit_per_min INTEGER NOT NULL DEFAULT 20`)

	// V2.5.0 Group interactive features: check-ins, persistent polls, raffles
	activitiesSchema := `
CREATE TABLE IF NOT EXISTS group_checkins (
	group_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	checkin_date TEXT NOT NULL,
	streak INTEGER NOT NULL DEFAULT 1,
	total_days INTEGER NOT NULL DEFAULT 1,
	points INTEGER NOT NULL DEFAULT 10,
	earned_points INTEGER NOT NULL DEFAULT 10,
	note TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	PRIMARY KEY (group_id, user_id, checkin_date),
	FOREIGN KEY(group_id) REFERENCES groups(id) ON DELETE CASCADE,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_group_checkins_date ON group_checkins(group_id, checkin_date);

CREATE TABLE IF NOT EXISTS group_polls (
	id TEXT PRIMARY KEY,
	group_id INTEGER NOT NULL,
	creator_id INTEGER NOT NULL,
	question TEXT NOT NULL,
	options_json TEXT NOT NULL,
	multi_select INTEGER NOT NULL DEFAULT 0,
	anonymous INTEGER NOT NULL DEFAULT 0,
	closed INTEGER NOT NULL DEFAULT 0,
	expires_at INTEGER,
	message_id INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	FOREIGN KEY(group_id) REFERENCES groups(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_group_polls_group ON group_polls(group_id, created_at DESC);

CREATE TABLE IF NOT EXISTS group_poll_votes (
	poll_id TEXT NOT NULL,
	user_id INTEGER NOT NULL,
	option_index INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (poll_id, user_id, option_index),
	FOREIGN KEY(poll_id) REFERENCES group_polls(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS group_raffles (
	id TEXT PRIMARY KEY,
	group_id INTEGER NOT NULL,
	creator_id INTEGER NOT NULL,
	title TEXT NOT NULL,
	prize TEXT NOT NULL,
	winner_count INTEGER NOT NULL DEFAULT 1,
	status TEXT NOT NULL DEFAULT 'open',
	winners_json TEXT NOT NULL DEFAULT '[]',
	message_id INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	drawn_at INTEGER,
	FOREIGN KEY(group_id) REFERENCES groups(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_group_raffles_group ON group_raffles(group_id, created_at DESC);

CREATE TABLE IF NOT EXISTS group_raffle_entries (
	raffle_id TEXT NOT NULL,
	user_id INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (raffle_id, user_id),
	FOREIGN KEY(raffle_id) REFERENCES group_raffles(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS group_checkin_cards (
	group_id INTEGER NOT NULL,
	checkin_date TEXT NOT NULL,
	message_id INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (group_id, checkin_date),
	FOREIGN KEY(group_id) REFERENCES groups(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS app_releases (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	version TEXT UNIQUE NOT NULL,
	title TEXT NOT NULL,
	notes TEXT NOT NULL DEFAULT '',
	platform TEXT NOT NULL DEFAULT 'windows-x64',
	installer_filename TEXT NOT NULL,
	storage_name TEXT NOT NULL,
	size_bytes INTEGER NOT NULL DEFAULT 0,
	sha256 TEXT NOT NULL DEFAULT '',
	mandatory INTEGER NOT NULL DEFAULT 0,
	is_latest INTEGER NOT NULL DEFAULT 0,
	created_by INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_app_releases_platform ON app_releases(platform, created_at DESC);
`
	_, err = s.db.Exec(activitiesSchema)
	if err != nil {
		return err
	}
	// V2.9.0 / V3.0.0 Account security, server owner & runtime server settings migrations (idempotent)
	_, _ = s.db.Exec(`ALTER TABLE users ADD COLUMN recovery_key_hash TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE users ADD COLUMN password_changed_at INTEGER NOT NULL DEFAULT 0`)
	_, _ = s.db.Exec(`ALTER TABLE users ADD COLUMN last_login_at INTEGER NOT NULL DEFAULT 0`)
	_, _ = s.db.Exec(`ALTER TABLE users ADD COLUMN last_login_ip TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE users ADD COLUMN must_change_password INTEGER NOT NULL DEFAULT 0`)
	_, _ = s.db.Exec(`ALTER TABLE invites ADD COLUMN note TEXT NOT NULL DEFAULT ''`)
	// V3.9.0 Multi-platform support: desktop + mobile session coexistence & per-platform release uniqueness
	_, _ = s.db.Exec(`ALTER TABLE sessions ADD COLUMN client_type TEXT NOT NULL DEFAULT 'desktop'`)
	if err := s.migrateAppReleasesMultiPlatform(); err != nil {
		return err
	}
	_, err = s.db.Exec(`
CREATE TABLE IF NOT EXISTS server_settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS group_announcements (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	group_id INTEGER NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	content TEXT NOT NULL,
	pinned INTEGER NOT NULL DEFAULT 0,
	created_by INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	FOREIGN KEY(group_id) REFERENCES groups(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_group_announcements_group ON group_announcements(group_id, pinned DESC, updated_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS bot_kv (
	bot_id INTEGER NOT NULL,
	key TEXT NOT NULL,
	value_json TEXT NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (bot_id, key),
	FOREIGN KEY(bot_id) REFERENCES group_bots(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS bot_deliveries (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	bot_id INTEGER NOT NULL,
	delivery_id TEXT NOT NULL,
	event TEXT NOT NULL,
	target_url TEXT NOT NULL,
	status_code INTEGER NOT NULL DEFAULT 0,
	latency_ms INTEGER NOT NULL DEFAULT 0,
	attempts INTEGER NOT NULL DEFAULT 1,
	success INTEGER NOT NULL DEFAULT 0,
	error_msg TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	FOREIGN KEY(bot_id) REFERENCES group_bots(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_bot_deliveries_bot ON bot_deliveries(bot_id, id DESC);
`)
	if err != nil {
		return err
	}
	// V3.14.0 Bot platform enhancements (idempotent column migrations)
	_, _ = s.db.Exec(`ALTER TABLE group_bots ADD COLUMN description TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE group_bots ADD COLUMN commands_json TEXT NOT NULL DEFAULT '[]'`)
	_, _ = s.db.Exec(`ALTER TABLE group_bots ADD COLUMN events_json TEXT NOT NULL DEFAULT '["group.message","card.action"]'`)
	_, _ = s.db.Exec(`ALTER TABLE bot_deliveries ADD COLUMN payload_json TEXT NOT NULL DEFAULT ''`)
	// Backfill legacy single group announcement into multi-announcement table idempotently
	_, err = s.db.Exec(`
INSERT INTO group_announcements (group_id, title, content, pinned, created_by, created_at, updated_at)
SELECT g.id, '', TRIM(g.announcement), 1, g.owner_id,
       COALESCE(g.announcement_updated_at, g.updated_at, g.created_at),
       COALESCE(g.announcement_updated_at, g.updated_at, g.created_at)
FROM groups g
WHERE TRIM(g.announcement) != ''
  AND NOT EXISTS (SELECT 1 FROM group_announcements ga WHERE ga.group_id = g.id);

-- V3.14.0 Unified Group Member Points Ledger (synced with daily check-ins & Bot Points API)
CREATE TABLE IF NOT EXISTS group_member_points (
	group_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	points INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (group_id, user_id),
	FOREIGN KEY(group_id) REFERENCES groups(id) ON DELETE CASCADE,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_group_member_points_rank ON group_member_points(group_id, points DESC);

CREATE TABLE IF NOT EXISTS group_point_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	group_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	delta INTEGER NOT NULL,
	balance_after INTEGER NOT NULL,
	reason TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'bot',
	operator_type TEXT NOT NULL DEFAULT 'bot',
	operator_id INTEGER NOT NULL DEFAULT 0,
	operator_name TEXT NOT NULL DEFAULT '',
	idempotency_key TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	FOREIGN KEY(group_id) REFERENCES groups(id) ON DELETE CASCADE,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_group_point_logs_group ON group_point_logs(group_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_group_point_logs_user ON group_point_logs(group_id, user_id, id DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_group_point_logs_idem ON group_point_logs(group_id, operator_type, operator_id, idempotency_key) WHERE idempotency_key != '';

INSERT OR IGNORE INTO group_member_points (group_id, user_id, points, updated_at)
SELECT c.group_id, c.user_id, c.points, c.created_at
FROM group_checkins c
JOIN (
	SELECT group_id, user_id, MAX(checkin_date) AS max_date
	FROM group_checkins GROUP BY group_id, user_id
) latest ON latest.group_id = c.group_id AND latest.user_id = c.user_id AND latest.max_date = c.checkin_date;

-- V3.16.0 Independent Key-Only Bot Console Auth Keys & Isolated Console Sessions
CREATE TABLE IF NOT EXISTS bot_console_keys (
	user_id INTEGER PRIMARY KEY,
	key_hash TEXT UNIQUE NOT NULL,
	created_at INTEGER NOT NULL,
	last_used_at INTEGER NOT NULL DEFAULT 0,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS bot_console_sessions (
	id TEXT PRIMARY KEY,
	token_hash TEXT UNIQUE NOT NULL,
	scope TEXT NOT NULL,
	user_id INTEGER NOT NULL DEFAULT 0,
	bot_id INTEGER NOT NULL DEFAULT 0,
	group_id INTEGER NOT NULL DEFAULT 0,
	label TEXT NOT NULL DEFAULT '',
	expires_at INTEGER NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_bot_console_sessions_exp ON bot_console_sessions(expires_at);

-- V3.17.0 Group Owner LLM Chat Bot Configs (1:1 attached to group_bots, API key encrypted at rest)
CREATE TABLE IF NOT EXISTS bot_llm_configs (
	bot_id INTEGER PRIMARY KEY,
	group_id INTEGER NOT NULL,
	provider TEXT NOT NULL DEFAULT 'openai_compat',
	base_url TEXT NOT NULL,
	api_key_enc TEXT NOT NULL DEFAULT '',
	api_key_masked TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL,
	system_prompt TEXT NOT NULL DEFAULT '',
	temperature REAL NOT NULL DEFAULT 0.7,
	max_tokens INTEGER NOT NULL DEFAULT 1024,
	context_messages INTEGER NOT NULL DEFAULT 12,
	trigger_prefix TEXT NOT NULL DEFAULT '/ai',
	daily_limit INTEGER NOT NULL DEFAULT 200,
	used_today INTEGER NOT NULL DEFAULT 0,
	used_date TEXT NOT NULL DEFAULT '',
	total_calls INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	last_used_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL,
	FOREIGN KEY(bot_id) REFERENCES group_bots(id) ON DELETE CASCADE,
	FOREIGN KEY(group_id) REFERENCES groups(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_bot_llm_configs_group ON bot_llm_configs(group_id);
`)
	return err
}

func (s *Store) migrateAppReleasesMultiPlatform() error {
	var ddl string
	if err := s.db.QueryRow(`SELECT COALESCE(sql, '') FROM sqlite_master WHERE type='table' AND name='app_releases'`).Scan(&ddl); err != nil {
		return nil
	}
	// If already migrated to UNIQUE(platform, version), nothing to do
	if containsIgnoreCase(ddl, "UNIQUE(platform, version)") || containsIgnoreCase(ddl, "UNIQUE (platform, version)") {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(`
CREATE TABLE app_releases_v2 (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	version TEXT NOT NULL,
	title TEXT NOT NULL,
	notes TEXT NOT NULL DEFAULT '',
	platform TEXT NOT NULL DEFAULT 'windows-x64',
	installer_filename TEXT NOT NULL,
	storage_name TEXT NOT NULL,
	size_bytes INTEGER NOT NULL DEFAULT 0,
	sha256 TEXT NOT NULL DEFAULT '',
	mandatory INTEGER NOT NULL DEFAULT 0,
	is_latest INTEGER NOT NULL DEFAULT 0,
	created_by INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	UNIQUE(platform, version)
);
INSERT INTO app_releases_v2 (id, version, title, notes, platform, installer_filename, storage_name, size_bytes, sha256, mandatory, is_latest, created_by, created_at)
SELECT id, version, title, notes, platform, installer_filename, storage_name, size_bytes, sha256, mandatory, is_latest, created_by, created_at FROM app_releases;
DROP TABLE app_releases;
ALTER TABLE app_releases_v2 RENAME TO app_releases;
CREATE INDEX IF NOT EXISTS idx_app_releases_platform ON app_releases(platform, created_at DESC);
`)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func containsIgnoreCase(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	ls := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		ls[i] = c
	}
	lsub := make([]byte, len(sub))
	for i := 0; i < len(sub); i++ {
		c := sub[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		lsub[i] = c
	}
	for i := 0; i+len(lsub) <= len(ls); i++ {
		match := true
		for j := 0; j < len(lsub); j++ {
			if ls[i+j] != lsub[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
