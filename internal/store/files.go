package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"time"
)

type FileRecord struct {
	ID           string `json:"id"`
	Scope        string `json:"scope"`       // chat_media | group_file | avatar
	TargetType   string `json:"target_type"` // dm | group | user
	TargetID     int64  `json:"target_id"`
	UploaderID   int64  `json:"uploader_id"`
	UploaderName string `json:"uploader_name,omitempty"`
	Filename     string `json:"filename"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
	SHA256       string `json:"sha256"`
	StorageName  string `json:"-"`
	Folder       string `json:"folder"`
	Pinned       bool   `json:"pinned"`
	Downloads    int    `json:"downloads"`
	ExpiresAt    *int64 `json:"expires_at"`
	CreatedAt    int64  `json:"created_at"`
	URL          string `json:"url,omitempty"`
}

type CleanupResult struct {
	DeletedMessages int64 `json:"deleted_messages"`
	DeletedFiles    int64 `json:"deleted_files"`
	DeletedSessions int64 `json:"deleted_sessions"`
	FreedBytes      int64 `json:"freed_bytes"`
	Timestamp       int64 `json:"timestamp"`
}

type StorageStats struct {
	MessageCount      int64  `json:"message_count"`
	OldestMsgExpires  *int64 `json:"oldest_msg_expires"`
	ChatMediaCount    int64  `json:"chat_media_count"`
	ChatMediaBytes    int64  `json:"chat_media_bytes"`
	GroupFileCount    int64  `json:"group_file_count"`
	GroupFileBytes    int64  `json:"group_file_bytes"`
	AvatarCount       int64  `json:"avatar_count"`
	AvatarBytes       int64  `json:"avatar_bytes"`
	OldestFileExpires *int64 `json:"oldest_file_expires"`
	UserCount         int64  `json:"user_count"`
	GroupCount        int64  `json:"group_count"`
}

func (s *Store) InsertFile(rec *FileRecord) error {
	pinnedInt := 0
	if rec.Pinned {
		pinnedInt = 1
	}
	_, err := s.db.Exec(
		`INSERT INTO files (id, scope, target_type, target_id, uploader_id, filename, mime_type, size_bytes, sha256, storage_name, folder, pinned, downloads, expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		rec.ID, rec.Scope, rec.TargetType, rec.TargetID, rec.UploaderID, rec.Filename, rec.MimeType, rec.SizeBytes, rec.SHA256, rec.StorageName, rec.Folder, pinnedInt, rec.ExpiresAt, rec.CreatedAt,
	)
	return err
}

func (s *Store) GetFileByID(id string) (*FileRecord, error) {
	var f FileRecord
	var pinned int
	var exp sql.NullInt64
	err := s.db.QueryRow(
		`SELECT f.id, f.scope, f.target_type, f.target_id, f.uploader_id, COALESCE(u.nickname, ''),
		        f.filename, f.mime_type, f.size_bytes, f.sha256, f.storage_name, f.folder, f.pinned, f.downloads, f.expires_at, f.created_at
		 FROM files f LEFT JOIN users u ON u.id = f.uploader_id
		 WHERE f.id = ?`, id,
	).Scan(&f.ID, &f.Scope, &f.TargetType, &f.TargetID, &f.UploaderID, &f.UploaderName,
		&f.Filename, &f.MimeType, &f.SizeBytes, &f.SHA256, &f.StorageName, &f.Folder, &pinned, &f.Downloads, &exp, &f.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	f.Pinned = pinned != 0
	if exp.Valid {
		v := exp.Int64
		f.ExpiresAt = &v
	}
	f.URL = "/api/files/" + f.ID
	return &f, err
}

func (s *Store) ListGroupFiles(groupID int64) ([]FileRecord, error) {
	now := nowSec()
	rows, err := s.db.Query(
		`SELECT f.id, f.scope, f.target_type, f.target_id, f.uploader_id, COALESCE(u.nickname, ''),
		        f.filename, f.mime_type, f.size_bytes, f.sha256, f.storage_name, f.folder, f.pinned, f.downloads, f.expires_at, f.created_at
		 FROM files f LEFT JOIN users u ON u.id = f.uploader_id
		 WHERE f.scope='group_file' AND f.target_type='group' AND f.target_id=?
		   AND (f.pinned=1 OR f.expires_at IS NULL OR f.expires_at > ?)
		 ORDER BY f.pinned DESC, f.created_at DESC`, groupID, now,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []FileRecord
	for rows.Next() {
		var f FileRecord
		var pinned int
		var exp sql.NullInt64
		if err := rows.Scan(&f.ID, &f.Scope, &f.TargetType, &f.TargetID, &f.UploaderID, &f.UploaderName,
			&f.Filename, &f.MimeType, &f.SizeBytes, &f.SHA256, &f.StorageName, &f.Folder, &pinned, &f.Downloads, &exp, &f.CreatedAt); err != nil {
			return nil, err
		}
		f.Pinned = pinned != 0
		if exp.Valid {
			v := exp.Int64
			f.ExpiresAt = &v
		}
		f.URL = "/api/files/" + f.ID
		list = append(list, f)
	}
	return list, rows.Err()
}

func (s *Store) GroupFilesUsageBytes(groupID int64) (int64, error) {
	now := nowSec()
	var total int64
	err := s.db.QueryRow(
		`SELECT COALESCE(SUM(size_bytes), 0) FROM files
		 WHERE scope='group_file' AND target_type='group' AND target_id=?
		   AND (pinned=1 OR expires_at IS NULL OR expires_at > ?)`, groupID, now,
	).Scan(&total)
	return total, err
}

func (s *Store) IncrementFileDownload(id string) {
	_, _ = s.db.Exec(`UPDATE files SET downloads = downloads + 1 WHERE id=?`, id)
}

func (s *Store) SetFilePinned(id string, pinned bool) error {
	v := 0
	if pinned {
		v = 1
	}
	_, err := s.db.Exec(`UPDATE files SET pinned=? WHERE id=?`, v, id)
	return err
}

func (s *Store) UpdateFileFolder(id, folder string) error {
	if folder == "" {
		folder = "/"
	}
	_, err := s.db.Exec(`UPDATE files SET folder=? WHERE id=?`, folder, id)
	return err
}

func (s *Store) DeleteFile(id string) (*FileRecord, error) {
	rec, err := s.GetFileByID(id)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(`DELETE FROM files WHERE id=?`, id); err != nil {
		return nil, err
	}
	if rec.StorageName != "" {
		_ = os.Remove(filepath.Join(s.filesDir, filepath.Base(rec.StorageName)))
	}
	return rec, nil
}

// CleanupExpired hard-deletes expired messages (24h), expired chat media (24h), expired group files (7d), and expired sessions.
func (s *Store) CleanupExpired() (CleanupResult, error) {
	now := nowSec()
	res := CleanupResult{Timestamp: now}

	// 1. Messages past expires_at (24h)
	rMsg, err := s.db.Exec(`DELETE FROM messages WHERE expires_at <= ?`, now)
	if err != nil {
		return res, err
	}
	res.DeletedMessages, _ = rMsg.RowsAffected()

	// 2. Expired files (unpinned)
	rows, err := s.db.Query(
		`SELECT id, storage_name, size_bytes FROM files WHERE pinned = 0 AND expires_at IS NOT NULL AND expires_at <= ?`, now,
	)
	if err != nil {
		return res, err
	}
	type deadFile struct {
		id          string
		storageName string
		size        int64
	}
	var dead []deadFile
	for rows.Next() {
		var d deadFile
		if err := rows.Scan(&d.id, &d.storageName, &d.size); err == nil {
			dead = append(dead, d)
		}
	}
	_ = rows.Close()

	for _, d := range dead {
		if _, err := s.db.Exec(`DELETE FROM files WHERE id=?`, d.id); err == nil {
			res.DeletedFiles++
			res.FreedBytes += d.size
			if d.storageName != "" {
				_ = os.Remove(filepath.Join(s.filesDir, filepath.Base(d.storageName)))
			}
		}
	}

	// 3. Orphan files in data/files/ (unreferenced in DB and older than 2 hours, e.g. from interrupted uploads)
	if entries, err := os.ReadDir(s.filesDir); err == nil && len(entries) > 0 {
		refRows, qErr := s.db.Query(`SELECT storage_name FROM files`)
		if qErr == nil {
			refs := make(map[string]struct{})
			for refRows.Next() {
				var sn string
				if refRows.Scan(&sn) == nil && sn != "" {
					refs[filepath.Base(sn)] = struct{}{}
				}
			}
			_ = refRows.Close()
			cutoff := time.Now().Add(-2 * time.Hour)
			for _, ent := range entries {
				if ent.IsDir() {
					continue
				}
				name := ent.Name()
				if _, ok := refs[name]; ok {
					continue
				}
				if info, iErr := ent.Info(); iErr == nil && info.ModTime().Before(cutoff) {
					if os.Remove(filepath.Join(s.filesDir, name)) == nil {
						res.DeletedFiles++
						res.FreedBytes += info.Size()
					}
				}
			}
		}
	}

	// 4. Expired sessions (chat & isolated bot console sessions)
	rSess, err := s.db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, now)
	if err == nil {
		res.DeletedSessions, _ = rSess.RowsAffected()
	}
	if rBCSess, err := s.db.Exec(`DELETE FROM bot_console_sessions WHERE expires_at <= ?`, now); err == nil {
		if n, _ := rBCSess.RowsAffected(); n > 0 {
			res.DeletedSessions += n
		}
	}

	// 5. Prune stale housekeeping rows so long-running SQLite DBs stay bounded
	_, _ = s.db.Exec(`DELETE FROM group_checkin_cards WHERE created_at < ?`, now-7*86400)
	_, _ = s.db.Exec(`DELETE FROM audit_logs WHERE created_at < ?`, now-90*86400)
	_, _ = s.db.Exec(`DELETE FROM friend_requests WHERE status != 'pending' AND created_at < ?`, now-30*86400)
	_, _ = s.db.Exec(`DELETE FROM group_join_requests WHERE status != 'pending' AND created_at < ?`, now-30*86400)

	// Reclaim WAL pages smoothly when data was purged
	if res.DeletedMessages > 0 || res.DeletedFiles > 0 || res.DeletedSessions > 0 {
		_, _ = s.db.Exec(`PRAGMA wal_checkpoint(PASSIVE)`)
		_, _ = s.db.Exec(`PRAGMA optimize`)
	}

	return res, nil
}

func (s *Store) GetStorageStats() (StorageStats, error) {
	now := nowSec()
	var st StorageStats
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&st.UserCount)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM groups`).Scan(&st.GroupCount)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE expires_at > ?`, now).Scan(&st.MessageCount)
	var minMsg sql.NullInt64
	_ = s.db.QueryRow(`SELECT MIN(expires_at) FROM messages WHERE expires_at > ?`, now).Scan(&minMsg)
	if minMsg.Valid {
		v := minMsg.Int64
		st.OldestMsgExpires = &v
	}
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(size_bytes),0) FROM files WHERE scope='chat_media'`).Scan(&st.ChatMediaCount, &st.ChatMediaBytes)
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(size_bytes),0) FROM files WHERE scope='group_file'`).Scan(&st.GroupFileCount, &st.GroupFileBytes)
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(size_bytes),0) FROM files WHERE scope IN ('avatar','group_avatar')`).Scan(&st.AvatarCount, &st.AvatarBytes)
	var minFile sql.NullInt64
	_ = s.db.QueryRow(`SELECT MIN(expires_at) FROM files WHERE pinned=0 AND expires_at IS NOT NULL AND expires_at > ?`, now).Scan(&minFile)
	if minFile.Valid {
		v := minFile.Int64
		st.OldestFileExpires = &v
	}
	return st, nil
}
