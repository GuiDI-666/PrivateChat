package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
)

func (s *Store) GetServerSetting(key string) (string, bool) {
	var val string
	err := s.db.QueryRow(`SELECT value FROM server_settings WHERE key=?`, key).Scan(&val)
	if err != nil {
		return "", false
	}
	return val, true
}

func (s *Store) SetServerSetting(key, value string) error {
	_, err := s.db.Exec(
		`INSERT INTO server_settings (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		key, value, nowSec(),
	)
	return err
}

func (s *Store) GetAllServerSettings() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT key, value FROM server_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			out[k] = v
		}
	}
	return out, rows.Err()
}

// EnsureServerOwnerID returns the designated Server Owner (服主) user ID.
// Defaults to the first registered user / lowest-ID active superadmin.
func (s *Store) EnsureServerOwnerID() int64 {
	if raw, ok := s.GetServerSetting("owner_user_id"); ok {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			if u, err := s.GetUserByID(id); err == nil && !u.IsBanned {
				return id
			}
		}
	}
	var id int64
	err := s.db.QueryRow(
		`SELECT id FROM users WHERE role='superadmin' AND is_banned=0 ORDER BY id ASC LIMIT 1`,
	).Scan(&id)
	if err == nil && id > 0 {
		_ = s.SetServerSetting("owner_user_id", strconv.FormatInt(id, 10))
		return id
	}
	return 0
}

func (s *Store) SetServerOwnerID(userID int64) error {
	u, err := s.GetUserByID(userID)
	if err != nil {
		return err
	}
	if u.IsBanned {
		return errors.New("cannot transfer server owner to banned user")
	}
	if u.Role != "superadmin" {
		if _, err := s.db.Exec(`UPDATE users SET role='superadmin', updated_at=? WHERE id=?`, nowSec(), userID); err != nil {
			return err
		}
	}
	return s.SetServerSetting("owner_user_id", strconv.FormatInt(userID, 10))
}

func (s *Store) DeleteInvite(code string) error {
	res, err := s.db.Exec(`DELETE FROM invites WHERE UPPER(code) = UPPER(?)`, code)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// EnsureServerInstanceID returns a persistent globally-unique identifier for this SQLite database instance.
// Clients namespace their local IndexedDB message cache by (server_instance_id, user_id) so switching servers
// or recreating a database can never mix old local messages into newly created groups or DMs.
func (s *Store) EnsureServerInstanceID() string {
	if raw, ok := s.GetServerSetting("server_instance_id"); ok && strings.TrimSpace(raw) != "" {
		return strings.TrimSpace(raw)
	}
	buf := make([]byte, 12)
	_, _ = rand.Read(buf)
	id := "srv_" + hex.EncodeToString(buf)
	_ = s.SetServerSetting("server_instance_id", id)
	return id
}
