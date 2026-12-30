package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var semverRe = regexp.MustCompile(`^[vV]?(\d+)\.(\d+)\.(\d+)$`)

type AppRelease struct {
	ID                int64  `json:"id"`
	Version           string `json:"version"`
	Title             string `json:"title"`
	Notes             string `json:"notes"`
	Platform          string `json:"platform"`
	InstallerFilename string `json:"filename"`
	StorageName       string `json:"-"`
	SizeBytes         int64  `json:"size_bytes"`
	SHA256            string `json:"sha256"`
	Mandatory         bool   `json:"mandatory"`
	IsLatest          bool   `json:"is_latest"`
	CreatedBy         int64  `json:"created_by"`
	CreatedAt         int64  `json:"created_at"`
	DownloadURL       string `json:"download_url"`
}

func NormalizeSemver(v string) (string, bool) {
	v = strings.TrimSpace(v)
	m := semverRe.FindStringSubmatch(v)
	if len(m) != 4 {
		return "", false
	}
	return m[1] + "." + m[2] + "." + m[3], true
}

func parseSemverParts(v string) ([3]int, bool) {
	m := semverRe.FindStringSubmatch(strings.TrimSpace(v))
	if len(m) != 4 {
		return [3]int{}, false
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	c, _ := strconv.Atoi(m[3])
	return [3]int{a, b, c}, true
}

// CompareSemver returns 1 if a > b, -1 if a < b, 0 if equal (or both unparseable).
func CompareSemver(a, b string) int {
	pa, oka := parseSemverParts(a)
	pb, okb := parseSemverParts(b)
	if !oka && !okb {
		return 0
	}
	if !oka {
		return -1
	}
	if !okb {
		return 1
	}
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	return 0
}

func (s *Store) ReleasesDir() string {
	return filepath.Join(filepath.Dir(s.filesDir), "releases")
}

func (s *Store) releaseFromRow(row interface{ Scan(...any) error }) (*AppRelease, error) {
	var r AppRelease
	var mand, latest int
	err := row.Scan(
		&r.ID, &r.Version, &r.Title, &r.Notes, &r.Platform,
		&r.InstallerFilename, &r.StorageName, &r.SizeBytes, &r.SHA256,
		&mand, &latest, &r.CreatedBy, &r.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Mandatory = mand != 0
	r.IsLatest = latest != 0
	r.DownloadURL = "/api/app/releases/" + strconv.FormatInt(r.ID, 10) + "/download"
	return &r, nil
}

func (s *Store) recomputeLatestRelease(platform string) {
	rows, err := s.db.Query(`SELECT id, version FROM app_releases WHERE platform=?`, platform)
	if err != nil {
		return
	}
	type item struct {
		id  int64
		ver string
	}
	var all []item
	for rows.Next() {
		var it item
		if rows.Scan(&it.id, &it.ver) == nil {
			all = append(all, it)
		}
	}
	_ = rows.Close()
	_, _ = s.db.Exec(`UPDATE app_releases SET is_latest=0 WHERE platform=?`, platform)
	if len(all) == 0 {
		return
	}
	best := all[0]
	for _, it := range all[1:] {
		if CompareSemver(it.ver, best.ver) > 0 || (CompareSemver(it.ver, best.ver) == 0 && it.id > best.id) {
			best = it
		}
	}
	_, _ = s.db.Exec(`UPDATE app_releases SET is_latest=1 WHERE id=?`, best.id)
}

func (s *Store) CreateAppRelease(version, title, notes, platform, filename, storageName string, sizeBytes int64, sha256Hex string, mandatory bool, createdBy int64) (*AppRelease, error) {
	norm, ok := NormalizeSemver(version)
	if !ok {
		return nil, errors.New("invalid semver")
	}
	if platform == "" {
		platform = "windows-x64"
	}
	mandInt := 0
	if mandatory {
		mandInt = 1
	}
	res, err := s.db.Exec(
		`INSERT INTO app_releases (version, title, notes, platform, installer_filename, storage_name, size_bytes, sha256, mandatory, is_latest, created_by, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		norm, title, notes, platform, filename, storageName, sizeBytes, sha256Hex, mandInt, createdBy, nowSec(),
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	s.recomputeLatestRelease(platform)
	return s.GetAppReleaseByID(id)
}

func (s *Store) GetAppReleaseByID(id int64) (*AppRelease, error) {
	return s.releaseFromRow(s.db.QueryRow(
		`SELECT id, version, title, notes, platform, installer_filename, storage_name, size_bytes, sha256, mandatory, is_latest, created_by, created_at
		 FROM app_releases WHERE id=?`, id,
	))
}

func (s *Store) GetLatestAppRelease(platform string) (*AppRelease, error) {
	if platform == "" {
		platform = "windows-x64"
	}
	r, err := s.releaseFromRow(s.db.QueryRow(
		`SELECT id, version, title, notes, platform, installer_filename, storage_name, size_bytes, sha256, mandatory, is_latest, created_by, created_at
		 FROM app_releases WHERE platform=? AND is_latest=1 ORDER BY id DESC LIMIT 1`, platform,
	))
	if err == nil {
		return r, nil
	}
	list, lErr := s.ListAppReleases(platform, 1)
	if lErr != nil || len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

func (s *Store) ListAppReleases(platform string, limit int) ([]AppRelease, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if platform == "" {
		platform = "windows-x64"
	}
	rows, err := s.db.Query(
		`SELECT id, version, title, notes, platform, installer_filename, storage_name, size_bytes, sha256, mandatory, is_latest, created_by, created_at
		 FROM app_releases WHERE platform=? ORDER BY created_at DESC, id DESC LIMIT ?`, platform, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AppRelease, 0)
	for rows.Next() {
		r, err := s.releaseFromRow(rows)
		if err == nil {
			out = append(out, *r)
		}
	}
	return out, rows.Err()
}

func (s *Store) DeleteAppRelease(id int64) (*AppRelease, error) {
	r, err := s.GetAppReleaseByID(id)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(`DELETE FROM app_releases WHERE id=?`, id); err != nil {
		return nil, err
	}
	s.recomputeLatestRelease(r.Platform)
	if r.StorageName != "" {
		cleanBase := filepath.Base(r.StorageName)
		_ = os.Remove(filepath.Join(s.ReleasesDir(), cleanBase))
	}
	return r, nil
}

type ReleaseCleanupResult struct {
	DeletedReleases int   `json:"deleted_releases"`
	DeletedOrphans  int   `json:"deleted_orphans"`
	DeletedTemps    int   `json:"deleted_temps"`
	FreedBytes      int64 `json:"freed_bytes"`
}

// CleanupReleases removes stale .tmp uploads, orphan installer files not tracked in DB,
// and trims old releases beyond keepPerPlatform (keeping latest + rollback copies).
func (s *Store) CleanupReleases(keepPerPlatform int) (ReleaseCleanupResult, error) {
	var res ReleaseCleanupResult
	if keepPerPlatform < 1 {
		keepPerPlatform = 3
	}

	// 1. Prune older releases per platform beyond keepPerPlatform
	platRows, err := s.db.Query(`SELECT DISTINCT platform FROM app_releases`)
	if err == nil {
		var platforms []string
		for platRows.Next() {
			var p string
			if platRows.Scan(&p) == nil {
				platforms = append(platforms, p)
			}
		}
		_ = platRows.Close()
		for _, p := range platforms {
			all, err := s.ListAppReleases(p, 50)
			if err != nil || len(all) <= keepPerPlatform {
				continue
			}
			sort.Slice(all, func(i, j int) bool {
				cmp := CompareSemver(all[i].Version, all[j].Version)
				if cmp != 0 {
					return cmp > 0
				}
				return all[i].ID > all[j].ID
			})
			for _, old := range all[keepPerPlatform:] {
				if fi, err := os.Stat(filepath.Join(s.ReleasesDir(), filepath.Base(old.StorageName))); err == nil {
					res.FreedBytes += fi.Size()
				}
				if _, err := s.DeleteAppRelease(old.ID); err == nil {
					res.DeletedReleases++
				}
			}
		}
	}

	// 2. Scan disk directory for stale .tmp files and unreferenced orphans
	relDir := s.ReleasesDir()
	entries, err := os.ReadDir(relDir)
	if err != nil {
		return res, nil
	}
	referenced := make(map[string]bool)
	rows, err := s.db.Query(`SELECT storage_name FROM app_releases`)
	if err == nil {
		for rows.Next() {
			var name string
			if rows.Scan(&name) == nil && name != "" {
				referenced[filepath.Base(name)] = true
			}
		}
		_ = rows.Close()
	}
	cutoff := time.Now().Add(-1 * time.Hour)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		full := filepath.Join(relDir, name)
		fi, err := e.Info()
		if err != nil {
			continue
		}
		if strings.HasSuffix(strings.ToLower(name), ".tmp") {
			if fi.ModTime().Before(cutoff) {
				if os.Remove(full) == nil {
					res.DeletedTemps++
					res.FreedBytes += fi.Size()
				}
			}
			continue
		}
		if !referenced[name] && fi.ModTime().Before(cutoff) {
			if os.Remove(full) == nil {
				res.DeletedOrphans++
				res.FreedBytes += fi.Size()
			}
		}
	}
	return res, nil
}
