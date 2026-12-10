package health

import (
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const logLimit = 50_000
const cacheTTL = 30 * time.Second

type Channel struct {
	ID, Name string
	Enabled  bool
}
type ModelState struct {
	ID, ModelKey         string
	Enabled              bool
	Protocol, Capability string
}
type Store interface {
	SystemChannels(bool) ([]Channel, error)
	AdminModelHealthLogs(time.Time, time.Time, []string, int) ([]model.ApiCallLog, error)
	ModelState(string, string) (ModelState, error)
	SetChannelModelEnabled(string, string, bool) error
}
type ChannelAdminPort interface {
	AdminChannelModelsRaw(*model.User, string) ([]json.RawMessage, error)
	SyncChannelModelNames(string) error
	InvalidateRouteCatalog()
	ChannelModelRaw(string, string) (json.RawMessage, error)
}
type AuditPort interface {
	AppendAdminAudit(*model.User, string, string, string, string, json.RawMessage) error
}
type Options struct {
	Store    Store
	Channels ChannelAdminPort
	Audit    AuditPort
}

// This cache has exactly one owner for this runtime. Host legacy cache fields must be removed.
type Service struct {
	deps  Options
	mu    sync.Mutex
	cache *AdminChannelModelHealthReport
}

func New(deps Options) (*Service, error) { s := &Service{deps: deps}; return s, s.ready() }
func nilPort(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}
func (s *Service) ready() error {
	if s == nil {
		return kernel.NewAppError(503, "模型健康服务未配置")
	}
	for _, p := range []any{s.deps.Store, s.deps.Channels, s.deps.Audit} {
		if nilPort(p) {
			return kernel.NewAppError(503, "模型健康服务未配置")
		}
	}
	return nil
}
func (s *Service) authorize(actor *model.User) error {
	if err := channeladmin.RequireAdmin(actor); err != nil {
		return err
	}
	return s.ready()
}
func (s *Service) AdminAllChannelModels(actor *model.User) ([]json.RawMessage, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	channels, err := s.deps.Store.SystemChannels(true)
	if err != nil {
		return nil, err
	}
	result := make([]json.RawMessage, 0)
	for _, channel := range channels {
		items, err := s.deps.Channels.AdminChannelModelsRaw(actor, channel.ID)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			merged, err := mergeChannelFields(item, channel)
			if err != nil {
				return nil, err
			}
			result = append(result, merged)
		}
	}
	return result, nil
}
func mergeChannelFields(raw json.RawMessage, c Channel) (json.RawMessage, error) {
	// Decode only the object envelope into RawMessage values: no number becomes float64.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, kernel.NewAppError(500, "渠道模型响应无效")
	}
	name, err := json.Marshal(c.Name)
	if err != nil {
		return nil, err
	}
	enabled, err := json.Marshal(c.Enabled)
	if err != nil {
		return nil, err
	}
	fields["channelName"] = name
	fields["channelEnabled"] = enabled
	return json.Marshal(fields)
}
func (s *Service) AdminChannelModelHealth(actor *model.User, channelID string) (*AdminChannelModelHealthReport, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	report, err := s.cachedReport(time.Now().UTC())
	if err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return report, nil
	}
	filtered := &AdminChannelModelHealthReport{ComputedAt: report.ComputedAt, Truncated: report.Truncated, Items: make([]AdminChannelModelHealth, 0)}
	for _, item := range report.Items {
		if item.ChannelID == channelID {
			filtered.Items = append(filtered.Items, item)
		}
	}
	return filtered, nil
}
func (s *Service) cachedReport(now time.Time) (*AdminChannelModelHealthReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache != nil && now.Sub(s.cache.ComputedAt) < cacheTTL {
		return s.cache, nil
	}
	channels, err := s.deps.Store.SystemChannels(true)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(channels))
	for _, c := range channels {
		ids = append(ids, c.ID)
	}
	logs, err := s.deps.Store.AdminModelHealthLogs(now.Add(-7*24*time.Hour), now, ids, logLimit)
	if err != nil {
		return nil, err
	}
	report := BuildReport(logs, now)
	report.Truncated = len(logs) >= logLimit
	s.cache = report
	return report, nil
}
func (s *Service) SetAdminChannelModelEnabled(actor *model.User, channelID, id string, enabled bool) (json.RawMessage, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	item, err := s.deps.Store.ModelState(channelID, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	rawItem, err := s.deps.Channels.ChannelModelRaw(channelID, item.ID)
	if err != nil {
		return nil, err
	}
	if item.Enabled == enabled {
		return rawItem, nil
	}
	if enabled && (item.Protocol == "" || item.Capability == "") {
		return nil, kernel.BadAuthRequest("模型尚未配置能力与请求协议，请先编辑模型")
	}
	if err := s.deps.Store.SetChannelModelEnabled(channelID, item.ID, enabled); err != nil {
		return nil, err
	}
	s.deps.Channels.InvalidateRouteCatalog()
	if err := s.deps.Channels.SyncChannelModelNames(channelID); err != nil {
		return nil, err
	}
	// Original syncLogicalModelsFromChannelModel only invalidates the same catalog.
	s.deps.Channels.InvalidateRouteCatalog()
	action, summary := "channel_model.disable", "停用渠道模型 "+item.ModelKey
	if enabled {
		action, summary = "channel_model.enable", "启用渠道模型 "+item.ModelKey
	}
	raw, err := json.Marshal(struct {
		ChannelID string `json:"channelId"`
		ModelKey  string `json:"modelKey"`
		Enabled   bool   `json:"enabled"`
	}{channelID, item.ModelKey, enabled})
	if err != nil {
		return nil, err
	}
	if err := s.deps.Audit.AppendAdminAudit(actor, action, "channel_model", item.ID, summary, raw); err != nil {
		return nil, err
	}
	return setEnabledField(rawItem, enabled)
}

func setEnabledField(raw json.RawMessage, enabled bool) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, kernel.NewAppError(500, "渠道模型响应无效")
	}
	value, err := json.Marshal(enabled)
	if err != nil {
		return nil, err
	}
	fields["enabled"] = value
	return json.Marshal(fields)
}
