package modules

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"privatechat/internal/config"
	"privatechat/internal/store"
)

// SenderFunc delivers a group message from a module into the target group.
type SenderFunc func(groupID int64, botID *int64, senderName, kind, body, metaJSON string) *store.Message

// ConfigProvider returns the current runtime server configuration snapshot.
type ConfigProvider func() config.Config

// Meta describes an installable group feature module shown in the group modules drawer.
type Meta struct {
	Key           string   `json:"key"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Category      string   `json:"category"`
	Commands      []string `json:"commands"`
	MonitorURL    string   `json:"monitor_url,omitempty"`
	DefaultConfig any      `json:"default_config"`
}

// View combines catalog metadata with per-group installation state and live summary.
type View struct {
	Meta
	Installed bool           `json:"installed"`
	Enabled   bool           `json:"enabled"`
	Config    any            `json:"config"`
	AddedBy   int64          `json:"added_by,omitempty"`
	UpdatedAt int64          `json:"updated_at,omitempty"`
	Summary   map[string]any `json:"summary,omitempty"`
	LastError string         `json:"last_error,omitempty"`
}

// PushError conveys an HTTP-mappable error returned by manual module push.
type PushError struct {
	Status  int
	Code    string
	Message string
}

func (e *PushError) Error() string { return e.Message }

// ErrUnsupportedPush indicates a module does not implement manual push.
var ErrUnsupportedPush = errors.New("module does not support manual push")

// GroupModule is the plugin contract implemented by every extensible group feature module.
type GroupModule interface {
	Meta() Meta
	ParseConfig(rawJSON string) any
	MarshalConfig(raw json.RawMessage) (string, error)
	InitialBaselineIDs(ctx context.Context) []string
	Summary(ctx context.Context) (summary map[string]any, lastErr string)
	PollInterval() time.Duration
	SyncAndNotify(ctx context.Context, st *store.Store, send SenderFunc) (int, error)
	HandlesCommand(cmd string) bool
	HandleSlashCommand(ctx context.Context, groupID int64, st *store.Store, send SenderFunc)
	PushLatest(ctx context.Context, groupID int64, send SenderFunc) (*store.Message, error)
}

// Registry manages registered GroupModule plugins and their background sync loops.
type Registry struct {
	order   []string
	byKey   map[string]GroupModule
	qqspeed *QQSpeedModule
}

// NewRegistry constructs the default module registry with all built-in group modules.
func NewRegistry(cfgProvider ConfigProvider) *Registry {
	r := &Registry{
		byKey: make(map[string]GroupModule),
	}
	qq := NewQQSpeedModule(cfgProvider)
	r.qqspeed = qq
	r.Register(qq)
	return r
}

// Register adds a GroupModule plugin to the registry.
func (r *Registry) Register(m GroupModule) {
	if m == nil {
		return
	}
	key := m.Meta().Key
	if _, exists := r.byKey[key]; !exists {
		r.order = append(r.order, key)
	}
	r.byKey[key] = m
}

// Get returns the registered module by key.
func (r *Registry) Get(key string) (GroupModule, bool) {
	m, ok := r.byKey[strings.TrimSpace(key)]
	return m, ok
}

// All returns all registered modules in deterministic catalog order.
func (r *Registry) All() []GroupModule {
	out := make([]GroupModule, 0, len(r.order))
	for _, k := range r.order {
		if m, ok := r.byKey[k]; ok {
			out = append(out, m)
		}
	}
	return out
}

// QQSpeed exposes the built-in QQSpeed module for direct tests and sync hooks.
func (r *Registry) QQSpeed() *QQSpeedModule {
	return r.qqspeed
}

// MatchSlashCommand finds the module handling cmd (e.g. "/qqspeed", "/补丁").
func (r *Registry) MatchSlashCommand(cmd string) (GroupModule, bool) {
	for _, k := range r.order {
		if m := r.byKey[k]; m.HandlesCommand(cmd) {
			return m, true
		}
	}
	return nil, false
}

// StartLoops launches background sync goroutines for every registered module with a positive poll interval.
func (r *Registry) StartLoops(ctx context.Context, st *store.Store, send SenderFunc) {
	for _, m := range r.All() {
		mod := m
		poll := mod.PollInterval()
		if poll <= 0 {
			continue
		}
		key := mod.Meta().Key
		go func() {
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("[group-modules] panic in %s sync loop: %v", key, rec)
				}
			}()
			// Delay initial fetch briefly so server startup is never blocked
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			if n, err := mod.SyncAndNotify(ctx, st, send); err != nil {
				log.Printf("[group-modules] initial %s sync skipped/failed: %v", key, err)
			} else if n > 0 {
				log.Printf("[group-modules] %s pushed updates to %d group(s)", key, n)
			}

			ticker := time.NewTicker(poll)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if n, err := mod.SyncAndNotify(ctx, st, send); err != nil {
						log.Printf("[group-modules] %s sync failed: %v", key, err)
					} else if n > 0 {
						log.Printf("[group-modules] %s pushed updates to %d group(s)", key, n)
					}
				}
			}
		}()
	}
}
