package defaults

import (
	"errors"
	"reflect"
	"sync"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrNotFound = errors.New("default skill not found")
var ErrUnavailable = kernel.NewAppError(503, "默认技能服务未配置")

type SkillReader interface {
	Skill(string) (*model.Skill, error)
	SkillVersion(string) (*model.SkillVersion, error)
}
type Store interface {
	SkillReader
	AgentSkillDefaultsSnapshot() ([]model.AgentSkillDefault, int64, error)
	ReplaceAgentSkillDefaults(int64, []model.AgentSkillDefault, string) (int64, error)
}
type SeedTx interface {
	SkillReader
	LockAgentSkillDefaults() (int64, error)
	AgentSkillDefaultsSeeded() ([]string, error)
	AgentSkillDefaultRows() ([]model.AgentSkillDefault, error)
	UpdateAgentSkillDefaultVersion(string, string, string, string, int64, string) (bool, error)
	CreateAgentSkillDefaultIfMissing(*model.AgentSkillDefault) (bool, error)
	SetAgentSkillDefaultsRevision(int64, string) error
	SaveAgentSkillDefaultsSeeded([]string, string) error
}
type SeedTransactionPort interface {
	WithSeedTx(func(SeedTx) error) error
}
type SelectedSkill struct{ SkillID string }
type Options struct {
	Store             Store
	Transactions      SeedTransactionPort
	Locker            sync.Locker
	IndexContextBytes func(string, string, string) int64
	SelectedSkills    func(string, string) ([]SelectedSkill, error)
}
type Service struct {
	repo Store
	deps Options
}

func New(deps Options) (*Service, error) {
	s := &Service{repo: deps.Store, deps: deps}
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
	if s == nil {
		return ErrUnavailable
	}
	for _, port := range []any{s.repo, s.deps.Transactions, s.deps.Locker, s.deps.IndexContextBytes, s.deps.SelectedSkills} {
		if nilPort(port) {
			return ErrUnavailable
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
