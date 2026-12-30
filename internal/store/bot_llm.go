package store

import (
	"database/sql"
	"errors"
	"strings"
)

// BotLLMConfig persists a group bot's LLM chat integration parameters (API key stored encrypted at rest).
type BotLLMConfig struct {
	BotID           int64   `json:"bot_id"`
	GroupID         int64   `json:"group_id"`
	Provider        string  `json:"provider"` // openai_compat | anthropic | gemini
	BaseURL         string  `json:"base_url"`
	APIKeyEnc       string  `json:"-"`
	APIKeyMasked    string  `json:"api_key_masked"`
	HasAPIKey       bool    `json:"has_api_key"`
	Model           string  `json:"model"`
	SystemPrompt    string  `json:"system_prompt"`
	Temperature     float64 `json:"temperature"`
	MaxTokens       int     `json:"max_tokens"`
	ContextMessages int     `json:"context_messages"`
	TriggerPrefix   string  `json:"trigger_prefix"`
	DailyLimit      int     `json:"daily_limit"`
	UsedToday       int     `json:"used_today"`
	UsedDate        string  `json:"used_date"`
	TotalCalls      int64   `json:"total_calls"`
	LastError       string  `json:"last_error"`
	LastUsedAt      int64   `json:"last_used_at"`
	UpdatedAt       int64   `json:"updated_at"`
}

// GroupLLMBotView combines group_bots metadata with its LLM config for Group Settings UI.
type GroupLLMBotView struct {
	BotID           int64   `json:"bot_id"`
	GroupID         int64   `json:"group_id"`
	Name            string  `json:"name"`
	Description     string  `json:"description"`
	AvatarURL       string  `json:"avatar_url"`
	Enabled         bool    `json:"enabled"`
	TriggerMode     string  `json:"trigger_mode"`
	RateLimitPerMin int     `json:"rate_limit_per_min"`
	Provider        string  `json:"provider"`
	BaseURL         string  `json:"base_url,omitempty"`
	APIKeyMasked    string  `json:"api_key_masked,omitempty"`
	HasAPIKey       bool    `json:"has_api_key"`
	Model           string  `json:"model"`
	SystemPrompt    string  `json:"system_prompt,omitempty"`
	Temperature     float64 `json:"temperature"`
	MaxTokens       int     `json:"max_tokens"`
	ContextMessages int     `json:"context_messages"`
	TriggerPrefix   string  `json:"trigger_prefix"`
	DailyLimit      int     `json:"daily_limit"`
	UsedToday       int     `json:"used_today"`
	TotalCalls      int64   `json:"total_calls"`
	LastError       string  `json:"last_error,omitempty"`
	LastUsedAt      int64   `json:"last_used_at"`
	UpdatedAt       int64   `json:"updated_at"`
}

func (s *Store) UpsertBotLLMConfig(cfg BotLLMConfig) (*BotLLMConfig, error) {
	now := nowSec()
	_, err := s.db.Exec(
		`INSERT INTO bot_llm_configs (
		   bot_id, group_id, provider, base_url, api_key_enc, api_key_masked,
		   model, system_prompt, temperature, max_tokens, context_messages,
		   trigger_prefix, daily_limit, updated_at
		 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(bot_id) DO UPDATE SET
		   provider = excluded.provider,
		   base_url = excluded.base_url,
		   api_key_enc = excluded.api_key_enc,
		   api_key_masked = excluded.api_key_masked,
		   model = excluded.model,
		   system_prompt = excluded.system_prompt,
		   temperature = excluded.temperature,
		   max_tokens = excluded.max_tokens,
		   context_messages = excluded.context_messages,
		   trigger_prefix = excluded.trigger_prefix,
		   daily_limit = excluded.daily_limit,
		   updated_at = excluded.updated_at`,
		cfg.BotID, cfg.GroupID, cfg.Provider, cfg.BaseURL, cfg.APIKeyEnc, cfg.APIKeyMasked,
		cfg.Model, cfg.SystemPrompt, cfg.Temperature, cfg.MaxTokens, cfg.ContextMessages,
		cfg.TriggerPrefix, cfg.DailyLimit, now,
	)
	if err != nil {
		return nil, err
	}
	return s.GetBotLLMConfigByBotID(cfg.BotID)
}

func (s *Store) GetBotLLMConfigByBotID(botID int64) (*BotLLMConfig, error) {
	var c BotLLMConfig
	err := s.db.QueryRow(
		`SELECT bot_id, group_id, provider, base_url, api_key_enc, api_key_masked,
		        model, system_prompt, temperature, max_tokens, context_messages,
		        trigger_prefix, daily_limit, used_today, used_date, total_calls,
		        last_error, last_used_at, updated_at
		 FROM bot_llm_configs WHERE bot_id = ?`,
		botID,
	).Scan(
		&c.BotID, &c.GroupID, &c.Provider, &c.BaseURL, &c.APIKeyEnc, &c.APIKeyMasked,
		&c.Model, &c.SystemPrompt, &c.Temperature, &c.MaxTokens, &c.ContextMessages,
		&c.TriggerPrefix, &c.DailyLimit, &c.UsedToday, &c.UsedDate, &c.TotalCalls,
		&c.LastError, &c.LastUsedAt, &c.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.HasAPIKey = strings.TrimSpace(c.APIKeyEnc) != ""
	return &c, nil
}

func (s *Store) DeleteBotLLMConfig(botID int64) error {
	_, err := s.db.Exec(`DELETE FROM bot_llm_configs WHERE bot_id = ?`, botID)
	return err
}

func (s *Store) ListGroupLLMBots(groupID int64, today string) ([]GroupLLMBotView, error) {
	rows, err := s.db.Query(
		`SELECT b.id, b.group_id, b.name, COALESCE(b.description, ''), COALESCE(b.avatar_url, ''),
		        b.enabled, b.trigger_mode, b.rate_limit_per_min,
		        c.provider, c.base_url, c.api_key_enc, c.api_key_masked, c.model,
		        c.system_prompt, c.temperature, c.max_tokens, c.context_messages,
		        c.trigger_prefix, c.daily_limit, c.used_today, c.used_date,
		        c.total_calls, c.last_error, c.last_used_at, c.updated_at
		 FROM bot_llm_configs c
		 JOIN group_bots b ON b.id = c.bot_id
		 WHERE c.group_id = ?
		 ORDER BY b.id ASC`,
		groupID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]GroupLLMBotView, 0)
	for rows.Next() {
		var v GroupLLMBotView
		var enInt int
		var keyEnc, usedDate string
		if err := rows.Scan(
			&v.BotID, &v.GroupID, &v.Name, &v.Description, &v.AvatarURL,
			&enInt, &v.TriggerMode, &v.RateLimitPerMin,
			&v.Provider, &v.BaseURL, &keyEnc, &v.APIKeyMasked, &v.Model,
			&v.SystemPrompt, &v.Temperature, &v.MaxTokens, &v.ContextMessages,
			&v.TriggerPrefix, &v.DailyLimit, &v.UsedToday, &usedDate,
			&v.TotalCalls, &v.LastError, &v.LastUsedAt, &v.UpdatedAt,
		); err != nil {
			return nil, err
		}
		v.Enabled = enInt != 0
		v.HasAPIKey = strings.TrimSpace(keyEnc) != ""
		if today != "" && usedDate != today {
			v.UsedToday = 0
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

// GetFirstEnabledGroupLLMBot returns the first enabled LLM config in a group (used by Bot Open API /llm/chat fallback).
func (s *Store) GetFirstEnabledGroupLLMBot(groupID int64) (*BotLLMConfig, error) {
	var bid int64
	err := s.db.QueryRow(
		`SELECT c.bot_id
		 FROM bot_llm_configs c
		 JOIN group_bots b ON b.id = c.bot_id
		 WHERE c.group_id = ? AND b.enabled = 1
		 ORDER BY b.id ASC LIMIT 1`,
		groupID,
	).Scan(&bid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.GetBotLLMConfigByBotID(bid)
}

// ReserveBotLLMQuota atomically checks and increments today's LLM call counter.
func (s *Store) ReserveBotLLMQuota(botID int64, today string) (used int, limit int, allowed bool, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var usedToday, dailyLimit int
	var usedDate string
	if err := tx.QueryRow(
		`SELECT used_today, used_date, daily_limit FROM bot_llm_configs WHERE bot_id = ?`,
		botID,
	).Scan(&usedToday, &usedDate, &dailyLimit); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, 0, false, ErrNotFound
		}
		return 0, 0, false, err
	}
	if usedDate != today {
		usedToday = 0
	}
	if dailyLimit > 0 && usedToday >= dailyLimit {
		return usedToday, dailyLimit, false, nil
	}
	usedToday++
	if _, err := tx.Exec(
		`UPDATE bot_llm_configs SET used_today = ?, used_date = ?, total_calls = total_calls + 1, last_used_at = ? WHERE bot_id = ?`,
		usedToday, today, nowSec(), botID,
	); err != nil {
		return 0, 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, false, err
	}
	return usedToday, dailyLimit, true, nil
}

// RefundBotLLMQuota rolls back 1 reserved daily call when an upstream LLM call fails before producing output.
func (s *Store) RefundBotLLMQuota(botID int64, today string) {
	_, _ = s.db.Exec(
		`UPDATE bot_llm_configs
		 SET used_today = CASE WHEN used_date = ? AND used_today > 0 THEN used_today - 1 ELSE used_today END,
		     total_calls = CASE WHEN total_calls > 0 THEN total_calls - 1 ELSE 0 END
		 WHERE bot_id = ?`,
		today, botID,
	)
}

func (s *Store) RecordBotLLMResult(botID int64, errMsg string) {
	_, _ = s.db.Exec(
		`UPDATE bot_llm_configs SET last_error = ?, last_used_at = ? WHERE bot_id = ?`,
		errMsg, nowSec(), botID,
	)
}
