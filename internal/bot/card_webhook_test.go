package bot

import (
	"strings"
	"testing"
)

func TestSanitizeCardStripsPasswordDefaultValue(t *testing.T) {
	card, err := SanitizeCard(&Card{
		Title: "账号自助面板",
		Inputs: []CardInput{
			{
				Name:         "password",
				Label:        "游戏密码",
				Type:         "password",
				DefaultValue: "LeakedPlaintext123",
				MaxLength:    32,
			},
			{
				Name:         "account_name",
				Label:        "登录账号",
				Type:         "text",
				DefaultValue: "pc10001",
				MaxLength:    20,
			},
		},
		Actions: []CardAction{
			{ID: "acc_change_pwd", Label: "修改密码", Type: "callback"},
		},
	}, 7, 0, "")
	if err != nil {
		t.Fatalf("SanitizeCard unexpected error: %v", err)
	}
	if card.Inputs[0].DefaultValue != "" {
		t.Fatalf("expected password default_value to be stripped, got %q", card.Inputs[0].DefaultValue)
	}
	if card.Inputs[1].DefaultValue != "pc10001" {
		t.Fatalf("expected text default_value preserved, got %q", card.Inputs[1].DefaultValue)
	}
}

func TestValidateCardInputsPasswordExactAndNoSilentTruncate(t *testing.T) {
	card := &Card{
		Title: "QQ飞车 · 账号自助服务",
		Inputs: []CardInput{
			{Name: "account_name", Label: "账号", Type: "text", MaxLength: 20},
			{Name: "role_uin", Label: "角色Uin", Type: "number"},
			{Name: "password", Label: "游戏密码", Type: "password", MaxLength: 32, DefaultValue: "ignored_default"},
		},
	}

	// 1. Optional password left empty (e.g., clicking acc_register / acc_view_pwd) MUST pass as ""
	cleaned, err := ValidateCardInputs(card, map[string]string{
		"account_name": "  pc_demo  ",
		"password":     "",
	})
	if err != nil {
		t.Fatalf("expected optional empty password to pass, got %v", err)
	}
	if cleaned["account_name"] != "pc_demo" {
		t.Fatalf("expected trimmed text input, got %q", cleaned["account_name"])
	}
	if cleaned["password"] != "" {
		t.Fatalf("expected empty password (not default_value fallback), got %q", cleaned["password"])
	}

	// 2. Password with leading/trailing spaces MUST be preserved verbatim (not trimmed)
	exactPwd := "  Abc 123  "
	cleaned, err = ValidateCardInputs(card, map[string]string{
		"password": exactPwd,
	})
	if err != nil {
		t.Fatalf("expected spaced password within max_length to pass, got %v", err)
	}
	if cleaned["password"] != exactPwd {
		t.Fatalf("expected exact password %q, got %q", exactPwd, cleaned["password"])
	}

	// 3. Password exceeding max_length MUST fail explicitly (never silently truncated)
	tooLong := strings.Repeat("a", 33)
	if _, err := ValidateCardInputs(card, map[string]string{"password": tooLong}); err == nil {
		t.Fatalf("expected error for password exceeding max_length=32")
	}

	// 4. Required password empty MUST fail
	reqCard := &Card{
		Title: "必填密码",
		Inputs: []CardInput{
			{Name: "pin", Label: "管理口令", Type: "password", Required: true, MaxLength: 16},
		},
	}
	if _, err := ValidateCardInputs(reqCard, map[string]string{"pin": ""}); err == nil {
		t.Fatalf("expected error for empty required password")
	}
}

func TestRedactWebhookLogPayloadFailClosed(t *testing.T) {
	secret := "MyTopSecret#2027"
	rawBody := []byte(`{"event":"card.action","inputs":{"password":"` + secret + `","account_name":"pc1001"}}`)

	// Case 1: map[string]string
	got1 := redactWebhookLogPayload(map[string]any{
		"event": "card.action",
		"inputs": map[string]string{
			"password":     secret,
			"account_name": "pc1001",
		},
	}, rawBody, []string{"password"})
	if strings.Contains(got1, secret) || !strings.Contains(got1, `"password":"***"`) {
		t.Fatalf("map[string]string redaction failed: %s", got1)
	}

	// Case 2: map[string]any (e.g., generic JSON unmarshaled map)
	got2 := redactWebhookLogPayload(map[string]any{
		"event": "card.action",
		"inputs": map[string]any{
			"password":     secret,
			"account_name": "pc1001",
		},
	}, rawBody, []string{"password"})
	if strings.Contains(got2, secret) || !strings.Contains(got2, `"password":"***"`) {
		t.Fatalf("map[string]any redaction failed: %s", got2)
	}

	// Case 3: unexpected inputs type -> fail closed (never falls back to rawBody)
	got3 := redactWebhookLogPayload(map[string]any{
		"event":  "card.action",
		"inputs": secret,
	}, rawBody, []string{"password"})
	if strings.Contains(got3, secret) || !strings.Contains(got3, `"inputs":"[redacted]"`) {
		t.Fatalf("unexpected type fail-closed failed: %s", got3)
	}

	// Case 4: unmarshalable field forces json.Marshal error -> fail closed (never falls back to rawBody)
	got4 := redactWebhookLogPayload(map[string]any{
		"event":  "card.action",
		"inputs": map[string]string{"password": secret},
		"bad":    func() {},
	}, rawBody, []string{"password"})
	if strings.Contains(got4, secret) || !strings.Contains(got4, `"_redacted":true`) {
		t.Fatalf("marshal error fail-closed failed: %s", got4)
	}
}
