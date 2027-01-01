package bot

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxCardFields     = 12
	MaxCardBadges     = 6
	MaxCardInputs     = 6
	MaxCardActions    = 10
	MaxCardOptions    = 20
	MaxCardJSONBytes  = 16 * 1024
	MaxBotCommands    = 20
)

var (
	cardIdentRe  = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,48}$`)
	inputNameRe  = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,32}$`)
	commandKeyRe = regexp.MustCompile(`^/[a-zA-Z0-9_\p{Han}-]{1,24}$`)
)

// CardField represents one structured key/value item inside an interactive bot card.
type CardField struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Short bool   `json:"short,omitempty"`
}

// CardBadge represents a compact status tag pill on a card header or body.
type CardBadge struct {
	Text string `json:"text"`
	Tone string `json:"tone,omitempty"` // brand | info | success | warn | danger | neutral
}

// CardProgress represents a visual progress bar primitive (e.g. team slots 3/5, task progress).
type CardProgress struct {
	Label       string `json:"label,omitempty"`
	Value       int    `json:"value"`
	Max         int    `json:"max"`
	Tone        string `json:"tone,omitempty"` // brand | info | success | warn | danger | neutral
	ShowPercent bool   `json:"show_percent,omitempty"`
}

// CardInputOption represents one dropdown option for a select input on a card.
type CardInputOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// CardInput represents a generic interactive form control inside a card.
type CardInput struct {
	Name         string            `json:"name"`
	Label        string            `json:"label"`
	Placeholder  string            `json:"placeholder,omitempty"`
	Type         string            `json:"type"` // text | password | textarea | number | select | member_select | checkbox
	DefaultValue string            `json:"default_value,omitempty"`
	Required     bool              `json:"required,omitempty"`
	MaxLength    int               `json:"max_length,omitempty"`
	Min          *int              `json:"min,omitempty"`
	Max          *int              `json:"max,omitempty"`
	Step         *int              `json:"step,omitempty"`
	Options      []CardInputOption `json:"options,omitempty"`
}

// PrivateModal represents an ephemeral, actor-only result dialog returned synchronously
// from a card.action webhook (never persisted to group messages or broadcast to other members).
type PrivateModal struct {
	Title    string `json:"title"`
	Content  string `json:"content"`
	CopyText string `json:"copy_text,omitempty"`
	Tone     string `json:"tone,omitempty"` // info | success | warn | danger | brand | neutral
}

// SanitizePrivateModal normalizes and enforces length limits on an ephemeral private modal payload.
func SanitizePrivateModal(in *PrivateModal) *PrivateModal {
	if in == nil {
		return nil
	}
	title := clampRunes(in.Title, 80)
	content := clampRunes(in.Content, 2000)
	copyText := clampRunes(in.CopyText, 512)
	if title == "" && content == "" {
		return nil
	}
	if title == "" {
		title = "操作结果"
	}
	return &PrivateModal{
		Title:    title,
		Content:  content,
		CopyText: copyText,
		Tone:     normalizeCardTone(in.Tone),
	}
}

// CardAction represents a clickable button on an interactive bot card.
type CardAction struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Style     string `json:"style,omitempty"`      // primary | default | danger | success
	Type      string `json:"type"`                 // callback | command | link
	Value     string `json:"value,omitempty"`      // payload returned on callback or command text
	URL       string `json:"url,omitempty"`        // http/https URL when type == "link"
	Confirm   string `json:"confirm,omitempty"`    // optional confirm prompt before execution
	RoleLimit string `json:"role_limit,omitempty"` // "" (all members) | "admin" (owner/admin only)
	Disabled  bool   `json:"disabled,omitempty"`
}

// Card defines a structured interactive message card sent and updated by group bots.
type Card struct {
	ID         string       `json:"id"`
	BotID      int64        `json:"bot_id,omitempty"`
	Title      string       `json:"title"`
	Subtitle   string       `json:"subtitle,omitempty"`
	Theme      string       `json:"theme,omitempty"` // brand | info | success | warn | danger | neutral
	HeaderTag  string        `json:"header_tag,omitempty"`
	Badges     []CardBadge   `json:"badges,omitempty"`
	ImageURL   string        `json:"image_url,omitempty"`
	Markdown   string        `json:"markdown,omitempty"`
	Progress   *CardProgress `json:"progress,omitempty"`
	Fields     []CardField   `json:"fields,omitempty"`
	Inputs     []CardInput   `json:"inputs,omitempty"`
	Actions    []CardAction  `json:"actions,omitempty"`
	Footer     string       `json:"footer,omitempty"`
	StatusText string       `json:"status_text,omitempty"`
	Disabled   bool         `json:"disabled,omitempty"`
	Version    int          `json:"version"`
	UpdatedAt  int64        `json:"updated_at"`
}

// CommandDef describes one slash command registered by a group bot for client autocomplete & help.
type CommandDef struct {
	Command     string `json:"command"`
	Description string `json:"description"`
	Usage       string `json:"usage,omitempty"`
}

func clampRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > max {
		return string(r[:max])
	}
	return s
}

func randomCardID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "card_" + hex.EncodeToString(b)
}

func isSafeCardLinkURL(raw string) bool {
	if raw == "" || len(raw) > 1024 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Hostname() != ""
}

func isSafeInternalFileURL(raw string) bool {
	if raw == "" {
		return true
	}
	if !strings.HasPrefix(raw, "/api/files/") || len(raw) > 96 {
		return false
	}
	if strings.ContainsAny(raw, " \t\r\n?&#\\") || strings.Contains(raw, "..") {
		return false
	}
	fid := strings.TrimPrefix(raw, "/api/files/")
	return fid != "" && !strings.Contains(fid, "/")
}

// SanitizeCard validates and normalizes an interactive bot card, enforcing strict size and safety boundaries.
func SanitizeCard(in *Card, botID int64, prevVersion int, prevID string) (*Card, error) {
	if in == nil {
		return nil, errors.New("卡片内容不能为空")
	}
	title := clampRunes(in.Title, 80)
	if title == "" {
		return nil, errors.New("卡片标题不能为空")
	}
	theme := strings.ToLower(strings.TrimSpace(in.Theme))
	switch theme {
	case "", "brand":
		theme = "brand"
	case "info", "success", "warn", "danger", "neutral":
	default:
		theme = "brand"
	}

	imgURL := strings.TrimSpace(in.ImageURL)
	if imgURL != "" && !isSafeInternalFileURL(imgURL) {
		return nil, errors.New("卡片图片地址仅允许使用通过 Bot API 上传的站内 /api/files/... 文件")
	}

	out := &Card{
		ID:         strings.TrimSpace(in.ID),
		BotID:      botID,
		Title:      title,
		Subtitle:   clampRunes(in.Subtitle, 120),
		Theme:      theme,
		HeaderTag:  clampRunes(in.HeaderTag, 24),
		ImageURL:   imgURL,
		Markdown:   clampRunes(in.Markdown, 4000),
		Footer:     clampRunes(in.Footer, 120),
		StatusText: clampRunes(in.StatusText, 160),
		Disabled:   in.Disabled,
		Version:    prevVersion + 1,
		UpdatedAt:  time.Now().Unix(),
	}
	if prevID != "" {
		out.ID = prevID
	} else if out.ID == "" || !cardIdentRe.MatchString(out.ID) {
		out.ID = randomCardID()
	}

	if len(in.Badges) > MaxCardBadges {
		return nil, errors.New("卡片标签徽章不能超过 6 个")
	}
	for _, b := range in.Badges {
		txt := clampRunes(b.Text, 24)
		if txt == "" {
			continue
		}
		tone := normalizeCardTone(b.Tone)
		out.Badges = append(out.Badges, CardBadge{Text: txt, Tone: tone})
	}

	if in.Progress != nil {
		maxVal := in.Progress.Max
		if maxVal <= 0 {
			maxVal = 100
		}
		if maxVal > 1_000_000 {
			maxVal = 1_000_000
		}
		val := in.Progress.Value
		if val < 0 {
			val = 0
		}
		if val > maxVal {
			val = maxVal
		}
		out.Progress = &CardProgress{
			Label:       clampRunes(in.Progress.Label, 60),
			Value:       val,
			Max:         maxVal,
			Tone:        normalizeCardTone(in.Progress.Tone),
			ShowPercent: in.Progress.ShowPercent,
		}
	}

	if len(in.Fields) > MaxCardFields {
		return nil, errors.New("卡片信息字段不能超过 12 项")
	}
	for _, f := range in.Fields {
		lbl := clampRunes(f.Label, 40)
		val := clampRunes(f.Value, 200)
		if lbl == "" && val == "" {
			continue
		}
		out.Fields = append(out.Fields, CardField{
			Label: lbl,
			Value: val,
			Short: f.Short,
		})
	}

	if len(in.Inputs) > MaxCardInputs {
		return nil, errors.New("卡片交互输入项不能超过 6 个")
	}
	seenInputs := make(map[string]struct{}, len(in.Inputs))
	for _, inp := range in.Inputs {
		name := strings.TrimSpace(inp.Name)
		if !inputNameRe.MatchString(name) {
			return nil, errors.New("卡片输入项 name 仅允许 1–32 位字母、数字、下划线或连字符")
		}
		if _, dup := seenInputs[name]; dup {
			return nil, errors.New("卡片输入项 name 不能重复")
		}
		seenInputs[name] = struct{}{}
		typ := strings.ToLower(strings.TrimSpace(inp.Type))
		if typ == "" {
			typ = "text"
		}
		switch typ {
		case "text", "password", "textarea", "number", "select", "member_select", "checkbox":
		default:
			return nil, errors.New("卡片输入项 type 仅支持 text / password / textarea / number / select / member_select / checkbox")
		}
		maxLen := inp.MaxLength
		if maxLen <= 0 {
			if typ == "textarea" {
				maxLen = 300
			} else {
				maxLen = 120
			}
		}
		if maxLen > 500 {
			maxLen = 500
		}
		defVal := clampRunes(inp.DefaultValue, maxLen)
		if typ == "password" {
			// Never allow plaintext password defaults to be persisted in group messages or broadcast
			defVal = ""
		} else if typ == "checkbox" {
			if defVal == "true" || defVal == "1" {
				defVal = "true"
			} else {
				defVal = "false"
			}
		}
		cleanInp := CardInput{
			Name:         name,
			Label:        clampRunes(inp.Label, 40),
			Placeholder:  clampRunes(inp.Placeholder, 80),
			Type:         typ,
			DefaultValue: defVal,
			Required:     inp.Required,
			MaxLength:    maxLen,
		}
		if typ == "number" {
			if inp.Min != nil {
				v := *inp.Min
				cleanInp.Min = &v
			}
			if inp.Max != nil {
				v := *inp.Max
				cleanInp.Max = &v
			}
			if cleanInp.Min != nil && cleanInp.Max != nil && *cleanInp.Min > *cleanInp.Max {
				return nil, errors.New("数字输入项 min 不能大于 max")
			}
			if inp.Step != nil && *inp.Step > 0 {
				v := *inp.Step
				cleanInp.Step = &v
			}
		}
		if typ == "select" {
			if len(inp.Options) == 0 || len(inp.Options) > MaxCardOptions {
				return nil, errors.New("下拉输入项须提供 1–20 个选项")
			}
			for _, o := range inp.Options {
				ol := clampRunes(o.Label, 40)
				ov := clampRunes(o.Value, 80)
				if ol == "" && ov == "" {
					continue
				}
				if ol == "" {
					ol = ov
				}
				if ov == "" {
					ov = ol
				}
				cleanInp.Options = append(cleanInp.Options, CardInputOption{Label: ol, Value: ov})
			}
			if len(cleanInp.Options) == 0 {
				return nil, errors.New("下拉输入项选项不能为空")
			}
		}
		out.Inputs = append(out.Inputs, cleanInp)
	}

	if len(in.Actions) > MaxCardActions {
		return nil, errors.New("卡片交互按钮不能超过 10 个")
	}
	seenActions := make(map[string]struct{}, len(in.Actions))
	for _, act := range in.Actions {
		id := strings.TrimSpace(act.ID)
		if !cardIdentRe.MatchString(id) {
			return nil, errors.New("卡片按钮 id 仅允许 1–48 位字母、数字或 _ . : -")
		}
		if _, dup := seenActions[id]; dup {
			return nil, errors.New("卡片按钮 id 不能重复")
		}
		seenActions[id] = struct{}{}
		lbl := clampRunes(act.Label, 24)
		if lbl == "" {
			return nil, errors.New("卡片按钮文案不能为空")
		}
		style := strings.ToLower(strings.TrimSpace(act.Style))
		switch style {
		case "", "default":
			style = "default"
		case "primary", "danger", "success":
		default:
			style = "default"
		}
		typ := strings.ToLower(strings.TrimSpace(act.Type))
		if typ == "" {
			typ = "callback"
		}
		switch typ {
		case "callback", "command", "link":
		default:
			return nil, errors.New("卡片按钮 type 仅支持 callback / command / link")
		}
		roleLimit := strings.ToLower(strings.TrimSpace(act.RoleLimit))
		if roleLimit != "" && roleLimit != "admin" {
			return nil, errors.New("卡片按钮 role_limit 仅支持空值或 admin")
		}
		linkURL := strings.TrimSpace(act.URL)
		val := clampRunes(act.Value, 256)
		if typ == "link" {
			if !isSafeCardLinkURL(linkURL) {
				return nil, errors.New("卡片外链按钮 URL 必须为合法的 http:// 或 https:// 地址")
			}
		} else {
			linkURL = ""
		}
		if typ == "command" && val == "" {
			return nil, errors.New("指令按钮必须提供 value（将发送到群聊的命令文本）")
		}
		out.Actions = append(out.Actions, CardAction{
			ID:        id,
			Label:     lbl,
			Style:     style,
			Type:      typ,
			Value:     val,
			URL:       linkURL,
			Confirm:   clampRunes(act.Confirm, 120),
			RoleLimit: roleLimit,
			Disabled:  act.Disabled,
		})
	}

	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxCardJSONBytes {
		return nil, errors.New("卡片内容序列化后超出 16KB 上限")
	}
	return out, nil
}

func normalizeCardTone(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "info", "success", "warn", "danger", "neutral":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "brand"
	}
}

// ValidateCardInputs checks user-submitted input values against the card's declared input schema.
func ValidateCardInputs(card *Card, raw map[string]string) (map[string]string, error) {
	cleaned := make(map[string]string, len(card.Inputs))
	for _, inp := range card.Inputs {
		lbl := inp.Label
		if lbl == "" {
			lbl = inp.Name
		}
		maxLen := inp.MaxLength
		if maxLen <= 0 || maxLen > 500 {
			maxLen = 120
		}
		if inp.Type == "password" {
			// Preserve exact user-entered password (no TrimSpace, no default_value fallback, no silent truncation)
			pwd := ""
			if raw != nil {
				pwd = raw[inp.Name]
			}
			if inp.Required && pwd == "" {
				return nil, errors.New("请填写必填项：" + lbl)
			}
			if utf8.RuneCountInString(pwd) > maxLen {
				return nil, fmt.Errorf("%s 长度不能超过 %d 个字符", lbl, maxLen)
			}
			cleaned[inp.Name] = pwd
			continue
		}
		val := ""
		if raw != nil {
			val = strings.TrimSpace(raw[inp.Name])
		}
		if val == "" && inp.Type != "checkbox" {
			val = inp.DefaultValue
		}
		if inp.Type == "checkbox" {
			checked := val == "true" || val == "1" || val == "on"
			if inp.Required && !checked {
				return nil, errors.New("请先勾选必填项：" + lbl)
			}
			if checked {
				cleaned[inp.Name] = "true"
			} else {
				cleaned[inp.Name] = "false"
			}
			continue
		}
		if inp.Required && val == "" {
			return nil, errors.New("请填写必填项：" + lbl)
		}
		if inp.Type == "select" && val != "" {
			valid := false
			for _, opt := range inp.Options {
				if opt.Value == val {
					valid = true
					break
				}
			}
			if !valid {
				return nil, errors.New("下拉选择值无效：" + lbl)
			}
		}
		if inp.Type == "number" && val != "" {
			num, err := strconv.Atoi(val)
			if err != nil {
				return nil, errors.New("请输入有效整数：" + lbl)
			}
			if inp.Min != nil && num < *inp.Min {
				return nil, fmt.Errorf("%s 不能小于 %d", lbl, *inp.Min)
			}
			if inp.Max != nil && num > *inp.Max {
				return nil, fmt.Errorf("%s 不能大于 %d", lbl, *inp.Max)
			}
			val = strconv.Itoa(num)
		}
		if inp.Type == "member_select" && val != "" {
			uid, err := strconv.ParseInt(val, 10, 64)
			if err != nil || uid <= 0 {
				return nil, errors.New("请选择有效的群成员：" + lbl)
			}
			val = strconv.FormatInt(uid, 10)
		}
		cleaned[inp.Name] = clampRunes(val, maxLen)
	}
	return cleaned, nil
}

// SanitizeCommands validates and normalizes custom bot command declarations.
func SanitizeCommands(cmds []CommandDef) ([]CommandDef, error) {
	if len(cmds) > MaxBotCommands {
		return nil, errors.New("单个机器人最多注册 20 条自定义指令")
	}
	seen := make(map[string]struct{}, len(cmds))
	out := make([]CommandDef, 0, len(cmds))
	for _, c := range cmds {
		cmd := strings.TrimSpace(c.Command)
		if cmd == "" {
			continue
		}
		if !strings.HasPrefix(cmd, "/") {
			cmd = "/" + cmd
		}
		if !commandKeyRe.MatchString(cmd) {
			return nil, errors.New("指令格式无效（需以 / 开头，1–24 位字母/数字/中文/下划线）：" + cmd)
		}
		low := strings.ToLower(cmd)
		if _, dup := seen[low]; dup {
			continue
		}
		seen[low] = struct{}{}
		out = append(out, CommandDef{
			Command:     cmd,
			Description: clampRunes(c.Description, 80),
			Usage:       clampRunes(c.Usage, 80),
		})
	}
	return out, nil
}

// ParseCommandTrigger extracts mention/command/args from a group text message for a given bot name.
func ParseCommandTrigger(text, botName string) (mentioned bool, command string, args string) {
	trimmed := strings.TrimSpace(text)
	if botName != "" && strings.Contains(trimmed, "@"+botName) {
		mentioned = true
	}
	body := trimmed
	if botName != "" && strings.HasPrefix(body, "@"+botName) {
		body = strings.TrimSpace(strings.TrimPrefix(body, "@"+botName))
	}
	if strings.HasPrefix(body, "/") {
		fields := strings.Fields(body)
		if len(fields) > 0 {
			command = fields[0]
			args = strings.TrimSpace(strings.TrimPrefix(body, fields[0]))
		}
	}
	return mentioned, command, args
}
