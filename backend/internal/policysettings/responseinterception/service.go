// Package responseinterception owns response display rules and their settings.
// Persistence, administrator authorization and audit delivery stay behind ports.
package responseinterception

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const SettingKey = "response_interception"

const (
	maxResponseInterceptionRules        = 100
	maxResponseInterceptionTextRunes    = 200
	maxResponseInterceptionReplaceRunes = 500
	UnavailableMessage                  = "模型响应拦截服务不可用"
)

type Rule struct {
	Contains string `json:"contains"`
	Replace  string `json:"replace"`
}

type Setting struct {
	Enabled bool   `json:"enabled"`
	Rules   []Rule `json:"rules"`
}

// Record keeps persistence metadata without exposing an ORM model or error.
type Record struct {
	ValueJSON string
	UpdatedBy string
	CreatedAt time.Time
}

// Store.Load returns nil for an absent setting. All other errors retain their
// identity. Save preserves the existing row's creation time.
type Store interface {
	Load() (*Record, error)
	Save(Record) error
}

type Host interface {
	RequireAdmin(actor *model.User) error
	RecordUpdate(actor *model.User, before, after Setting) error
	FailureMessage(error) string
}

type Service struct {
	store Store
	host  Host
}

func New(store Store, host Host) *Service {
	if nilPort(store) {
		store = nil
	}
	if nilPort(host) {
		host = nil
	}
	return &Service{store: store, host: host}
}

func nilPort(port any) bool {
	if port == nil {
		return true
	}
	value := reflect.ValueOf(port)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func (s *Service) available() bool {
	return s != nil && !nilPort(s.store) && !nilPort(s.host)
}

func defaultResponseInterceptionSetting() Setting {
	return Setting{Rules: []Rule{}}
}

func (s *Service) requireAdmin(actor *model.User) error {
	if !s.available() {
		return kernel.NewAppError(503, UnavailableMessage)
	}
	if actor == nil {
		return kernel.Unauthorized("请先登录")
	}
	return s.host.RequireAdmin(actor)
}

func (s *Service) AdminResponseInterceptionSetting(actor *model.User) (*Setting, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	value, err := s.responseInterceptionSetting()
	if err != nil {
		return nil, err
	}
	return &value, nil
}

func (s *Service) UpdateResponseInterceptionSetting(actor *model.User, value Setting) (*Setting, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	value = normalizeResponseInterceptionSetting(value)
	if err := validateResponseInterceptionSetting(value); err != nil {
		return nil, err
	}
	before, err := s.responseInterceptionSetting()
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	current, err := s.store.Load()
	if err != nil {
		return nil, err
	}
	setting := Record{ValueJSON: string(encoded), UpdatedBy: actor.ID}
	if current != nil {
		setting.CreatedAt = current.CreatedAt
	}
	if err := s.store.Save(setting); err != nil {
		return nil, err
	}
	if err := s.host.RecordUpdate(actor, before, value); err != nil {
		return nil, err
	}
	return &value, nil
}

// InterceptResponseText changes only user-visible text, never the stored
// upstream response. An unwired runtime must not disclose its input.
func (s *Service) InterceptResponseText(raw string) string {
	if !s.available() {
		return UnavailableMessage
	}
	raw = strings.TrimSpace(raw)
	setting, readErr := s.responseInterceptionSetting()
	if readErr != nil || !setting.Enabled {
		return raw
	}
	return interceptResponseMessage(setting, raw)
}

func (s *Service) UserFacingErrorMessage(err error) string {
	if !s.available() {
		return UnavailableMessage
	}
	return s.InterceptResponseText(s.host.FailureMessage(err))
}

func (s *Service) responseInterceptionSetting() (Setting, error) {
	if s == nil || nilPort(s.store) {
		return Setting{}, kernel.NewAppError(503, UnavailableMessage)
	}
	setting, err := s.store.Load()
	if err != nil {
		return Setting{}, err
	}
	value := defaultResponseInterceptionSetting()
	if setting == nil || strings.TrimSpace(setting.ValueJSON) == "" {
		return value, nil
	}
	if err := json.Unmarshal([]byte(setting.ValueJSON), &value); err != nil {
		return Setting{}, fmt.Errorf("模型响应拦截配置格式错误: %w", err)
	}
	value = normalizeResponseInterceptionSetting(value)
	if err := validateResponseInterceptionSetting(value); err != nil {
		return Setting{}, err
	}
	return value, nil
}
