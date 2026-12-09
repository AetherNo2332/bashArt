package loginadmin

import (
	"errors"
	"net"
	"reflect"
	"strings"
	"time"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type LoginLogQuery struct{ Keyword, Event, Method, Result, IP, From, To string }
type LoginLogPage struct {
	Logs     []model.LoginLog `json:"logs"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
}

func (s *Service) AdminLoginLogs(actor *model.User, query LoginLogQuery, page, pageSize int) (*LoginLogPage, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	filter := Filter{Keyword: strings.TrimSpace(query.Keyword), Event: strings.TrimSpace(query.Event), Method: strings.TrimSpace(query.Method), Result: strings.TrimSpace(query.Result), IP: strings.TrimSpace(query.IP)}
	for _, enum := range []struct {
		value   string
		options []string
	}{
		{filter.Event, []string{"", "login", "logout"}},
		{filter.Result, []string{"", "success", "failed"}},
		{filter.Method, []string{"", "password", "email", "sms", "linuxdo", "oidc", "verification", "unknown"}},
	} {
		valid := false
		for _, option := range enum.options {
			if option == enum.value {
				valid = true
				break
			}
		}
		if !valid {
			return nil, kernel.BadAuthRequest("登录日志筛选参数无效")
		}
	}
	if len([]rune(filter.Keyword)) > 160 || (filter.IP != "" && net.ParseIP(filter.IP) == nil) {
		return nil, kernel.BadAuthRequest("关键词或 IP 参数无效")
	}
	for _, bound := range []struct {
		raw   string
		value **time.Time
	}{{query.From, &filter.From}, {query.To, &filter.To}} {
		if bound.raw == "" {
			continue
		}
		parsed, err := time.Parse(time.RFC3339, bound.raw)
		if err != nil {
			return nil, kernel.BadAuthRequest("时间必须使用 RFC3339 格式")
		}
		*bound.value = &parsed
	}
	if filter.From != nil && filter.To != nil && filter.From.After(*filter.To) {
		return nil, kernel.BadAuthRequest("开始时间不能晚于结束时间")
	}
	page, pageSize = normalizePage(page, pageSize)
	logs, total, err := s.repo.LoginLogs(filter, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, err
	}
	return &LoginLogPage{Logs: logs, Total: total, Page: page, PageSize: pageSize}, nil
}

func (s *Service) AdminLoginLog(actor *model.User, id string) (*model.LoginLog, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	event, err := s.repo.LoginLog(strings.TrimSpace(id))
	if errors.Is(err, ErrNotFound) {
		return nil, kernel.NotFound("登录日志不存在")
	}
	return event, err
}

func (s *Service) RecordRejectedLogin(method string, context auth.LoginContext, status int) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.rejected.RecordRejectedLogin(method, context, status)
}

var ErrNotFound = errors.New("login log not found")
var ErrUnavailable = kernel.NewAppError(503, "登录日志服务未配置")

type Filter struct {
	Keyword, Event, Method, Result, IP string
	From, To                           *time.Time
}
type Store interface {
	LoginLogs(Filter, int, int) ([]model.LoginLog, int64, error)
	LoginLog(string) (*model.LoginLog, error)
}
type RejectedLoginPort interface {
	RecordRejectedLogin(string, auth.LoginContext, int) error
}
type Service struct {
	repo     Store
	rejected RejectedLoginPort
}

func New(store Store, rejected RejectedLoginPort) (*Service, error) {
	s := &Service{repo: store, rejected: rejected}
	return s, s.ready()
}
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
	if s == nil || nilPort(s.repo) || nilPort(s.rejected) {
		return ErrUnavailable
	}
	return nil
}
func (s *Service) authorize(actor *model.User) error {
	if err := channeladmin.RequireAdmin(actor); err != nil {
		return err
	}
	return s.ready()
}
func normalizePage(page, limit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return page, limit
}
