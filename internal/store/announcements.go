package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type GroupAnnouncement struct {
	ID          int64  `json:"id"`
	GroupID     int64  `json:"group_id"`
	Title       string `json:"title"`
	Content     string `json:"content"`
	Pinned      bool   `json:"pinned"`
	CreatedBy   int64  `json:"created_by"`
	CreatorName string `json:"creator_name"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

func formatAnnouncementSummary(title, content string) string {
	t := strings.TrimSpace(title)
	c := strings.TrimSpace(content)
	if t == "" {
		return c
	}
	if c == "" {
		return t
	}
	return fmt.Sprintf("【%s】%s", t, c)
}

func (s *Store) syncGroupPrimaryAnnouncement(groupID int64) {
	var title, content string
	var updatedAt int64
	err := s.db.QueryRow(
		`SELECT title, content, updated_at FROM group_announcements
		 WHERE group_id = ?
		 ORDER BY pinned DESC, updated_at DESC, id DESC
		 LIMIT 1`, groupID,
	).Scan(&title, &content, &updatedAt)
	now := nowSec()
	if errors.Is(err, sql.ErrNoRows) {
		_, _ = s.db.Exec(
			`UPDATE groups SET announcement = '', announcement_updated_at = NULL, updated_at = ? WHERE id = ?`,
			now, groupID,
		)
		return
	}
	if err != nil {
		return
	}
	summary := formatAnnouncementSummary(title, content)
	_, _ = s.db.Exec(
		`UPDATE groups SET announcement = ?, announcement_updated_at = ?, updated_at = ? WHERE id = ?`,
		summary, updatedAt, now, groupID,
	)
}

func (s *Store) ListGroupAnnouncements(groupID int64) ([]GroupAnnouncement, error) {
	rows, err := s.db.Query(
		`SELECT ga.id, ga.group_id, ga.title, ga.content, ga.pinned, ga.created_by,
		        COALESCE(NULLIF(gm.card_name, ''), u.nickname, '管理员'),
		        ga.created_at, ga.updated_at
		 FROM group_announcements ga
		 LEFT JOIN users u ON u.id = ga.created_by
		 LEFT JOIN group_members gm ON gm.group_id = ga.group_id AND gm.user_id = ga.created_by
		 WHERE ga.group_id = ?
		 ORDER BY ga.pinned DESC, ga.updated_at DESC, ga.id DESC`, groupID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []GroupAnnouncement
	for rows.Next() {
		var a GroupAnnouncement
		var pinned int
		if err := rows.Scan(&a.ID, &a.GroupID, &a.Title, &a.Content, &pinned, &a.CreatedBy, &a.CreatorName, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		a.Pinned = pinned != 0
		list = append(list, a)
	}
	return list, rows.Err()
}

func (s *Store) GetGroupAnnouncement(groupID, annID int64) (*GroupAnnouncement, error) {
	var a GroupAnnouncement
	var pinned int
	err := s.db.QueryRow(
		`SELECT ga.id, ga.group_id, ga.title, ga.content, ga.pinned, ga.created_by,
		        COALESCE(NULLIF(gm.card_name, ''), u.nickname, '管理员'),
		        ga.created_at, ga.updated_at
		 FROM group_announcements ga
		 LEFT JOIN users u ON u.id = ga.created_by
		 LEFT JOIN group_members gm ON gm.group_id = ga.group_id AND gm.user_id = ga.created_by
		 WHERE ga.group_id = ? AND ga.id = ?`, groupID, annID,
	).Scan(&a.ID, &a.GroupID, &a.Title, &a.Content, &pinned, &a.CreatedBy, &a.CreatorName, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.Pinned = pinned != 0
	return &a, nil
}

func (s *Store) CountGroupAnnouncements(groupID int64) (int, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM group_announcements WHERE group_id = ?`, groupID).Scan(&count)
	return count, err
}

func (s *Store) CreateGroupAnnouncement(groupID, createdBy int64, title, content string, pinned bool) (*GroupAnnouncement, error) {
	now := nowSec()
	pinnedInt := 0
	if pinned {
		pinnedInt = 1
	}
	res, err := s.db.Exec(
		`INSERT INTO group_announcements (group_id, title, content, pinned, created_by, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		groupID, strings.TrimSpace(title), strings.TrimSpace(content), pinnedInt, createdBy, now, now,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	s.syncGroupPrimaryAnnouncement(groupID)
	return s.GetGroupAnnouncement(groupID, id)
}

func (s *Store) UpdateGroupAnnouncement(groupID, annID int64, title, content *string, pinned *bool) (*GroupAnnouncement, error) {
	cur, err := s.GetGroupAnnouncement(groupID, annID)
	if err != nil {
		return nil, err
	}
	if title != nil {
		cur.Title = strings.TrimSpace(*title)
	}
	if content != nil {
		cur.Content = strings.TrimSpace(*content)
	}
	if pinned != nil {
		cur.Pinned = *pinned
	}
	pinnedInt := 0
	if cur.Pinned {
		pinnedInt = 1
	}
	now := nowSec()
	_, err = s.db.Exec(
		`UPDATE group_announcements SET title = ?, content = ?, pinned = ?, updated_at = ?
		 WHERE group_id = ? AND id = ?`,
		cur.Title, cur.Content, pinnedInt, now, groupID, annID,
	)
	if err != nil {
		return nil, err
	}
	s.syncGroupPrimaryAnnouncement(groupID)
	return s.GetGroupAnnouncement(groupID, annID)
}

func (s *Store) DeleteGroupAnnouncement(groupID, annID int64) error {
	res, err := s.db.Exec(`DELETE FROM group_announcements WHERE group_id = ? AND id = ?`, groupID, annID)
	if err != nil {
		return err
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrNotFound
	}
	s.syncGroupPrimaryAnnouncement(groupID)
	return nil
}

func (s *Store) ClearGroupAnnouncements(groupID int64) error {
	if _, err := s.db.Exec(`DELETE FROM group_announcements WHERE group_id = ?`, groupID); err != nil {
		return err
	}
	s.syncGroupPrimaryAnnouncement(groupID)
	return nil
}
