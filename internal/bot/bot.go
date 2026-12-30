package bot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var rollRe = regexp.MustCompile(`^(\d{1,2})d(\d{1,4})$`)

type PollOption struct {
	Index int     `json:"index"`
	Text  string  `json:"text"`
	Votes []int64 `json:"votes"`
}

type Poll struct {
	ID        string       `json:"id"`
	GroupID   int64        `json:"group_id"`
	Question  string       `json:"question"`
	Options   []PollOption `json:"options"`
	CreatedBy int64        `json:"created_by"`
	CreatedAt int64        `json:"created_at"`
}

type Reply struct {
	Kind     string
	Body     string
	MetaJSON string
	Poll     *Poll
}

type RemindFn func(groupID int64, mentionUserID int64, text string)

type reminderItem struct {
	Timer      *time.Timer
	Note       string
	SenderName string
	FireAt     int64
}

type Engine struct {
	mu              sync.Mutex
	polls           map[string]*Poll
	reminds         map[int64]map[*time.Timer]*reminderItem
	closed          bool
	hookSem         chan struct{}
	transport       *http.Transport
	llmTransport    *http.Transport
	client          *http.Client
	onRemind        RemindFn
	allowHostsFn    AllowHostsFn
	llmAllowHostsFn AllowHostsFn
	onDelivery      DeliveryFn
}

const (
	maxRemindersPerGroup = 30
	maxInMemoryPolls     = 500
)

var (
	ErrPollNotFound  = errors.New("poll not found or expired")
	ErrPollWrongGrp  = errors.New("poll belongs to another group")
	ErrInvalidOption = errors.New("invalid option")
	cgnatNet         = func() *net.IPNet { _, n, _ := net.ParseCIDR("100.64.0.0/10"); return n }()
)

func isBlockedWebhookIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	if cgnatNet != nil && cgnatNet.Contains(ip) {
		return true
	}
	return false
}

func NewEngine(onRemind RemindFn) *Engine {
	return NewEngineWithConfig(onRemind, nil, nil)
}

func buildSafeTransport(dialTimeout time.Duration, allowFn func() []string, label string) *http.Transport {
	dialer := &net.Dialer{Timeout: dialTimeout, KeepAlive: 15 * time.Second}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			explicitAllowed := isTargetExplicitlyAllowed(host, port, allowFn())
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("resolve %s host failed", label)
			}
			var safeIP net.IP
			for _, ipAddr := range ips {
				if !explicitAllowed && isBlockedWebhookIP(ipAddr.IP) {
					return nil, fmt.Errorf("blocked unsafe %s resolved IP %s", label, ipAddr.IP.String())
				}
				if safeIP == nil {
					safeIP = ipAddr.IP
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(safeIP.String(), port))
		},
		MaxIdleConns:        24,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 6 * time.Second,
	}
}

func NewEngineWithConfig(onRemind RemindFn, allowHostsFn AllowHostsFn, onDelivery DeliveryFn) *Engine {
	e := &Engine{
		polls:        make(map[string]*Poll),
		reminds:      make(map[int64]map[*time.Timer]*reminderItem),
		hookSem:      make(chan struct{}, 24),
		onRemind:     onRemind,
		allowHostsFn: allowHostsFn,
		onDelivery:   onDelivery,
	}
	e.transport = buildSafeTransport(4*time.Second, e.allowHosts, "webhook")
	e.llmTransport = buildSafeTransport(10*time.Second, e.llmAllowHosts, "llm")
	e.client = e.buildWebhookHTTPClient(5 * time.Second)
	return e
}

// SetLLMAllowHostsFn configures an isolated host/port allowlist for LLM API calls (separate from webhook_allow_hosts).
func (e *Engine) SetLLMAllowHostsFn(fn AllowHostsFn) {
	e.mu.Lock()
	e.llmAllowHostsFn = fn
	e.mu.Unlock()
}

func (e *Engine) llmAllowHosts() []string {
	e.mu.Lock()
	fn := e.llmAllowHostsFn
	e.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn()
}

// CancelGroupReminders stops and removes all pending /remind timers for a dissolved group.
func (e *Engine) CancelGroupReminders(groupID int64) {
	e.mu.Lock()
	timers := e.reminds[groupID]
	delete(e.reminds, groupID)
	e.mu.Unlock()
	for t := range timers {
		t.Stop()
	}
}

// Close stops all pending reminder timers and closes idle webhook HTTP connections.
func (e *Engine) Close() {
	e.mu.Lock()
	e.closed = true
	all := e.reminds
	e.reminds = make(map[int64]map[*time.Timer]*reminderItem)
	e.mu.Unlock()
	for _, timers := range all {
		for t := range timers {
			t.Stop()
		}
	}
	if e.transport != nil {
		e.transport.CloseIdleConnections()
	}
	if e.llmTransport != nil {
		e.llmTransport.CloseIdleConnections()
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// HandleBuiltinCommand parses slash commands like /help, /ping, /roll, /poll, /remind.
func (e *Engine) HandleBuiltinCommand(groupID, senderID int64, senderName, text string) *Reply {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "/") {
		return nil
	}
	parts := strings.Fields(trimmed)
	cmd := strings.ToLower(parts[0])
	rest := strings.TrimSpace(strings.TrimPrefix(trimmed, parts[0]))

	switch cmd {
	case "/help":
		return &Reply{
			Kind: "text",
			Body: strings.Join([]string{
				"群小助手机器人指令：",
				"/help — 查看机器人指令帮助",
				"/ping — 检测服务连通性",
				"/roll [NdM] — 多面跑团骰子（默认 1d100，最多 20 枚，如 /roll 2d6）",
				"/choose 选项1 | 选项2 — 随机帮你做决定",
				"/remind 10s 喝水 — 设置群内定时提醒（支持 s/m/h，/remind list 查看，/remind clear 清空）",
				"/whoami — 查看当前触发信息",
				"（提示：群签到、群投票、群抽奖、群模块请直接使用群面板对应功能入口）",
			}, "\n"),
		}
	case "/ping":
		return &Reply{
			Kind: "text",
			Body: fmt.Sprintf("pong! 当前服务时间 %s（消息 24h 后自删 · 群文件 7 天自删）", time.Now().Format("15:04:05")),
		}
	case "/whoami":
		return &Reply{
			Kind: "text",
			Body: fmt.Sprintf("触发者：%s（UID: %d） · 群 ID: %d", senderName, senderID, groupID),
		}
	case "/roll":
		count, sides := 1, 100
		if rest != "" {
			spec := strings.ToLower(strings.TrimSpace(rest))
			if m := rollRe.FindStringSubmatch(spec); len(m) == 3 {
				count, _ = strconv.Atoi(m[1])
				sides, _ = strconv.Atoi(m[2])
			} else if n, err := strconv.Atoi(spec); err == nil && n >= 2 && n <= 10000 {
				count, sides = 1, n
			} else {
				return &Reply{Kind: "text", Body: "格式示例：/roll 或 /roll 2d6 或 /roll 100"}
			}
		}
		if count < 1 {
			count = 1
		}
		if count > 20 {
			count = 20
		}
		if sides < 2 {
			sides = 2
		}
		results := make([]int, count)
		total := 0
		max := big.NewInt(int64(sides))
		for i := 0; i < count; i++ {
			n, _ := rand.Int(rand.Reader, max)
			v := int(n.Int64()) + 1
			results[i] = v
			total += v
		}
		if count == 1 {
			return &Reply{Kind: "text", Body: fmt.Sprintf("🎲 %s 掷出了 %d（1d%d）", senderName, total, sides)}
		}
		nums := make([]string, len(results))
		for i, v := range results {
			nums[i] = strconv.Itoa(v)
		}
		return &Reply{Kind: "text", Body: fmt.Sprintf("🎲 %s 掷出了 %dd%d = [%s]，合计 %d", senderName, count, sides, strings.Join(nums, " + "), total)}
	case "/choose":
		segs := strings.Split(rest, "|")
		var choices []string
		for _, s := range segs {
			s = strings.TrimSpace(s)
			if s != "" {
				if len([]rune(s)) > 40 {
					s = string([]rune(s)[:40])
				}
				choices = append(choices, s)
			}
		}
		if len(choices) < 2 {
			return &Reply{Kind: "text", Body: "格式示例：/choose 火锅 | 烧烤 | 披萨（至少 2 个选项）"}
		}
		if len(choices) > 20 {
			choices = choices[:20]
		}
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(choices))))
		picked := choices[n.Int64()]
		return &Reply{Kind: "text", Body: fmt.Sprintf("🎯 帮 %s 选好了：「%s」（共 %d 个候选）", senderName, picked, len(choices))}
	case "/poll":
		segs := strings.Split(rest, "|")
		var clean []string
		for _, s := range segs {
			s = strings.TrimSpace(s)
			if s != "" {
				clean = append(clean, s)
			}
		}
		if len(clean) < 3 {
			return &Reply{Kind: "text", Body: "格式示例：/poll 今晚吃什么 | 火锅 | 烧烤 | 披萨"}
		}
		if len(clean) > 7 {
			clean = clean[:7]
		}
		opts := make([]PollOption, 0, len(clean)-1)
		for i, txt := range clean[1:] {
			opts = append(opts, PollOption{Index: i, Text: txt, Votes: []int64{}})
		}
		poll := &Poll{
			ID:        "poll_" + randomHex(6),
			GroupID:   groupID,
			Question:  clean[0],
			Options:   opts,
			CreatedBy: senderID,
			CreatedAt: time.Now().Unix(),
		}
		e.mu.Lock()
		e.polls[poll.ID] = poll
		// Prune polls older than 24h and cap total map size to bound memory
		cutoff := time.Now().Unix() - 86400
		for k, p := range e.polls {
			if p.CreatedAt < cutoff {
				delete(e.polls, k)
			}
		}
		for len(e.polls) > maxInMemoryPolls {
			var oldestKey string
			var oldestTS int64 = 1<<63 - 1
			for k, p := range e.polls {
				if k != poll.ID && p.CreatedAt < oldestTS {
					oldestTS = p.CreatedAt
					oldestKey = k
				}
			}
			if oldestKey == "" {
				break
			}
			delete(e.polls, oldestKey)
		}
		e.mu.Unlock()
		meta, _ := json.Marshal(map[string]any{"poll": poll})
		return &Reply{
			Kind:     "poll",
			Body:     poll.Question,
			MetaJSON: string(meta),
			Poll:     poll,
		}
	case "/remind":
		if len(parts) == 2 && strings.EqualFold(parts[1], "list") {
			e.mu.Lock()
			items := make([]*reminderItem, 0, len(e.reminds[groupID]))
			for _, it := range e.reminds[groupID] {
				items = append(items, it)
			}
			e.mu.Unlock()
			if len(items) == 0 {
				return &Reply{Kind: "text", Body: "本群当前没有待触发的定时提醒"}
			}
			sort.Slice(items, func(i, j int) bool { return items[i].FireAt < items[j].FireAt })
			lines := []string{fmt.Sprintf("本群待触发提醒（共 %d 条）：", len(items))}
			for i, it := range items {
				rem := time.Until(time.Unix(it.FireAt, 0)).Round(time.Second)
				if rem < 0 {
					rem = 0
				}
				lines = append(lines, fmt.Sprintf("%d. [%s 后] %s（由 %s 设置）", i+1, rem.String(), it.Note, it.SenderName))
			}
			return &Reply{Kind: "text", Body: strings.Join(lines, "\n")}
		}
		if len(parts) == 2 && strings.EqualFold(parts[1], "clear") {
			e.mu.Lock()
			cnt := len(e.reminds[groupID])
			timers := e.reminds[groupID]
			delete(e.reminds, groupID)
			e.mu.Unlock()
			for t := range timers {
				t.Stop()
			}
			return &Reply{Kind: "text", Body: fmt.Sprintf("已清空本群 %d 条待触发定时提醒", cnt)}
		}
		if len(parts) < 3 {
			return &Reply{Kind: "text", Body: "格式示例：/remind 10m 喝水（支持 s/m/h，最长 12h；可用 /remind list 或 /remind clear）"}
		}
		dur, err := time.ParseDuration(parts[1])
		if err != nil || dur < 1*time.Second || dur > 12*time.Hour {
			return &Reply{Kind: "text", Body: "时间格式无效，示例：10s / 5m / 1h（范围 1s–12h）"}
		}
		note := strings.TrimSpace(strings.TrimPrefix(rest, parts[1]))
		if note == "" {
			return &Reply{Kind: "text", Body: "请填写提醒内容，如：/remind 5m 集合"}
		}
		if len([]rune(note)) > 200 {
			note = string([]rune(note)[:200])
		}
		if e.onRemind != nil {
			e.mu.Lock()
			if e.closed {
				e.mu.Unlock()
				return nil
			}
			if len(e.reminds[groupID]) >= maxRemindersPerGroup {
				e.mu.Unlock()
				return &Reply{Kind: "text", Body: fmt.Sprintf("本群待触发提醒已达上限（%d 条），请等待旧提醒触发后再添加", maxRemindersPerGroup)}
			}
			if e.reminds[groupID] == nil {
				e.reminds[groupID] = make(map[*time.Timer]*reminderItem)
			}
			var timer *time.Timer
			timer = time.AfterFunc(dur, func() {
				e.mu.Lock()
				if e.closed {
					e.mu.Unlock()
					return
				}
				set := e.reminds[groupID]
				if _, stillActive := set[timer]; !stillActive {
					e.mu.Unlock()
					return
				}
				delete(set, timer)
				if len(set) == 0 {
					delete(e.reminds, groupID)
				}
				e.mu.Unlock()
				e.onRemind(groupID, senderID, fmt.Sprintf("⏰ 提醒 @%s：%s", senderName, note))
			})
			e.reminds[groupID][timer] = &reminderItem{
				Timer:      timer,
				Note:       note,
				SenderName: senderName,
				FireAt:     time.Now().Add(dur).Unix(),
			}
			e.mu.Unlock()
		}
		return &Reply{Kind: "text", Body: fmt.Sprintf("已设置 %s 后提醒：%s", dur.String(), note)}
	default:
		return nil
	}
}

func (e *Engine) VotePoll(pollID string, expectedGroupID int64, optionIndex int, userID int64) (*Poll, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, ok := e.polls[pollID]
	if !ok {
		return nil, ErrPollNotFound
	}
	if expectedGroupID > 0 && p.GroupID != expectedGroupID {
		return nil, ErrPollWrongGrp
	}
	if optionIndex < 0 || optionIndex >= len(p.Options) {
		return nil, ErrInvalidOption
	}
	// Remove previous vote by this user (single choice toggle)
	for i := range p.Options {
		filtered := p.Options[i].Votes[:0]
		for _, uid := range p.Options[i].Votes {
			if uid != userID {
				filtered = append(filtered, uid)
			}
		}
		p.Options[i].Votes = filtered
	}
	p.Options[optionIndex].Votes = append(p.Options[optionIndex].Votes, userID)
	cp := *p
	cp.Options = make([]PollOption, len(p.Options))
	for i, o := range p.Options {
		votes := make([]int64, len(o.Votes))
		copy(votes, o.Votes)
		cp.Options[i] = PollOption{Index: o.Index, Text: o.Text, Votes: votes}
	}
	return &cp, nil
}
