package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"time"
)

var (
	ErrAlreadyCheckedIn = errors.New("already checked in today")
	ErrPollClosed       = errors.New("poll is closed or expired")
	ErrRaffleClosed     = errors.New("raffle is not open")
)

/* ---------------- Group Check-in ---------------- */

type CheckinEntry struct {
	GroupID      int64  `json:"group_id"`
	UserID       int64  `json:"user_id"`
	Nickname     string `json:"nickname"`
	AvatarURL    string `json:"avatar_url"`
	CheckinDate  string `json:"checkin_date"`
	Streak       int    `json:"streak"`
	TotalDays    int    `json:"total_days"`
	Points       int    `json:"points"`
	EarnedPoints int    `json:"earned_points"`
	Note         string `json:"note"`
	CreatedAt    int64  `json:"created_at"`
}

type CheckinRankItem struct {
	UserID     int64  `json:"user_id"`
	Nickname   string `json:"nickname"`
	AvatarURL  string `json:"avatar_url"`
	TotalDays  int    `json:"total_days"`
	Streak     int    `json:"streak"`
	Points     int    `json:"points"`
	LastDate   string `json:"last_date"`
}

type CheckinOverview struct {
	Today       string            `json:"today"`
	CheckedIn   bool              `json:"checked_in"`
	MyStats     *CheckinRankItem  `json:"my_stats"`
	TodayList   []CheckinEntry    `json:"today_list"`
	Leaderboard []CheckinRankItem `json:"leaderboard"`
}

type CheckinCardView struct {
	GroupID          int64          `json:"group_id"`
	Date             string         `json:"date"`
	MessageID        int64          `json:"message_id"`
	TotalMembers     int            `json:"total_members"`
	CheckedInCount   int            `json:"checked_in_count"`
	CheckedInUserIDs []int64        `json:"checked_in_user_ids"`
	RecentUsers      []CheckinEntry `json:"recent_users"`
}

func todayDateStr(t time.Time) string {
	return t.Format("2006-01-02")
}

// ClaimDailyCheckinCard atomically reserves today's single check-in card slot for a group.
// If a valid (non-recalled, non-expired) card message already exists today, shouldCreate is false.
func (s *Store) ClaimDailyCheckinCard(groupID int64) (date string, existingMsgID int64, shouldCreate bool, err error) {
	now := time.Now()
	today := todayDateStr(now)
	nowUnix := now.Unix()

	tx, err := s.db.Begin()
	if err != nil {
		return today, 0, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var msgID, createdAt int64
	qErr := tx.QueryRow(
		`SELECT message_id, created_at FROM group_checkin_cards WHERE group_id=? AND checkin_date=?`,
		groupID, today,
	).Scan(&msgID, &createdAt)
	if qErr == nil {
		if msgID > 0 {
			var alive int
			mErr := tx.QueryRow(
				`SELECT 1 FROM messages WHERE id=? AND target_type='group' AND target_id=? AND recalled=0 AND expires_at>?`,
				msgID, groupID, nowUnix,
			).Scan(&alive)
			if mErr == nil {
				if err := tx.Commit(); err != nil {
					return today, 0, false, err
				}
				return today, msgID, false, nil
			}
		} else if nowUnix-createdAt < 10 {
			// Another goroutine is currently inserting today's card.
			if err := tx.Commit(); err != nil {
				return today, 0, false, err
			}
			return today, 0, false, nil
		}
		if _, err := tx.Exec(`DELETE FROM group_checkin_cards WHERE group_id=? AND checkin_date=?`, groupID, today); err != nil {
			return today, 0, false, err
		}
	} else if !errors.Is(qErr, sql.ErrNoRows) {
		return today, 0, false, qErr
	}

	if _, err := tx.Exec(
		`INSERT INTO group_checkin_cards (group_id, checkin_date, message_id, created_at) VALUES (?, ?, 0, ?)`,
		groupID, today, nowUnix,
	); err != nil {
		return today, 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return today, 0, false, err
	}
	return today, 0, true, nil
}

func (s *Store) SetDailyCheckinCardMessageID(groupID int64, date string, msgID int64) {
	_, _ = s.db.Exec(
		`UPDATE group_checkin_cards SET message_id=? WHERE group_id=? AND checkin_date=?`,
		msgID, groupID, date,
	)
}

func (s *Store) ReleaseDailyCheckinCard(groupID int64, date string) {
	_, _ = s.db.Exec(
		`DELETE FROM group_checkin_cards WHERE group_id=? AND checkin_date=? AND message_id=0`,
		groupID, date,
	)
}

func (s *Store) ClearDailyCheckinCards(groupID int64) {
	_, _ = s.db.Exec(`DELETE FROM group_checkin_cards WHERE group_id=?`, groupID)
}

func (s *Store) GetBuiltinBotID(groupID int64) *int64 {
	var id int64
	if err := s.db.QueryRow(
		`SELECT id FROM group_bots WHERE group_id=? AND is_builtin=1 AND enabled=1 ORDER BY id ASC LIMIT 1`,
		groupID,
	).Scan(&id); err == nil && id > 0 {
		return &id
	}
	return nil
}

func (s *Store) GetDailyCheckinCard(groupID int64, date string) (*CheckinCardView, error) {
	if date == "" {
		date = todayDateStr(time.Now())
	}
	card := &CheckinCardView{
		GroupID:          groupID,
		Date:             date,
		CheckedInUserIDs: []int64{},
		RecentUsers:      []CheckinEntry{},
	}
	_ = s.db.QueryRow(
		`SELECT message_id FROM group_checkin_cards WHERE group_id=? AND checkin_date=?`,
		groupID, date,
	).Scan(&card.MessageID)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM group_members WHERE group_id=?`, groupID).Scan(&card.TotalMembers)

	rows, err := s.db.Query(
		`SELECT c.group_id, c.user_id, COALESCE(u.nickname, '成员'), COALESCE(u.avatar_url, ''),
		        c.checkin_date, c.streak, c.total_days, c.points, c.earned_points, c.note, c.created_at
		 FROM group_checkins c LEFT JOIN users u ON u.id = c.user_id
		 WHERE c.group_id = ? AND c.checkin_date = ?
		 ORDER BY c.created_at DESC`, groupID, date,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e CheckinEntry
		if err := rows.Scan(&e.GroupID, &e.UserID, &e.Nickname, &e.AvatarURL, &e.CheckinDate,
			&e.Streak, &e.TotalDays, &e.Points, &e.EarnedPoints, &e.Note, &e.CreatedAt); err == nil {
			card.CheckedInUserIDs = append(card.CheckedInUserIDs, e.UserID)
			if len(card.RecentUsers) < 8 {
				card.RecentUsers = append(card.RecentUsers, e)
			}
		}
	}
	card.CheckedInCount = len(card.CheckedInUserIDs)
	return card, nil
}

func (s *Store) DoGroupCheckin(groupID, userID int64, note string) (*CheckinEntry, error) {
	now := time.Now()
	today := todayDateStr(now)
	yesterday := todayDateStr(now.AddDate(0, 0, -1))

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRow(
		`SELECT 1 FROM group_checkins WHERE group_id=? AND user_id=? AND checkin_date=?`,
		groupID, userID, today,
	).Scan(&exists); err == nil {
		return nil, ErrAlreadyCheckedIn
	}

	var prevDate string
	var prevStreak, prevTotal, prevPoints int
	prevErr := tx.QueryRow(
		`SELECT checkin_date, streak, total_days, points FROM group_checkins
		 WHERE group_id=? AND user_id=? ORDER BY checkin_date DESC LIMIT 1`,
		groupID, userID,
	).Scan(&prevDate, &prevStreak, &prevTotal, &prevPoints)

	streak := 1
	totalDays := 1
	points := 0
	if prevErr == nil {
		totalDays = prevTotal + 1
		points = prevPoints
		if prevDate == yesterday {
			streak = prevStreak + 1
		}
	}
	var ledgerPoints int
	if err := tx.QueryRow(`SELECT points FROM group_member_points WHERE group_id=? AND user_id=?`, groupID, userID).Scan(&ledgerPoints); err == nil {
		points = ledgerPoints
	}
	bonus := streak
	if bonus > 7 {
		bonus = 7
	}
	earned := 10 + bonus*2
	points += earned

	ts := now.Unix()
	if _, err := tx.Exec(
		`INSERT INTO group_checkins (group_id, user_id, checkin_date, streak, total_days, points, earned_points, note, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		groupID, userID, today, streak, totalDays, points, earned, note, ts,
	); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, ErrAlreadyCheckedIn
		}
		return nil, err
	}
	if _, err := tx.Exec(
		`INSERT INTO group_member_points (group_id, user_id, points, updated_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(group_id, user_id) DO UPDATE SET points = excluded.points, updated_at = excluded.updated_at`,
		groupID, userID, points, ts,
	); err != nil {
		return nil, err
	}
	_, _ = tx.Exec(
		`INSERT INTO group_point_logs (group_id, user_id, delta, balance_after, reason, source, operator_type, operator_id, operator_name, idempotency_key, created_at)
		 VALUES (?, ?, ?, ?, ?, 'checkin', 'system', 0, '每日签到', '', ?)`,
		groupID, userID, earned, points, "每日群签到奖励", ts,
	)
	if err := tx.Commit(); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, ErrAlreadyCheckedIn
		}
		return nil, err
	}

	var nick, av string
	_ = s.db.QueryRow(`SELECT nickname, avatar_url FROM users WHERE id=?`, userID).Scan(&nick, &av)
	return &CheckinEntry{
		GroupID:      groupID,
		UserID:       userID,
		Nickname:     nick,
		AvatarURL:    av,
		CheckinDate:  today,
		Streak:       streak,
		TotalDays:    totalDays,
		Points:       points,
		EarnedPoints: earned,
		Note:         note,
		CreatedAt:    ts,
	}, nil
}

func (s *Store) GetGroupCheckinOverview(groupID, viewerID int64) (*CheckinOverview, error) {
	today := todayDateStr(time.Now())
	ov := &CheckinOverview{
		Today:       today,
		TodayList:   []CheckinEntry{},
		Leaderboard: []CheckinRankItem{},
	}

	rows, err := s.db.Query(
		`SELECT c.group_id, c.user_id, COALESCE(u.nickname, '成员'), COALESCE(u.avatar_url, ''),
		        c.checkin_date, c.streak, c.total_days, c.points, c.earned_points, c.note, c.created_at
		 FROM group_checkins c LEFT JOIN users u ON u.id = c.user_id
		 WHERE c.group_id = ? AND c.checkin_date = ?
		 ORDER BY c.created_at ASC`, groupID, today,
	)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var e CheckinEntry
		if err := rows.Scan(&e.GroupID, &e.UserID, &e.Nickname, &e.AvatarURL, &e.CheckinDate,
			&e.Streak, &e.TotalDays, &e.Points, &e.EarnedPoints, &e.Note, &e.CreatedAt); err == nil {
			if e.UserID == viewerID {
				ov.CheckedIn = true
			}
			ov.TodayList = append(ov.TodayList, e)
		}
	}
	_ = rows.Close()

	// Leaderboard using unified group_member_points merged with check-in stats
	lbRows, err := s.db.Query(
		`SELECT gm.user_id, COALESCE(u.nickname, '成员'), COALESCE(u.avatar_url, ''),
		        COALESCE(lc.total_days, 0), COALESCE(lc.streak, 0),
		        COALESCE(p.points, lc.points, 0) AS pts, COALESCE(lc.checkin_date, '')
		 FROM group_members gm
		 LEFT JOIN users u ON u.id = gm.user_id
		 LEFT JOIN group_member_points p ON p.group_id = gm.group_id AND p.user_id = gm.user_id
		 LEFT JOIN (
		   SELECT c.group_id, c.user_id, c.total_days, c.streak, c.points, c.checkin_date
		   FROM group_checkins c
		   JOIN (
		     SELECT group_id, user_id, MAX(checkin_date) AS max_date FROM group_checkins WHERE group_id = ? GROUP BY group_id, user_id
		   ) latest ON latest.group_id = c.group_id AND latest.user_id = c.user_id AND latest.max_date = c.checkin_date
		 ) lc ON lc.group_id = gm.group_id AND lc.user_id = gm.user_id
		 WHERE gm.group_id = ? AND (p.user_id IS NOT NULL OR lc.user_id IS NOT NULL)
		 ORDER BY pts DESC, COALESCE(lc.streak, 0) DESC, gm.user_id ASC LIMIT 20`, groupID, groupID,
	)
	if err == nil {
		for lbRows.Next() {
			var item CheckinRankItem
			if err := lbRows.Scan(&item.UserID, &item.Nickname, &item.AvatarURL, &item.TotalDays, &item.Streak, &item.Points, &item.LastDate); err == nil {
				if item.UserID == viewerID {
					cp := item
					ov.MyStats = &cp
				}
				ov.Leaderboard = append(ov.Leaderboard, item)
			}
		}
		_ = lbRows.Close()
	}
	// If viewer has points or checked in before but ranks outside Top 20, still return their own stats
	if ov.MyStats == nil && viewerID > 0 {
		var mine CheckinRankItem
		if err := s.db.QueryRow(
			`SELECT gm.user_id, COALESCE(u.nickname, '成员'), COALESCE(u.avatar_url, ''),
			        COALESCE(lc.total_days, 0), COALESCE(lc.streak, 0),
			        COALESCE(p.points, lc.points, 0), COALESCE(lc.checkin_date, '')
			 FROM group_members gm
			 LEFT JOIN users u ON u.id = gm.user_id
			 LEFT JOIN group_member_points p ON p.group_id = gm.group_id AND p.user_id = gm.user_id
			 LEFT JOIN (
			   SELECT c.group_id, c.user_id, c.total_days, c.streak, c.points, c.checkin_date
			   FROM group_checkins c
			   WHERE c.group_id = ? AND c.user_id = ?
			   ORDER BY c.checkin_date DESC LIMIT 1
			 ) lc ON lc.group_id = gm.group_id AND lc.user_id = gm.user_id
			 WHERE gm.group_id = ? AND gm.user_id = ? AND (p.user_id IS NOT NULL OR lc.user_id IS NOT NULL)`,
			groupID, viewerID, groupID, viewerID,
		).Scan(&mine.UserID, &mine.Nickname, &mine.AvatarURL, &mine.TotalDays, &mine.Streak, &mine.Points, &mine.LastDate); err == nil {
			ov.MyStats = &mine
		}
	}
	return ov, nil
}

/* ---------------- Persistent Group Polls ---------------- */

type GroupPollOptionView struct {
	Index      int      `json:"index"`
	Text       string   `json:"text"`
	Votes      []int64  `json:"votes"`
	VoterNames []string `json:"voter_names,omitempty"`
}

type GroupPollView struct {
	ID          string                `json:"id"`
	GroupID     int64                 `json:"group_id"`
	CreatorID   int64                 `json:"creator_id"`
	CreatorName string                `json:"creator_name"`
	Question    string                `json:"question"`
	Options     []GroupPollOptionView `json:"options"`
	MultiSelect bool                  `json:"multi_select"`
	Anonymous   bool                  `json:"anonymous"`
	Closed      bool                  `json:"closed"`
	ExpiresAt   *int64                `json:"expires_at,omitempty"`
	MessageID   int64                 `json:"message_id"`
	TotalVoters int                   `json:"total_voters"`
	CreatedAt   int64                 `json:"created_at"`
}

func (s *Store) CreateGroupPoll(id string, groupID, creatorID int64, question string, options []string, multiSelect, anonymous bool, expiresAt *int64) (*GroupPollView, error) {
	optsBytes, _ := json.Marshal(options)
	mInt, aInt := 0, 0
	if multiSelect {
		mInt = 1
	}
	if anonymous {
		aInt = 1
	}
	now := nowSec()
	_, err := s.db.Exec(
		`INSERT INTO group_polls (id, group_id, creator_id, question, options_json, multi_select, anonymous, closed, expires_at, message_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, 0, ?)`,
		id, groupID, creatorID, question, string(optsBytes), mInt, aInt, expiresAt, now,
	)
	if err != nil {
		return nil, err
	}
	return s.GetGroupPollByID(id)
}

func (s *Store) SetGroupPollMessageID(pollID string, msgID int64) {
	_, _ = s.db.Exec(`UPDATE group_polls SET message_id=? WHERE id=?`, msgID, pollID)
}

func (s *Store) GetGroupPollByID(pollID string) (*GroupPollView, error) {
	var p GroupPollView
	var optsJSON string
	var multiInt, anonInt, closedInt int
	var exp sql.NullInt64
	err := s.db.QueryRow(
		`SELECT p.id, p.group_id, p.creator_id, COALESCE(u.nickname, '成员'), p.question, p.options_json,
		        p.multi_select, p.anonymous, p.closed, p.expires_at, p.message_id, p.created_at
		 FROM group_polls p LEFT JOIN users u ON u.id = p.creator_id
		 WHERE p.id = ?`, pollID,
	).Scan(&p.ID, &p.GroupID, &p.CreatorID, &p.CreatorName, &p.Question, &optsJSON,
		&multiInt, &anonInt, &closedInt, &exp, &p.MessageID, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.MultiSelect = multiInt != 0
	p.Anonymous = anonInt != 0
	p.Closed = closedInt != 0
	if exp.Valid {
		v := exp.Int64
		p.ExpiresAt = &v
		if v <= nowSec() {
			p.Closed = true
		}
	}

	var texts []string
	_ = json.Unmarshal([]byte(optsJSON), &texts)
	p.Options = make([]GroupPollOptionView, len(texts))
	for i, txt := range texts {
		p.Options[i] = GroupPollOptionView{Index: i, Text: txt, Votes: []int64{}}
	}

	voterSet := make(map[int64]bool)
	vRows, err := s.db.Query(
		`SELECT v.user_id, COALESCE(u.nickname, '成员'), v.option_index
		 FROM group_poll_votes v LEFT JOIN users u ON u.id = v.user_id
		 WHERE v.poll_id = ? ORDER BY v.created_at ASC`, pollID,
	)
	if err == nil {
		for vRows.Next() {
			var uid int64
			var nick string
			var idx int
			if err := vRows.Scan(&uid, &nick, &idx); err == nil && idx >= 0 && idx < len(p.Options) {
				p.Options[idx].Votes = append(p.Options[idx].Votes, uid)
				if !p.Anonymous {
					p.Options[idx].VoterNames = append(p.Options[idx].VoterNames, nick)
				}
				voterSet[uid] = true
			}
		}
		_ = vRows.Close()
	}
	p.TotalVoters = len(voterSet)
	return &p, nil
}

// SanitizeForViewer returns a copy of GroupPollView safe for delivery to viewerID (or 0 for shared broadcast/storage).
// For anonymous polls, voter_names are stripped and other users' user_ids in Votes are masked to -1 so vote counts stay
// exact without revealing who voted for which option.
func (p *GroupPollView) SanitizeForViewer(viewerID int64) *GroupPollView {
	if p == nil || !p.Anonymous {
		return p
	}
	cp := *p
	cp.Options = make([]GroupPollOptionView, len(p.Options))
	for i, opt := range p.Options {
		masked := make([]int64, len(opt.Votes))
		for j, uid := range opt.Votes {
			if viewerID > 0 && uid == viewerID {
				masked[j] = uid
			} else {
				masked[j] = -1
			}
		}
		cp.Options[i] = GroupPollOptionView{
			Index:      opt.Index,
			Text:       opt.Text,
			Votes:      masked,
			VoterNames: nil,
		}
	}
	return &cp
}

func (s *Store) ListGroupPolls(groupID int64) ([]GroupPollView, error) {
	rows, err := s.db.Query(`SELECT id FROM group_polls WHERE group_id=? ORDER BY created_at DESC LIMIT 30`, groupID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	out := make([]GroupPollView, 0, len(ids))
	for _, id := range ids {
		if p, err := s.GetGroupPollByID(id); err == nil {
			out = append(out, *p)
		}
	}
	return out, nil
}

func (s *Store) VoteGroupPoll(pollID string, userID int64, optionIndices []int) (*GroupPollView, error) {
	p, err := s.GetGroupPollByID(pollID)
	if err != nil {
		return nil, err
	}
	if p.Closed {
		return nil, ErrPollClosed
	}
	if len(optionIndices) == 0 {
		return nil, errors.New("empty options")
	}
	if !p.MultiSelect {
		optionIndices = optionIndices[:1]
	}
	seen := make(map[int]bool)
	var clean []int
	for _, idx := range optionIndices {
		if idx >= 0 && idx < len(p.Options) && !seen[idx] {
			seen[idx] = true
			clean = append(clean, idx)
		}
	}
	if len(clean) == 0 {
		return nil, errors.New("invalid options")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// Re-check closed/expired state inside transaction to prevent TOCTOU race with CloseGroupPoll
	var closedInt int
	var exp sql.NullInt64
	if err := tx.QueryRow(`SELECT closed, expires_at FROM group_polls WHERE id=?`, pollID).Scan(&closedInt, &exp); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	now := nowSec()
	if closedInt != 0 || (exp.Valid && exp.Int64 <= now) {
		return nil, ErrPollClosed
	}
	if _, err := tx.Exec(`DELETE FROM group_poll_votes WHERE poll_id=? AND user_id=?`, pollID, userID); err != nil {
		return nil, err
	}
	for _, idx := range clean {
		if _, err := tx.Exec(`INSERT INTO group_poll_votes (poll_id, user_id, option_index, created_at) VALUES (?, ?, ?, ?)`, pollID, userID, idx, now); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetGroupPollByID(pollID)
}

func (s *Store) CloseGroupPoll(pollID string) (*GroupPollView, error) {
	if _, err := s.db.Exec(`UPDATE group_polls SET closed=1 WHERE id=?`, pollID); err != nil {
		return nil, err
	}
	return s.GetGroupPollByID(pollID)
}

/* ---------------- Group Raffles (Giveaways) ---------------- */

type RaffleParticipant struct {
	UserID    int64  `json:"user_id"`
	Nickname  string `json:"nickname"`
	AvatarURL string `json:"avatar_url"`
}

type GroupRaffleView struct {
	ID           string              `json:"id"`
	GroupID      int64               `json:"group_id"`
	CreatorID    int64               `json:"creator_id"`
	CreatorName  string              `json:"creator_name"`
	Title        string              `json:"title"`
	Prize        string              `json:"prize"`
	WinnerCount  int                 `json:"winner_count"`
	Status       string              `json:"status"` // open | drawn | cancelled
	Winners      []RaffleParticipant `json:"winners"`
	Participants []RaffleParticipant `json:"participants"`
	EntryCount   int                 `json:"entry_count"`
	MessageID    int64               `json:"message_id"`
	CreatedAt    int64               `json:"created_at"`
	DrawnAt      *int64              `json:"drawn_at,omitempty"`
}

func (s *Store) CreateGroupRaffle(id string, groupID, creatorID int64, title, prize string, winnerCount int) (*GroupRaffleView, error) {
	if winnerCount < 1 {
		winnerCount = 1
	}
	if winnerCount > 20 {
		winnerCount = 20
	}
	now := nowSec()
	_, err := s.db.Exec(
		`INSERT INTO group_raffles (id, group_id, creator_id, title, prize, winner_count, status, winners_json, message_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, 'open', '[]', 0, ?)`,
		id, groupID, creatorID, title, prize, winnerCount, now,
	)
	if err != nil {
		return nil, err
	}
	return s.GetGroupRaffleByID(id)
}

func (s *Store) SetGroupRaffleMessageID(raffleID string, msgID int64) {
	_, _ = s.db.Exec(`UPDATE group_raffles SET message_id=? WHERE id=?`, msgID, raffleID)
}

func (s *Store) GetGroupRaffleByID(raffleID string) (*GroupRaffleView, error) {
	var r GroupRaffleView
	var winnersJSON string
	var drawnAt sql.NullInt64
	err := s.db.QueryRow(
		`SELECT r.id, r.group_id, r.creator_id, COALESCE(u.nickname, '成员'), r.title, r.prize,
		        r.winner_count, r.status, r.winners_json, r.message_id, r.created_at, r.drawn_at
		 FROM group_raffles r LEFT JOIN users u ON u.id = r.creator_id
		 WHERE r.id = ?`, raffleID,
	).Scan(&r.ID, &r.GroupID, &r.CreatorID, &r.CreatorName, &r.Title, &r.Prize,
		&r.WinnerCount, &r.Status, &winnersJSON, &r.MessageID, &r.CreatedAt, &drawnAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if drawnAt.Valid {
		v := drawnAt.Int64
		r.DrawnAt = &v
	}
	r.Winners = []RaffleParticipant{}
	_ = json.Unmarshal([]byte(winnersJSON), &r.Winners)
	r.Participants = []RaffleParticipant{}

	rows, err := s.db.Query(
		`SELECT e.user_id, COALESCE(u.nickname, '成员'), COALESCE(u.avatar_url, '')
		 FROM group_raffle_entries e LEFT JOIN users u ON u.id = e.user_id
		 WHERE e.raffle_id = ? ORDER BY e.created_at ASC`, raffleID,
	)
	if err == nil {
		for rows.Next() {
			var p RaffleParticipant
			if rows.Scan(&p.UserID, &p.Nickname, &p.AvatarURL) == nil {
				r.Participants = append(r.Participants, p)
			}
		}
		_ = rows.Close()
	}
	r.EntryCount = len(r.Participants)
	return &r, nil
}

func (s *Store) ListGroupRaffles(groupID int64) ([]GroupRaffleView, error) {
	rows, err := s.db.Query(`SELECT id FROM group_raffles WHERE group_id=? ORDER BY created_at DESC LIMIT 30`, groupID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	out := make([]GroupRaffleView, 0, len(ids))
	for _, id := range ids {
		if r, err := s.GetGroupRaffleByID(id); err == nil {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (s *Store) JoinGroupRaffle(raffleID string, userID int64) (*GroupRaffleView, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var status string
	if err := tx.QueryRow(`SELECT status FROM group_raffles WHERE id=?`, raffleID).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if status != "open" {
		return nil, ErrRaffleClosed
	}
	if _, err := tx.Exec(
		`INSERT OR IGNORE INTO group_raffle_entries (raffle_id, user_id, created_at) VALUES (?, ?, ?)`,
		raffleID, userID, nowSec(),
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetGroupRaffleByID(raffleID)
}

// DrawGroupRaffle performs an atomic, cryptographically fair Fisher-Yates shuffle using crypto/rand.
func (s *Store) DrawGroupRaffle(raffleID string) (*GroupRaffleView, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var status string
	var winnerCount int
	if err := tx.QueryRow(`SELECT status, winner_count FROM group_raffles WHERE id=?`, raffleID).Scan(&status, &winnerCount); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if status != "open" {
		return nil, ErrRaffleClosed
	}

	rows, err := tx.Query(
		`SELECT e.user_id, COALESCE(u.nickname, '成员'), COALESCE(u.avatar_url, '')
		 FROM group_raffle_entries e LEFT JOIN users u ON u.id = e.user_id
		 WHERE e.raffle_id = ? ORDER BY e.created_at ASC`, raffleID,
	)
	if err != nil {
		return nil, err
	}
	var pool []RaffleParticipant
	for rows.Next() {
		var p RaffleParticipant
		if rows.Scan(&p.UserID, &p.Nickname, &p.AvatarURL) == nil {
			pool = append(pool, p)
		}
	}
	_ = rows.Close()
	if len(pool) == 0 {
		return nil, errors.New("no participants")
	}

	for i := len(pool) - 1; i > 0; i-- {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return nil, err
		}
		j := int(n.Int64())
		pool[i], pool[j] = pool[j], pool[i]
	}

	k := winnerCount
	if k > len(pool) {
		k = len(pool)
	}
	winners := pool[:k]
	wb, _ := json.Marshal(winners)
	now := nowSec()
	res, err := tx.Exec(
		`UPDATE group_raffles SET status='drawn', winners_json=?, drawn_at=? WHERE id=? AND status='open'`,
		string(wb), now, raffleID,
	)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrRaffleClosed
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetGroupRaffleByID(raffleID)
}

func (s *Store) CancelGroupRaffle(raffleID string) (*GroupRaffleView, error) {
	res, err := s.db.Exec(`UPDATE group_raffles SET status='cancelled' WHERE id=? AND status='open'`, raffleID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		r, gErr := s.GetGroupRaffleByID(raffleID)
		if gErr != nil {
			return nil, gErr
		}
		if r.Status != "open" {
			return nil, ErrRaffleClosed
		}
	}
	return s.GetGroupRaffleByID(raffleID)
}
