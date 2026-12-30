package store

import (
	"database/sql"
	"errors"
	"strings"
)

type GroupBot struct {
	ID              int64  `json:"id"`
	GroupID         int64  `json:"group_id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	AvatarURL       string `json:"avatar_url"`
	TokenHash       string `json:"-"`
	Secret          string `json:"secret,omitempty"`
	WebhookURL      string `json:"webhook_url"`
	TriggerMode     string `json:"trigger_mode"` // mention_or_slash | slash_only | all
	PermissionsJSON string `json:"permissions_json"`
	CommandsJSON    string `json:"commands_json"`
	EventsJSON      string `json:"events_json"`
	IsBuiltin       bool   `json:"is_builtin"`
	Enabled         bool   `json:"enabled"`
	RateLimitPerMin int    `json:"rate_limit_per_min"`
	WSOnline        int    `json:"ws_online"`
	CreatedBy       int64  `json:"created_by"`
	CreatedAt       int64  `json:"created_at"`
}

type BotKVEntry struct {
	Key       string `json:"key"`
	ValueJSON string `json:"value_json"`
	UpdatedAt int64  `json:"updated_at"`
}

type BotDeliveryLog struct {
	ID          int64  `json:"id"`
	BotID       int64  `json:"bot_id"`
	DeliveryID  string `json:"delivery_id"`
	Event       string `json:"event"`
	TargetURL   string `json:"target_url"`
	StatusCode  int    `json:"status_code"`
	LatencyMs   int64  `json:"latency_ms"`
	Attempts    int    `json:"attempts"`
	Success     bool   `json:"success"`
	ErrorMsg    string `json:"error_msg"`
	PayloadJSON string `json:"payload_json,omitempty"`
	CreatedAt   int64  `json:"created_at"`
}

type ManagedGroupSummary struct {
	ID          int64  `json:"id"`
	GroupNo     string `json:"group_no"`
	Name        string `json:"name"`
	AvatarURL   string `json:"avatar_url"`
	Role        string `json:"role"`
	MemberCount int    `json:"member_count"`
}

type BotConsoleKeyMeta struct {
	HasKey     bool  `json:"has_key"`
	CreatedAt  int64 `json:"created_at"`
	LastUsedAt int64 `json:"last_used_at"`
}

type BotConsoleSession struct {
	ID        string `json:"id"`
	TokenHash string `json:"-"`
	Scope     string `json:"scope"` // server | admin | bot
	UserID    int64  `json:"user_id"`
	BotID     int64  `json:"bot_id"`
	GroupID   int64  `json:"group_id"`
	Label     string `json:"label"`
	ExpiresAt int64  `json:"expires_at"`
	CreatedAt int64  `json:"created_at"`
}

const (
	MaxBotKVEntries = 200
	MaxBotDeliveriesKept = 50
)

var ErrBotKVLimit = errors.New("bot kv limit reached")

func (s *Store) CreateGroupBot(groupID int64, name, tokenHash, secret, webhookURL, triggerMode, permsJSON string, isBuiltin bool, createdBy int64) (*GroupBot, error) {
	return s.CreateGroupBotEx(groupID, name, "", "", tokenHash, secret, webhookURL, triggerMode, permsJSON, "[]", `["group.message","card.action"]`, 20, isBuiltin, createdBy)
}

func (s *Store) CreateGroupBotEx(groupID int64, name, desc, avatarURL, tokenHash, secret, webhookURL, triggerMode, permsJSON, commandsJSON, eventsJSON string, rateLimit int, isBuiltin bool, createdBy int64) (*GroupBot, error) {
	if triggerMode == "" {
		triggerMode = "mention_or_slash"
	}
	if permsJSON == "" {
		permsJSON = `["send_msg"]`
	}
	if commandsJSON == "" {
		commandsJSON = "[]"
	}
	if eventsJSON == "" {
		eventsJSON = `["group.message","card.action"]`
	}
	if rateLimit < 1 {
		rateLimit = 20
	}
	if rateLimit > 120 {
		rateLimit = 120
	}
	builtinInt := 0
	if isBuiltin {
		builtinInt = 1
	}
	now := nowSec()
	res, err := s.db.Exec(
		`INSERT INTO group_bots (group_id, name, description, avatar_url, token_hash, secret, webhook_url, trigger_mode, permissions_json, commands_json, events_json, is_builtin, enabled, rate_limit_per_min, created_by, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?)`,
		groupID, name, desc, avatarURL, tokenHash, secret, webhookURL, triggerMode, permsJSON, commandsJSON, eventsJSON, builtinInt, rateLimit, createdBy, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetGroupBotByID(id)
}

func (s *Store) GetGroupBotByID(id int64) (*GroupBot, error) {
	var b GroupBot
	var builtin, enabled int
	err := s.db.QueryRow(
		`SELECT id, group_id, name, description, avatar_url, token_hash, secret, webhook_url, trigger_mode, permissions_json, commands_json, events_json, is_builtin, enabled, rate_limit_per_min, created_by, created_at
		 FROM group_bots WHERE id=?`, id,
	).Scan(&b.ID, &b.GroupID, &b.Name, &b.Description, &b.AvatarURL, &b.TokenHash, &b.Secret, &b.WebhookURL, &b.TriggerMode, &b.PermissionsJSON, &b.CommandsJSON, &b.EventsJSON, &builtin, &enabled, &b.RateLimitPerMin, &b.CreatedBy, &b.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	b.IsBuiltin = builtin != 0
	b.Enabled = enabled != 0
	return &b, err
}

func (s *Store) GetGroupBotByTokenHash(tokenHash string) (*GroupBot, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM group_bots WHERE token_hash=? AND enabled=1`, tokenHash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.GetGroupBotByID(id)
}

func (s *Store) ListGroupBots(groupID int64) ([]GroupBot, error) {
	rows, err := s.db.Query(
		`SELECT id, group_id, name, description, avatar_url, token_hash, secret, webhook_url, trigger_mode, permissions_json, commands_json, events_json, is_builtin, enabled, rate_limit_per_min, created_by, created_at
		 FROM group_bots WHERE group_id=? ORDER BY is_builtin DESC, id ASC`, groupID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []GroupBot
	for rows.Next() {
		var b GroupBot
		var builtin, enabled int
		if err := rows.Scan(&b.ID, &b.GroupID, &b.Name, &b.Description, &b.AvatarURL, &b.TokenHash, &b.Secret, &b.WebhookURL, &b.TriggerMode, &b.PermissionsJSON, &b.CommandsJSON, &b.EventsJSON, &builtin, &enabled, &b.RateLimitPerMin, &b.CreatedBy, &b.CreatedAt); err != nil {
			return nil, err
		}
		b.IsBuiltin = builtin != 0
		b.Enabled = enabled != 0
		list = append(list, b)
	}
	return list, rows.Err()
}

type GroupBotPatch struct {
	Name            *string
	Description     *string
	AvatarURL       *string
	WebhookURL      *string
	TriggerMode     *string
	PermissionsJSON *string
	CommandsJSON    *string
	EventsJSON      *string
	Enabled         *bool
	RateLimitPerMin *int
	NewTokenHash    *string
	NewSecret       *string
}

func (s *Store) UpdateGroupBot(id int64, name, webhookURL, triggerMode, permsJSON *string, enabled *bool, newTokenHash *string) (*GroupBot, error) {
	return s.UpdateGroupBotPatch(id, GroupBotPatch{
		Name:            name,
		WebhookURL:      webhookURL,
		TriggerMode:     triggerMode,
		PermissionsJSON: permsJSON,
		Enabled:         enabled,
		NewTokenHash:    newTokenHash,
	})
}

func (s *Store) UpdateGroupBotPatch(id int64, p GroupBotPatch) (*GroupBot, error) {
	cur, err := s.GetGroupBotByID(id)
	if err != nil {
		return nil, err
	}
	if p.Name != nil && strings.TrimSpace(*p.Name) != "" {
		cur.Name = strings.TrimSpace(*p.Name)
	}
	if p.Description != nil {
		cur.Description = strings.TrimSpace(*p.Description)
	}
	if p.AvatarURL != nil {
		cur.AvatarURL = strings.TrimSpace(*p.AvatarURL)
	}
	if p.WebhookURL != nil {
		cur.WebhookURL = strings.TrimSpace(*p.WebhookURL)
	}
	if p.TriggerMode != nil {
		switch *p.TriggerMode {
		case "mention_or_slash", "slash_only", "all":
			cur.TriggerMode = *p.TriggerMode
		}
	}
	if p.PermissionsJSON != nil {
		cur.PermissionsJSON = *p.PermissionsJSON
	}
	if p.CommandsJSON != nil {
		cur.CommandsJSON = *p.CommandsJSON
	}
	if p.EventsJSON != nil {
		cur.EventsJSON = *p.EventsJSON
	}
	if p.Enabled != nil {
		cur.Enabled = *p.Enabled
	}
	if p.RateLimitPerMin != nil {
		rl := *p.RateLimitPerMin
		if rl < 1 {
			rl = 1
		}
		if rl > 120 {
			rl = 120
		}
		cur.RateLimitPerMin = rl
	}
	if p.NewTokenHash != nil {
		cur.TokenHash = *p.NewTokenHash
	}
	if p.NewSecret != nil {
		cur.Secret = *p.NewSecret
	}
	enInt := 0
	if cur.Enabled {
		enInt = 1
	}
	_, err = s.db.Exec(
		`UPDATE group_bots
		 SET name=?, description=?, avatar_url=?, webhook_url=?, trigger_mode=?, permissions_json=?, commands_json=?, events_json=?, enabled=?, rate_limit_per_min=?, token_hash=?, secret=?
		 WHERE id=?`,
		cur.Name, cur.Description, cur.AvatarURL, cur.WebhookURL, cur.TriggerMode, cur.PermissionsJSON, cur.CommandsJSON, cur.EventsJSON, enInt, cur.RateLimitPerMin, cur.TokenHash, cur.Secret, id,
	)
	if err != nil {
		return nil, err
	}
	return cur, nil
}

func (s *Store) UpdateGroupBotRateLimit(id int64, rateLimit int) error {
	if rateLimit < 1 {
		rateLimit = 1
	}
	if rateLimit > 120 {
		rateLimit = 120
	}
	_, err := s.db.Exec(`UPDATE group_bots SET rate_limit_per_min=? WHERE id=?`, rateLimit, id)
	return err
}

func (s *Store) DeleteGroupBot(id int64) error {
	_, err := s.db.Exec(`DELETE FROM group_bots WHERE id=?`, id)
	return err
}

/* ---------------- Bot Persistent KV Storage ---------------- */

func (s *Store) GetBotKV(botID int64, key string) (*BotKVEntry, error) {
	var e BotKVEntry
	err := s.db.QueryRow(
		`SELECT key, value_json, updated_at FROM bot_kv WHERE bot_id=? AND key=?`,
		botID, key,
	).Scan(&e.Key, &e.ValueJSON, &e.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &e, err
}

func (s *Store) SetBotKV(botID int64, key, valueJSON string) (*BotKVEntry, error) {
	var exists int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM bot_kv WHERE bot_id=? AND key=?`, botID, key).Scan(&exists)
	if exists == 0 {
		var total int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM bot_kv WHERE bot_id=?`, botID).Scan(&total); err != nil {
			return nil, err
		}
		if total >= MaxBotKVEntries {
			return nil, ErrBotKVLimit
		}
	}
	now := nowSec()
	_, err := s.db.Exec(
		`INSERT INTO bot_kv (bot_id, key, value_json, updated_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(bot_id, key) DO UPDATE SET value_json=excluded.value_json, updated_at=excluded.updated_at`,
		botID, key, valueJSON, now,
	)
	if err != nil {
		return nil, err
	}
	return &BotKVEntry{Key: key, ValueJSON: valueJSON, UpdatedAt: now}, nil
}

func (s *Store) DeleteBotKV(botID int64, key string) error {
	_, err := s.db.Exec(`DELETE FROM bot_kv WHERE bot_id=? AND key=?`, botID, key)
	return err
}

func (s *Store) ListBotKV(botID int64, prefix string, limit int) ([]BotKVEntry, error) {
	if limit <= 0 || limit > MaxBotKVEntries {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if prefix != "" {
		like := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix) + "%"
		rows, err = s.db.Query(
			`SELECT key, value_json, updated_at FROM bot_kv WHERE bot_id=? AND key LIKE ? ESCAPE '\' ORDER BY key ASC LIMIT ?`,
			botID, like, limit,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT key, value_json, updated_at FROM bot_kv WHERE bot_id=? ORDER BY key ASC LIMIT ?`,
			botID, limit,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []BotKVEntry
	for rows.Next() {
		var e BotKVEntry
		if err := rows.Scan(&e.Key, &e.ValueJSON, &e.UpdatedAt); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, rows.Err()
}

/* ---------------- Bot Webhook Delivery Logs ---------------- */

func (s *Store) InsertBotDelivery(entry BotDeliveryLog) error {
	okInt := 0
	if entry.Success {
		okInt = 1
	}
	ts := entry.CreatedAt
	if ts <= 0 {
		ts = nowSec()
	}
	_, err := s.db.Exec(
		`INSERT INTO bot_deliveries (bot_id, delivery_id, event, target_url, status_code, latency_ms, attempts, success, error_msg, payload_json, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.BotID, entry.DeliveryID, entry.Event, entry.TargetURL, entry.StatusCode, entry.LatencyMs, entry.Attempts, okInt, entry.ErrorMsg, entry.PayloadJSON, ts,
	)
	if err != nil {
		return err
	}
	// Keep bounded recent history per bot
	_, _ = s.db.Exec(
		`DELETE FROM bot_deliveries WHERE bot_id=? AND id NOT IN (
		   SELECT id FROM bot_deliveries WHERE bot_id=? ORDER BY id DESC LIMIT ?
		 )`,
		entry.BotID, entry.BotID, MaxBotDeliveriesKept,
	)
	return nil
}

func (s *Store) ListBotDeliveries(botID int64, limit int) ([]BotDeliveryLog, error) {
	if limit <= 0 || limit > MaxBotDeliveriesKept {
		limit = 30
	}
	rows, err := s.db.Query(
		`SELECT id, bot_id, delivery_id, event, target_url, status_code, latency_ms, attempts, success, error_msg, COALESCE(payload_json, ''), created_at
		 FROM bot_deliveries WHERE bot_id=? ORDER BY id DESC LIMIT ?`,
		botID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []BotDeliveryLog
	for rows.Next() {
		var d BotDeliveryLog
		var okInt int
		if err := rows.Scan(&d.ID, &d.BotID, &d.DeliveryID, &d.Event, &d.TargetURL, &d.StatusCode, &d.LatencyMs, &d.Attempts, &okInt, &d.ErrorMsg, &d.PayloadJSON, &d.CreatedAt); err != nil {
			return nil, err
		}
		d.Success = okInt != 0
		list = append(list, d)
	}
	return list, rows.Err()
}

func (s *Store) GetBotDeliveryByID(botID, deliveryRowID int64) (*BotDeliveryLog, error) {
	var d BotDeliveryLog
	var okInt int
	err := s.db.QueryRow(
		`SELECT id, bot_id, delivery_id, event, target_url, status_code, latency_ms, attempts, success, error_msg, COALESCE(payload_json, ''), created_at
		 FROM bot_deliveries WHERE bot_id=? AND id=?`,
		botID, deliveryRowID,
	).Scan(&d.ID, &d.BotID, &d.DeliveryID, &d.Event, &d.TargetURL, &d.StatusCode, &d.LatencyMs, &d.Attempts, &okInt, &d.ErrorMsg, &d.PayloadJSON, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.Success = okInt != 0
	return &d, nil
}

func (s *Store) ListManagedGroupsForUser(userID int64) ([]ManagedGroupSummary, error) {
	rows, err := s.db.Query(
		`SELECT g.id, g.group_no, g.name, COALESCE(g.avatar_url, ''), gm.role,
		        (SELECT COUNT(*) FROM group_members gm2 WHERE gm2.group_id = g.id) AS member_count
		 FROM group_members gm
		 JOIN groups g ON g.id = gm.group_id
		 WHERE gm.user_id = ? AND gm.role IN ('owner', 'admin')
		 ORDER BY g.id ASC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]ManagedGroupSummary, 0)
	for rows.Next() {
		var item ManagedGroupSummary
		if err := rows.Scan(&item.ID, &item.GroupNo, &item.Name, &item.AvatarURL, &item.Role, &item.MemberCount); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func (s *Store) ListAllGroupsSummary() ([]ManagedGroupSummary, error) {
	rows, err := s.db.Query(
		`SELECT g.id, g.group_no, g.name, COALESCE(g.avatar_url, ''), 'server',
		        (SELECT COUNT(*) FROM group_members gm2 WHERE gm2.group_id = g.id) AS member_count
		 FROM groups g
		 ORDER BY g.id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]ManagedGroupSummary, 0)
	for rows.Next() {
		var item ManagedGroupSummary
		if err := rows.Scan(&item.ID, &item.GroupNo, &item.Name, &item.AvatarURL, &item.Role, &item.MemberCount); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

/* ---------------- Bot Console Key-Only Auth & Isolated Sessions ---------------- */

func (s *Store) SetUserBotConsoleKey(userID int64, keyHash string) error {
	now := nowSec()
	_, err := s.db.Exec(
		`INSERT INTO bot_console_keys (user_id, key_hash, created_at, last_used_at)
		 VALUES (?, ?, ?, 0)
		 ON CONFLICT(user_id) DO UPDATE SET key_hash = excluded.key_hash, created_at = excluded.created_at, last_used_at = 0`,
		userID, keyHash, now,
	)
	return err
}

func (s *Store) GetUserBotConsoleKeyMeta(userID int64) (*BotConsoleKeyMeta, error) {
	var m BotConsoleKeyMeta
	err := s.db.QueryRow(
		`SELECT created_at, last_used_at FROM bot_console_keys WHERE user_id = ?`,
		userID,
	).Scan(&m.CreatedAt, &m.LastUsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return &BotConsoleKeyMeta{HasKey: false}, nil
	}
	if err != nil {
		return nil, err
	}
	m.HasKey = true
	return &m, nil
}

func (s *Store) LookupUserByBotConsoleKeyHash(keyHash string) (*User, error) {
	var uid int64
	err := s.db.QueryRow(`SELECT user_id FROM bot_console_keys WHERE key_hash = ?`, keyHash).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u, err := s.GetUserByID(uid)
	if err != nil || u.IsBanned {
		return nil, ErrNotFound
	}
	_, _ = s.db.Exec(`UPDATE bot_console_keys SET last_used_at = ? WHERE user_id = ?`, nowSec(), uid)
	return u, nil
}

func (s *Store) CreateBotConsoleSession(sess BotConsoleSession) error {
	_, _ = s.db.Exec(`DELETE FROM bot_console_sessions WHERE expires_at <= ?`, nowSec())
	_, err := s.db.Exec(
		`INSERT INTO bot_console_sessions (id, token_hash, scope, user_id, bot_id, group_id, label, expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sess.ID, sess.TokenHash, sess.Scope, sess.UserID, sess.BotID, sess.GroupID, sess.Label, sess.ExpiresAt, sess.CreatedAt,
	)
	return err
}

func (s *Store) GetBotConsoleSessionByTokenHash(tokenHash string) (*BotConsoleSession, error) {
	var sess BotConsoleSession
	err := s.db.QueryRow(
		`SELECT id, token_hash, scope, user_id, bot_id, group_id, label, expires_at, created_at
		 FROM bot_console_sessions WHERE token_hash = ? AND expires_at > ?`,
		tokenHash, nowSec(),
	).Scan(&sess.ID, &sess.TokenHash, &sess.Scope, &sess.UserID, &sess.BotID, &sess.GroupID, &sess.Label, &sess.ExpiresAt, &sess.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s *Store) DeleteBotConsoleSessionByTokenHash(tokenHash string) error {
	_, err := s.db.Exec(`DELETE FROM bot_console_sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) RevokeBotConsoleSessionsForUser(userID int64) error {
	_, err := s.db.Exec(`DELETE FROM bot_console_sessions WHERE scope = 'admin' AND user_id = ?`, userID)
	return err
}

func (s *Store) RevokeBotConsoleSessionsForBot(botID int64) error {
	_, err := s.db.Exec(`DELETE FROM bot_console_sessions WHERE scope = 'bot' AND bot_id = ?`, botID)
	return err
}

func (s *Store) RevokeBotConsoleSessionsForGroup(groupID int64) error {
	_, err := s.db.Exec(`DELETE FROM bot_console_sessions WHERE scope = 'bot' AND group_id = ?`, groupID)
	return err
}
