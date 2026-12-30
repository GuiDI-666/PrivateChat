package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"privatechat/internal/auth"
	"privatechat/internal/bot"
	"privatechat/internal/store"
)

const (
	maxLLMSystemPromptRunes = 4000
	maxLLMDailyLimit        = 5000
	defaultLLMDailyLimit    = 200
	defaultLLMMaxTokens     = 1024
	defaultLLMContextMsgs   = 10
	defaultLLMRateLimit     = 15
	maxLLMHistoryTurnRunes  = 1200
	maxLLMConcurrency       = 12
)

// initLLMMasterKey loads or creates a 32-byte encryption key for encrypting bot LLM API keys at rest.
func (s *Server) initLLMMasterKey() {
	cfg := s.cfgSnapshot()
	if strings.TrimSpace(cfg.DataDir) == "" {
		raw, err := auth.GenerateToken(32)
		if err != nil {
			raw = auth.RandomID("llm_ephem_")
		}
		s.llmMasterKey = auth.DeriveSecretKey([]byte(raw))
		return
	}
	keyPath := cfg.LLMMasterKeyPath()
	if b, err := os.ReadFile(keyPath); err == nil {
		if existing := strings.TrimSpace(string(b)); len(existing) >= 16 {
			s.llmMasterKey = auth.DeriveSecretKey([]byte(existing))
			return
		}
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o755); err != nil {
		raw, _ := auth.GenerateToken(32)
		s.llmMasterKey = auth.DeriveSecretKey([]byte(raw))
		return
	}
	generated, err := auth.GenerateToken(32)
	if err != nil {
		generated = auth.RandomID("llm_key_")
	}
	if err := os.WriteFile(keyPath, []byte(generated+"\n"), 0o600); err != nil {
		log.Printf("[llm] failed to persist master key: %v", err)
	}
	s.llmMasterKey = auth.DeriveSecretKey([]byte(generated))
}

func llmTodayDate() string {
	return time.Now().Format("2006-01-02")
}

func clampLLMRuneText(s string, max int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > max {
		return string(r[:max])
	}
	return s
}

func isValidLLMTriggerMode(mode string) bool {
	return mode == "" || mode == "mention_or_slash" || mode == "slash_only" || mode == "all"
}

func buildLLMCommandsJSON(existingJSON, oldPrefix, newPrefix, botName string) string {
	var cmds []bot.CommandDef
	if strings.TrimSpace(existingJSON) != "" {
		_ = json.Unmarshal([]byte(existingJSON), &cmds)
	}
	filtered := make([]bot.CommandDef, 0, len(cmds)+1)
	for _, c := range cmds {
		if oldPrefix != "" && strings.EqualFold(c.Command, oldPrefix) {
			continue
		}
		if newPrefix != "" && strings.EqualFold(c.Command, newPrefix) {
			continue
		}
		filtered = append(filtered, c)
	}
	if newPrefix != "" {
		filtered = append([]bot.CommandDef{{
			Command:     newPrefix,
			Description: clampLLMRuneText("向 AI 助手 "+botName+" 提问", 80),
			Usage:       clampLLMRuneText(newPrefix+" 你的问题", 80),
		}}, filtered...)
	}
	if len(filtered) > bot.MaxBotCommands {
		filtered = filtered[:bot.MaxBotCommands]
	}
	b, _ := json.Marshal(filtered)
	return string(b)
}

func redactLLMBotViewForNonOwner(v *store.GroupLLMBotView) {
	v.BaseURL = ""
	v.APIKeyMasked = ""
	v.SystemPrompt = ""
	v.LastError = ""
}

/* ---------------- Group Owner LLM Management Endpoints ---------------- */

func (s *Server) handleListGroupLLMBots(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || gid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil {
		writeError(w, http.StatusForbidden, "NOT_MEMBER", "你不是该群成员")
		return
	}
	list, err := s.store.ListGroupLLMBots(gid, llmTodayDate())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "获取大模型机器人失败")
		return
	}
	if me.Role != "owner" {
		for i := range list {
			redactLLMBotViewForNonOwner(&list[i])
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"llm_bots": list,
		"is_owner": me.Role == "owner",
	})
}

func (s *Server) handleCreateGroupLLMBot(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || gid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || me.Role != "owner" {
		writeError(w, http.StatusForbidden, "OWNER_ONLY", "仅群主可在群设置中添加大模型机器人")
		return
	}

	var req struct {
		BotID           int64    `json:"bot_id"` // optional: bind to an existing non-builtin bot in this group
		Name            string   `json:"name"`
		Description     string   `json:"description"`
		AvatarURL       string   `json:"avatar_url"`
		Provider        string   `json:"provider"`
		BaseURL         string   `json:"base_url"`
		APIKey          string   `json:"api_key"`
		Model           string   `json:"model"`
		SystemPrompt    string   `json:"system_prompt"`
		Temperature     *float64 `json:"temperature"`
		MaxTokens       *int     `json:"max_tokens"`
		ContextMessages *int     `json:"context_messages"`
		TriggerMode     string   `json:"trigger_mode"`
		TriggerPrefix   string   `json:"trigger_prefix"`
		DailyLimit      *int     `json:"daily_limit"`
		RateLimitPerMin *int     `json:"rate_limit_per_min"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}

	provider, ok := bot.NormalizeLLMProvider(req.Provider)
	if !ok {
		writeError(w, http.StatusBadRequest, "INVALID_PROVIDER", "不支持的大模型协议（支持 openai_compat / anthropic / gemini）")
		return
	}
	baseURL, err := bot.NormalizeLLMBaseURL(provider, req.BaseURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BASE_URL", err.Error())
		return
	}
	if !bot.IsSafeLLMURL(baseURL, s.cfgSnapshot().LLMAllowHosts) {
		writeError(w, http.StatusBadRequest, "UNSAFE_LLM_URL", "接口地址命中受限内网地址（如需接入本机 Ollama/vLLM，请服主在 config.yaml 的 llm_allow_hosts 中添加精确 host:port 白名单）")
		return
	}
	model := strings.TrimSpace(req.Model)
	if model == "" || len([]rune(model)) > 128 {
		writeError(w, http.StatusBadRequest, "INVALID_MODEL", "请输入有效的模型名称（1–128 字符，如 deepseek-chat / qwen-plus / gpt-4o-mini）")
		return
	}
	if !isValidLLMTriggerMode(req.TriggerMode) {
		writeError(w, http.StatusBadRequest, "INVALID_TRIGGER_MODE", "触发模式无效")
		return
	}
	triggerMode := req.TriggerMode
	if triggerMode == "" {
		triggerMode = "mention_or_slash"
	}
	triggerPrefix, err := bot.ValidateTriggerPrefix(req.TriggerPrefix)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_TRIGGER_PREFIX", err.Error())
		return
	}
	temp := 0.7
	if req.Temperature != nil {
		temp = *req.Temperature
	}
	if temp < 0 || temp > 2 {
		writeError(w, http.StatusBadRequest, "INVALID_TEMPERATURE", "Temperature 须在 0.0–2.0 之间")
		return
	}
	maxTokens := defaultLLMMaxTokens
	if req.MaxTokens != nil {
		maxTokens = *req.MaxTokens
	}
	if maxTokens < 64 || maxTokens > 4096 {
		writeError(w, http.StatusBadRequest, "INVALID_MAX_TOKENS", "最大回复 Token 数须在 64–4096 之间")
		return
	}
	ctxMsgs := defaultLLMContextMsgs
	if req.ContextMessages != nil {
		ctxMsgs = *req.ContextMessages
	}
	if ctxMsgs < 0 || ctxMsgs > 30 {
		writeError(w, http.StatusBadRequest, "INVALID_CONTEXT_MESSAGES", "上下文条数须在 0–30 之间")
		return
	}
	dailyLimit := defaultLLMDailyLimit
	if req.DailyLimit != nil {
		dailyLimit = *req.DailyLimit
	}
	if dailyLimit < 0 || dailyLimit > maxLLMDailyLimit {
		writeError(w, http.StatusBadRequest, "INVALID_DAILY_LIMIT", fmt.Sprintf("每日调用限额须在 0–%d 之间（0 表示不限）", maxLLMDailyLimit))
		return
	}
	rateLimit := defaultLLMRateLimit
	if req.RateLimitPerMin != nil {
		rateLimit = *req.RateLimitPerMin
	}
	if rateLimit < 1 || rateLimit > 60 {
		writeError(w, http.StatusBadRequest, "INVALID_RATE_LIMIT", "每分钟限流阈值须在 1–60 之间")
		return
	}
	sysPrompt := clampLLMRuneText(req.SystemPrompt, maxLLMSystemPromptRunes)
	rawKey := strings.TrimSpace(req.APIKey)
	if len(rawKey) > 512 {
		writeError(w, http.StatusBadRequest, "INVALID_API_KEY", "API Key 过长")
		return
	}
	keyEnc, err := auth.EncryptSecret(s.llmMasterKey, rawKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ENCRYPT_ERROR", "加密 API Key 失败")
		return
	}
	keyMasked := auth.MaskAPIKey(rawKey)

	var targetBot *store.GroupBot
	if req.BotID > 0 {
		existing, gErr := s.store.GetGroupBotByID(req.BotID)
		if gErr != nil || existing.GroupID != gid || existing.IsBuiltin {
			writeError(w, http.StatusNotFound, "BOT_NOT_FOUND", "目标机器人不存在或不可绑定大模型")
			return
		}
		targetBot = existing
		// Ensure trigger_prefix is registered into commands_json
		cmdsJSON := buildLLMCommandsJSON(existing.CommandsJSON, "", triggerPrefix, existing.Name)
		_, _ = s.store.UpdateGroupBotPatch(existing.ID, store.GroupBotPatch{
			TriggerMode:     &triggerMode,
			RateLimitPerMin: &rateLimit,
			CommandsJSON:    &cmdsJSON,
		})
	} else {
		if existingBots, err := s.store.ListGroupBots(gid); err == nil && len(existingBots) >= maxBotsPerGroup {
			writeError(w, http.StatusBadRequest, "BOT_LIMIT_REACHED", fmt.Sprintf("单个群最多可配置 %d 个机器人", maxBotsPerGroup))
			return
		}
		name := clampLLMRuneText(req.Name, 32)
		if name == "" {
			writeError(w, http.StatusBadRequest, "EMPTY_NAME", "请输入大模型机器人名称（例如 DeepSeek 助手）")
			return
		}
		desc := clampLLMRuneText(req.Description, 200)
		if desc == "" {
			desc = clampLLMRuneText(fmt.Sprintf("大模型聊天助手 · %s", model), 200)
		}
		avatarURL := ""
		if strings.TrimSpace(req.AvatarURL) != "" {
			av, ok := s.validateOwnedAvatarURL(req.AvatarURL, "bot_avatar", gid)
			if !ok {
				writeError(w, http.StatusBadRequest, "INVALID_AVATAR", "机器人头像地址无效或不属于本群")
				return
			}
			avatarURL = av
		}
		rawTok, tokErr := generateBotToken()
		secret, secErr := generateBotSecret()
		if tokErr != nil || secErr != nil {
			writeError(w, http.StatusInternalServerError, "TOKEN_ERROR", "生成机器人凭证失败")
			return
		}
		permsJSON, _ := json.Marshal([]string{"send_msg", "read_members", "use_llm"})
		eventsJSON, _ := json.Marshal([]string{"group.message"})
		cmdsJSON := buildLLMCommandsJSON("[]", "", triggerPrefix, name)
		created, cErr := s.store.CreateGroupBotEx(
			gid, name, desc, avatarURL, auth.HashToken(rawTok), secret,
			"", triggerMode, string(permsJSON), cmdsJSON, string(eventsJSON),
			rateLimit, false, u.ID,
		)
		if cErr != nil {
			writeError(w, http.StatusInternalServerError, "DB_ERROR", "创建大模型机器人失败")
			return
		}
		targetBot = created
	}

	_, err = s.store.UpsertBotLLMConfig(store.BotLLMConfig{
		BotID:           targetBot.ID,
		GroupID:         gid,
		Provider:        provider,
		BaseURL:         baseURL,
		APIKeyEnc:       keyEnc,
		APIKeyMasked:    keyMasked,
		Model:           model,
		SystemPrompt:    sysPrompt,
		Temperature:     temp,
		MaxTokens:       maxTokens,
		ContextMessages: ctxMsgs,
		TriggerPrefix:   triggerPrefix,
		DailyLimit:      dailyLimit,
	})
	if err != nil {
		if req.BotID == 0 {
			_ = s.store.DeleteGroupBot(targetBot.ID)
		}
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "保存大模型配置失败")
		return
	}

	s.store.AddAuditLog(&gid, u.ID, "create_llm_bot", &targetBot.ID, fmt.Sprintf(`{"name":%q,"provider":%q,"model":%q}`, targetBot.Name, provider, model))
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "bots_updated", "group_id": gid})
	views, _ := s.store.ListGroupLLMBots(gid, llmTodayDate())
	var item *store.GroupLLMBotView
	for i := range views {
		if views[i].BotID == targetBot.ID {
			v := views[i]
			item = &v
			break
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"llm_bot": item})
}

func (s *Server) handleUpdateGroupLLMBot(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil || gid <= 0 || bid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || me.Role != "owner" {
		writeError(w, http.StatusForbidden, "OWNER_ONLY", "仅群主可修改大模型机器人配置")
		return
	}
	curBot, err := s.store.GetGroupBotByID(bid)
	if err != nil || curBot.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "机器人不存在")
		return
	}
	curLLM, err := s.store.GetBotLLMConfigByBotID(bid)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "该机器人未绑定大模型配置")
		return
	}

	var req struct {
		Name            *string  `json:"name"`
		Description     *string  `json:"description"`
		AvatarURL       *string  `json:"avatar_url"`
		Enabled         *bool    `json:"enabled"`
		TriggerMode     *string  `json:"trigger_mode"`
		RateLimitPerMin *int     `json:"rate_limit_per_min"`
		Provider        *string  `json:"provider"`
		BaseURL         *string  `json:"base_url"`
		APIKey          *string  `json:"api_key"`
		ClearAPIKey     bool     `json:"clear_api_key"`
		Model           *string  `json:"model"`
		SystemPrompt    *string  `json:"system_prompt"`
		Temperature     *float64 `json:"temperature"`
		MaxTokens       *int     `json:"max_tokens"`
		ContextMessages *int     `json:"context_messages"`
		TriggerPrefix   *string  `json:"trigger_prefix"`
		DailyLimit      *int     `json:"daily_limit"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}

	next := *curLLM
	if req.Provider != nil {
		p, ok := bot.NormalizeLLMProvider(*req.Provider)
		if !ok {
			writeError(w, http.StatusBadRequest, "INVALID_PROVIDER", "不支持的大模型协议类型")
			return
		}
		next.Provider = p
	}
	if req.BaseURL != nil {
		bu, bErr := bot.NormalizeLLMBaseURL(next.Provider, *req.BaseURL)
		if bErr != nil {
			writeError(w, http.StatusBadRequest, "INVALID_BASE_URL", bErr.Error())
			return
		}
		if !bot.IsSafeLLMURL(bu, s.cfgSnapshot().LLMAllowHosts) {
			writeError(w, http.StatusBadRequest, "UNSAFE_LLM_URL", "接口地址命中受限内网地址")
			return
		}
		next.BaseURL = bu
	}
	if req.ClearAPIKey {
		next.APIKeyEnc = ""
		next.APIKeyMasked = ""
	} else if req.APIKey != nil && strings.TrimSpace(*req.APIKey) != "" {
		rawKey := strings.TrimSpace(*req.APIKey)
		if len(rawKey) > 512 {
			writeError(w, http.StatusBadRequest, "INVALID_API_KEY", "API Key 过长")
			return
		}
		enc, eErr := auth.EncryptSecret(s.llmMasterKey, rawKey)
		if eErr != nil {
			writeError(w, http.StatusInternalServerError, "ENCRYPT_ERROR", "加密 API Key 失败")
			return
		}
		next.APIKeyEnc = enc
		next.APIKeyMasked = auth.MaskAPIKey(rawKey)
	}
	if req.Model != nil {
		m := strings.TrimSpace(*req.Model)
		if m == "" || len([]rune(m)) > 128 {
			writeError(w, http.StatusBadRequest, "INVALID_MODEL", "模型名称无效（1–128 字符）")
			return
		}
		next.Model = m
	}
	if req.SystemPrompt != nil {
		next.SystemPrompt = clampLLMRuneText(*req.SystemPrompt, maxLLMSystemPromptRunes)
	}
	if req.Temperature != nil {
		if *req.Temperature < 0 || *req.Temperature > 2 {
			writeError(w, http.StatusBadRequest, "INVALID_TEMPERATURE", "Temperature 须在 0.0–2.0 之间")
			return
		}
		next.Temperature = *req.Temperature
	}
	if req.MaxTokens != nil {
		if *req.MaxTokens < 64 || *req.MaxTokens > 4096 {
			writeError(w, http.StatusBadRequest, "INVALID_MAX_TOKENS", "最大回复 Token 数须在 64–4096 之间")
			return
		}
		next.MaxTokens = *req.MaxTokens
	}
	if req.ContextMessages != nil {
		if *req.ContextMessages < 0 || *req.ContextMessages > 30 {
			writeError(w, http.StatusBadRequest, "INVALID_CONTEXT_MESSAGES", "上下文条数须在 0–30 之间")
			return
		}
		next.ContextMessages = *req.ContextMessages
	}
	oldPrefix := curLLM.TriggerPrefix
	if req.TriggerPrefix != nil {
		tp, tErr := bot.ValidateTriggerPrefix(*req.TriggerPrefix)
		if tErr != nil {
			writeError(w, http.StatusBadRequest, "INVALID_TRIGGER_PREFIX", tErr.Error())
			return
		}
		next.TriggerPrefix = tp
	}
	if req.DailyLimit != nil {
		if *req.DailyLimit < 0 || *req.DailyLimit > maxLLMDailyLimit {
			writeError(w, http.StatusBadRequest, "INVALID_DAILY_LIMIT", fmt.Sprintf("每日调用限额须在 0–%d 之间", maxLLMDailyLimit))
			return
		}
		next.DailyLimit = *req.DailyLimit
	}

	patch := store.GroupBotPatch{Enabled: req.Enabled}
	botName := curBot.Name
	if req.Name != nil {
		v := clampLLMRuneText(*req.Name, 32)
		if v == "" {
			writeError(w, http.StatusBadRequest, "EMPTY_NAME", "机器人名称不能为空")
			return
		}
		botName = v
		patch.Name = &v
	}
	if req.Description != nil {
		v := clampLLMRuneText(*req.Description, 200)
		patch.Description = &v
	}
	if req.AvatarURL != nil {
		av, ok := s.validateOwnedAvatarURL(*req.AvatarURL, "bot_avatar", gid)
		if !ok {
			writeError(w, http.StatusBadRequest, "INVALID_AVATAR", "机器人头像地址无效或不属于本群")
			return
		}
		patch.AvatarURL = &av
	}
	if req.TriggerMode != nil {
		if !isValidLLMTriggerMode(*req.TriggerMode) || *req.TriggerMode == "" {
			writeError(w, http.StatusBadRequest, "INVALID_TRIGGER_MODE", "触发模式无效")
			return
		}
		patch.TriggerMode = req.TriggerMode
	}
	if req.RateLimitPerMin != nil {
		if *req.RateLimitPerMin < 1 || *req.RateLimitPerMin > 60 {
			writeError(w, http.StatusBadRequest, "INVALID_RATE_LIMIT", "每分钟限流阈值须在 1–60 之间")
			return
		}
		patch.RateLimitPerMin = req.RateLimitPerMin
	}
	if req.TriggerPrefix != nil || req.Name != nil {
		cmdsJSON := buildLLMCommandsJSON(curBot.CommandsJSON, oldPrefix, next.TriggerPrefix, botName)
		patch.CommandsJSON = &cmdsJSON
	}

	prevAvatar := curBot.AvatarURL
	if _, err := s.store.UpdateGroupBotPatch(bid, patch); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "更新机器人基础信息失败")
		return
	}
	if patch.AvatarURL != nil && prevAvatar != "" && prevAvatar != *patch.AvatarURL {
		s.safeDeleteOwnedAvatarFile(prevAvatar, "bot_avatar", gid)
	}
	if _, err := s.store.UpsertBotLLMConfig(next); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "更新大模型配置失败")
		return
	}
	if req.Enabled != nil && !*req.Enabled {
		s.closeBotConns(bid)
		_ = s.store.RevokeBotConsoleSessionsForBot(bid)
	}

	s.store.AddAuditLog(&gid, u.ID, "update_llm_bot", &bid, fmt.Sprintf(`{"name":%q,"model":%q}`, botName, next.Model))
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "bots_updated", "group_id": gid})
	views, _ := s.store.ListGroupLLMBots(gid, llmTodayDate())
	var item *store.GroupLLMBotView
	for i := range views {
		if views[i].BotID == bid {
			v := views[i]
			item = &v
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"llm_bot": item})
}

func (s *Server) handleDeleteGroupLLMBot(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	bid, err2 := strconv.ParseInt(r.PathValue("bid"), 10, 64)
	if err != nil || err2 != nil || gid <= 0 || bid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效参数")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || me.Role != "owner" {
		writeError(w, http.StatusForbidden, "OWNER_ONLY", "仅群主可删除大模型机器人")
		return
	}
	curBot, err := s.store.GetGroupBotByID(bid)
	if err != nil || curBot.GroupID != gid {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "机器人不存在")
		return
	}
	if _, err := s.store.GetBotLLMConfigByBotID(bid); err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "该机器人未绑定大模型配置")
		return
	}

	if r.URL.Query().Get("unbind_only") == "1" {
		if err := s.store.DeleteBotLLMConfig(bid); err != nil {
			writeError(w, http.StatusInternalServerError, "DB_ERROR", "解绑大模型配置失败")
			return
		}
	} else {
		if curBot.IsBuiltin {
			writeError(w, http.StatusBadRequest, "CANNOT_DELETE_BUILTIN", "内置机器人无法删除")
			return
		}
		if err := s.store.DeleteGroupBot(bid); err != nil {
			writeError(w, http.StatusInternalServerError, "DB_ERROR", "删除大模型机器人失败")
			return
		}
		if curBot.AvatarURL != "" {
			s.safeDeleteOwnedAvatarFile(curBot.AvatarURL, "bot_avatar", gid)
		}
		s.closeBotConns(bid)
		_ = s.store.RevokeBotConsoleSessionsForBot(bid)
	}
	s.store.AddAuditLog(&gid, u.ID, "delete_llm_bot", &bid, fmt.Sprintf(`{"name":%q}`, curBot.Name))
	s.notifyGroupMembers(gid, "group.event", map[string]any{"kind": "bots_updated", "group_id": gid})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTestGroupLLMBot(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	gid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || gid <= 0 {
		writeError(w, http.StatusBadRequest, "BAD_ID", "无效群 ID")
		return
	}
	me, err := s.requireGroupRole(gid, u.ID)
	if err != nil || me.Role != "owner" {
		writeError(w, http.StatusForbidden, "OWNER_ONLY", "仅群主可测试大模型连接")
		return
	}
	if !s.botLimiter.Allow("llm_test:"+strconv.FormatInt(u.ID, 10), 12) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "测试过于频繁，请稍后再试")
		return
	}

	var req struct {
		BotID        int64  `json:"bot_id"`
		Provider     string `json:"provider"`
		BaseURL      string `json:"base_url"`
		APIKey       string `json:"api_key"`
		Model        string `json:"model"`
		SystemPrompt string `json:"system_prompt"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}

	providerRaw := req.Provider
	baseURLRaw := req.BaseURL
	apiKey := strings.TrimSpace(req.APIKey)
	model := strings.TrimSpace(req.Model)
	var savedCfg *store.BotLLMConfig

	if req.BotID > 0 {
		cfg, cErr := s.store.GetBotLLMConfigByBotID(req.BotID)
		if cErr != nil || cfg.GroupID != gid {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "未找到对应的大模型机器人")
			return
		}
		savedCfg = cfg
		if strings.TrimSpace(providerRaw) == "" {
			providerRaw = cfg.Provider
		}
		if strings.TrimSpace(baseURLRaw) == "" {
			baseURLRaw = cfg.BaseURL
		}
		if model == "" {
			model = cfg.Model
		}
		if apiKey == "" && cfg.APIKeyEnc != "" {
			dec, dErr := auth.DecryptSecret(s.llmMasterKey, cfg.APIKeyEnc)
			if dErr != nil {
				writeError(w, http.StatusInternalServerError, "DECRYPT_ERROR", "解密已保存 API Key 失败，请重新填写并保存")
				return
			}
			apiKey = dec
		}
	}

	provider, ok := bot.NormalizeLLMProvider(providerRaw)
	if !ok {
		writeError(w, http.StatusBadRequest, "INVALID_PROVIDER", "不支持的大模型协议类型")
		return
	}
	baseURL, err := bot.NormalizeLLMBaseURL(provider, baseURLRaw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BASE_URL", err.Error())
		return
	}
	if !bot.IsSafeLLMURL(baseURL, s.cfgSnapshot().LLMAllowHosts) {
		writeError(w, http.StatusBadRequest, "UNSAFE_LLM_URL", "接口地址命中受限内网地址")
		return
	}
	if model == "" {
		writeError(w, http.StatusBadRequest, "INVALID_MODEL", "请填写模型名称")
		return
	}

	res, callErr := s.bots.CallLLM(r.Context(), bot.LLMConfig{
		Provider:     provider,
		BaseURL:      baseURL,
		APIKey:       apiKey,
		Model:        model,
		SystemPrompt: clampLLMRuneText(req.SystemPrompt, 400),
		Temperature:  0.1,
		MaxTokens:    64,
	}, []bot.LLMMessage{
		{Role: "user", Content: "请简短回复：连接正常"},
	})
	if callErr != nil {
		errSummary := clampLLMRuneText(callErr.Error(), 240)
		if savedCfg != nil {
			s.store.RecordBotLLMResult(savedCfg.BotID, errSummary)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    false,
			"error": errSummary,
		})
		return
	}
	if savedCfg != nil {
		s.store.RecordBotLLMResult(savedCfg.BotID, "")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"model":         res.Model,
		"latency_ms":    res.LatencyMs,
		"reply_preview": clampLLMRuneText(res.Content, 160),
	})
}

/* ---------------- Bot Open API v1: POST /api/bot/v1/llm/chat ---------------- */

func (s *Server) handleBotLLMChat(w http.ResponseWriter, r *http.Request) {
	b, err := s.authenticateBot(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_BOT_TOKEN", "Bot Token 无效")
		return
	}
	if !botHasPerm(b, "use_llm") {
		writeError(w, http.StatusForbidden, "NO_PERMISSION", "该 Bot 无 use_llm 权限，请联系群主在机器人权限中勾选")
		return
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Bot 调用频率超出每分钟限流阈值")
		return
	}

	llmCfg, err := s.store.GetBotLLMConfigByBotID(b.ID)
	if err != nil {
		llmCfg, err = s.store.GetFirstEnabledGroupLLMBot(b.GroupID)
		if err != nil {
			writeError(w, http.StatusNotFound, "LLM_NOT_CONFIGURED", "本群尚未配置可用的大模型机器人，请群主在群设置中添加")
			return
		}
	}

	var req struct {
		Prompt              string           `json:"prompt"`
		Messages            []bot.LLMMessage `json:"messages"`
		SystemPrompt        string           `json:"system_prompt"`
		IncludeGroupContext bool             `json:"include_group_context"`
		ContextLimit        int              `json:"context_limit"`
		Temperature         *float64         `json:"temperature"`
		MaxTokens           *int             `json:"max_tokens"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_JSON", "请求格式无效")
		return
	}

	var msgs []bot.LLMMessage
	if req.IncludeGroupContext {
		ctxLimit := req.ContextLimit
		if ctxLimit <= 0 {
			ctxLimit = llmCfg.ContextMessages
		}
		if ctxLimit > 30 {
			ctxLimit = 30
		}
		if ctxLimit > 0 {
			msgs = append(msgs, s.buildGroupLLMContext(b.GroupID, llmCfg.BotID, 0, ctxLimit)...)
		}
	}
	for _, m := range req.Messages {
		content := clampLLMRuneText(m.Content, 4000)
		if content == "" {
			continue
		}
		role := "user"
		if m.Role == "assistant" {
			role = "assistant"
		}
		msgs = append(msgs, bot.LLMMessage{Role: role, Content: content})
	}
	if p := clampLLMRuneText(req.Prompt, 4000); p != "" {
		msgs = append(msgs, bot.LLMMessage{Role: "user", Content: p})
	}
	if len(msgs) == 0 {
		writeError(w, http.StatusBadRequest, "EMPTY_PROMPT", "请提供 prompt 或 messages 对话内容")
		return
	}
	if len(msgs) > 40 {
		msgs = msgs[len(msgs)-40:]
	}

	apiKey, err := auth.DecryptSecret(s.llmMasterKey, llmCfg.APIKeyEnc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DECRYPT_ERROR", "大模型密钥解密失败，请群主在群设置中重新保存")
		return
	}

	today := llmTodayDate()
	used, limit, allowed, err := s.store.ReserveBotLLMQuota(llmCfg.BotID, today)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "校验大模型配额失败")
		return
	}
	if !allowed {
		writeError(w, http.StatusTooManyRequests, "DAILY_QUOTA_EXCEEDED", fmt.Sprintf("本群大模型今日额度已用尽（%d/%d）", used, limit))
		return
	}

	select {
	case s.llmSem <- struct{}{}:
		defer func() { <-s.llmSem }()
	case <-r.Context().Done():
		s.store.RefundBotLLMQuota(llmCfg.BotID, today)
		writeError(w, http.StatusRequestTimeout, "CANCELLED", "请求已取消")
		return
	case <-time.After(3 * time.Second):
		s.store.RefundBotLLMQuota(llmCfg.BotID, today)
		writeError(w, http.StatusServiceUnavailable, "LLM_BUSY", "当前大模型并发请求繁忙，请稍后重试")
		return
	}

	sysPrompt := llmCfg.SystemPrompt
	if strings.TrimSpace(req.SystemPrompt) != "" {
		sysPrompt = clampLLMRuneText(req.SystemPrompt, maxLLMSystemPromptRunes)
	}
	temp := llmCfg.Temperature
	if req.Temperature != nil && *req.Temperature >= 0 && *req.Temperature <= 2 {
		temp = *req.Temperature
	}
	maxTokens := llmCfg.MaxTokens
	if req.MaxTokens != nil && *req.MaxTokens >= 64 && *req.MaxTokens <= 4096 {
		maxTokens = *req.MaxTokens
	}

	res, callErr := s.bots.CallLLM(r.Context(), bot.LLMConfig{
		Provider:     llmCfg.Provider,
		BaseURL:      llmCfg.BaseURL,
		APIKey:       apiKey,
		Model:        llmCfg.Model,
		SystemPrompt: sysPrompt,
		Temperature:  temp,
		MaxTokens:    maxTokens,
	}, msgs)
	if callErr != nil {
		s.store.RefundBotLLMQuota(llmCfg.BotID, today)
		errSummary := clampLLMRuneText(callErr.Error(), 240)
		s.store.RecordBotLLMResult(llmCfg.BotID, errSummary)
		writeError(w, http.StatusBadGateway, "LLM_UPSTREAM_ERROR", "大模型上游接口调用失败："+errSummary)
		return
	}
	s.store.RecordBotLLMResult(llmCfg.BotID, "")
	writeJSON(w, http.StatusOK, map[string]any{
		"reply":             res.Content,
		"model":             res.Model,
		"prompt_tokens":     res.PromptTokens,
		"completion_tokens": res.CompletionTokens,
		"latency_ms":        res.LatencyMs,
		"quota": map[string]any{
			"used_today":  used,
			"daily_limit": limit,
		},
	})
}

/* ---------------- Real-Time Group Chat LLM Trigger ---------------- */

func (s *Server) buildGroupLLMContext(groupID, botID, excludeMsgID int64, limit int) []bot.LLMMessage {
	if limit <= 0 {
		return nil
	}
	history, err := s.store.ListMessages(0, "group", groupID, 0, limit+6)
	if err != nil || len(history) == 0 {
		return nil
	}
	var turns []bot.LLMMessage
	for _, m := range history {
		if m.ID == excludeMsgID || m.Recalled || m.Kind != "text" {
			continue
		}
		body := clampLLMRuneText(m.Body, maxLLMHistoryTurnRunes)
		if body == "" {
			continue
		}
		if m.SenderKind == "bot" && m.BotID != nil && *m.BotID == botID {
			turns = append(turns, bot.LLMMessage{Role: "assistant", Content: body})
		} else if m.SenderKind == "user" || m.SenderKind == "bot" {
			// Strictly use display SenderName (group card or nickname), NEVER user account
			sender := strings.TrimSpace(m.SenderName)
			if sender == "" {
				sender = "群成员"
			}
			turns = append(turns, bot.LLMMessage{Role: "user", Content: sender + "：" + body})
		}
	}
	if len(turns) > limit {
		turns = turns[len(turns)-limit:]
	}
	return turns
}

func (s *Server) sendBotTextReply(groupID, botID int64, body string, replyToID *int64) *store.Message {
	bid := botID
	msg, _, err := s.store.CreateMessage(
		auth.RandomID("llm_"), "group", groupID, bid, "bot", &bid,
		"text", body, "{}", replyToID, s.cfgSnapshot().MsgTTLSeconds(),
	)
	if err != nil {
		return nil
	}
	memberIDs, _ := s.store.ListGroupMemberIDs(groupID)
	s.hub.SendToUsers(memberIDs, "msg.deliver", "", msg)
	return msg
}

func matchLLMTrigger(text, botName, triggerMode, triggerPrefix string, repliedToBot bool) (matched bool, explicit bool, prompt string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false, false, ""
	}
	mentionTag := "@" + botName
	mentioned := botName != "" && strings.Contains(trimmed, mentionTag)

	body := trimmed
	if mentioned {
		body = strings.TrimSpace(strings.ReplaceAll(body, mentionTag, ""))
	}

	prefixHit := false
	if triggerPrefix != "" {
		fields := strings.Fields(body)
		if len(fields) > 0 && strings.EqualFold(fields[0], triggerPrefix) {
			prefixHit = true
			body = strings.TrimSpace(strings.TrimPrefix(body, fields[0]))
		}
	}

	explicit = mentioned || repliedToBot || prefixHit
	switch triggerMode {
	case "slash_only":
		if triggerPrefix != "" {
			matched = prefixHit
		} else {
			matched = strings.HasPrefix(trimmed, "/")
		}
	case "all":
		matched = explicit || !strings.HasPrefix(trimmed, "/")
	default: // mention_or_slash
		matched = explicit
	}
	return matched, explicit, strings.TrimSpace(body)
}

// tryHandleGroupBotLLM checks whether a group bot is configured with an LLM backend and asynchronously generates a reply.
func (s *Server) tryHandleGroupBotLLM(groupID, senderID int64, msg *store.Message, b store.GroupBot) bool {
	if msg == nil || msg.SenderKind != "user" || msg.Kind != "text" || !b.Enabled || b.IsBuiltin {
		return false
	}
	llmCfg, err := s.store.GetBotLLMConfigByBotID(b.ID)
	if err != nil {
		return false
	}

	repliedToBot := false
	if msg.ReplyToID != nil && *msg.ReplyToID > 0 {
		if parent, pErr := s.store.GetMessageByID(*msg.ReplyToID); pErr == nil {
			if parent.TargetType == "group" && parent.TargetID == groupID &&
				parent.SenderKind == "bot" && parent.BotID != nil && *parent.BotID == b.ID {
				repliedToBot = true
			}
		}
	}

	matched, explicit, prompt := matchLLMTrigger(msg.Body, b.Name, b.TriggerMode, llmCfg.TriggerPrefix, repliedToBot)
	if !matched {
		return false
	}
	if prompt == "" {
		prompt = "你好，请简短介绍一下你可以帮本群做什么。"
	}
	if !s.allowBotSend(b.ID, b.RateLimitPerMin) {
		return true
	}

	today := llmTodayDate()
	used, limit, allowed, qErr := s.store.ReserveBotLLMQuota(b.ID, today)
	if qErr != nil {
		return true
	}
	replyID := msg.ID
	if !allowed {
		if explicit {
			s.sendBotTextReply(groupID, b.ID, fmt.Sprintf("今日大模型调用额度已用完（%d/%d），请明日再试或联系群主调整配额。", used, limit), &replyID)
		}
		return true
	}

	apiKey, decErr := auth.DecryptSecret(s.llmMasterKey, llmCfg.APIKeyEnc)
	if decErr != nil {
		s.store.RefundBotLLMQuota(b.ID, today)
		s.store.RecordBotLLMResult(b.ID, "API Key 解密失败")
		if explicit {
			s.sendBotTextReply(groupID, b.ID, "⚠️ 大模型密钥异常，请联系群主在群设置中重新保存配置。", &replyID)
		}
		return true
	}

	senderName := strings.TrimSpace(msg.SenderName)
	if senderName == "" {
		senderName = "群成员"
	}
	botCopy := b
	cfgCopy := *llmCfg
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				s.store.RefundBotLLMQuota(botCopy.ID, today)
				log.Printf("[panic] tryHandleGroupBotLLM group=%d bot=%d: %v", groupID, botCopy.ID, rec)
			}
		}()
		select {
		case s.llmSem <- struct{}{}:
			defer func() { <-s.llmSem }()
		case <-time.After(4 * time.Second):
			s.store.RefundBotLLMQuota(botCopy.ID, today)
			if explicit {
				s.sendBotTextReply(groupID, botCopy.ID, "当前大模型并发请求较忙，请稍后再试。", &replyID)
			}
			return
		}

		turns := s.buildGroupLLMContext(groupID, botCopy.ID, msg.ID, cfgCopy.ContextMessages)
		turns = append(turns, bot.LLMMessage{
			Role:    "user",
			Content: senderName + "：" + clampLLMRuneText(prompt, 4000),
		})

		sysPrompt := strings.TrimSpace(cfgCopy.SystemPrompt)
		if sysPrompt == "" {
			sysPrompt = fmt.Sprintf("你是群聊里的 AI 助手「%s」。请用自然、简洁、有帮助的简体中文回复群成员的问题。", botCopy.Name)
		}

		res, callErr := s.bots.CallLLM(context.Background(), bot.LLMConfig{
			Provider:     cfgCopy.Provider,
			BaseURL:      cfgCopy.BaseURL,
			APIKey:       apiKey,
			Model:        cfgCopy.Model,
			SystemPrompt: sysPrompt,
			Temperature:  cfgCopy.Temperature,
			MaxTokens:    cfgCopy.MaxTokens,
		}, turns)
		if callErr != nil {
			s.store.RefundBotLLMQuota(botCopy.ID, today)
			s.store.RecordBotLLMResult(botCopy.ID, clampLLMRuneText(callErr.Error(), 240))
			if explicit {
				s.sendBotTextReply(groupID, botCopy.ID, "⚠️ 大模型暂时无法回复，请稍后重试或联系群主检查群设置中的大模型配置。", &replyID)
			}
			return
		}
		s.store.RecordBotLLMResult(botCopy.ID, "")
		s.sendBotTextReply(groupID, botCopy.ID, res.Content, &replyID)
	}()
	return true
}
