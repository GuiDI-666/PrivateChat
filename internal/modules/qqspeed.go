package modules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"privatechat/internal/store"
)

const (
	KeyQQSpeedPatch = "qqspeed_patch"
)

type QQSpeedModuleConfig struct {
	PushPrerelease bool `json:"push_prerelease"`
	PushOfficial   bool `json:"push_official"`
}

type QQSpeedPatchItem struct {
	ID           string `json:"id"`
	FromVersion  int    `json:"fromVersion"`
	ToVersion    int    `json:"toVersion"`
	Label        string `json:"label"`
	URL          string `json:"url"`
	SizeBytes    int64  `json:"sizeBytes"`
	SizeText     string `json:"sizeText"`
	ReleaseDate  string `json:"releaseDate"`
	UploadedAt   string `json:"uploadedAt"`
	Source       string `json:"source"`
	IsPrerelease bool   `json:"isPrerelease"`
}

type QQSpeedPatchSnapshot struct {
	UpdatedAt               string `json:"updatedAt"`
	Status                  string `json:"status"`
	OfficialBaselineVersion int    `json:"officialBaselineVersion"`
	LatestDetectedVersion   int    `json:"latestDetectedVersion"`
	Stats                   struct {
		TotalPatches    int `json:"totalPatches"`
		PrereleaseCount int `json:"prereleaseCount"`
		OfficialCount   int `json:"officialCount"`
	} `json:"stats"`
	PrereleasePatches []QQSpeedPatchItem `json:"prereleasePatches"`
	LatestPatch       *QQSpeedPatchItem  `json:"latestPatch"`
	Patches           []QQSpeedPatchItem `json:"patches"`
}

// QQSpeedModule implements GroupModule for QQ Speed official & prerelease patch monitoring.
type QQSpeedModule struct {
	cfgProvider ConfigProvider
	client      *http.Client

	mu         sync.RWMutex
	snap       *QQSpeedPatchSnapshot
	fetchedAt  time.Time
	lastErr    string
	manualPush map[int64]time.Time
}

func NewQQSpeedModule(cfgProvider ConfigProvider) *QQSpeedModule {
	return &QQSpeedModule{
		cfgProvider: cfgProvider,
		client:      &http.Client{Timeout: 8 * time.Second},
		manualPush:  make(map[int64]time.Time),
	}
}

func (m *QQSpeedModule) monitorURL() string {
	if m.cfgProvider != nil {
		return strings.TrimSpace(m.cfgProvider().QQSpeedMonitorWebURL)
	}
	return ""
}

func (m *QQSpeedModule) Meta() Meta {
	return Meta{
		Key:         KeyQQSpeedPatch,
		Name:        "QQ 飞车补丁探测",
		Description: "对接自建官方补丁探测服务（需在 config.yaml 配置 qqspeed_patch_api_url），自动追踪正式补丁与抢先包并在发现更新时推送至群聊。",
		Category:    "实时监测",
		Commands:    []string{},
		MonitorURL:  m.monitorURL(),
		DefaultConfig: QQSpeedModuleConfig{
			PushPrerelease: true,
			PushOfficial:   true,
		},
	}
}

func parseQQSpeedConfig(raw string) QQSpeedModuleConfig {
	cfg := QQSpeedModuleConfig{
		PushPrerelease: true,
		PushOfficial:   true,
	}
	if strings.TrimSpace(raw) == "" || raw == "{}" {
		return cfg
	}
	_ = json.Unmarshal([]byte(raw), &cfg)
	return cfg
}

func (m *QQSpeedModule) ParseConfig(rawJSON string) any {
	return parseQQSpeedConfig(rawJSON)
}

func (m *QQSpeedModule) MarshalConfig(raw json.RawMessage) (string, error) {
	cfg := QQSpeedModuleConfig{
		PushPrerelease: true,
		PushOfficial:   true,
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return "", err
		}
	}
	b, err := json.Marshal(cfg)
	return string(b), err
}

func (m *QQSpeedModule) PollInterval() time.Duration {
	secs := 120
	if m.cfgProvider != nil {
		if v := m.cfgProvider().QQSpeedPollSecs; v >= 15 {
			secs = v
		}
	}
	return time.Duration(secs) * time.Second
}

func (m *QQSpeedModule) HandlesCommand(cmd string) bool {
	return strings.EqualFold(cmd, "/qqspeed") || cmd == "/补丁"
}

func formatBeijingTime(iso string) string {
	if strings.TrimSpace(iso) == "" {
		return "未知"
	}
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		t, err = time.Parse(time.RFC3339Nano, iso)
		if err != nil {
			return iso
		}
	}
	bj := time.FixedZone("CST", 8*3600)
	return t.In(bj).Format("2006/01/02 15:04")
}

func formatQQSpeedPushMessage(header string, patches []QQSpeedPatchItem, monitorURL string) string {
	var b strings.Builder
	b.WriteString(header)
	for i, p := range patches {
		tag := "官网正式"
		if p.IsPrerelease {
			tag = "抢先探测"
		}
		meta := tag
		if strings.TrimSpace(p.SizeText) != "" {
			meta = fmt.Sprintf("%s · %s", tag, strings.TrimSpace(p.SizeText))
		}
		b.WriteString(fmt.Sprintf("\n%d. %d 更新至 %d（%s）", i+1, p.FromVersion, p.ToVersion, meta))
		if strings.TrimSpace(p.URL) != "" {
			b.WriteString("\n" + strings.TrimSpace(p.URL))
		}
		if strings.TrimSpace(p.UploadedAt) != "" {
			b.WriteString("\n上传时间：" + formatBeijingTime(p.UploadedAt))
		} else if strings.TrimSpace(p.ReleaseDate) != "" {
			b.WriteString("\n发布日期：" + strings.TrimSpace(p.ReleaseDate))
		}
	}
	if u := strings.TrimSpace(monitorURL); u != "" {
		b.WriteString("\n查看详情与日历：" + u)
	}
	return b.String()
}

func (m *QQSpeedModule) FetchSnapshot(ctx context.Context) (*QQSpeedPatchSnapshot, error) {
	apiURL := ""
	if m.cfgProvider != nil {
		apiURL = strings.TrimSpace(m.cfgProvider().QQSpeedPatchAPIURL)
	}
	if apiURL == "" {
		return nil, errors.New("qqspeed_patch_api_url not configured")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "PrivateChat-GroupModule/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var snap QQSpeedPatchSnapshot
	if err := json.Unmarshal(body, &snap); err != nil {
		return nil, err
	}

	m.mu.Lock()
	m.snap = &snap
	m.fetchedAt = time.Now()
	m.lastErr = ""
	m.mu.Unlock()
	return &snap, nil
}

func (m *QQSpeedModule) CachedSnapshot() (*QQSpeedPatchSnapshot, time.Time, string) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snap, m.fetchedAt, m.lastErr
}

func (m *QQSpeedModule) InitialBaselineIDs(ctx context.Context) []string {
	snap, _, _ := m.CachedSnapshot()
	if snap == nil {
		if fresh, err := m.FetchSnapshot(ctx); err == nil {
			snap = fresh
		}
	}
	if snap == nil {
		return nil
	}
	ids := make([]string, 0, len(snap.Patches))
	for _, p := range snap.Patches {
		if p.ID != "" {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

func (m *QQSpeedModule) Summary(ctx context.Context) (map[string]any, string) {
	snap, fetchedAt, lastErr := m.CachedSnapshot()
	if snap == nil {
		if fresh, ferr := m.FetchSnapshot(ctx); ferr == nil {
			snap = fresh
			fetchedAt = time.Now()
			lastErr = ""
		} else {
			lastErr = ferr.Error()
		}
	}
	if snap == nil {
		return nil, lastErr
	}
	return map[string]any{
		"status":                    snap.Status,
		"updated_at":                snap.UpdatedAt,
		"official_baseline_version": snap.OfficialBaselineVersion,
		"latest_detected_version":   snap.LatestDetectedVersion,
		"prerelease_count":          snap.Stats.PrereleaseCount,
		"total_patches":             snap.Stats.TotalPatches,
		"latest_patch":              snap.LatestPatch,
		"fetched_at":                fetchedAt.Unix(),
	}, ""
}

func (m *QQSpeedModule) SyncAndNotify(ctx context.Context, st *store.Store, send SenderFunc) (int, error) {
	snap, err := m.FetchSnapshot(ctx)
	if err != nil {
		m.mu.Lock()
		m.lastErr = err.Error()
		m.mu.Unlock()
		return 0, err
	}
	if len(snap.Patches) == 0 {
		return 0, nil
	}

	subs, err := st.ListEnabledModulesByKey(KeyQQSpeedPatch)
	if err != nil || len(subs) == 0 {
		return 0, err
	}

	allIDs := make([]string, 0, len(snap.Patches))
	for _, p := range snap.Patches {
		if p.ID != "" {
			allIDs = append(allIDs, p.ID)
		}
	}

	totalPushedGroups := 0
	for _, sub := range subs {
		modCfg := parseQQSpeedConfig(sub.ConfigJSON)
		seen := make(map[string]struct{}, len(sub.PushedIDs))
		for _, id := range sub.PushedIDs {
			seen[id] = struct{}{}
		}

		// 若该群首次添加时尚未获取到基线（pushed_ids 为空），本次先写入基线避免刷历史旧包
		if len(seen) == 0 {
			_ = st.UpdateGroupModulePushedIDs(sub.GroupID, KeyQQSpeedPatch, allIDs)
			continue
		}

		var newPatches []QQSpeedPatchItem
		nextIDs := append([]string(nil), sub.PushedIDs...)
		for _, p := range snap.Patches {
			if p.ID == "" {
				continue
			}
			if _, ok := seen[p.ID]; ok {
				continue
			}
			seen[p.ID] = struct{}{}
			nextIDs = append(nextIDs, p.ID)

			if p.IsPrerelease && !modCfg.PushPrerelease {
				continue
			}
			if !p.IsPrerelease && !modCfg.PushOfficial {
				continue
			}
			newPatches = append(newPatches, p)
		}

		if len(nextIDs) != len(sub.PushedIDs) {
			_ = st.UpdateGroupModulePushedIDs(sub.GroupID, KeyQQSpeedPatch, nextIDs)
		}
		if len(newPatches) == 0 {
			continue
		}

		sort.Slice(newPatches, func(i, j int) bool {
			if newPatches[i].ToVersion != newPatches[j].ToVersion {
				return newPatches[i].ToVersion < newPatches[j].ToVersion
			}
			return newPatches[i].FromVersion < newPatches[j].FromVersion
		})

		body := formatQQSpeedPushMessage("【QQ飞车补丁探测 · 发现新补丁】", newPatches, m.monitorURL())
		send(sub.GroupID, nil, "QQ飞车补丁探测", "text", body, "{}")
		totalPushedGroups++
	}

	return totalPushedGroups, nil
}

func selectLatestQQSpeedDisplay(snap *QQSpeedPatchSnapshot, defaultHeader, consistentFmt string) (string, []QQSpeedPatchItem) {
	if len(snap.PrereleasePatches) > 0 {
		return fmt.Sprintf("【QQ飞车补丁探测 · 抢先补丁（官网基线 %d）】", snap.OfficialBaselineVersion), snap.PrereleasePatches
	}
	if snap.LatestPatch != nil {
		return fmt.Sprintf(consistentFmt, snap.OfficialBaselineVersion), []QQSpeedPatchItem{*snap.LatestPatch}
	}
	return defaultHeader, snap.Patches[:1]
}

func (m *QQSpeedModule) HandleSlashCommand(ctx context.Context, groupID int64, st *store.Store, send SenderFunc) {
	mod, err := st.GetGroupModule(groupID, KeyQQSpeedPatch)
	if err != nil || !mod.Enabled {
		send(
			groupID,
			nil,
			"QQ飞车补丁探测",
			"text",
			"本群尚未启用「QQ 飞车补丁探测」模块。群主或管理员可在群右侧「模块」面板中一键添加，即可接收新补丁自动推送。",
			"{}",
		)
		return
	}

	snap, fetchedAt, _ := m.CachedSnapshot()
	if snap == nil || time.Since(fetchedAt) > 2*time.Minute {
		if fresh, err := m.FetchSnapshot(ctx); err == nil {
			snap = fresh
		}
	}
	if snap == nil || len(snap.Patches) == 0 {
		send(groupID, nil, "QQ飞车补丁探测", "text", "暂未获取到最新补丁探测数据，请稍后再试。", "{}")
		return
	}

	header, items := selectLatestQQSpeedDisplay(
		snap,
		"【QQ飞车补丁探测 · 当前最新】",
		"【QQ飞车补丁探测 · 当前与官网最新一致（Ver %d）】",
	)
	send(groupID, nil, "QQ飞车补丁探测", "text", formatQQSpeedPushMessage(header, items, m.monitorURL()), "{}")
}

func (m *QQSpeedModule) PushLatest(ctx context.Context, groupID int64, send SenderFunc) (*store.Message, error) {
	// 单群 15 秒手动推送冷却，防止管理员误连点刷屏
	m.mu.Lock()
	now := time.Now()
	if last, ok := m.manualPush[groupID]; ok && now.Sub(last) < 15*time.Second {
		m.mu.Unlock()
		return nil, &PushError{Status: http.StatusTooManyRequests, Code: "COOLDOWN", Message: "推送过于频繁，请 15 秒后再试"}
	}
	m.mu.Unlock()

	snap, err := m.FetchSnapshot(ctx)
	if err != nil {
		snap, _, _ = m.CachedSnapshot()
	}
	if snap == nil || len(snap.Patches) == 0 {
		return nil, &PushError{Status: http.StatusBadGateway, Code: "UPSTREAM_UNAVAILABLE", Message: "暂未获取到补丁探测数据，请稍后再试"}
	}

	// Only stamp cooldown when a valid snapshot is actually being pushed, and prune stale entries
	m.mu.Lock()
	now = time.Now()
	if last, ok := m.manualPush[groupID]; ok && now.Sub(last) < 15*time.Second {
		m.mu.Unlock()
		return nil, &PushError{Status: http.StatusTooManyRequests, Code: "COOLDOWN", Message: "推送过于频繁，请 15 秒后再试"}
	}
	m.manualPush[groupID] = now
	if len(m.manualPush) > 128 {
		for gid, ts := range m.manualPush {
			if now.Sub(ts) >= time.Minute {
				delete(m.manualPush, gid)
			}
		}
	}
	m.mu.Unlock()

	header, items := selectLatestQQSpeedDisplay(
		snap,
		"【QQ飞车补丁探测】",
		"【QQ飞车补丁探测 · 最新版本（Ver %d）】",
	)
	msg := send(groupID, nil, "QQ飞车补丁探测", "text", formatQQSpeedPushMessage(header, items, m.monitorURL()), "{}")
	return msg, nil
}
