package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"privatechat/internal/config"
	"privatechat/internal/store"
)

func TestGroupModulesQQSpeedAutoPush(t *testing.T) {
	var mu sync.Mutex
	upstreamSnap := QQSpeedPatchSnapshot{
		UpdatedAt:               "2026-12-24T10:00:00Z",
		Status:                  "ok",
		OfficialBaselineVersion: 22090,
		LatestDetectedVersion:   22137,
		Patches: []QQSpeedPatchItem{
			{
				ID:           "22090_22137",
				FromVersion:  22090,
				ToVersion:    22137,
				Label:        "Ver22090—Ver22137",
				URL:          "https://down-update.qq.com/qqkart/autopatch/patch_22090_22137.exe",
				SizeBytes:    115918752,
				SizeText:     "110.55 MB",
				UploadedAt:   "2026-12-24T09:53:41Z",
				Source:       "cdn_probe",
				IsPrerelease: true,
			},
			{
				ID:           "22017_22090",
				FromVersion:  22017,
				ToVersion:    22090,
				Label:        "Beta204 Ver22017—Beta204 Ver22090",
				URL:          "https://down-update.qq.com/qqkart/autopatch/patch_22017_22090.exe",
				SizeText:     "608.64 MB",
				ReleaseDate:  "2026-12-17",
				UploadedAt:   "2026-12-16T13:08:24Z",
				Source:       "official",
				IsPrerelease: false,
			},
		},
	}
	upstreamSnap.Stats.TotalPatches = 2
	upstreamSnap.Stats.PrereleaseCount = 1
	upstreamSnap.Stats.OfficialCount = 1
	upstreamSnap.PrereleasePatches = []QQSpeedPatchItem{upstreamSnap.Patches[0]}
	upstreamSnap.LatestPatch = &upstreamSnap.Patches[0]

	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(upstreamSnap)
	}))
	defer mockUpstream.Close()

	tmp := t.TempDir()
	cfg := config.Default()
	cfg.DataDir = tmp
	cfg.QQSpeedPatchAPIURL = mockUpstream.URL
	cfg.QQSpeedPollSecs = 60

	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	srv := NewServer(cfg, st, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	_, rOwner := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account":  "mod_owner",
		"password": "password123",
		"nickname": "Owner",
	})
	tokOwner := rOwner["token"].(string)
	ownerID := int64(rOwner["user"].(map[string]any)["id"].(float64))

	_, rMem := doJSON(t, client, "POST", ts.URL+"/api/auth/register", "", map[string]string{
		"account":  "mod_member",
		"password": "password123",
		"nickname": "Member",
	})
	tokMem := rMem["token"].(string)

	_, gRes := doJSON(t, client, "POST", ts.URL+"/api/groups", tokOwner, map[string]string{"name": "飞车测试群"})
	gObj := gRes["group"].(map[string]any)
	gid := int64(gObj["id"].(float64))
	inv := gObj["invite_code"].(string)
	doJSON(t, client, "POST", ts.URL+"/api/groups/join", tokMem, map[string]string{"invite_code": inv})

	// 1. Regular member cannot add module
	code, _ := doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/modules", gid), tokMem, map[string]any{
		"module_key": ModuleKeyQQSpeedPatch,
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected 403 for member add module, got %d", code)
	}

	// 2. Owner adds qqspeed_patch module -> baseline seeded, should NOT flood old patches
	code, _ = doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/modules", gid), tokOwner, map[string]any{
		"module_key": ModuleKeyQQSpeedPatch,
	})
	if code != http.StatusCreated {
		t.Fatalf("expected 201 for owner add module, got %d", code)
	}

	countBotPatchMessages := func() []store.Message {
		msgs, err := st.ListMessages(ownerID, "group", gid, 0, 50)
		if err != nil {
			t.Fatalf("list messages: %v", err)
		}
		var out []store.Message
		for _, m := range msgs {
			if strings.Contains(m.Body, "发现新补丁") {
				out = append(out, m)
			}
		}
		return out
	}

	// Sync with unchanged baseline -> 0 auto pushes
	pushedGroups, err := srv.SyncQQSpeedPatchesAndNotify(context.Background())
	if err != nil || pushedGroups != 0 {
		t.Fatalf("expected 0 pushed on baseline sync, got %d err=%v", pushedGroups, err)
	}
	if len(countBotPatchMessages()) != 0 {
		t.Fatalf("expected 0 auto push messages on baseline")
	}

	// 3. Upstream publishes a NEW prerelease patch 22137 -> 22140
	mu.Lock()
	newPatch := QQSpeedPatchItem{
		ID:           "22137_22140",
		FromVersion:  22137,
		ToVersion:    22140,
		Label:        "Ver22137—Ver22140",
		URL:          "https://down-update.qq.com/qqkart/autopatch/patch_22137_22140.exe",
		SizeBytes:    25600000,
		SizeText:     "24.41 MB",
		UploadedAt:   "2026-12-25T02:15:00Z",
		Source:       "cdn_probe",
		IsPrerelease: true,
	}
	upstreamSnap.LatestDetectedVersion = 22140
	upstreamSnap.Patches = append([]QQSpeedPatchItem{newPatch}, upstreamSnap.Patches...)
	upstreamSnap.PrereleasePatches = append([]QQSpeedPatchItem{newPatch}, upstreamSnap.PrereleasePatches...)
	upstreamSnap.LatestPatch = &newPatch
	upstreamSnap.Stats.TotalPatches = len(upstreamSnap.Patches)
	upstreamSnap.Stats.PrereleaseCount = len(upstreamSnap.PrereleasePatches)
	mu.Unlock()

	pushedGroups, err = srv.SyncQQSpeedPatchesAndNotify(context.Background())
	if err != nil || pushedGroups != 1 {
		t.Fatalf("expected 1 group pushed on new patch, got %d err=%v", pushedGroups, err)
	}
	pushedMsgs := countBotPatchMessages()
	if len(pushedMsgs) != 1 {
		t.Fatalf("expected exactly 1 auto push message, got %d", len(pushedMsgs))
	}
	if !strings.Contains(pushedMsgs[0].Body, "22137 更新至 22140") || !strings.Contains(pushedMsgs[0].Body, "patch_22137_22140.exe") {
		t.Fatalf("unexpected push message body: %s", pushedMsgs[0].Body)
	}

	// 4. Subsequent sync with same snapshot -> NO duplicate push
	pushedGroups, err = srv.SyncQQSpeedPatchesAndNotify(context.Background())
	if err != nil || pushedGroups != 0 {
		t.Fatalf("expected 0 duplicate push, got %d err=%v", pushedGroups, err)
	}
	if len(countBotPatchMessages()) != 1 {
		t.Fatalf("expected still 1 auto push message")
	}

	// 5. Manual push latest works once, then cooldown blocks immediate retry
	code, _ = doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/modules/%s/push-latest", gid, ModuleKeyQQSpeedPatch), tokOwner, nil)
	if code != http.StatusOK {
		t.Fatalf("expected 200 for push-latest, got %d", code)
	}
	code, _ = doJSON(t, client, "POST", ts.URL+fmt.Sprintf("/api/groups/%d/modules/%s/push-latest", gid, ModuleKeyQQSpeedPatch), tokOwner, nil)
	if code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 cooldown on immediate retry, got %d", code)
	}

	// 6. Pause module -> new patch should NOT push while disabled
	code, _ = doJSON(t, client, "PATCH", ts.URL+fmt.Sprintf("/api/groups/%d/modules/%s", gid, ModuleKeyQQSpeedPatch), tokOwner, map[string]any{
		"enabled": false,
	})
	if code != http.StatusOK {
		t.Fatalf("expected 200 disable module, got %d", code)
	}

	mu.Lock()
	patch2 := QQSpeedPatchItem{
		ID:           "22140_22145",
		FromVersion:  22140,
		ToVersion:    22145,
		URL:          "https://down-update.qq.com/qqkart/autopatch/patch_22140_22145.exe",
		SizeText:     "12.00 MB",
		UploadedAt:   "2026-12-26T04:00:00Z",
		Source:       "cdn_probe",
		IsPrerelease: true,
	}
	upstreamSnap.Patches = append([]QQSpeedPatchItem{patch2}, upstreamSnap.Patches...)
	mu.Unlock()

	pushedGroups, err = srv.SyncQQSpeedPatchesAndNotify(context.Background())
	if err != nil || pushedGroups != 0 {
		t.Fatalf("expected 0 pushed when module disabled, got %d err=%v", pushedGroups, err)
	}

	// 7. List modules reflects installed=true, enabled=false, and summary
	code, listRes := doJSON(t, client, "GET", ts.URL+fmt.Sprintf("/api/groups/%d/modules", gid), tokMem, nil)
	if code != http.StatusOK {
		t.Fatalf("expected 200 list modules, got %d", code)
	}
	mods := listRes["modules"].([]any)
	if len(mods) != 1 {
		t.Fatalf("expected 1 catalog module, got %d", len(mods))
	}
	firstMod := mods[0].(map[string]any)
	if firstMod["installed"] != true || firstMod["enabled"] != false {
		t.Fatalf("unexpected module state: %v", firstMod)
	}

	// 8. Delete module
	code, _ = doJSON(t, client, "DELETE", ts.URL+fmt.Sprintf("/api/groups/%d/modules/%s", gid, ModuleKeyQQSpeedPatch), tokOwner, nil)
	if code != http.StatusOK {
		t.Fatalf("expected 200 delete module, got %d", code)
	}
}
