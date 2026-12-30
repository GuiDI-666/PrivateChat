package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	LLMProviderOpenAICompat = "openai_compat"
	LLMProviderAnthropic    = "anthropic"
	LLMProviderGemini       = "gemini"

	maxLLMResponseBytes = 512 * 1024
	maxLLMReplyRunes    = 8000
	defaultLLMTimeout   = 45 * time.Second
)

// LLMConfig describes the model provider and inference parameters for an AI chat bot.
type LLMConfig struct {
	Provider        string  `json:"provider"`         // openai_compat | anthropic | gemini
	BaseURL         string  `json:"base_url"`
	APIKey          string  `json:"-"`
	Model           string  `json:"model"`
	SystemPrompt    string  `json:"system_prompt"`
	Temperature     float64 `json:"temperature"`
	MaxTokens       int     `json:"max_tokens"`
	ContextMessages int     `json:"context_messages"`
}

// LLMMessage represents a single chat turn sent to an upstream LLM API.
type LLMMessage struct {
	Role    string `json:"role"` // system | user | assistant
	Content string `json:"content"`
}

// LLMResult captures a completed inference response and telemetry.
type LLMResult struct {
	Content          string `json:"content"`
	Model            string `json:"model"`
	PromptTokens     int    `json:"prompt_tokens,omitempty"`
	CompletionTokens int    `json:"completion_tokens,omitempty"`
	LatencyMs        int64  `json:"latency_ms"`
}

// NormalizeLLMProvider validates and canonicalizes the provider protocol string.
func NormalizeLLMProvider(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "openai", "openai_compat", "openai-compatible":
		return LLMProviderOpenAICompat, true
	case "anthropic", "claude":
		return LLMProviderAnthropic, true
	case "gemini", "google":
		return LLMProviderGemini, true
	default:
		return "", false
	}
}

// NormalizeLLMBaseURL validates and normalizes an LLM API base URL.
func NormalizeLLMBaseURL(provider, raw string) (string, error) {
	s := strings.TrimRight(strings.TrimSpace(raw), "/")
	if s == "" {
		switch provider {
		case LLMProviderAnthropic:
			return "https://api.anthropic.com", nil
		case LLMProviderGemini:
			return "https://generativelanguage.googleapis.com", nil
		default:
			return "", errors.New("请填写大模型接口 Base URL（例如 https://api.deepseek.com/v1）")
		}
	}
	if len(s) > 512 {
		return "", errors.New("大模型接口地址过长（最大 512 字符）")
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return "", errors.New("大模型接口地址格式无效，须为合法的 http:// 或 https:// 地址")
	}
	return s, nil
}

// ValidateTriggerPrefix validates an optional slash prefix (e.g. "/ai") used to trigger an LLM bot.
func ValidateTriggerPrefix(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	if !commandKeyRe.MatchString(s) {
		return "", errors.New("触发指令前缀无效（须以 / 开头，1–24 位字母/数字/中文/下划线，例如 /ai）")
	}
	return s, nil
}

// IsSafeLLMURL enforces SSRF protection (blocking loopback/private/metadata IPs unless explicitly allowlisted).
func IsSafeLLMURL(raw string, allowHosts []string) bool {
	return IsSafeWebhookURLWithPolicy(raw, allowHosts)
}

func (e *Engine) buildLLMHTTPClient(timeout time.Duration) *http.Client {
	tr := e.llmTransport
	if tr == nil {
		tr = e.transport
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 2 || !IsSafeWebhookURLWithPolicy(req.URL.String(), e.llmAllowHosts()) {
				return fmt.Errorf("blocked unsafe LLM redirect")
			}
			return nil
		},
	}
}

// CallLLM executes a chat completion request against an OpenAI-compatible, Anthropic, or Gemini endpoint.
func (e *Engine) CallLLM(ctx context.Context, cfg LLMConfig, messages []LLMMessage) (*LLMResult, error) {
	provider, ok := NormalizeLLMProvider(cfg.Provider)
	if !ok {
		return nil, errors.New("不支持的大模型协议类型")
	}
	baseURL, err := NormalizeLLMBaseURL(provider, cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	if !IsSafeLLMURL(baseURL, e.llmAllowHosts()) {
		return nil, errors.New("大模型接口命中受限内网地址（如需接入本机 Ollama/vLLM，请服主在 config.yaml 的 llm_allow_hosts 中配置精确 host:port 白名单）")
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" || len([]rune(model)) > 128 {
		return nil, errors.New("模型名称无效（1–128 字符）")
	}
	maxTokens := cfg.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 1024
	}
	if maxTokens > 4096 {
		maxTokens = 4096
	}
	temp := cfg.Temperature
	if temp < 0 {
		temp = 0
	}
	if temp > 2 {
		temp = 2
	}

	reqCtx, cancel := context.WithTimeout(ctx, defaultLLMTimeout)
	defer cancel()
	client := e.buildLLMHTTPClient(defaultLLMTimeout)
	start := time.Now()

	switch provider {
	case LLMProviderAnthropic:
		return callAnthropic(reqCtx, client, baseURL, cfg.APIKey, model, cfg.SystemPrompt, messages, temp, maxTokens, start)
	case LLMProviderGemini:
		return callGemini(reqCtx, client, baseURL, cfg.APIKey, model, cfg.SystemPrompt, messages, temp, maxTokens, start)
	default:
		return callOpenAICompat(reqCtx, client, baseURL, cfg.APIKey, model, cfg.SystemPrompt, messages, temp, maxTokens, start)
	}
}

func extractUpstreamError(status int, body []byte) error {
	var parsed struct {
		Error any    `json:"error"`
		Msg   string `json:"message"`
	}
	msg := ""
	if json.Unmarshal(body, &parsed) == nil {
		switch v := parsed.Error.(type) {
		case map[string]any:
			if m, ok := v["message"].(string); ok && strings.TrimSpace(m) != "" {
				msg = m
			}
		case string:
			msg = v
		}
		if msg == "" {
			msg = parsed.Msg
		}
	}
	msg = clampRunes(msg, 180)
	if msg == "" {
		return fmt.Errorf("大模型接口返回 HTTP %d", status)
	}
	return fmt.Errorf("HTTP %d: %s", status, msg)
}

func callOpenAICompat(
	ctx context.Context,
	client *http.Client,
	baseURL, apiKey, model, sysPrompt string,
	messages []LLMMessage,
	temp float64,
	maxTokens int,
	start time.Time,
) (*LLMResult, error) {
	endpoint := baseURL + "/chat/completions"
	if strings.HasSuffix(strings.ToLower(baseURL), "/chat/completions") {
		endpoint = baseURL
	}
	wireMsgs := make([]map[string]string, 0, len(messages)+1)
	if sp := strings.TrimSpace(sysPrompt); sp != "" {
		wireMsgs = append(wireMsgs, map[string]string{"role": "system", "content": sp})
	}
	for _, m := range messages {
		content := strings.TrimSpace(m.Content)
		if content == "" {
			continue
		}
		role := m.Role
		if role != "system" && role != "assistant" {
			role = "user"
		}
		wireMsgs = append(wireMsgs, map[string]string{"role": role, "content": content})
	}
	if len(wireMsgs) == 0 {
		return nil, errors.New("对话内容不能为空")
	}

	payload := map[string]any{
		"model":       model,
		"messages":    wireMsgs,
		"temperature": temp,
		"max_tokens":  maxTokens,
		"stream":      false,
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "PrivateChat-LLM/1.0")
	if k := strings.TrimSpace(apiKey); k != "" {
		req.Header.Set("Authorization", "Bearer "+k)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接大模型接口失败：%w", err)
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxLLMResponseBytes))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, extractUpstreamError(resp.StatusCode, respBytes)
	}

	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content          any    `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, errors.New("无法解析大模型返回的 JSON 响应")
	}
	if len(parsed.Choices) == 0 {
		return nil, errors.New("大模型返回了空回复列表")
	}
	text := extractTextFromAnyContent(parsed.Choices[0].Message.Content)
	if text == "" {
		text = strings.TrimSpace(parsed.Choices[0].Message.ReasoningContent)
	}
	text = clampRunes(text, maxLLMReplyRunes)
	if text == "" {
		return nil, errors.New("大模型返回内容为空")
	}
	usedModel := parsed.Model
	if usedModel == "" {
		usedModel = model
	}
	return &LLMResult{
		Content:          text,
		Model:            usedModel,
		PromptTokens:     parsed.Usage.PromptTokens,
		CompletionTokens: parsed.Usage.CompletionTokens,
		LatencyMs:        time.Since(start).Milliseconds(),
	}, nil
}

func extractTextFromAnyContent(v any) string {
	switch c := v.(type) {
	case string:
		return strings.TrimSpace(c)
	case []any:
		var parts []string
		for _, item := range c {
			if m, ok := item.(map[string]any); ok {
				if t, ok := m["text"].(string); ok && strings.TrimSpace(t) != "" {
					parts = append(parts, strings.TrimSpace(t))
				}
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	default:
		return ""
	}
}

func callAnthropic(
	ctx context.Context,
	client *http.Client,
	baseURL, apiKey, model, sysPrompt string,
	messages []LLMMessage,
	temp float64,
	maxTokens int,
	start time.Time,
) (*LLMResult, error) {
	endpoint := baseURL + "/v1/messages"
	if strings.HasSuffix(strings.ToLower(baseURL), "/v1") {
		endpoint = baseURL + "/messages"
	} else if strings.HasSuffix(strings.ToLower(baseURL), "/messages") {
		endpoint = baseURL
	}

	wireMsgs := make([]map[string]string, 0, len(messages))
	for _, m := range messages {
		content := strings.TrimSpace(m.Content)
		if content == "" || m.Role == "system" {
			continue
		}
		role := "user"
		if m.Role == "assistant" {
			role = "assistant"
		}
		// Anthropic requires alternating roles; merge consecutive same-role messages cleanly
		if len(wireMsgs) > 0 && wireMsgs[len(wireMsgs)-1]["role"] == role {
			wireMsgs[len(wireMsgs)-1]["content"] += "\n" + content
			continue
		}
		wireMsgs = append(wireMsgs, map[string]string{"role": role, "content": content})
	}
	if len(wireMsgs) == 0 {
		return nil, errors.New("对话内容不能为空")
	}
	if wireMsgs[0]["role"] != "user" {
		wireMsgs = append([]map[string]string{{"role": "user", "content": "继续对话"}}, wireMsgs...)
	}

	// Anthropic temperature range is 0..1
	if temp > 1 {
		temp = 1
	}
	payload := map[string]any{
		"model":       model,
		"messages":    wireMsgs,
		"max_tokens":  maxTokens,
		"temperature": temp,
	}
	if sp := strings.TrimSpace(sysPrompt); sp != "" {
		payload["system"] = sp
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("User-Agent", "PrivateChat-LLM/1.0")
	if k := strings.TrimSpace(apiKey); k != "" {
		req.Header.Set("x-api-key", k)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 Anthropic 接口失败：%w", err)
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxLLMResponseBytes))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, extractUpstreamError(resp.StatusCode, respBytes)
	}

	var parsed struct {
		Model   string `json:"model"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, errors.New("无法解析 Anthropic 响应")
	}
	var parts []string
	for _, blk := range parsed.Content {
		if blk.Type == "text" && strings.TrimSpace(blk.Text) != "" {
			parts = append(parts, strings.TrimSpace(blk.Text))
		}
	}
	text := clampRunes(strings.Join(parts, "\n"), maxLLMReplyRunes)
	if text == "" {
		return nil, errors.New("Anthropic 返回内容为空")
	}
	usedModel := parsed.Model
	if usedModel == "" {
		usedModel = model
	}
	return &LLMResult{
		Content:          text,
		Model:            usedModel,
		PromptTokens:     parsed.Usage.InputTokens,
		CompletionTokens: parsed.Usage.OutputTokens,
		LatencyMs:        time.Since(start).Milliseconds(),
	}, nil
}

func callGemini(
	ctx context.Context,
	client *http.Client,
	baseURL, apiKey, model, sysPrompt string,
	messages []LLMMessage,
	temp float64,
	maxTokens int,
	start time.Time,
) (*LLMResult, error) {
	escapedModel := url.PathEscape(model)
	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent", baseURL, escapedModel)
	if strings.Contains(baseURL, ":generateContent") {
		endpoint = baseURL
	} else if strings.HasSuffix(strings.ToLower(baseURL), "/v1beta") || strings.HasSuffix(strings.ToLower(baseURL), "/v1") {
		endpoint = fmt.Sprintf("%s/models/%s:generateContent", baseURL, escapedModel)
	}

	contents := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		content := strings.TrimSpace(m.Content)
		if content == "" || m.Role == "system" {
			continue
		}
		role := "user"
		if m.Role == "assistant" {
			role = "model"
		}
		contents = append(contents, map[string]any{
			"role":  role,
			"parts": []map[string]string{{"text": content}},
		})
	}
	if len(contents) == 0 {
		return nil, errors.New("对话内容不能为空")
	}
	payload := map[string]any{
		"contents": contents,
		"generationConfig": map[string]any{
			"temperature":     temp,
			"maxOutputTokens": maxTokens,
		},
	}
	if sp := strings.TrimSpace(sysPrompt); sp != "" {
		payload["systemInstruction"] = map[string]any{
			"parts": []map[string]string{{"text": sp}},
		}
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "PrivateChat-LLM/1.0")
	if k := strings.TrimSpace(apiKey); k != "" {
		req.Header.Set("x-goog-api-key", k)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 Gemini 接口失败：%w", err)
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxLLMResponseBytes))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, extractUpstreamError(resp.StatusCode, respBytes)
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata struct {
			PromptTokenCount     int `json:"promptTokenCount"`
			CandidatesTokenCount int `json:"candidatesTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, errors.New("无法解析 Gemini 响应")
	}
	if len(parsed.Candidates) == 0 {
		return nil, errors.New("Gemini 返回了空候选结果")
	}
	var parts []string
	for _, p := range parsed.Candidates[0].Content.Parts {
		if strings.TrimSpace(p.Text) != "" {
			parts = append(parts, strings.TrimSpace(p.Text))
		}
	}
	text := clampRunes(strings.Join(parts, "\n"), maxLLMReplyRunes)
	if text == "" {
		return nil, errors.New("Gemini 返回内容为空")
	}
	return &LLMResult{
		Content:          text,
		Model:            model,
		PromptTokens:     parsed.UsageMetadata.PromptTokenCount,
		CompletionTokens: parsed.UsageMetadata.CandidatesTokenCount,
		LatencyMs:        time.Since(start).Milliseconds(),
	}, nil
}
