package websearch

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/tools"
)

var ErrUnavailable = errors.New("Agent web search unavailable")

type Setting struct {
	Enabled         bool
	EncryptedAPIKey string
}
type Settings interface {
	ReadSearchSetting() (Setting, error)
	DecryptSettingSecret(string) (string, error)
}
type Service struct {
	settings Settings
	client   *http.Client
}

func New(settings Settings, client *http.Client) *Service {
	return &Service{settings: settings, client: client}
}
func (s *Service) Search(query string) (*tools.WebSearchResult, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if _, err := tools.NormalizeWebSearchQuery(query); err != nil {
		return nil, err
	}
	setting, err := s.settings.ReadSearchSetting()
	if err != nil {
		return nil, err
	}
	if !setting.Enabled || setting.EncryptedAPIKey == "" {
		return nil, kernel.Forbidden("联网搜索已关闭或未配置 Tavily API Key")
	}
	key, err := s.settings.DecryptSettingSecret(setting.EncryptedAPIKey)
	if err != nil {
		return nil, &keyReadError{cause: err}
	}
	return tools.SearchWeb(context.Background(), key, query, s.client)
}

// ConfigureHTTPClient binds the caller-owned transport before use.
func (s *Service) ConfigureHTTPClient(client *http.Client) {
	if s != nil {
		s.client = client
	}
}

// Keep the original public message while retaining the cause for errors.Is/As.
type keyReadError struct{ cause error }

func (e *keyReadError) Error() string { return "Tavily 密钥读取失败，请管理员重新配置" }
func (e *keyReadError) Unwrap() error { return e.cause }
func (s *Service) Ready() error {
	if s == nil || s.settings == nil {
		return ErrUnavailable
	}
	v := reflect.ValueOf(s.settings)
	switch v.Kind() {
	case reflect.Pointer, reflect.Func, reflect.Interface, reflect.Map, reflect.Chan, reflect.Slice:
		if v.IsNil() {
			return ErrUnavailable
		}
	}
	return nil
}
