package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

type GroupModule struct {
	GroupID       int64    `json:"group_id"`
	ModuleKey     string   `json:"module_key"`
	Enabled       bool     `json:"enabled"`
	ConfigJSON    string   `json:"config_json"`
	PushedIDs     []string `json:"-"`
	PushedIDsJSON string   `json:"-"`
	AddedBy       int64    `json:"added_by"`
	CreatedAt     int64    `json:"created_at"`
	UpdatedAt     int64    `json:"updated_at"`
}

func decodeStringSlice(raw string) []string {
	var out []string
	if raw == "" {
		return []string{}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func scanGroupModule(row interface{ Scan(...any) error }) (*GroupModule, error) {
	var m GroupModule
	var enabled int
	if err := row.Scan(
		&m.GroupID,
		&m.ModuleKey,
		&enabled,
		&m.ConfigJSON,
		&m.PushedIDsJSON,
		&m.AddedBy,
		&m.CreatedAt,
		&m.UpdatedAt,
	); err != nil {
		return nil, err
	}
	m.Enabled = enabled != 0
	m.PushedIDs = decodeStringSlice(m.PushedIDsJSON)
	return &m, nil
}

func (s *Store) ListGroupModules(groupID int64) ([]GroupModule, error) {
	rows, err := s.db.Query(`
		SELECT group_id, module_key, enabled, config_json, pushed_ids_json, added_by, created_at, updated_at
		FROM group_modules
		WHERE group_id = ?
		ORDER BY created_at ASC
	`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []GroupModule
	for rows.Next() {
		m, err := scanGroupModule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	if out == nil {
		out = []GroupModule{}
	}
	return out, rows.Err()
}

func (s *Store) GetGroupModule(groupID int64, moduleKey string) (*GroupModule, error) {
	row := s.db.QueryRow(`
		SELECT group_id, module_key, enabled, config_json, pushed_ids_json, added_by, created_at, updated_at
		FROM group_modules
		WHERE group_id = ? AND module_key = ?
	`, groupID, moduleKey)
	m, err := scanGroupModule(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return m, err
}

func (s *Store) ListEnabledModulesByKey(moduleKey string) ([]GroupModule, error) {
	rows, err := s.db.Query(`
		SELECT group_id, module_key, enabled, config_json, pushed_ids_json, added_by, created_at, updated_at
		FROM group_modules
		WHERE module_key = ? AND enabled = 1
		ORDER BY group_id ASC
	`, moduleKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []GroupModule
	for rows.Next() {
		m, err := scanGroupModule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	if out == nil {
		out = []GroupModule{}
	}
	return out, rows.Err()
}

func (s *Store) UpsertGroupModule(groupID int64, moduleKey string, enabled bool, configJSON string, pushedIDs []string, addedBy int64) (*GroupModule, error) {
	now := nowSec()
	if configJSON == "" {
		configJSON = "{}"
	}
	if pushedIDs == nil {
		pushedIDs = []string{}
	}
	// 仅保留最近 200 条已推送 ID 避免无限膨胀
	if len(pushedIDs) > 200 {
		pushedIDs = pushedIDs[len(pushedIDs)-200:]
	}
	pushedBytes, _ := json.Marshal(pushedIDs)
	en := 0
	if enabled {
		en = 1
	}
	_, err := s.db.Exec(`
		INSERT INTO group_modules (group_id, module_key, enabled, config_json, pushed_ids_json, added_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(group_id, module_key) DO UPDATE SET
			enabled = excluded.enabled,
			config_json = excluded.config_json,
			updated_at = excluded.updated_at
	`, groupID, moduleKey, en, configJSON, string(pushedBytes), addedBy, now, now)
	if err != nil {
		return nil, err
	}
	return s.GetGroupModule(groupID, moduleKey)
}

func (s *Store) UpdateGroupModule(groupID int64, moduleKey string, enabled *bool, configJSON *string) (*GroupModule, error) {
	cur, err := s.GetGroupModule(groupID, moduleKey)
	if err != nil {
		return nil, err
	}
	nextEnabled := cur.Enabled
	if enabled != nil {
		nextEnabled = *enabled
	}
	nextCfg := cur.ConfigJSON
	if configJSON != nil && *configJSON != "" {
		nextCfg = *configJSON
	}
	en := 0
	if nextEnabled {
		en = 1
	}
	_, err = s.db.Exec(`
		UPDATE group_modules
		SET enabled = ?, config_json = ?, updated_at = ?
		WHERE group_id = ? AND module_key = ?
	`, en, nextCfg, nowSec(), groupID, moduleKey)
	if err != nil {
		return nil, err
	}
	return s.GetGroupModule(groupID, moduleKey)
}

func (s *Store) UpdateGroupModulePushedIDs(groupID int64, moduleKey string, pushedIDs []string) error {
	if pushedIDs == nil {
		pushedIDs = []string{}
	}
	if len(pushedIDs) > 200 {
		pushedIDs = pushedIDs[len(pushedIDs)-200:]
	}
	b, _ := json.Marshal(pushedIDs)
	_, err := s.db.Exec(`
		UPDATE group_modules
		SET pushed_ids_json = ?, updated_at = ?
		WHERE group_id = ? AND module_key = ?
	`, string(b), nowSec(), groupID, moduleKey)
	return err
}

func (s *Store) DeleteGroupModule(groupID int64, moduleKey string) error {
	res, err := s.db.Exec(`DELETE FROM group_modules WHERE group_id = ? AND module_key = ?`, groupID, moduleKey)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
