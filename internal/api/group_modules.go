package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"privatechat/internal/modules"
	"privatechat/internal/store"
)

// Backwards-compatible aliases for callers and tests in package api.
const ModuleKeyQQSpeedPatch = modules.KeyQQSpeedPatch

type (
	GroupModuleMeta      = modules.Meta
	QQSpeedModuleConfig  = modules.QQSpeedModuleConfig
	QQSpeedPatchItem     = modules.QQSpeedPatchItem
	QQSpeedPatchSnapshot = modules.QQSpeedPatchSnapshot
)

// SyncQQSpeedPatchesAndNotify delegates to the registered QQ Speed module plugin.
func (s *Server) SyncQQSpeedPatchesAndNotify(ctx context.Context) (int, error) {
	return s.modules.QQSpeed().SyncAndNotify(ctx, s.store, s.sendSystemOrBotMessage)
}

// StartGroupModuleLoops launches background polling loops for all registered group module plugins.
func (s *Server) StartGroupModuleLoops(ctx context.Context) {
	s.modules.StartLoops(ctx, s.store, s.sendSystemOrBotMessage)
}

func (s *Server) handleListGroupModules(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	if _, err := s.requireGroupRole(gid, u.ID); err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}

	installed, err := s.store.ListGroupModules(gid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取群模块失败")
		return
	}
	installedMap := make(map[string]store.GroupModule, len(installed))
	for _, m := range installed {
		installedMap[m.ModuleKey] = m
	}

	catalog := s.modules.All()
	items := make([]modules.View, 0, len(catalog))
	for _, plugin := range catalog {
		meta := plugin.Meta()
		summary, lastErr := plugin.Summary(r.Context())
		v := modules.View{
			Meta:    meta,
			Config:  meta.DefaultConfig,
			Summary: summary,
		}
		if summary == nil && lastErr != "" {
			v.LastError = lastErr
		}
		if cur, ok := installedMap[meta.Key]; ok {
			v.Installed = true
			v.Enabled = cur.Enabled
			v.Config = plugin.ParseConfig(cur.ConfigJSON)
			v.AddedBy = cur.AddedBy
			v.UpdatedAt = cur.UpdatedAt
		}
		items = append(items, v)
	}

	writeJSON(w, http.StatusOK, map[string]any{"modules": items})
}

func (s *Server) handleAddGroupModule(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可添加群模块")
		return
	}

	var req struct {
		ModuleKey string          `json:"module_key"`
		Config    json.RawMessage `json:"config"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}
	plugin, ok := s.modules.Get(req.ModuleKey)
	if !ok {
		writeError(w, http.StatusBadRequest, "UNKNOWN_MODULE", "不支持的群模块类型")
		return
	}
	meta := plugin.Meta()

	cfgJSON, err := plugin.MarshalConfig(req.Config)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_CONFIG", "模块配置格式无效")
		return
	}

	// 首次添加时先将当前已有事件记为基线，防止历史数据一次性刷屏
	baselineIDs := plugin.InitialBaselineIDs(r.Context())

	_, alreadyExistedErr := s.store.GetGroupModule(gid, meta.Key)
	mod, err := s.store.UpsertGroupModule(gid, meta.Key, true, cfgJSON, baselineIDs, u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "添加群模块失败")
		return
	}

	s.store.AddAuditLog(&gid, u.ID, "add_group_module", nil, fmt.Sprintf(`{"module_key":%q}`, meta.Key))
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "modules_updated", "group_id": gid})
	if errors.Is(alreadyExistedErr, store.ErrNotFound) {
		s.sendSystemOrBotMessage(
			gid,
			nil,
			meta.Name,
			"text",
			fmt.Sprintf("%s 已为本群添加「%s」模块。后续探测到新补丁时将自动推送至群聊，管理员也可在群模块面板随时一键推送最新补丁。", u.Nickname, meta.Name),
			"{}",
		)
	}

	writeJSON(w, http.StatusCreated, map[string]any{"module": mod})
}

func (s *Server) handleUpdateGroupModule(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可修改群模块设置")
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	plugin, ok := s.modules.Get(key)
	if !ok {
		writeError(w, http.StatusNotFound, "UNKNOWN_MODULE", "模块不存在")
		return
	}

	var req struct {
		Enabled *bool           `json:"enabled"`
		Config  json.RawMessage `json:"config"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}

	var cfgJSONPtr *string
	if len(req.Config) > 0 && string(req.Config) != "null" {
		sVal, mErr := plugin.MarshalConfig(req.Config)
		if mErr != nil {
			writeError(w, http.StatusBadRequest, "INVALID_CONFIG", "模块配置格式无效")
			return
		}
		cfgJSONPtr = &sVal
	}

	mod, err := s.store.UpdateGroupModule(gid, key, req.Enabled, cfgJSONPtr)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_INSTALLED", "该群尚未添加此模块")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "更新模块设置失败")
		return
	}

	s.store.AddAuditLog(&gid, u.ID, "update_group_module", nil, fmt.Sprintf(`{"module_key":%q,"enabled":%v}`, key, mod.Enabled))
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "modules_updated", "group_id": gid})
	writeJSON(w, http.StatusOK, map[string]any{"module": mod})
}

func (s *Server) handleDeleteGroupModule(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可移除群模块")
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	plugin, ok := s.modules.Get(key)
	if !ok {
		writeError(w, http.StatusNotFound, "UNKNOWN_MODULE", "模块不存在")
		return
	}

	if err := s.store.DeleteGroupModule(gid, key); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_INSTALLED", "该群尚未添加此模块")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "移除模块失败")
		return
	}

	s.store.AddAuditLog(&gid, u.ID, "delete_group_module", nil, fmt.Sprintf(`{"module_key":%q}`, key))
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "modules_updated", "group_id": gid})
	s.sendSystemOrBotMessage(gid, nil, "系统", "system", fmt.Sprintf("%s 移除了群模块「%s」", u.Nickname, plugin.Meta().Name), "{}")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePushLatestGroupModule(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	mem, err := s.requireGroupRole(gid, u.ID)
	if err != nil || !isAdminRole(mem.Role) {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "仅群主或管理员可手动触发模块推送")
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	plugin, ok := s.modules.Get(key)
	if !ok {
		writeError(w, http.StatusBadRequest, "UNSUPPORTED", "该模块暂不支持手动推送")
		return
	}
	mod, err := s.store.GetGroupModule(gid, key)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_INSTALLED", "请先为本群添加该模块")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "查询模块失败")
		return
	}
	if !mod.Enabled {
		writeError(w, http.StatusBadRequest, "MODULE_DISABLED", "该模块当前已暂停，请先启用")
		return
	}

	msg, err := plugin.PushLatest(r.Context(), gid, s.sendSystemOrBotMessage)
	if err != nil {
		var pe *modules.PushError
		if errors.As(err, &pe) {
			writeError(w, pe.Status, pe.Code, pe.Message)
			return
		}
		if errors.Is(err, modules.ErrUnsupportedPush) {
			writeError(w, http.StatusBadRequest, "UNSUPPORTED", "该模块暂不支持手动推送")
			return
		}
		writeError(w, http.StatusBadGateway, "UPSTREAM_UNAVAILABLE", "推送失败，请稍后再试")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}
