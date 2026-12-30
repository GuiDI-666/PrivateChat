package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type Message struct {
	ID          int64  `json:"id"`
	ClientMsgID string `json:"client_msg_id"`
	TargetType  string `json:"target_type"` // dm | group
	TargetID    int64  `json:"target_id"`   // friend user_id (normalized or stored as peer) / group_id
	SenderID    int64  `json:"sender_id"`
	SenderKind  string `json:"sender_kind"` // user | bot | system
	BotID       *int64 `json:"bot_id,omitempty"`
	Kind        string `json:"kind"` // text | image | voice | file | system | poll | raffle | checkin
	Body        string `json:"body"`
	MetaJSON    string `json:"meta_json"`
	ReplyToID   *int64 `json:"reply_to_id,omitempty"`
	Recalled    bool   `json:"recalled"`
	CreatedAt   int64  `json:"created_at"`
	ExpiresAt   int64  `json:"expires_at"`
	// Enriched display fields
	SenderName   string `json:"sender_name,omitempty"`
	SenderAvatar string `json:"sender_avatar,omitempty"`
	SenderTitle  string `json:"sender_title,omitempty"`
}

type ConversationSummary struct {
	TargetType   string   `json:"target_type"` // dm | group
	TargetID     int64    `json:"target_id"`
	Title        string   `json:"title"`
	AvatarURL    string   `json:"avatar_url"`
	Subtitle     string   `json:"subtitle"`
	LastMessage  *Message `json:"last_message,omitempty"`
	UnreadCount  int      `json:"unread_count"`
	Online       bool     `json:"online,omitempty"`
	Status       string   `json:"status,omitempty"`
	StatusPref   string   `json:"-"`
	MemberCount  int      `json:"member_count,omitempty"`
	GroupNo      string   `json:"group_no,omitempty"`
	Account      string   `json:"account,omitempty"`
	Pinned       bool     `json:"pinned,omitempty"`
	Muted        bool     `json:"muted,omitempty"`
	PeerReadID   int64    `json:"peer_read_id,omitempty"`
}

// CreateMessage stores a message on disk with explicit expires_at TTL (default 24h).
// For DMs, target_id is stored as the receiver's user_id so queries match either (sender=A,target=B) or (sender=B,target=A).
func (s *Store) CreateMessage(clientMsgID, targetType string, targetID, senderID int64, senderKind string, botID *int64, kind, body, metaJSON string, replyToID *int64, ttlSecs int64) (*Message, bool, error) {
	if senderKind == "" {
		senderKind = "user"
	}
	if metaJSON == "" {
		metaJSON = "{}"
	}
	if kind == "" {
		kind = "text"
	}
	now := nowSec()
	expiresAt := now + ttlSecs

	// Idempotency check
	existing, err := s.getMessageByClientID(senderKind, senderID, clientMsgID)
	if err == nil {
		return existing, true, nil
	}

	res, err := s.db.Exec(
		`INSERT INTO messages (client_msg_id, target_type, target_id, sender_id, sender_kind, bot_id, kind, body, meta_json, reply_to_id, recalled, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		clientMsgID, targetType, targetID, senderID, senderKind, botID, kind, body, metaJSON, replyToID, now, expiresAt,
	)
	if err != nil {
		// Handle concurrent duplicate
		if existing, err2 := s.getMessageByClientID(senderKind, senderID, clientMsgID); err2 == nil {
			return existing, true, nil
		}
		return nil, false, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, false, err
	}
	m, err := s.GetMessageByID(id)
	return m, false, err
}

func (s *Store) getMessageByClientID(senderKind string, senderID int64, clientMsgID string) (*Message, error) {
	var id int64
	err := s.db.QueryRow(
		`SELECT id FROM messages WHERE sender_kind=? AND sender_id=? AND client_msg_id=?`,
		senderKind, senderID, clientMsgID,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.GetMessageByID(id)
}

// GetMessagesByIDs fetches enriched messages for a batch of IDs in a single SQL query (eliminates N+1).
func (s *Store) GetMessagesByIDs(ids []int64) (map[int64]Message, error) {
	out := make(map[int64]Message, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	q := fmt.Sprintf(
		`SELECT m.id, m.client_msg_id, m.target_type, m.target_id, m.sender_id, m.sender_kind, m.bot_id,
		        m.kind, m.body, m.meta_json, m.reply_to_id, m.recalled, m.created_at, m.expires_at,
		        CASE
		          WHEN m.sender_kind = 'bot' THEN COALESCE(b.name, '群机器人')
		          WHEN m.sender_kind = 'system' THEN '系统'
		          ELSE COALESCE(NULLIF(gm.card_name, ''), u.nickname, '用户')
		        END AS sender_name,
		        CASE
		          WHEN m.sender_kind = 'user' THEN COALESCE(u.avatar_url, '')
		          WHEN m.sender_kind = 'bot' THEN COALESCE(b.avatar_url, '')
		          ELSE ''
		        END AS sender_avatar,
		        CASE
		          WHEN m.sender_kind = 'user' AND m.target_type = 'group' THEN COALESCE(gm.title, '')
		          WHEN m.sender_kind = 'bot' THEN 'BOT'
		          ELSE ''
		        END AS sender_title
		 FROM messages m
		 LEFT JOIN users u ON m.sender_kind = 'user' AND u.id = m.sender_id
		 LEFT JOIN group_bots b ON m.sender_kind = 'bot' AND b.id = m.bot_id
		 LEFT JOIN group_members gm ON m.sender_kind = 'user' AND m.target_type = 'group' AND gm.group_id = m.target_id AND gm.user_id = m.sender_id
		 WHERE m.id IN (%s)`,
		strings.Join(placeholders, ","),
	)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m Message
		var botID, replyID sql.NullInt64
		var recalled int
		if err := rows.Scan(&m.ID, &m.ClientMsgID, &m.TargetType, &m.TargetID, &m.SenderID, &m.SenderKind, &botID,
			&m.Kind, &m.Body, &m.MetaJSON, &replyID, &recalled, &m.CreatedAt, &m.ExpiresAt,
			&m.SenderName, &m.SenderAvatar, &m.SenderTitle); err != nil {
			return nil, err
		}
		if botID.Valid {
			v := botID.Int64
			m.BotID = &v
		}
		if replyID.Valid {
			v := replyID.Int64
			m.ReplyToID = &v
		}
		m.Recalled = recalled != 0
		out[m.ID] = m
	}
	return out, rows.Err()
}

func (s *Store) GetMessageByID(id int64) (*Message, error) {
	var m Message
	var botID, replyID sql.NullInt64
	var recalled int
	err := s.db.QueryRow(
		`SELECT m.id, m.client_msg_id, m.target_type, m.target_id, m.sender_id, m.sender_kind, m.bot_id,
		        m.kind, m.body, m.meta_json, m.reply_to_id, m.recalled, m.created_at, m.expires_at,
		        CASE
		          WHEN m.sender_kind = 'bot' THEN COALESCE((SELECT b.name FROM group_bots b WHERE b.id = m.bot_id), '群机器人')
		          WHEN m.sender_kind = 'system' THEN '系统'
		          ELSE COALESCE(NULLIF((SELECT gm.card_name FROM group_members gm WHERE m.target_type='group' AND gm.group_id=m.target_id AND gm.user_id=m.sender_id), ''), u.nickname, '用户')
		        END AS sender_name,
		        CASE
		          WHEN m.sender_kind = 'user' THEN COALESCE(u.avatar_url, '')
		          WHEN m.sender_kind = 'bot' THEN COALESCE((SELECT b.avatar_url FROM group_bots b WHERE b.id = m.bot_id), '')
		          ELSE ''
		        END AS sender_avatar,
		        CASE
		          WHEN m.sender_kind = 'user' AND m.target_type = 'group' THEN COALESCE((SELECT gm.title FROM group_members gm WHERE gm.group_id=m.target_id AND gm.user_id=m.sender_id), '')
		          WHEN m.sender_kind = 'bot' THEN 'BOT'
		          ELSE ''
		        END AS sender_title
		 FROM messages m
		 LEFT JOIN users u ON m.sender_kind = 'user' AND u.id = m.sender_id
		 WHERE m.id = ?`, id,
	).Scan(&m.ID, &m.ClientMsgID, &m.TargetType, &m.TargetID, &m.SenderID, &m.SenderKind, &botID,
		&m.Kind, &m.Body, &m.MetaJSON, &replyID, &recalled, &m.CreatedAt, &m.ExpiresAt,
		&m.SenderName, &m.SenderAvatar, &m.SenderTitle)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if botID.Valid {
		v := botID.Int64
		m.BotID = &v
	}
	if replyID.Valid {
		v := replyID.Int64
		m.ReplyToID = &v
	}
	m.Recalled = recalled != 0
	return &m, err
}

func (s *Store) ListMessages(viewerID int64, targetType string, targetID, beforeID int64, limit int) ([]Message, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	now := nowSec()
	var rows *sql.Rows
	var err error

	if targetType == "group" {
		if beforeID > 0 {
			rows, err = s.db.Query(
				`SELECT m.id, m.client_msg_id, m.target_type, m.target_id, m.sender_id, m.sender_kind, m.bot_id,
				        m.kind, m.body, m.meta_json, m.reply_to_id, m.recalled, m.created_at, m.expires_at,
				        CASE
				          WHEN m.sender_kind = 'bot' THEN COALESCE((SELECT b.name FROM group_bots b WHERE b.id = m.bot_id), '群机器人')
				          WHEN m.sender_kind = 'system' THEN '系统'
				          ELSE COALESCE(NULLIF(gm.card_name, ''), u.nickname, '用户')
				        END,
				        CASE
				          WHEN m.sender_kind = 'user' THEN COALESCE(u.avatar_url, '')
				          WHEN m.sender_kind = 'bot' THEN COALESCE((SELECT b.avatar_url FROM group_bots b WHERE b.id = m.bot_id), '')
				          ELSE ''
				        END,
				        CASE WHEN m.sender_kind = 'bot' THEN 'BOT' ELSE COALESCE(gm.title, '') END
				 FROM messages m
				 LEFT JOIN users u ON m.sender_kind='user' AND u.id=m.sender_id
				 LEFT JOIN group_members gm ON m.sender_kind='user' AND gm.group_id=m.target_id AND gm.user_id=m.sender_id
				 WHERE m.target_type='group' AND m.target_id=? AND m.expires_at > ? AND m.id < ?
				 ORDER BY m.id DESC LIMIT ?`, targetID, now, beforeID, limit,
			)
		} else {
			rows, err = s.db.Query(
				`SELECT m.id, m.client_msg_id, m.target_type, m.target_id, m.sender_id, m.sender_kind, m.bot_id,
				        m.kind, m.body, m.meta_json, m.reply_to_id, m.recalled, m.created_at, m.expires_at,
				        CASE
				          WHEN m.sender_kind = 'bot' THEN COALESCE((SELECT b.name FROM group_bots b WHERE b.id = m.bot_id), '群机器人')
				          WHEN m.sender_kind = 'system' THEN '系统'
				          ELSE COALESCE(NULLIF(gm.card_name, ''), u.nickname, '用户')
				        END,
				        CASE
				          WHEN m.sender_kind = 'user' THEN COALESCE(u.avatar_url, '')
				          WHEN m.sender_kind = 'bot' THEN COALESCE((SELECT b.avatar_url FROM group_bots b WHERE b.id = m.bot_id), '')
				          ELSE ''
				        END,
				        CASE WHEN m.sender_kind = 'bot' THEN 'BOT' ELSE COALESCE(gm.title, '') END
				 FROM messages m
				 LEFT JOIN users u ON m.sender_kind='user' AND u.id=m.sender_id
				 LEFT JOIN group_members gm ON m.sender_kind='user' AND gm.group_id=m.target_id AND gm.user_id=m.sender_id
				 WHERE m.target_type='group' AND m.target_id=? AND m.expires_at > ?
				 ORDER BY m.id DESC LIMIT ?`, targetID, now, limit,
			)
		}
	} else {
		if beforeID > 0 {
			rows, err = s.db.Query(
				`SELECT m.id, m.client_msg_id, m.target_type, m.target_id, m.sender_id, m.sender_kind, m.bot_id,
				        m.kind, m.body, m.meta_json, m.reply_to_id, m.recalled, m.created_at, m.expires_at,
				        COALESCE(u.nickname, '用户'), COALESCE(u.avatar_url, ''), ''
				 FROM messages m
				 LEFT JOIN users u ON u.id=m.sender_id
				 WHERE m.target_type='dm' AND m.expires_at > ?
				   AND ((m.sender_id=? AND m.target_id=?) OR (m.sender_id=? AND m.target_id=?))
				   AND m.id < ?
				 ORDER BY m.id DESC LIMIT ?`, now, viewerID, targetID, targetID, viewerID, beforeID, limit,
			)
		} else {
			rows, err = s.db.Query(
				`SELECT m.id, m.client_msg_id, m.target_type, m.target_id, m.sender_id, m.sender_kind, m.bot_id,
				        m.kind, m.body, m.meta_json, m.reply_to_id, m.recalled, m.created_at, m.expires_at,
				        COALESCE(u.nickname, '用户'), COALESCE(u.avatar_url, ''), ''
				 FROM messages m
				 LEFT JOIN users u ON u.id=m.sender_id
				 WHERE m.target_type='dm' AND m.expires_at > ?
				   AND ((m.sender_id=? AND m.target_id=?) OR (m.sender_id=? AND m.target_id=?))
				 ORDER BY m.id DESC LIMIT ?`, now, viewerID, targetID, targetID, viewerID, limit,
			)
		}
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var desc []Message
	for rows.Next() {
		var m Message
		var botID, replyID sql.NullInt64
		var recalled int
		if err := rows.Scan(&m.ID, &m.ClientMsgID, &m.TargetType, &m.TargetID, &m.SenderID, &m.SenderKind, &botID,
			&m.Kind, &m.Body, &m.MetaJSON, &replyID, &recalled, &m.CreatedAt, &m.ExpiresAt,
			&m.SenderName, &m.SenderAvatar, &m.SenderTitle); err != nil {
			return nil, err
		}
		if botID.Valid {
			v := botID.Int64
			m.BotID = &v
		}
		if replyID.Valid {
			v := replyID.Int64
			m.ReplyToID = &v
		}
		m.Recalled = recalled != 0
		desc = append(desc, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Reverse to chronological ascending order
	for i, j := 0, len(desc)-1; i < j; i, j = i+1, j-1 {
		desc[i], desc[j] = desc[j], desc[i]
	}
	return desc, nil
}

func (s *Store) RecallMessage(id int64) (*Message, error) {
	_, err := s.db.Exec(`UPDATE messages SET recalled=1, body='', meta_json='{}' WHERE id=?`, id)
	if err != nil {
		return nil, err
	}
	return s.GetMessageByID(id)
}

func (s *Store) UpdateMessageBodyMeta(id int64, body, metaJSON string) error {
	_, err := s.db.Exec(`UPDATE messages SET body=?, meta_json=? WHERE id=?`, body, metaJSON, id)
	return err
}

func (s *Store) MarkRead(userID int64, targetType string, targetID, lastReadMsgID int64) error {
	if lastReadMsgID <= 0 {
		return nil
	}
	now := nowSec()
	_, err := s.db.Exec(
		`INSERT INTO read_cursors (user_id, target_type, target_id, last_read_msg_id, updated_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(user_id, target_type, target_id)
		 DO UPDATE SET last_read_msg_id = MAX(last_read_msg_id, excluded.last_read_msg_id), updated_at = excluded.updated_at`,
		userID, targetType, targetID, lastReadMsgID, now,
	)
	return err
}

func (s *Store) SetConversationMeta(userID int64, targetType string, targetID int64, pinned, muted, hidden *bool) error {
	var p, m, h int
	err := s.db.QueryRow(
		`SELECT pinned, muted, hidden FROM user_conversations WHERE user_id=? AND target_type=? AND target_id=?`,
		userID, targetType, targetID,
	).Scan(&p, &m, &h)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if pinned != nil {
		if *pinned {
			p = 1
		} else {
			p = 0
		}
	}
	if muted != nil {
		if *muted {
			m = 1
		} else {
			m = 0
		}
	}
	if hidden != nil {
		if *hidden {
			h = 1
		} else {
			h = 0
		}
	}
	_, err = s.db.Exec(
		`INSERT INTO user_conversations (user_id, target_type, target_id, pinned, muted, hidden, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(user_id, target_type, target_id)
		 DO UPDATE SET pinned=excluded.pinned, muted=excluded.muted, hidden=excluded.hidden, updated_at=excluded.updated_at`,
		userID, targetType, targetID, p, m, h, nowSec(),
	)
	return err
}

// escapeLikePattern escapes SQL LIKE wildcard characters so user input is matched literally.
func escapeLikePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(strings.TrimSpace(q)) + "%"
}

func (s *Store) SearchMessages(viewerID int64, targetType string, targetID int64, query string, limit int) ([]Message, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	like := escapeLikePattern(query)
	now := nowSec()
	var rows *sql.Rows
	var err error
	if targetType == "group" {
		rows, err = s.db.Query(
			`SELECT m.id FROM messages m
			 WHERE m.target_type='group' AND m.target_id=? AND m.expires_at > ? AND m.recalled=0 AND m.body LIKE ? ESCAPE '\'
			 ORDER BY m.id DESC LIMIT ?`, targetID, now, like, limit,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT m.id FROM messages m
			 WHERE m.target_type='dm' AND m.expires_at > ? AND m.recalled=0 AND m.body LIKE ? ESCAPE '\'
			   AND ((m.sender_id=? AND m.target_id=?) OR (m.sender_id=? AND m.target_id=?))
			 ORDER BY m.id DESC LIMIT ?`, now, like, viewerID, targetID, targetID, viewerID, limit,
		)
	}
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	if len(ids) == 0 {
		return []Message{}, nil
	}
	msgMap, err := s.GetMessagesByIDs(ids)
	if err != nil {
		return nil, err
	}
	out := make([]Message, 0, len(ids))
	for i := len(ids) - 1; i >= 0; i-- {
		if m, ok := msgMap[ids[i]]; ok {
			out = append(out, m)
		}
	}
	return out, nil
}

func (s *Store) ListConversations(userID int64) ([]ConversationSummary, error) {
	now := nowSec()

	// 1. Load conversation meta (pin/mute/hidden) in 1 query
	type cMeta struct{ pinned, muted, hidden bool }
	metas := make(map[string]cMeta)
	if mrows, err := s.db.Query(`SELECT target_type, target_id, pinned, muted, hidden FROM user_conversations WHERE user_id=?`, userID); err == nil {
		for mrows.Next() {
			var tt string
			var tid int64
			var p, m, h int
			if err := mrows.Scan(&tt, &tid, &p, &m, &h); err == nil {
				metas[fmt.Sprintf("%s:%d", tt, tid)] = cMeta{p != 0, m != 0, h != 0}
			}
		}
		_ = mrows.Close()
	}
	getMeta := func(tt string, tid int64) cMeta {
		return metas[fmt.Sprintf("%s:%d", tt, tid)]
	}

	// 2. Load own read cursors & peer DM read receipts in 2 single queries (eliminates 2*N queries)
	ownCursors := make(map[string]int64)
	if crows, err := s.db.Query(`SELECT target_type, target_id, last_read_msg_id FROM read_cursors WHERE user_id=?`, userID); err == nil {
		for crows.Next() {
			var tt string
			var tid, cur int64
			if err := crows.Scan(&tt, &tid, &cur); err == nil {
				ownCursors[fmt.Sprintf("%s:%d", tt, tid)] = cur
			}
		}
		_ = crows.Close()
	}
	peerReadIDs := make(map[int64]int64)
	if prows, err := s.db.Query(`SELECT user_id, last_read_msg_id FROM read_cursors WHERE target_type='dm' AND target_id=?`, userID); err == nil {
		for prows.Next() {
			var peerUID, cur int64
			if err := prows.Scan(&peerUID, &cur); err == nil {
				peerReadIDs[peerUID] = cur
			}
		}
		_ = prows.Close()
	}

	// 3. Load groups & friends
	groups, err := s.ListUserGroups(userID)
	if err != nil {
		return nil, err
	}
	friends, err := s.ListFriends(userID)
	if err != nil {
		return nil, err
	}

	// 4. Batch-load latest message IDs for all user groups in 1 query
	groupLastIDs := make(map[int64]int64, len(groups))
	if len(groups) > 0 {
		ph := make([]string, len(groups))
		args := make([]any, 0, len(groups)+1)
		args = append(args, now)
		for i, g := range groups {
			ph[i] = "?"
			args = append(args, g.ID)
		}
		q := fmt.Sprintf(
			`SELECT target_id, MAX(id) FROM messages
			 WHERE target_type='group' AND expires_at > ? AND target_id IN (%s)
			 GROUP BY target_id`,
			strings.Join(ph, ","),
		)
		if rows, err := s.db.Query(q, args...); err == nil {
			for rows.Next() {
				var gid, mid int64
				if err := rows.Scan(&gid, &mid); err == nil {
					groupLastIDs[gid] = mid
				}
			}
			_ = rows.Close()
		}
	}

	// 5. Batch-load latest message IDs for all DMs involving userID in 1 query
	dmLastIDs := make(map[int64]int64, len(friends))
	if len(friends) > 0 {
		if rows, err := s.db.Query(
			`SELECT CASE WHEN sender_id=? THEN target_id ELSE sender_id END AS peer_id, MAX(id)
			 FROM messages
			 WHERE target_type='dm' AND expires_at > ? AND (sender_id=? OR target_id=?)
			 GROUP BY peer_id`,
			userID, now, userID, userID,
		); err == nil {
			for rows.Next() {
				var peerID, mid int64
				if err := rows.Scan(&peerID, &mid); err == nil {
					dmLastIDs[peerID] = mid
				}
			}
			_ = rows.Close()
		}
	}

	// 6. Batch-fetch all latest messages in 1 query
	lastMsgIDs := make([]int64, 0, len(groupLastIDs)+len(dmLastIDs))
	for _, g := range groups {
		if mid := groupLastIDs[g.ID]; mid > 0 {
			lastMsgIDs = append(lastMsgIDs, mid)
		}
	}
	for _, f := range friends {
		if mid := dmLastIDs[f.UserID]; mid > 0 {
			lastMsgIDs = append(lastMsgIDs, mid)
		}
	}
	msgByID, err := s.GetMessagesByIDs(lastMsgIDs)
	if err != nil {
		msgByID = map[int64]Message{}
	}

	// 7. Batch-compute unread counts ONLY for conversations whose latest message exceeds own cursor
	groupUnreads := make(map[int64]int)
	var unreadGroupIDs []int64
	for _, g := range groups {
		if mid := groupLastIDs[g.ID]; mid > 0 && mid > ownCursors[fmt.Sprintf("group:%d", g.ID)] {
			unreadGroupIDs = append(unreadGroupIDs, g.ID)
		}
	}
	if len(unreadGroupIDs) > 0 {
		ph := make([]string, len(unreadGroupIDs))
		args := make([]any, 0, len(unreadGroupIDs)+3)
		args = append(args, userID, now, userID)
		for i, gid := range unreadGroupIDs {
			ph[i] = "?"
			args = append(args, gid)
		}
		q := fmt.Sprintf(
			`SELECT m.target_id, COUNT(*)
			 FROM messages m
			 LEFT JOIN read_cursors rc ON rc.user_id=? AND rc.target_type='group' AND rc.target_id=m.target_id
			 WHERE m.target_type='group' AND m.expires_at > ? AND m.recalled = 0 AND NOT (m.sender_kind='user' AND m.sender_id=?)
			   AND m.target_id IN (%s) AND m.id > COALESCE(rc.last_read_msg_id, 0)
			 GROUP BY m.target_id`,
			strings.Join(ph, ","),
		)
		if rows, err := s.db.Query(q, args...); err == nil {
			for rows.Next() {
				var gid int64
				var cnt int
				if err := rows.Scan(&gid, &cnt); err == nil {
					groupUnreads[gid] = cnt
				}
			}
			_ = rows.Close()
		}
	}

	dmUnreads := make(map[int64]int)
	var unreadPeerIDs []int64
	for _, f := range friends {
		if mid := dmLastIDs[f.UserID]; mid > 0 && mid > ownCursors[fmt.Sprintf("dm:%d", f.UserID)] {
			unreadPeerIDs = append(unreadPeerIDs, f.UserID)
		}
	}
	if len(unreadPeerIDs) > 0 {
		ph := make([]string, len(unreadPeerIDs))
		args := make([]any, 0, len(unreadPeerIDs)+3)
		args = append(args, userID, now, userID)
		for i, pid := range unreadPeerIDs {
			ph[i] = "?"
			args = append(args, pid)
		}
		q := fmt.Sprintf(
			`SELECT m.sender_id, COUNT(*)
			 FROM messages m
			 LEFT JOIN read_cursors rc ON rc.user_id=? AND rc.target_type='dm' AND rc.target_id=m.sender_id
			 WHERE m.target_type='dm' AND m.expires_at > ? AND m.recalled = 0 AND m.sender_kind='user' AND m.target_id=?
			   AND m.sender_id IN (%s) AND m.id > COALESCE(rc.last_read_msg_id, 0)
			 GROUP BY m.sender_id`,
			strings.Join(ph, ","),
		)
		if rows, err := s.db.Query(q, args...); err == nil {
			for rows.Next() {
				var pid int64
				var cnt int
				if err := rows.Scan(&pid, &cnt); err == nil {
					dmUnreads[pid] = cnt
				}
			}
			_ = rows.Close()
		}
	}

	// 8. Assemble ConversationSummary slice
	list := make([]ConversationSummary, 0, len(groups)+len(friends))
	for _, g := range groups {
		cm := getMeta("group", g.ID)
		cs := ConversationSummary{
			TargetType:  "group",
			TargetID:    g.ID,
			Title:       g.Name,
			AvatarURL:   g.AvatarURL,
			Subtitle:    g.Description,
			MemberCount: g.MemberCount,
			GroupNo:     g.GroupNo,
			Pinned:      cm.pinned,
			Muted:       cm.muted,
			UnreadCount: groupUnreads[g.ID],
		}
		if mid := groupLastIDs[g.ID]; mid > 0 {
			if m, ok := msgByID[mid]; ok {
				cp := m
				cs.LastMessage = &cp
			}
		}
		list = append(list, cs)
	}
	for _, f := range friends {
		cm := getMeta("dm", f.UserID)
		title := f.Nickname
		if strings.TrimSpace(f.Remark) != "" {
			title = f.Remark
		}
		cs := ConversationSummary{
			TargetType:  "dm",
			TargetID:    f.UserID,
			Title:       title,
			AvatarURL:   f.AvatarURL,
			Subtitle:    f.Signature,
			StatusPref:  f.StatusPref,
			Pinned:      cm.pinned,
			Muted:       cm.muted,
			PeerReadID:  peerReadIDs[f.UserID],
			UnreadCount: dmUnreads[f.UserID],
		}
		if mid := dmLastIDs[f.UserID]; mid > 0 {
			if m, ok := msgByID[mid]; ok {
				cp := m
				cs.LastMessage = &cp
			}
		}
		list = append(list, cs)
	}

	return list, nil
}

func (s *Store) ClearGroupMessages(groupID int64) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM messages WHERE target_type='group' AND target_id=?`, groupID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
