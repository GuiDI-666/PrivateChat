package store

import (
	"database/sql"
	"errors"
	"strings"
)

var (
	ErrInsufficientPoints = errors.New("insufficient points")
	ErrPointsOutOfRange   = errors.New("points delta or balance out of range")
)

const (
	MaxPointsDelta   = 1_000_000
	MaxPointsBalance = 100_000_000
	MinPointsBalance = -100_000_000
)

type MemberPointsItem struct {
	GroupID          int64  `json:"group_id"`
	UserID           int64  `json:"user_id"`
	Nickname         string `json:"nickname"`
	AvatarURL        string `json:"avatar_url"`
	CardName         string `json:"card_name,omitempty"`
	Role             string `json:"role,omitempty"`
	Points           int    `json:"points"`
	Rank             int    `json:"rank"`
	TotalCheckinDays int    `json:"total_checkin_days"`
	CheckinStreak    int    `json:"checkin_streak"`
	LastCheckinDate  string `json:"last_checkin_date,omitempty"`
	UpdatedAt        int64  `json:"updated_at"`
}

type PointLogEntry struct {
	ID             int64  `json:"id"`
	GroupID        int64  `json:"group_id"`
	UserID         int64  `json:"user_id"`
	Nickname       string `json:"nickname"`
	Delta          int    `json:"delta"`
	BalanceAfter   int    `json:"balance_after"`
	Reason         string `json:"reason"`
	Source         string `json:"source"`
	OperatorType   string `json:"operator_type"`
	OperatorID     int64  `json:"operator_id"`
	OperatorName   string `json:"operator_name"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
	CreatedAt      int64  `json:"created_at"`
}

func (s *Store) GetGroupMemberPoints(groupID, userID int64) (*MemberPointsItem, error) {
	var item MemberPointsItem
	err := s.db.QueryRow(
		`SELECT gm.group_id, gm.user_id, COALESCE(u.nickname, '成员'), COALESCE(u.avatar_url, ''),
		        COALESCE(gm.card_name, ''), gm.role,
		        COALESCE(p.points, 0), COALESCE(p.updated_at, 0),
		        COALESCE(lc.total_days, 0), COALESCE(lc.streak, 0), COALESCE(lc.checkin_date, '')
		 FROM group_members gm
		 LEFT JOIN users u ON u.id = gm.user_id
		 LEFT JOIN group_member_points p ON p.group_id = gm.group_id AND p.user_id = gm.user_id
		 LEFT JOIN (
		   SELECT c.group_id, c.user_id, c.total_days, c.streak, c.checkin_date
		   FROM group_checkins c
		   JOIN (
		     SELECT group_id, user_id, MAX(checkin_date) AS max_date
		     FROM group_checkins WHERE group_id = ? AND user_id = ? GROUP BY group_id, user_id
		   ) mx ON mx.group_id = c.group_id AND mx.user_id = c.user_id AND mx.max_date = c.checkin_date
		 ) lc ON lc.group_id = gm.group_id AND lc.user_id = gm.user_id
		 WHERE gm.group_id = ? AND gm.user_id = ?`,
		groupID, userID, groupID, userID,
	).Scan(
		&item.GroupID, &item.UserID, &item.Nickname, &item.AvatarURL,
		&item.CardName, &item.Role,
		&item.Points, &item.UpdatedAt,
		&item.TotalCheckinDays, &item.CheckinStreak, &item.LastCheckinDate,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var higher int
	_ = s.db.QueryRow(
		`SELECT COUNT(*) FROM group_members gm
		 LEFT JOIN group_member_points p ON p.group_id = gm.group_id AND p.user_id = gm.user_id
		 WHERE gm.group_id = ? AND (COALESCE(p.points, 0) > ? OR (COALESCE(p.points, 0) = ? AND gm.user_id < ?))`,
		groupID, item.Points, item.Points, userID,
	).Scan(&higher)
	item.Rank = higher + 1
	return &item, nil
}

func (s *Store) ListGroupPointsLeaderboard(groupID int64, limit, offset int) ([]MemberPointsItem, int, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	var total int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM group_members WHERE group_id = ?`, groupID).Scan(&total)

	rows, err := s.db.Query(
		`SELECT gm.group_id, gm.user_id, COALESCE(u.nickname, '成员'), COALESCE(u.avatar_url, ''),
		        COALESCE(gm.card_name, ''), gm.role,
		        COALESCE(p.points, 0) AS pts, COALESCE(p.updated_at, 0),
		        COALESCE(lc.total_days, 0), COALESCE(lc.streak, 0), COALESCE(lc.checkin_date, '')
		 FROM group_members gm
		 LEFT JOIN users u ON u.id = gm.user_id
		 LEFT JOIN group_member_points p ON p.group_id = gm.group_id AND p.user_id = gm.user_id
		 LEFT JOIN (
		   SELECT c.group_id, c.user_id, c.total_days, c.streak, c.checkin_date
		   FROM group_checkins c
		   JOIN (
		     SELECT group_id, user_id, MAX(checkin_date) AS max_date
		     FROM group_checkins WHERE group_id = ? GROUP BY group_id, user_id
		   ) mx ON mx.group_id = c.group_id AND mx.user_id = c.user_id AND mx.max_date = c.checkin_date
		 ) lc ON lc.group_id = gm.group_id AND lc.user_id = gm.user_id
		 WHERE gm.group_id = ?
		 ORDER BY pts DESC, COALESCE(lc.streak, 0) DESC, gm.user_id ASC
		 LIMIT ? OFFSET ?`,
		groupID, groupID, limit, offset,
	)
	if err != nil {
		return nil, total, err
	}
	defer rows.Close()

	list := make([]MemberPointsItem, 0, limit)
	idx := offset
	for rows.Next() {
		idx++
		var item MemberPointsItem
		if err := rows.Scan(
			&item.GroupID, &item.UserID, &item.Nickname, &item.AvatarURL,
			&item.CardName, &item.Role,
			&item.Points, &item.UpdatedAt,
			&item.TotalCheckinDays, &item.CheckinStreak, &item.LastCheckinDate,
		); err != nil {
			return nil, total, err
		}
		item.Rank = idx
		list = append(list, item)
	}
	return list, total, rows.Err()
}

func (s *Store) GetGroupPointsSummary(groupID int64) (totalPoints int64, activeMembers int, err error) {
	err = s.db.QueryRow(
		`SELECT COALESCE(SUM(p.points), 0), COUNT(*)
		 FROM group_member_points p
		 JOIN group_members gm ON gm.group_id = p.group_id AND gm.user_id = p.user_id
		 WHERE p.group_id = ?`,
		groupID,
	).Scan(&totalPoints, &activeMembers)
	return totalPoints, activeMembers, err
}

// AdjustGroupMemberPoints atomically adjusts a group member's points balance and appends an audit log entry.
// When idempotencyKey is non-empty and was already processed by the same operator in the group,
// it returns the existing log entry with deduplicated=true without re-applying the delta.
func (s *Store) AdjustGroupMemberPoints(
	groupID, userID int64,
	delta int,
	reason, source, opType string,
	opID int64,
	opName, idempotencyKey string,
	allowNegative bool,
) (*PointLogEntry, bool, error) {
	if delta == 0 || delta > MaxPointsDelta || delta < -MaxPointsDelta {
		return nil, false, ErrPointsOutOfRange
	}
	reason = strings.TrimSpace(reason)
	if source == "" {
		source = "bot"
	}
	if opType == "" {
		opType = "bot"
	}
	idempotencyKey = strings.TrimSpace(idempotencyKey)

	tx, err := s.db.Begin()
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()

	if idempotencyKey != "" {
		var existing PointLogEntry
		err := tx.QueryRow(
			`SELECT l.id, l.group_id, l.user_id, COALESCE(u.nickname, '成员'),
			        l.delta, l.balance_after, l.reason, l.source,
			        l.operator_type, l.operator_id, l.operator_name, l.idempotency_key, l.created_at
			 FROM group_point_logs l LEFT JOIN users u ON u.id = l.user_id
			 WHERE l.group_id = ? AND l.operator_type = ? AND l.operator_id = ? AND l.idempotency_key = ?`,
			groupID, opType, opID, idempotencyKey,
		).Scan(
			&existing.ID, &existing.GroupID, &existing.UserID, &existing.Nickname,
			&existing.Delta, &existing.BalanceAfter, &existing.Reason, &existing.Source,
			&existing.OperatorType, &existing.OperatorID, &existing.OperatorName, &existing.IdempotencyKey, &existing.CreatedAt,
		)
		if err == nil {
			return &existing, true, nil
		}
	}

	var memberExists int
	if err := tx.QueryRow(`SELECT 1 FROM group_members WHERE group_id = ? AND user_id = ?`, groupID, userID).Scan(&memberExists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, ErrNotFound
		}
		return nil, false, err
	}

	var cur int
	if err := tx.QueryRow(`SELECT points FROM group_member_points WHERE group_id = ? AND user_id = ?`, groupID, userID).Scan(&cur); errors.Is(err, sql.ErrNoRows) {
		_ = tx.QueryRow(
			`SELECT points FROM group_checkins WHERE group_id = ? AND user_id = ? ORDER BY checkin_date DESC LIMIT 1`,
			groupID, userID,
		).Scan(&cur)
	} else if err != nil {
		return nil, false, err
	}

	next := cur + delta
	if next < 0 && !allowNegative {
		return nil, false, ErrInsufficientPoints
	}
	if next > MaxPointsBalance || next < MinPointsBalance {
		return nil, false, ErrPointsOutOfRange
	}

	now := nowSec()
	if _, err := tx.Exec(
		`INSERT INTO group_member_points (group_id, user_id, points, updated_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(group_id, user_id) DO UPDATE SET points = excluded.points, updated_at = excluded.updated_at`,
		groupID, userID, next, now,
	); err != nil {
		return nil, false, err
	}

	res, err := tx.Exec(
		`INSERT INTO group_point_logs (group_id, user_id, delta, balance_after, reason, source, operator_type, operator_id, operator_name, idempotency_key, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		groupID, userID, delta, next, reason, source, opType, opID, opName, idempotencyKey, now,
	)
	if err != nil {
		return nil, false, err
	}
	logID, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}

	var nick string
	_ = s.db.QueryRow(`SELECT nickname FROM users WHERE id = ?`, userID).Scan(&nick)
	if nick == "" {
		nick = "成员"
	}
	return &PointLogEntry{
		ID:             logID,
		GroupID:        groupID,
		UserID:         userID,
		Nickname:       nick,
		Delta:          delta,
		BalanceAfter:   next,
		Reason:         reason,
		Source:         source,
		OperatorType:   opType,
		OperatorID:     opID,
		OperatorName:   opName,
		IdempotencyKey: idempotencyKey,
		CreatedAt:      now,
	}, false, nil
}

// SetGroupMemberPoints atomically sets a member's group points to targetPoints and logs the delta.
func (s *Store) SetGroupMemberPoints(
	groupID, userID int64,
	targetPoints int,
	reason, source, opType string,
	opID int64,
	opName string,
) (*PointLogEntry, error) {
	if targetPoints > MaxPointsBalance || targetPoints < MinPointsBalance {
		return nil, ErrPointsOutOfRange
	}
	reason = strings.TrimSpace(reason)
	if source == "" {
		source = "bot"
	}
	if opType == "" {
		opType = "bot"
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var memberExists int
	if err := tx.QueryRow(`SELECT 1 FROM group_members WHERE group_id = ? AND user_id = ?`, groupID, userID).Scan(&memberExists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	var cur int
	if err := tx.QueryRow(`SELECT points FROM group_member_points WHERE group_id = ? AND user_id = ?`, groupID, userID).Scan(&cur); errors.Is(err, sql.ErrNoRows) {
		_ = tx.QueryRow(
			`SELECT points FROM group_checkins WHERE group_id = ? AND user_id = ? ORDER BY checkin_date DESC LIMIT 1`,
			groupID, userID,
		).Scan(&cur)
	} else if err != nil {
		return nil, err
	}

	delta := targetPoints - cur
	now := nowSec()
	if _, err := tx.Exec(
		`INSERT INTO group_member_points (group_id, user_id, points, updated_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(group_id, user_id) DO UPDATE SET points = excluded.points, updated_at = excluded.updated_at`,
		groupID, userID, targetPoints, now,
	); err != nil {
		return nil, err
	}

	res, err := tx.Exec(
		`INSERT INTO group_point_logs (group_id, user_id, delta, balance_after, reason, source, operator_type, operator_id, operator_name, idempotency_key, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?)`,
		groupID, userID, delta, targetPoints, reason, source, opType, opID, opName, now,
	)
	if err != nil {
		return nil, err
	}
	logID, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	var nick string
	_ = s.db.QueryRow(`SELECT nickname FROM users WHERE id = ?`, userID).Scan(&nick)
	if nick == "" {
		nick = "成员"
	}
	return &PointLogEntry{
		ID:           logID,
		GroupID:      groupID,
		UserID:       userID,
		Nickname:     nick,
		Delta:        delta,
		BalanceAfter: targetPoints,
		Reason:       reason,
		Source:       source,
		OperatorType: opType,
		OperatorID:   opID,
		OperatorName: opName,
		CreatedAt:    now,
	}, nil
}

func (s *Store) ListGroupPointLogs(groupID, userID int64, source string, limit int, beforeID int64) ([]PointLogEntry, error) {
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}
	query := `SELECT l.id, l.group_id, l.user_id, COALESCE(u.nickname, '成员'),
	                 l.delta, l.balance_after, l.reason, l.source,
	                 l.operator_type, l.operator_id, l.operator_name, l.idempotency_key, l.created_at
	          FROM group_point_logs l LEFT JOIN users u ON u.id = l.user_id
	          WHERE l.group_id = ?`
	args := []any{groupID}
	if userID > 0 {
		query += ` AND l.user_id = ?`
		args = append(args, userID)
	}
	if source != "" {
		query += ` AND l.source = ?`
		args = append(args, source)
	}
	if beforeID > 0 {
		query += ` AND l.id < ?`
		args = append(args, beforeID)
	}
	query += ` ORDER BY l.id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]PointLogEntry, 0, limit)
	for rows.Next() {
		var e PointLogEntry
		if err := rows.Scan(
			&e.ID, &e.GroupID, &e.UserID, &e.Nickname,
			&e.Delta, &e.BalanceAfter, &e.Reason, &e.Source,
			&e.OperatorType, &e.OperatorID, &e.OperatorName, &e.IdempotencyKey, &e.CreatedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, rows.Err()
}
