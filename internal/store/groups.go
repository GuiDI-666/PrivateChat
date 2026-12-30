package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type Group struct {
	ID                    int64  `json:"id"`
	GroupNo               string `json:"group_no"`
	Name                  string `json:"name"`
	AvatarURL             string `json:"avatar_url"`
	Description           string `json:"description"`
	Announcement          string `json:"announcement"`
	AnnouncementUpdatedAt *int64 `json:"announcement_updated_at"`
	AnnouncementCount     int    `json:"announcement_count"`
	PendingRequestsCount  int    `json:"pending_requests_count"`
	OwnerID               int64  `json:"owner_id"`
	JoinMode              string `json:"join_mode"` // open | approval | invite
	InviteCode            string `json:"invite_code"`
	MuteAll               bool   `json:"mute_all"`
	FileQuotaBytes        int64  `json:"file_quota_bytes"`
	FileTTLDays           int    `json:"file_ttl_days"`
	WelcomeMsg            string `json:"welcome_msg"`
	SettingsJSON          string `json:"settings_json"`
	CreatedAt             int64  `json:"created_at"`
	UpdatedAt             int64  `json:"updated_at"`
	MemberCount           int    `json:"member_count"`
	MyRole                string `json:"my_role,omitempty"`
}

type GroupMember struct {
	GroupID    int64  `json:"group_id"`
	UserID     int64  `json:"user_id"`
	Account    string `json:"account"`
	Nickname   string `json:"nickname"`
	AvatarURL  string `json:"avatar_url"`
	Signature  string `json:"signature"`
	StatusPref string `json:"status_pref"`
	Role       string `json:"role"` // owner | admin | member
	CardName   string `json:"card_name"`
	Title      string `json:"title"`
	MuteUntil  int64  `json:"mute_until"`
	NotifyPref string `json:"notify_pref"`
	JoinedAt   int64  `json:"joined_at"`
	Online     bool   `json:"online"`
	Status     string `json:"status"`
}

type GroupJoinRequest struct {
	ID        int64      `json:"id"`
	GroupID   int64      `json:"group_id"`
	GroupName string     `json:"group_name,omitempty"`
	GroupNo   string     `json:"group_no,omitempty"`
	UserID    int64      `json:"user_id"`
	Reason    string     `json:"reason"`
	Status    string     `json:"status"`
	HandledBy *int64     `json:"handled_by"`
	CreatedAt int64      `json:"created_at"`
	User      PublicUser `json:"user"`
}

type AuditLog struct {
	ID        int64  `json:"id"`
	GroupID   *int64 `json:"group_id"`
	ActorID   int64  `json:"actor_id"`
	ActorName string `json:"actor_name"`
	Action    string `json:"action"`
	TargetID  *int64 `json:"target_id"`
	MetaJSON  string `json:"meta_json"`
	CreatedAt int64  `json:"created_at"`
}

func (s *Store) CreateGroup(groupNo, name, desc, inviteCode string, ownerID, quotaBytes int64, fileTTLDays int) (*Group, error) {
	now := nowSec()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(
		`INSERT INTO groups (group_no, name, description, owner_id, join_mode, invite_code, mute_all, file_quota_bytes, file_ttl_days, welcome_msg, settings_json, created_at, updated_at)
		 VALUES (?, ?, ?, ?, 'invite', ?, 0, ?, ?, '欢迎加入群聊！发送 /help 查看群小助手指令。', '{}', ?, ?)`,
		groupNo, strings.TrimSpace(name), strings.TrimSpace(desc), ownerID, inviteCode, quotaBytes, fileTTLDays, now, now,
	)
	if err != nil {
		return nil, err
	}
	gid, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(
		`INSERT INTO group_members (group_id, user_id, role, joined_at) VALUES (?, ?, 'owner', ?)`,
		gid, ownerID, now,
	)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetGroupByID(gid)
}

func (s *Store) GetGroupByID(id int64) (*Group, error) {
	var g Group
	var annAt sql.NullInt64
	var invite sql.NullString
	var muteAll int
	err := s.db.QueryRow(
		`SELECT g.id, g.group_no, g.name, g.avatar_url, g.description, g.announcement, g.announcement_updated_at,
		        (SELECT COUNT(*) FROM group_announcements ga WHERE ga.group_id = g.id),
		        (SELECT COUNT(*) FROM group_join_requests gjr WHERE gjr.group_id = g.id AND gjr.status = 'pending'),
		        g.owner_id, g.join_mode, g.invite_code, g.mute_all, g.file_quota_bytes, g.file_ttl_days,
		        g.welcome_msg, g.settings_json, g.created_at, g.updated_at,
		        (SELECT COUNT(*) FROM group_members gm WHERE gm.group_id = g.id)
		 FROM groups g WHERE g.id = ?`, id,
	).Scan(&g.ID, &g.GroupNo, &g.Name, &g.AvatarURL, &g.Description, &g.Announcement, &annAt, &g.AnnouncementCount, &g.PendingRequestsCount,
		&g.OwnerID, &g.JoinMode, &invite, &muteAll, &g.FileQuotaBytes, &g.FileTTLDays,
		&g.WelcomeMsg, &g.SettingsJSON, &g.CreatedAt, &g.UpdatedAt, &g.MemberCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if annAt.Valid {
		v := annAt.Int64
		g.AnnouncementUpdatedAt = &v
	}
	if invite.Valid {
		g.InviteCode = invite.String
	}
	g.MuteAll = muteAll != 0
	return &g, err
}

func (s *Store) GetGroupByNo(groupNo string) (*Group, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM groups WHERE group_no = ?`, strings.TrimSpace(groupNo)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.GetGroupByID(id)
}

func (s *Store) GetGroupByInviteCode(code string) (*Group, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM groups WHERE UPPER(invite_code) = UPPER(?)`, strings.TrimSpace(code)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.GetGroupByID(id)
}

func (s *Store) ListUserGroups(userID int64) ([]Group, error) {
	rows, err := s.db.Query(
		`SELECT g.id, g.group_no, g.name, g.avatar_url, g.description, g.announcement, g.announcement_updated_at,
		        (SELECT COUNT(*) FROM group_announcements ga WHERE ga.group_id = g.id),
		        (SELECT COUNT(*) FROM group_join_requests gjr WHERE gjr.group_id = g.id AND gjr.status = 'pending'),
		        g.owner_id, g.join_mode, g.invite_code, g.mute_all, g.file_quota_bytes, g.file_ttl_days,
		        g.welcome_msg, g.settings_json, g.created_at, g.updated_at,
		        (SELECT COUNT(*) FROM group_members gm2 WHERE gm2.group_id = g.id),
		        gm.role
		 FROM group_members gm
		 JOIN groups g ON g.id = gm.group_id
		 WHERE gm.user_id = ?
		 ORDER BY g.updated_at DESC, g.id DESC`, userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Group
	for rows.Next() {
		var g Group
		var annAt sql.NullInt64
		var invite sql.NullString
		var muteAll int
		if err := rows.Scan(&g.ID, &g.GroupNo, &g.Name, &g.AvatarURL, &g.Description, &g.Announcement, &annAt, &g.AnnouncementCount, &g.PendingRequestsCount,
			&g.OwnerID, &g.JoinMode, &invite, &muteAll, &g.FileQuotaBytes, &g.FileTTLDays,
			&g.WelcomeMsg, &g.SettingsJSON, &g.CreatedAt, &g.UpdatedAt, &g.MemberCount, &g.MyRole); err != nil {
			return nil, err
		}
		if annAt.Valid {
			v := annAt.Int64
			g.AnnouncementUpdatedAt = &v
		}
		if invite.Valid {
			g.InviteCode = invite.String
		}
		g.MuteAll = muteAll != 0
		list = append(list, g)
	}
	return list, rows.Err()
}

func (s *Store) UpdateGroup(id int64, name, avatarURL, desc, announcement, joinMode, inviteCode, welcomeMsg *string, muteAll *bool, fileTTLDays *int, fileQuotaBytes *int64) (*Group, error) {
	cur, err := s.GetGroupByID(id)
	if err != nil {
		return nil, err
	}
	now := nowSec()
	if name != nil && strings.TrimSpace(*name) != "" {
		cur.Name = strings.TrimSpace(*name)
	}
	if avatarURL != nil {
		cur.AvatarURL = *avatarURL
	}
	if desc != nil {
		cur.Description = *desc
	}
	if announcement != nil && *announcement != cur.Announcement {
		cur.Announcement = *announcement
		cur.AnnouncementUpdatedAt = &now
	}
	if joinMode != nil {
		switch *joinMode {
		case "open", "approval", "invite":
			cur.JoinMode = *joinMode
		}
	}
	if inviteCode != nil && strings.TrimSpace(*inviteCode) != "" {
		cur.InviteCode = strings.TrimSpace(*inviteCode)
	}
	if welcomeMsg != nil {
		cur.WelcomeMsg = *welcomeMsg
	}
	if muteAll != nil {
		cur.MuteAll = *muteAll
	}
	if fileTTLDays != nil && *fileTTLDays >= 1 && *fileTTLDays <= 365 {
		cur.FileTTLDays = *fileTTLDays
	}
	if fileQuotaBytes != nil && *fileQuotaBytes >= 10*1024*1024 {
		cur.FileQuotaBytes = *fileQuotaBytes
	}
	muteInt := 0
	if cur.MuteAll {
		muteInt = 1
	}
	_, err = s.db.Exec(
		`UPDATE groups SET name=?, avatar_url=?, description=?, announcement=?, announcement_updated_at=?,
		 join_mode=?, invite_code=?, mute_all=?, file_quota_bytes=?, file_ttl_days=?, welcome_msg=?, updated_at=?
		 WHERE id=?`,
		cur.Name, cur.AvatarURL, cur.Description, cur.Announcement, cur.AnnouncementUpdatedAt,
		cur.JoinMode, cur.InviteCode, muteInt, cur.FileQuotaBytes, cur.FileTTLDays, cur.WelcomeMsg, now, id,
	)
	if err != nil {
		return nil, err
	}
	cur.UpdatedAt = now
	return cur, nil
}

func (s *Store) DeleteGroup(id int64) error {
	// Physically clean up all group files & chat media belonging to this group (prevents orphaned disk leaks!)
	rows, err := s.db.Query(`SELECT id, storage_name FROM files WHERE target_type='group' AND target_id=?`, id)
	if err == nil {
		type gf struct{ id, storage string }
		var list []gf
		for rows.Next() {
			var f gf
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
	_, _ = s.db.Exec(`DELETE FROM messages WHERE target_type='group' AND target_id=?`, id)
	_, _ = s.db.Exec(`DELETE FROM read_cursors WHERE target_type='group' AND target_id=?`, id)
	_, _ = s.db.Exec(`DELETE FROM user_conversations WHERE target_type='group' AND target_id=?`, id)
	_, _ = s.db.Exec(`DELETE FROM audit_logs WHERE group_id=?`, id)
	_, err = s.db.Exec(`DELETE FROM groups WHERE id = ?`, id)
	return err
}

func (s *Store) IsGroupBanned(groupID, userID int64) (bool, error) {
	var x int
	err := s.db.QueryRow(`SELECT 1 FROM group_bans WHERE group_id=? AND user_id=?`, groupID, userID).Scan(&x)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) BanGroupMember(groupID, userID, bannedBy int64) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO group_bans (group_id, user_id, banned_by, created_at) VALUES (?, ?, ?, ?)`,
		groupID, userID, bannedBy, nowSec())
	return err
}

func (s *Store) UnbanGroupMember(groupID, userID int64) error {
	_, err := s.db.Exec(`DELETE FROM group_bans WHERE group_id=? AND user_id=?`, groupID, userID)
	return err
}

func (s *Store) ListGroupBans(groupID int64) ([]PublicUser, error) {
	rows, err := s.db.Query(
		`SELECT u.id, u.account, u.nickname, u.avatar_url, u.signature, u.role, u.status_pref
		 FROM group_bans b JOIN users u ON u.id = b.user_id
		 WHERE b.group_id = ? ORDER BY b.created_at DESC`, groupID,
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

func (s *Store) UpdateGroupSettingsJSON(groupID int64, settingsJSON string) error {
	if strings.TrimSpace(settingsJSON) == "" {
		settingsJSON = "{}"
	}
	_, err := s.db.Exec(`UPDATE groups SET settings_json=?, updated_at=? WHERE id=?`, settingsJSON, nowSec(), groupID)
	return err
}

func (s *Store) GetGroupMember(groupID, userID int64) (*GroupMember, error) {
	var m GroupMember
	err := s.db.QueryRow(
		`SELECT gm.group_id, gm.user_id, u.account, u.nickname, u.avatar_url, u.signature, u.status_pref,
		        gm.role, gm.card_name, gm.title, gm.mute_until, gm.notify_pref, gm.joined_at
		 FROM group_members gm JOIN users u ON u.id = gm.user_id
		 WHERE gm.group_id=? AND gm.user_id=?`, groupID, userID,
	).Scan(&m.GroupID, &m.UserID, &m.Account, &m.Nickname, &m.AvatarURL, &m.Signature, &m.StatusPref,
		&m.Role, &m.CardName, &m.Title, &m.MuteUntil, &m.NotifyPref, &m.JoinedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &m, err
}

func (s *Store) AddGroupMember(groupID, userID int64, role string) error {
	if role == "" {
		role = "member"
	}
	_, err := s.db.Exec(
		`INSERT OR IGNORE INTO group_members (group_id, user_id, role, joined_at) VALUES (?, ?, ?, ?)`,
		groupID, userID, role, nowSec(),
	)
	return err
}

func (s *Store) RemoveGroupMember(groupID, userID int64) error {
	_, err := s.db.Exec(`DELETE FROM group_members WHERE group_id=? AND user_id=?`, groupID, userID)
	return err
}

func (s *Store) ListGroupMembers(groupID int64) ([]GroupMember, error) {
	rows, err := s.db.Query(
		`SELECT gm.group_id, gm.user_id, u.account, u.nickname, u.avatar_url, u.signature, u.status_pref,
		        gm.role, gm.card_name, gm.title, gm.mute_until, gm.notify_pref, gm.joined_at
		 FROM group_members gm JOIN users u ON u.id = gm.user_id
		 WHERE gm.group_id=?
		 ORDER BY CASE gm.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END, gm.joined_at ASC`, groupID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []GroupMember
	for rows.Next() {
		var m GroupMember
		if err := rows.Scan(&m.GroupID, &m.UserID, &m.Account, &m.Nickname, &m.AvatarURL, &m.Signature, &m.StatusPref,
			&m.Role, &m.CardName, &m.Title, &m.MuteUntil, &m.NotifyPref, &m.JoinedAt); err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

func (s *Store) ListGroupMemberIDs(groupID int64) ([]int64, error) {
	rows, err := s.db.Query(`SELECT user_id FROM group_members WHERE group_id=?`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) ListGroupAdminIDs(groupID int64) ([]int64, error) {
	rows, err := s.db.Query(`SELECT user_id FROM group_members WHERE group_id=? AND role IN ('owner', 'admin')`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) UpdateGroupMember(groupID, userID int64, role, cardName, title, notifyPref *string, muteUntil *int64) (*GroupMember, error) {
	cur, err := s.GetGroupMember(groupID, userID)
	if err != nil {
		return nil, err
	}
	if role != nil {
		switch *role {
		case "owner", "admin", "member":
			cur.Role = *role
		}
	}
	if cardName != nil {
		cur.CardName = *cardName
	}
	if title != nil {
		cur.Title = *title
	}
	if notifyPref != nil {
		switch *notifyPref {
		case "all", "mention", "mute":
			cur.NotifyPref = *notifyPref
		}
	}
	if muteUntil != nil {
		cur.MuteUntil = *muteUntil
	}
	_, err = s.db.Exec(
		`UPDATE group_members SET role=?, card_name=?, title=?, mute_until=?, notify_pref=? WHERE group_id=? AND user_id=?`,
		cur.Role, cur.CardName, cur.Title, cur.MuteUntil, cur.NotifyPref, groupID, userID,
	)
	if err != nil {
		return nil, err
	}
	return cur, nil
}

func (s *Store) TransferGroupOwner(groupID, fromOwnerID, toUserID int64) error {
	if fromOwnerID == toUserID {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	resG, err := tx.Exec(`UPDATE groups SET owner_id=?, updated_at=? WHERE id=? AND owner_id=?`, toUserID, nowSec(), groupID, fromOwnerID)
	if err != nil {
		return err
	}
	if n, _ := resG.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	resTo, err := tx.Exec(`UPDATE group_members SET role='owner' WHERE group_id=? AND user_id=?`, groupID, toUserID)
	if err != nil {
		return err
	}
	if n, _ := resTo.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(`UPDATE group_members SET role='member' WHERE group_id=? AND user_id=?`, groupID, fromOwnerID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) CreateGroupJoinRequest(groupID, userID int64, reason string) error {
	var x int
	if err := s.db.QueryRow(`SELECT id FROM group_join_requests WHERE group_id=? AND user_id=? AND status='pending'`, groupID, userID).Scan(&x); err == nil {
		_, err = s.db.Exec(`UPDATE group_join_requests SET reason=? WHERE id=?`, reason, x)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO group_join_requests (group_id, user_id, reason, status, created_at) VALUES (?, ?, ?, 'pending', ?)`,
		groupID, userID, reason, nowSec())
	return err
}

func (s *Store) ListGroupJoinRequests(groupID int64) ([]GroupJoinRequest, error) {
	rows, err := s.db.Query(
		`SELECT r.id, r.group_id, g.name, g.group_no, r.user_id, r.reason, r.status, r.handled_by, r.created_at,
		        u.id, u.account, u.nickname, u.avatar_url, u.signature, u.role, u.status_pref
		 FROM group_join_requests r
		 JOIN groups g ON g.id = r.group_id
		 JOIN users u ON u.id = r.user_id
		 WHERE r.group_id=? AND r.status='pending' ORDER BY r.created_at DESC`, groupID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []GroupJoinRequest
	for rows.Next() {
		var r GroupJoinRequest
		var handled sql.NullInt64
		if err := rows.Scan(&r.ID, &r.GroupID, &r.GroupName, &r.GroupNo, &r.UserID, &r.Reason, &r.Status, &handled, &r.CreatedAt,
			&r.User.ID, &r.User.Account, &r.User.Nickname, &r.User.AvatarURL, &r.User.Signature, &r.User.Role, &r.User.StatusPref); err != nil {
			return nil, err
		}
		if handled.Valid {
			v := handled.Int64
			r.HandledBy = &v
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

func (s *Store) ListPendingGroupJoinRequestsForAdmin(userID int64) ([]GroupJoinRequest, error) {
	rows, err := s.db.Query(
		`SELECT r.id, r.group_id, g.name, g.group_no, r.user_id, r.reason, r.status, r.handled_by, r.created_at,
		        u.id, u.account, u.nickname, u.avatar_url, u.signature, u.role, u.status_pref
		 FROM group_join_requests r
		 JOIN group_members gm ON gm.group_id = r.group_id AND gm.user_id = ? AND gm.role IN ('owner', 'admin')
		 JOIN groups g ON g.id = r.group_id
		 JOIN users u ON u.id = r.user_id
		 WHERE r.status = 'pending'
		 ORDER BY r.created_at DESC, r.id DESC`, userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []GroupJoinRequest
	for rows.Next() {
		var r GroupJoinRequest
		var handled sql.NullInt64
		if err := rows.Scan(&r.ID, &r.GroupID, &r.GroupName, &r.GroupNo, &r.UserID, &r.Reason, &r.Status, &handled, &r.CreatedAt,
			&r.User.ID, &r.User.Account, &r.User.Nickname, &r.User.AvatarURL, &r.User.Signature, &r.User.Role, &r.User.StatusPref); err != nil {
			return nil, err
		}
		if handled.Valid {
			v := handled.Int64
			r.HandledBy = &v
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

var (
	ErrApplicantBanned       = errors.New("applicant is banned")
	ErrApplicantGroupBanned  = errors.New("applicant is group banned")
	ErrRequestAlreadyHandled = errors.New("join request already handled")
)

func (s *Store) HandleGroupJoinRequest(reqID, groupID, handlerID int64, accept bool) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var userID int64
	var status string
	err = tx.QueryRow(`SELECT user_id, status FROM group_join_requests WHERE id=? AND group_id=?`, reqID, groupID).Scan(&userID, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if status != "pending" {
		return userID, ErrRequestAlreadyHandled
	}
	newStatus := "rejected"
	var rejectErr error
	if accept {
		var isBanned int
		if uErr := tx.QueryRow(`SELECT is_banned FROM users WHERE id=?`, userID).Scan(&isBanned); uErr != nil || isBanned != 0 {
			rejectErr = ErrApplicantBanned
		} else {
			var gBan int
			if bErr := tx.QueryRow(`SELECT 1 FROM group_bans WHERE group_id=? AND user_id=?`, groupID, userID).Scan(&gBan); bErr == nil {
				rejectErr = ErrApplicantGroupBanned
			} else {
				newStatus = "accepted"
			}
		}
	}
	res, err := tx.Exec(`UPDATE group_join_requests SET status=?, handled_by=? WHERE id=? AND group_id=? AND status='pending'`, newStatus, handlerID, reqID, groupID)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return userID, ErrRequestAlreadyHandled
	}
	if newStatus == "accepted" {
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO group_members (group_id, user_id, role, joined_at) VALUES (?, ?, 'member', ?)`,
			groupID, userID, nowSec(),
		); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return userID, rejectErr
}

func (s *Store) UnmuteAllGroupMembers(groupID int64) error {
	_, err := s.db.Exec(`UPDATE group_members SET mute_until = 0 WHERE group_id = ?`, groupID)
	return err
}

func (s *Store) AddAuditLog(groupID *int64, actorID int64, action string, targetID *int64, metaJSON string) {
	if metaJSON == "" {
		metaJSON = "{}"
	}
	_, _ = s.db.Exec(
		`INSERT INTO audit_logs (group_id, actor_id, action, target_id, meta_json, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		groupID, actorID, action, targetID, metaJSON, nowSec(),
	)
}

func (s *Store) ListAuditLogs(groupID int64, limit int) ([]AuditLog, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.db.Query(
		`SELECT a.id, a.group_id, a.actor_id, COALESCE(u.nickname, '系统'), a.action, a.target_id, a.meta_json, a.created_at
		 FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_id
		 WHERE a.group_id = ? ORDER BY a.id DESC LIMIT ?`, groupID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []AuditLog
	for rows.Next() {
		var l AuditLog
		var gid, tid sql.NullInt64
		if err := rows.Scan(&l.ID, &gid, &l.ActorID, &l.ActorName, &l.Action, &tid, &l.MetaJSON, &l.CreatedAt); err != nil {
			return nil, err
		}
		if gid.Valid {
			v := gid.Int64
			l.GroupID = &v
		}
		if tid.Valid {
			v := tid.Int64
			l.TargetID = &v
		}
		list = append(list, l)
	}
	return list, rows.Err()
}
