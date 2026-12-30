package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type User struct {
	ID                 int64  `json:"id"`
	Account            string `json:"account"`
	PasswordHash       string `json:"-"`
	RecoveryKeyHash    string `json:"-"`
	HasRecoveryKey     bool   `json:"has_recovery_key"`
	MustChangePassword bool   `json:"must_change_password"`
	PasswordChangedAt  int64  `json:"password_changed_at"`
	LastLoginAt        int64  `json:"last_login_at"`
	LastLoginIP        string `json:"last_login_ip"`
	Nickname           string `json:"nickname"`
	AvatarURL          string `json:"avatar_url"`
	Signature          string `json:"signature"`
	Role               string `json:"role"`
	IsServerOwner      bool   `json:"is_server_owner"`
	StatusPref         string `json:"status_pref"`
	SettingsJSON       string `json:"settings_json"`
	IsBanned           bool   `json:"is_banned"`
	CreatedAt          int64  `json:"created_at"`
	UpdatedAt          int64  `json:"updated_at"`
}

type AdminUserView struct {
	ID                 int64  `json:"id"`
	Account            string `json:"account"`
	Nickname           string `json:"nickname"`
	AvatarURL          string `json:"avatar_url"`
	Role               string `json:"role"`
	IsServerOwner      bool   `json:"is_server_owner"`
	IsBanned           bool   `json:"is_banned"`
	HasRecoveryKey     bool   `json:"has_recovery_key"`
	MustChangePassword bool   `json:"must_change_password"`
	LastLoginAt        int64  `json:"last_login_at"`
	LastLoginIP        string `json:"last_login_ip"`
	CreatedAt          int64  `json:"created_at"`
	SessionCount       int    `json:"session_count"`
	Online             bool   `json:"online"`
	Status             string `json:"status"`
}

type PublicUser struct {
	ID         int64  `json:"id"`
	Account    string `json:"account"`
	Nickname   string `json:"nickname"`
	AvatarURL  string `json:"avatar_url"`
	Signature  string `json:"signature"`
	Role       string `json:"role"`
	StatusPref string `json:"status_pref"`
	Online     bool   `json:"online"`
	Status     string `json:"status"` // online/busy/away/offline
}

type Session struct {
	ID         string `json:"id"`
	UserID     int64  `json:"user_id"`
	TokenHash  string `json:"-"`
	DeviceName string `json:"device_name"`
	ClientType string `json:"client_type"` // desktop | mobile
	ExpiresAt  int64  `json:"expires_at"`
	CreatedAt  int64  `json:"created_at"`
}

type FriendEntry struct {
	UserID     int64  `json:"user_id"`
	Account    string `json:"account"`
	Nickname   string `json:"nickname"`
	AvatarURL  string `json:"avatar_url"`
	Signature  string `json:"signature"`
	StatusPref string `json:"status_pref"`
	GroupName  string `json:"group_name"`
	Remark     string `json:"remark"`
	IsBlocked  bool   `json:"is_blocked"`
	CreatedAt  int64  `json:"created_at"`
	Online     bool   `json:"online"`
	Status     string `json:"status"`
}

type FriendRequest struct {
	ID         int64      `json:"id"`
	FromUserID int64      `json:"from_user_id"`
	ToUserID   int64      `json:"to_user_id"`
	Greeting   string     `json:"greeting"`
	Status     string     `json:"status"`
	CreatedAt  int64      `json:"created_at"`
	FromUser   PublicUser `json:"from_user"`
}

type Invite struct {
	Code      string `json:"code"`
	Note      string `json:"note"`
	CreatedBy int64  `json:"created_by"`
	MaxUses   int    `json:"max_uses"`
	UsedCount int    `json:"used_count"`
	ExpiresAt *int64 `json:"expires_at"`
	CreatedAt int64  `json:"created_at"`
}

var ErrNotFound = errors.New("not found")

func (s *Store) CountUsers() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(account, passwordHash, nickname, role string) (*User, error) {
	now := nowSec()
	res, err := s.db.Exec(
		`INSERT INTO users (account, password_hash, nickname, role, status_pref, settings_json, created_at, updated_at)
		 VALUES (?, ?, ?, ?, 'online', '{}', ?, ?)`,
		account, passwordHash, nickname, role, now, now,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.GetUserByID(id)
}

func (s *Store) GetUserByID(id int64) (*User, error) {
	var u User
	var banned, mustChange int
	err := s.db.QueryRow(
		`SELECT id, account, password_hash, recovery_key_hash, must_change_password, password_changed_at, last_login_at, last_login_ip,
		        nickname, avatar_url, signature, role, status_pref, settings_json, is_banned, created_at, updated_at
		 FROM users WHERE id = ?`, id,
	).Scan(&u.ID, &u.Account, &u.PasswordHash, &u.RecoveryKeyHash, &mustChange, &u.PasswordChangedAt, &u.LastLoginAt, &u.LastLoginIP,
		&u.Nickname, &u.AvatarURL, &u.Signature, &u.Role, &u.StatusPref, &u.SettingsJSON, &banned, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	u.IsBanned = banned != 0
	u.MustChangePassword = mustChange != 0
	u.HasRecoveryKey = u.RecoveryKeyHash != ""
	return &u, err
}

func (s *Store) GetUserByAccount(account string) (*User, error) {
	var u User
	var banned, mustChange int
	err := s.db.QueryRow(
		`SELECT id, account, password_hash, recovery_key_hash, must_change_password, password_changed_at, last_login_at, last_login_ip,
		        nickname, avatar_url, signature, role, status_pref, settings_json, is_banned, created_at, updated_at
		 FROM users WHERE LOWER(account) = LOWER(?)`, account,
	).Scan(&u.ID, &u.Account, &u.PasswordHash, &u.RecoveryKeyHash, &mustChange, &u.PasswordChangedAt, &u.LastLoginAt, &u.LastLoginIP,
		&u.Nickname, &u.AvatarURL, &u.Signature, &u.Role, &u.StatusPref, &u.SettingsJSON, &banned, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	u.IsBanned = banned != 0
	u.MustChangePassword = mustChange != 0
	u.HasRecoveryKey = u.RecoveryKeyHash != ""
	return &u, err
}

func (s *Store) UpdateUserPassword(userID int64, passwordHash string, mustChange bool) error {
	mc := 0
	if mustChange {
		mc = 1
	}
	now := nowSec()
	_, err := s.db.Exec(
		`UPDATE users SET password_hash=?, must_change_password=?, password_changed_at=?, updated_at=? WHERE id=?`,
		passwordHash, mc, now, now, userID,
	)
	return err
}

func (s *Store) UpdateUserRecoveryKeyHash(userID int64, recoveryKeyHash string) error {
	_, err := s.db.Exec(
		`UPDATE users SET recovery_key_hash=?, updated_at=? WHERE id=?`,
		recoveryKeyHash, nowSec(), userID,
	)
	return err
}

func (s *Store) UpdateUserLoginInfo(userID int64, ip string) {
	_, _ = s.db.Exec(
		`UPDATE users SET last_login_at=?, last_login_ip=? WHERE id=?`,
		nowSec(), ip, userID,
	)
}

func (s *Store) DeleteAllUserSessions(userID int64) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM sessions WHERE user_id=?`, userID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) CountSuperAdmins() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE role='superadmin' AND is_banned=0`).Scan(&n)
	return n, err
}

func (s *Store) CountGroupsOwnedBy(userID int64) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM groups WHERE owner_id=?`, userID).Scan(&n)
	return n, err
}

func (s *Store) ListAdminUsers() ([]AdminUserView, error) {
	now := nowSec()
	rows, err := s.db.Query(
		`SELECT u.id, u.account, u.nickname, u.avatar_url, u.role, u.is_banned,
		        (u.recovery_key_hash != ''), u.must_change_password, u.last_login_at, u.last_login_ip, u.created_at,
		        (SELECT COUNT(*) FROM sessions s WHERE s.user_id = u.id AND s.expires_at > ?)
		 FROM users u ORDER BY u.id ASC`, now,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AdminUserView, 0)
	for rows.Next() {
		var item AdminUserView
		var banned, hasRec, mustChange int
		if err := rows.Scan(&item.ID, &item.Account, &item.Nickname, &item.AvatarURL, &item.Role, &banned,
			&hasRec, &mustChange, &item.LastLoginAt, &item.LastLoginIP, &item.CreatedAt, &item.SessionCount); err != nil {
			return nil, err
		}
		item.IsBanned = banned != 0
		item.HasRecoveryKey = hasRec != 0
		item.MustChangePassword = mustChange != 0
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) UpdateUserByAdmin(userID int64, nickname, role *string, isBanned *bool) (*User, error) {
	cur, err := s.GetUserByID(userID)
	if err != nil {
		return nil, err
	}
	if nickname != nil && strings.TrimSpace(*nickname) != "" {
		cur.Nickname = strings.TrimSpace(*nickname)
	}
	if role != nil && (*role == "user" || *role == "superadmin") {
		cur.Role = *role
	}
	if isBanned != nil {
		cur.IsBanned = *isBanned
	}
	bInt := 0
	if cur.IsBanned {
		bInt = 1
	}
	_, err = s.db.Exec(
		`UPDATE users SET nickname=?, role=?, is_banned=?, updated_at=? WHERE id=?`,
		cur.Nickname, cur.Role, bInt, nowSec(), userID,
	)
	if err != nil {
		return nil, err
	}
	return s.GetUserByID(userID)
}

func (s *Store) DeleteUser(userID int64) error {
	// Clean up user avatar files & DM media rows + physical files to avoid orphaned disk/DB records
	if rows, err := s.db.Query(`SELECT id, storage_name FROM files WHERE (scope='avatar' AND uploader_id=?) OR (target_type='dm' AND (uploader_id=? OR target_id=?))`, userID, userID, userID); err == nil {
		type uf struct{ id, storage string }
		var list []uf
		for rows.Next() {
			var f uf
			if rows.Scan(&f.id, &f.storage) == nil {
				list = append(list, f)
			}
		}
		_ = rows.Close()
		for _, f := range list {
			_, _ = s.db.Exec(`DELETE FROM files WHERE id=?`, f.id)
			if f.storage != "" {
				_ = os.Remove(filepath.Join(s.filesDir, filepath.Base(f.storage)))
			}
		}
	}
	_, _ = s.db.Exec(`DELETE FROM messages WHERE target_type='dm' AND (sender_id=? OR target_id=?)`, userID, userID)
	_, _ = s.db.Exec(`DELETE FROM read_cursors WHERE user_id=? OR (target_type='dm' AND target_id=?)`, userID, userID)
	_, _ = s.db.Exec(`DELETE FROM user_conversations WHERE user_id=? OR (target_type='dm' AND target_id=?)`, userID, userID)
	_, err := s.db.Exec(`DELETE FROM users WHERE id=?`, userID)
	return err
}

func (s *Store) UpdateUserProfile(id int64, nickname, avatarURL, signature, statusPref, settingsJSON *string) (*User, error) {
	cur, err := s.GetUserByID(id)
	if err != nil {
		return nil, err
	}
	if nickname != nil && strings.TrimSpace(*nickname) != "" {
		cur.Nickname = strings.TrimSpace(*nickname)
	}
	if avatarURL != nil {
		cur.AvatarURL = *avatarURL
	}
	if signature != nil {
		cur.Signature = *signature
	}
	if statusPref != nil {
		switch *statusPref {
		case "online", "busy", "away", "invisible":
			cur.StatusPref = *statusPref
		}
	}
	if settingsJSON != nil && strings.TrimSpace(*settingsJSON) != "" {
		cur.SettingsJSON = *settingsJSON
	}
	cur.UpdatedAt = nowSec()
	_, err = s.db.Exec(
		`UPDATE users SET nickname=?, avatar_url=?, signature=?, status_pref=?, settings_json=?, updated_at=? WHERE id=?`,
		cur.Nickname, cur.AvatarURL, cur.Signature, cur.StatusPref, cur.SettingsJSON, cur.UpdatedAt, id,
	)
	if err != nil {
		return nil, err
	}
	return cur, nil
}

func (s *Store) SearchUsers(query string, excludeID int64, limit int) ([]PublicUser, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	trimmed := strings.TrimSpace(query)
	like := escapeLikePattern(trimmed)
	rows, err := s.db.Query(
		`SELECT id, account, nickname, avatar_url, signature, role, status_pref
		 FROM users WHERE id != ? AND is_banned = 0 AND (nickname LIKE ? ESCAPE '\' OR (? != '' AND LOWER(account) = LOWER(?))) ORDER BY id ASC LIMIT ?`,
		excludeID, like, trimmed, trimmed, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []PublicUser
	for rows.Next() {
		var u PublicUser
		if err := rows.Scan(&u.ID, &u.Account, &u.Nickname, &u.AvatarURL, &u.Signature, &u.Role, &u.StatusPref); err != nil {
			return nil, err
		}
		list = append(list, u)
	}
	return list, rows.Err()
}

func (s *Store) ListAllUsers() ([]PublicUser, error) {
	rows, err := s.db.Query(
		`SELECT id, account, nickname, avatar_url, signature, role, status_pref FROM users ORDER BY id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []PublicUser
	for rows.Next() {
		var u PublicUser
		if err := rows.Scan(&u.ID, &u.Account, &u.Nickname, &u.AvatarURL, &u.Signature, &u.Role, &u.StatusPref); err != nil {
			return nil, err
		}
		list = append(list, u)
	}
	return list, rows.Err()
}

func NormalizeClientType(ct string) string {
	switch strings.ToLower(strings.TrimSpace(ct)) {
	case "mobile", "android", "ios":
		return "mobile"
	default:
		return "desktop"
	}
}

func (s *Store) CreateSession(id string, userID int64, tokenHash, deviceName string, ttlSecs int64) error {
	return s.CreateSessionWithType(id, userID, tokenHash, deviceName, "desktop", ttlSecs)
}

func (s *Store) CreateSessionWithType(id string, userID int64, tokenHash, deviceName, clientType string, ttlSecs int64) error {
	now := nowSec()
	ct := NormalizeClientType(clientType)
	_, err := s.db.Exec(
		`INSERT INTO sessions (id, user_id, token_hash, device_name, client_type, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, userID, tokenHash, deviceName, ct, now+ttlSecs, now,
	)
	return err
}

// ReplaceUserSession atomically revokes all prior desktop sessions for userID and creates a single new session.
func (s *Store) ReplaceUserSession(id string, userID int64, tokenHash, deviceName string, ttlSecs int64) (int64, error) {
	return s.ReplaceUserSessionByClientType(id, userID, tokenHash, deviceName, "desktop", ttlSecs)
}

// ReplaceUserSessionByClientType atomically revokes prior sessions of the SAME client_type (desktop or mobile)
// so desktop and mobile can stay logged in simultaneously while preventing duplicate logins on the same platform.
func (s *Store) ReplaceUserSessionByClientType(id string, userID int64, tokenHash, deviceName, clientType string, ttlSecs int64) (int64, error) {
	now := nowSec()
	ct := NormalizeClientType(clientType)
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`DELETE FROM sessions WHERE user_id = ? AND COALESCE(NULLIF(client_type, ''), 'desktop') = ?`, userID, ct)
	if err != nil {
		return 0, err
	}
	removed, _ := res.RowsAffected()
	if _, err := tx.Exec(
		`INSERT INTO sessions (id, user_id, token_hash, device_name, client_type, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, userID, tokenHash, deviceName, ct, now+ttlSecs, now,
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return removed, nil
}

func (s *Store) GetUserByTokenHash(tokenHash string) (*User, *Session, error) {
	now := nowSec()
	var sess Session
	err := s.db.QueryRow(
		`SELECT id, user_id, token_hash, device_name, COALESCE(NULLIF(client_type, ''), 'desktop'), expires_at, created_at FROM sessions WHERE token_hash = ? AND expires_at > ?`,
		tokenHash, now,
	).Scan(&sess.ID, &sess.UserID, &sess.TokenHash, &sess.DeviceName, &sess.ClientType, &sess.ExpiresAt, &sess.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	u, err := s.GetUserByID(sess.UserID)
	if err != nil {
		return nil, nil, err
	}
	return u, &sess, nil
}

func (s *Store) DeleteSessionByTokenHash(tokenHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) ListUserSessions(userID int64) ([]Session, error) {
	now := nowSec()
	rows, err := s.db.Query(
		`SELECT id, user_id, token_hash, device_name, COALESCE(NULLIF(client_type, ''), 'desktop'), expires_at, created_at
		 FROM sessions WHERE user_id = ? AND expires_at > ? ORDER BY created_at DESC`, userID, now,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Session
	for rows.Next() {
		var sess Session
		if err := rows.Scan(&sess.ID, &sess.UserID, &sess.TokenHash, &sess.DeviceName, &sess.ClientType, &sess.ExpiresAt, &sess.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, sess)
	}
	return list, rows.Err()
}

func (s *Store) GetSessionTokenHashByID(sessionID string, userID int64) (string, error) {
	var th string
	err := s.db.QueryRow(`SELECT token_hash FROM sessions WHERE id = ? AND user_id = ?`, sessionID, userID).Scan(&th)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return th, err
}

func (s *Store) DeleteSessionByID(sessionID string, userID int64) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE id = ? AND user_id = ?`, sessionID, userID)
	return err
}

func (s *Store) DeleteOtherSessions(userID int64, keepTokenHash string) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM sessions WHERE user_id = ? AND token_hash != ?`, userID, keepTokenHash)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) ListFriendGroups(userID int64) ([]string, error) {
	rows, err := s.db.Query(`SELECT DISTINCT group_name FROM friendships WHERE user_id = ? ORDER BY group_name ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err == nil && strings.TrimSpace(g) != "" {
			out = append(out, g)
		}
	}
	return out, rows.Err()
}

func (s *Store) RenameFriendGroup(userID int64, oldName, newName string) error {
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" || newName == "" {
		return errors.New("empty group name")
	}
	_, err := s.db.Exec(`UPDATE friendships SET group_name = ? WHERE user_id = ? AND group_name = ?`, newName, userID, oldName)
	return err
}

func (s *Store) CreateInvite(code string, createdBy int64, maxUses int, expiresAt *int64, note string) (*Invite, error) {
	if maxUses <= 0 {
		maxUses = 1
	}
	if maxUses > 999 {
		maxUses = 999
	}
	now := nowSec()
	_, err := s.db.Exec(
		`INSERT INTO invites (code, note, created_by, max_uses, used_count, expires_at, created_at) VALUES (?, ?, ?, ?, 0, ?, ?)`,
		code, note, createdBy, maxUses, expiresAt, now,
	)
	if err != nil {
		return nil, err
	}
	return &Invite{Code: code, Note: note, CreatedBy: createdBy, MaxUses: maxUses, UsedCount: 0, ExpiresAt: expiresAt, CreatedAt: now}, nil
}

func (s *Store) IsInviteValid(code string) (bool, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return false, nil
	}
	now := nowSec()
	var exists int
	err := s.db.QueryRow(
		`SELECT 1 FROM invites
		 WHERE UPPER(code) = UPPER(?) AND used_count < max_uses AND (expires_at IS NULL OR expires_at > ?) LIMIT 1`,
		trimmed, now,
	).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return exists == 1, nil
}

func (s *Store) ConsumeInvite(code string) (bool, error) {
	now := nowSec()
	res, err := s.db.Exec(
		`UPDATE invites SET used_count = used_count + 1
		 WHERE UPPER(code) = UPPER(?) AND used_count < max_uses AND (expires_at IS NULL OR expires_at > ?)`,
		strings.TrimSpace(code), now,
	)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *Store) ListInvites() ([]Invite, error) {
	rows, err := s.db.Query(`SELECT code, note, created_by, max_uses, used_count, expires_at, created_at FROM invites ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Invite
	for rows.Next() {
		var inv Invite
		var exp sql.NullInt64
		if err := rows.Scan(&inv.Code, &inv.Note, &inv.CreatedBy, &inv.MaxUses, &inv.UsedCount, &exp, &inv.CreatedAt); err != nil {
			return nil, err
		}
		if exp.Valid {
			v := exp.Int64
			inv.ExpiresAt = &v
		}
		list = append(list, inv)
	}
	return list, rows.Err()
}

// Friendships & requests
func (s *Store) AreFriends(u1, u2 int64) (bool, bool, error) {
	var blocked1, blocked2 int
	err1 := s.db.QueryRow(`SELECT is_blocked FROM friendships WHERE user_id=? AND friend_id=?`, u1, u2).Scan(&blocked1)
	if errors.Is(err1, sql.ErrNoRows) {
		return false, false, nil
	}
	if err1 != nil {
		return false, false, err1
	}
	err2 := s.db.QueryRow(`SELECT is_blocked FROM friendships WHERE user_id=? AND friend_id=?`, u2, u1).Scan(&blocked2)
	if errors.Is(err2, sql.ErrNoRows) {
		return false, false, nil
	}
	if err2 != nil {
		return false, false, err2
	}
	return true, blocked1 != 0 || blocked2 != 0, nil
}

func (s *Store) AddMutualFriends(u1, u2 int64) error {
	now := nowSec()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(`INSERT OR IGNORE INTO friendships (user_id, friend_id, created_at) VALUES (?, ?, ?)`, u1, u2, now)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT OR IGNORE INTO friendships (user_id, friend_id, created_at) VALUES (?, ?, ?)`, u2, u1, now)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RemoveMutualFriends(u1, u2 int64) error {
	_, err := s.db.Exec(`DELETE FROM friendships WHERE (user_id=? AND friend_id=?) OR (user_id=? AND friend_id=?)`, u1, u2, u2, u1)
	return err
}

func (s *Store) UpdateFriendship(userID, friendID int64, remark, groupName *string, isBlocked *bool) error {
	var curRemark, curGroup string
	var curBlocked int
	err := s.db.QueryRow(`SELECT remark, group_name, is_blocked FROM friendships WHERE user_id=? AND friend_id=?`, userID, friendID).
		Scan(&curRemark, &curGroup, &curBlocked)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if remark != nil {
		curRemark = *remark
	}
	if groupName != nil && strings.TrimSpace(*groupName) != "" {
		curGroup = strings.TrimSpace(*groupName)
	}
	if isBlocked != nil {
		if *isBlocked {
			curBlocked = 1
		} else {
			curBlocked = 0
		}
	}
	_, err = s.db.Exec(`UPDATE friendships SET remark=?, group_name=?, is_blocked=? WHERE user_id=? AND friend_id=?`,
		curRemark, curGroup, curBlocked, userID, friendID)
	return err
}

func (s *Store) ListFriends(userID int64) ([]FriendEntry, error) {
	rows, err := s.db.Query(
		`SELECT f.friend_id, u.account, u.nickname, u.avatar_url, u.signature, u.status_pref,
		        f.group_name, f.remark, f.is_blocked, f.created_at
		 FROM friendships f
		 JOIN users u ON u.id = f.friend_id
		 WHERE f.user_id = ?
		 ORDER BY f.group_name ASC, u.nickname ASC`, userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []FriendEntry
	for rows.Next() {
		var e FriendEntry
		var blk int
		if err := rows.Scan(&e.UserID, &e.Account, &e.Nickname, &e.AvatarURL, &e.Signature, &e.StatusPref,
			&e.GroupName, &e.Remark, &blk, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.IsBlocked = blk != 0
		list = append(list, e)
	}
	return list, rows.Err()
}

func (s *Store) CreateFriendRequest(fromID, toID int64, greeting string) (*FriendRequest, error) {
	if fromID == toID {
		return nil, errors.New("cannot add yourself")
	}
	// If there is already a pending request, update greeting and return it
	var existingID int64
	err := s.db.QueryRow(`SELECT id FROM friend_requests WHERE from_user_id=? AND to_user_id=? AND status='pending'`, fromID, toID).Scan(&existingID)
	if err == nil {
		_, _ = s.db.Exec(`UPDATE friend_requests SET greeting=? WHERE id=?`, greeting, existingID)
		return s.GetFriendRequest(existingID)
	}
	now := nowSec()
	res, err := s.db.Exec(
		`INSERT INTO friend_requests (from_user_id, to_user_id, greeting, status, created_at) VALUES (?, ?, ?, 'pending', ?)`,
		fromID, toID, greeting, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetFriendRequest(id)
}

func (s *Store) GetFriendRequest(id int64) (*FriendRequest, error) {
	var r FriendRequest
	err := s.db.QueryRow(
		`SELECT r.id, r.from_user_id, r.to_user_id, r.greeting, r.status, r.created_at,
		        u.id, u.account, u.nickname, u.avatar_url, u.signature, u.role, u.status_pref
		 FROM friend_requests r JOIN users u ON u.id = r.from_user_id WHERE r.id = ?`, id,
	).Scan(&r.ID, &r.FromUserID, &r.ToUserID, &r.Greeting, &r.Status, &r.CreatedAt,
		&r.FromUser.ID, &r.FromUser.Account, &r.FromUser.Nickname, &r.FromUser.AvatarURL, &r.FromUser.Signature, &r.FromUser.Role, &r.FromUser.StatusPref)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &r, err
}

func (s *Store) ListPendingFriendRequests(toUserID int64) ([]FriendRequest, error) {
	rows, err := s.db.Query(
		`SELECT r.id, r.from_user_id, r.to_user_id, r.greeting, r.status, r.created_at,
		        u.id, u.account, u.nickname, u.avatar_url, u.signature, u.role, u.status_pref
		 FROM friend_requests r JOIN users u ON u.id = r.from_user_id
		 WHERE r.to_user_id = ? AND r.status = 'pending' ORDER BY r.created_at DESC`, toUserID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []FriendRequest
	for rows.Next() {
		var r FriendRequest
		if err := rows.Scan(&r.ID, &r.FromUserID, &r.ToUserID, &r.Greeting, &r.Status, &r.CreatedAt,
			&r.FromUser.ID, &r.FromUser.Account, &r.FromUser.Nickname, &r.FromUser.AvatarURL, &r.FromUser.Signature, &r.FromUser.Role, &r.FromUser.StatusPref); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

func (s *Store) HandleFriendRequest(id, toUserID int64, accept bool) (*FriendRequest, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var fromUID, reqToUID int64
	var curStatus string
	err = tx.QueryRow(`SELECT from_user_id, to_user_id, status FROM friend_requests WHERE id=?`, id).Scan(&fromUID, &reqToUID, &curStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if reqToUID != toUserID {
		return nil, errors.New("forbidden")
	}
	if curStatus != "pending" {
		_ = tx.Rollback()
		return s.GetFriendRequest(id)
	}
	status := "rejected"
	if accept {
		status = "accepted"
	}
	res, err := tx.Exec(`UPDATE friend_requests SET status=? WHERE id=? AND status='pending'`, status, id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		_ = tx.Rollback()
		return s.GetFriendRequest(id)
	}
	if accept {
		now := nowSec()
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO friendships (user_id, friend_id, created_at) VALUES (?, ?, ?)`,
			fromUID, reqToUID, now,
		); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO friendships (user_id, friend_id, created_at) VALUES (?, ?, ?)`,
			reqToUID, fromUID, now,
		); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetFriendRequest(id)
}

// ListRelatedUserIDs returns distinct user IDs that share a friendship or group with userID
// (used to scope presence updates instead of leaking online status to unrelated users).
func (s *Store) ListRelatedUserIDs(userID int64) ([]int64, error) {
	rows, err := s.db.Query(
		`SELECT DISTINCT uid FROM (
			SELECT friend_id AS uid FROM friendships WHERE user_id = ? AND is_blocked = 0
			UNION
			SELECT user_id AS uid FROM friendships WHERE friend_id = ? AND is_blocked = 0
			UNION
			SELECT gm2.user_id AS uid
			FROM group_members gm1
			JOIN group_members gm2 ON gm1.group_id = gm2.group_id
			WHERE gm1.user_id = ?
		) WHERE uid != ?`,
		userID, userID, userID, userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}
