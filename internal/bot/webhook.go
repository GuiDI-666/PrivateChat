package bot

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DeliveryResult captures observability telemetry for one webhook dispatch attempt sequence.
type DeliveryResult struct {
	BotID       int64
	DeliveryID  string
	Event       string
	TargetURL   string
	StatusCode  int
	LatencyMs   int64
	Attempts    int
	Success     bool
	ErrorMsg    string
	PayloadJSON string
	CreatedAt   int64
}

func truncateWebhookPayload(body []byte) string {
	const maxBytes = 8192
	if len(body) <= maxBytes {
		return string(body)
	}
	return string(body[:maxBytes])
}

// DeliveryFn persists or observes webhook delivery results.
type DeliveryFn func(res DeliveryResult)

// AllowHostsFn returns the current configured host allowlist for private/self-hosted webhooks.
type AllowHostsFn func() []string

// WebhookActionReply is an optional synchronous JSON response from a bot webhook on card.action.
type WebhookActionReply struct {
	Toast        string        `json:"toast,omitempty"`
	Card         *Card         `json:"card,omitempty"`
	Reply        string        `json:"reply,omitempty"`
	PrivateModal *PrivateModal `json:"private_modal,omitempty"`
}

func isTargetExplicitlyAllowed(host, port string, allowHosts []string) bool {
	if len(allowHosts) == 0 {
		return false
	}
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	p := strings.TrimSpace(port)
	for _, item := range allowHosts {
		raw := strings.TrimSpace(item)
		if raw == "" {
			continue
		}
		if ah, ap, err := net.SplitHostPort(raw); err == nil {
			ah = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(ah)), ".")
			if ah != "" && ah == h && ap == p {
				return true
			}
			continue
		}
		a := strings.TrimSuffix(strings.ToLower(strings.Trim(raw, "[]")), ".")
		if a != "" && a == h {
			return true
		}
	}
	return false
}

// IsSafeWebhookURL checks webhook URL safety using strict default public-IP SSRF rules.
func IsSafeWebhookURL(raw string) bool {
	return IsSafeWebhookURLWithPolicy(raw, nil)
}

// IsSafeWebhookURLWithPolicy validates a webhook URL while optionally permitting
// explicitly allowlisted self-hosted/LAN hosts (or exact host:port targets) configured by the server administrator.
func IsSafeWebhookURLWithPolicy(raw string, allowHosts []string) bool {
	if len(raw) > 1024 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return false
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	if isTargetExplicitlyAllowed(host, port, allowHosts) {
		return true
	}
	if host == "localhost" || host == "metadata" || host == "metadata.google.internal" ||
		strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedWebhookIP(ip) {
			return false
		}
	}
	return true
}

func (e *Engine) allowHosts() []string {
	if e.allowHostsFn == nil {
		return nil
	}
	return e.allowHostsFn()
}

func (e *Engine) buildWebhookHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: e.transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 || !IsSafeWebhookURLWithPolicy(req.URL.String(), e.allowHosts()) {
				return fmt.Errorf("blocked unsafe webhook redirect")
			}
			return nil
		},
	}
}

func signWebhookBody(secret, tsStr string, body []byte) (sigV1, sigV2 string) {
	mac1 := hmac.New(sha256.New, []byte(secret))
	mac1.Write(body)
	sigV1 = hex.EncodeToString(mac1.Sum(nil))

	mac2 := hmac.New(sha256.New, []byte(secret))
	mac2.Write([]byte(tsStr))
	mac2.Write([]byte("."))
	mac2.Write(body)
	sigV2 = hex.EncodeToString(mac2.Sum(nil))
	return sigV1, sigV2
}

func (e *Engine) sendOnce(ctx context.Context, client *http.Client, webhookURL, secret, event, deliveryID string, body []byte) (statusCode int, respBody []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	tsStr := strconv.FormatInt(time.Now().Unix(), 10)
	sigV1, sigV2 := signWebhookBody(secret, tsStr, body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "PrivateChat-BotWebhook/2.0")
	req.Header.Set("X-PrivateChat-Event", event)
	req.Header.Set("X-PrivateChat-Delivery", deliveryID)
	req.Header.Set("X-PrivateChat-Timestamp", tsStr)
	req.Header.Set("X-PrivateChat-Signature", "sha256="+sigV1)
	req.Header.Set("X-PrivateChat-Signature-V2", "sha256="+sigV2)

	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	respBody, _ = io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	return resp.StatusCode, respBody, nil
}

// DispatchWebhook sends a signed HMAC-SHA256 event asynchronously with bounded retries and telemetry.
func (e *Engine) DispatchWebhook(webhookURL, secret string, payload map[string]any) {
	var botID int64
	if v, ok := payload["bot_id"].(int64); ok {
		botID = v
	}
	event, _ := payload["event"].(string)
	if event == "" {
		event = "group.message"
	}
	e.DispatchWebhookEvent(botID, event, webhookURL, secret, payload)
}

// DispatchWebhookEvent dispatches a named event asynchronously with retry and delivery logging.
func (e *Engine) DispatchWebhookEvent(botID int64, event, webhookURL, secret string, payload map[string]any) {
	if !IsSafeWebhookURLWithPolicy(webhookURL, e.allowHosts()) {
		return
	}
	deliveryID := "dlv_" + randomHex(8)
	cloned := make(map[string]any, len(payload)+1)
	for k, v := range payload {
		cloned[k] = v
	}
	if _, exists := cloned["delivery_id"]; !exists {
		cloned["delivery_id"] = deliveryID
	}
	body, err := json.Marshal(cloned)
	if err != nil {
		return
	}

	select {
	case e.hookSem <- struct{}{}:
	default:
		// Drop excess burst webhook calls instead of spawning unbounded goroutines
		return
	}
	go func() {
		defer func() { <-e.hookSem }()
		start := time.Now()
		client := e.buildWebhookHTTPClient(5 * time.Second)
		backoffs := []time.Duration{0, 400 * time.Millisecond, 1200 * time.Millisecond}
		var lastStatus int
		var lastErr error
		attempts := 0

		for idx, delay := range backoffs {
			if delay > 0 {
				time.Sleep(delay)
			}
			attempts = idx + 1
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			st, _, reqErr := e.sendOnce(ctx, client, webhookURL, secret, event, deliveryID, body)
			cancel()
			lastStatus = st
			lastErr = reqErr
			if reqErr == nil && st >= 200 && st < 300 {
				break
			}
			// Do not retry 4xx client errors (except 429 Too Many Requests)
			if reqErr == nil && st >= 400 && st < 500 && st != http.StatusTooManyRequests {
				break
			}
		}

		res := DeliveryResult{
			BotID:       botID,
			DeliveryID:  deliveryID,
			Event:       event,
			TargetURL:   webhookURL,
			StatusCode:  lastStatus,
			LatencyMs:   time.Since(start).Milliseconds(),
			Attempts:    attempts,
			Success:     lastErr == nil && lastStatus >= 200 && lastStatus < 300,
			PayloadJSON: truncateWebhookPayload(body),
			CreatedAt:   time.Now().Unix(),
		}
		if lastErr != nil {
			res.ErrorMsg = clampRunes(lastErr.Error(), 240)
		} else if !res.Success {
			res.ErrorMsg = fmt.Sprintf("HTTP %d", lastStatus)
		}
		if e.onDelivery != nil && botID > 0 {
			e.onDelivery(res)
		}
	}()
}

// DispatchWebhookSync performs a single bounded-timeout webhook call and returns both
// delivery telemetry and response bytes (used for interactive card.action & test-webhook).
// Optional redactInputKeys specifies keys inside payload["inputs"] to mask in delivery logs.
func (e *Engine) DispatchWebhookSync(ctx context.Context, botID int64, event, webhookURL, secret string, payload map[string]any, redactInputKeys ...string) (DeliveryResult, []byte) {
	deliveryID := "dlv_" + randomHex(8)
	res := DeliveryResult{
		BotID:      botID,
		DeliveryID: deliveryID,
		Event:      event,
		TargetURL:  webhookURL,
		Attempts:   1,
		CreatedAt:  time.Now().Unix(),
	}
	if !IsSafeWebhookURLWithPolicy(webhookURL, e.allowHosts()) {
		res.ErrorMsg = "Webhook URL 不合法或命中受限地址"
		return res, nil
	}
	cloned := make(map[string]any, len(payload)+1)
	for k, v := range payload {
		cloned[k] = v
	}
	cloned["delivery_id"] = deliveryID
	body, err := json.Marshal(cloned)
	if err != nil {
		res.ErrorMsg = err.Error()
		return res, nil
	}
	if len(redactInputKeys) > 0 {
		if rawInputs, ok := cloned["inputs"].(map[string]string); ok && len(rawInputs) > 0 {
			redacted := make(map[string]string, len(rawInputs))
			for k, v := range rawInputs {
				redacted[k] = v
			}
			for _, rk := range redactInputKeys {
				if v, exists := redacted[rk]; exists && v != "" {
					redacted[rk] = "***"
				}
			}
			logClone := make(map[string]any, len(cloned))
			for k, v := range cloned {
				logClone[k] = v
			}
			logClone["inputs"] = redacted
			if lb, lErr := json.Marshal(logClone); lErr == nil {
				res.PayloadJSON = truncateWebhookPayload(lb)
			} else {
				res.PayloadJSON = truncateWebhookPayload(body)
			}
		} else {
			res.PayloadJSON = truncateWebhookPayload(body)
		}
	} else {
		res.PayloadJSON = truncateWebhookPayload(body)
	}
	start := time.Now()
	client := e.buildWebhookHTTPClient(4500 * time.Millisecond)
	callCtx, cancel := context.WithTimeout(ctx, 4500*time.Millisecond)
	defer cancel()

	st, respBody, reqErr := e.sendOnce(callCtx, client, webhookURL, secret, event, deliveryID, body)
	res.LatencyMs = time.Since(start).Milliseconds()
	res.StatusCode = st
	if reqErr != nil {
		res.ErrorMsg = clampRunes(reqErr.Error(), 240)
	} else if st >= 200 && st < 300 {
		res.Success = true
	} else {
		res.ErrorMsg = fmt.Sprintf("HTTP %d", st)
	}
	if e.onDelivery != nil && botID > 0 {
		e.onDelivery(res)
	}
	return res, respBody
}
