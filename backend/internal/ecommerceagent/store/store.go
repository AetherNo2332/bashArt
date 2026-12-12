// Package store binds the ecommerce agent persistence ports to the owner-scoped
// repository. Run reservation, page CAS and settlement rules stay in
// ecommerceagent/application; this package owns persistence translation, model
// snapshots and transaction-scoped task binding only.
package store

import (
	"encoding/json"
	"errors"

	"gorm.io/gorm"

	agentapp "yingce/backend/internal/ecommerceagent/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Store implements the ecommerce agent run store.
type Store struct{ repo *repository.Repository }

var _ agentapp.StoreTxPort = (*Store)(nil)

// New binds the agent store to the owner-scoped repository.
func New(repo *repository.Repository) *Store { return &Store{repo: repo} }

// MapError maps repository sentinels onto the agent application owners.
func MapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return mappedError{cause: err, domain: agentapp.ErrNotFound}
	case errors.Is(err, repository.ErrInsufficientCredits):
		return mappedError{cause: err, domain: agentapp.ErrInsufficientCredits}
	default:
		return err
	}
}

func (s *Store) EcommerceAgentRunByKey(arg0 string, arg1 string) (*model.EcommerceAgentRun, error) {
	value, err := s.repo.EcommerceAgentRunByKey(arg0, arg1)
	return value, MapError(err)
}

func (s *Store) EcommerceAgentAnalysis(arg0 string, arg1 string) (*model.EcommerceAgentAnalysis, error) {
	value, err := s.repo.EcommerceAgentAnalysis(arg0, arg1)
	return value, MapError(err)
}

func (s *Store) SaveEcommerceAgentAnalysis(arg0 *model.EcommerceAgentAnalysis) error {
	return MapError(s.repo.SaveEcommerceAgentAnalysis(arg0))
}

func (s *Store) EcommerceAgentRun(arg0 string, arg1 string) (*model.EcommerceAgentRun, error) {
	value, err := s.repo.EcommerceAgentRun(arg0, arg1)
	return value, MapError(err)
}

func (s *Store) LatestEcommerceAgentRunByProject(arg0 string, arg1 string) (*model.EcommerceAgentRun, error) {
	value, err := s.repo.LatestEcommerceAgentRunByProject(arg0, arg1)
	return value, MapError(err)
}

func (s *Store) RequestEcommerceAgentCancel(arg0 string, arg1 string) error {
	return MapError(s.repo.RequestEcommerceAgentCancel(arg0, arg1))
}

func (s *Store) CreateEcommerceAgentRun(arg0 *model.EcommerceAgentRun, arg1 *model.EcommerceProject, arg2 *model.BillingOrder) error {
	return MapError(s.repo.CreateEcommerceAgentRun(arg0, arg1, arg2))
}

func (s *Store) SaveEcommerceAgentPage(arg0 string, arg1 *model.EcommerceAgentPage) error {
	return MapError(s.repo.SaveEcommerceAgentPage(arg0, arg1))
}

func (s *Store) EcommerceAgentPages(arg0 string, arg1 string) ([]model.EcommerceAgentPage, error) {
	value, err := s.repo.EcommerceAgentPages(arg0, arg1)
	return value, MapError(err)
}

func (s *Store) SaveEcommerceAgentResult(arg0 string, arg1 string, arg2 string, arg3 string, arg4 string) error {
	return MapError(s.repo.SaveEcommerceAgentResult(arg0, arg1, arg2, arg3, arg4))
}

func (s *Store) FinishEcommerceAgentRun(arg0 string, arg1 string, arg2 string, arg3 string) (*model.EcommerceAgentRun, error) {
	value, err := s.repo.FinishEcommerceAgentRun(arg0, arg1, arg2, arg3)
	return value, MapError(err)
}

func (s *Store) SaveEcommerceAgentCanvas(arg0 string, arg1 string, arg2 string) (*model.EcommerceAgentCanvasVersion, error) {
	value, err := s.repo.SaveEcommerceAgentCanvas(arg0, arg1, arg2)
	return value, MapError(err)
}

func (s *Store) EcommerceAgentCanvas(arg0 string, arg1 string) ([]model.EcommerceAgentCanvasVersion, error) {
	value, err := s.repo.EcommerceAgentCanvas(arg0, arg1)
	return value, MapError(err)
}

func (s *Store) EcommerceProject(arg0 string, arg1 string) (*model.EcommerceProject, error) {
	value, err := s.repo.EcommerceProject(arg0, arg1)
	return value, MapError(err)
}

func (s *Store) SaveEcommerceProject(arg0 *model.EcommerceProject, arg1 int64) error {
	return MapError(s.repo.SaveEcommerceProject(arg0, arg1))
}

func (s *Store) EcommerceRecommendation(arg0 string, arg1 string) (*model.EcommerceCreativeRecommendation, error) {
	value, err := s.repo.EcommerceRecommendation(arg0, arg1)
	return value, MapError(err)
}

func (s *Store) TaskControlBindingForTask(arg0 string) (*model.TaskControlBinding, error) {
	value, err := s.repo.TaskControlBindingForTask(arg0)
	return value, MapError(err)
}

func (s *Store) TaskForControlOwner(arg0 string, arg1 string, arg2 string) (*model.Task, error) {
	value, err := s.repo.TaskForControlOwner(arg0, arg1, arg2)
	return value, MapError(err)
}

func (s *Store) ChannelModel(id string) (json.RawMessage, error) {
	row, err := s.repo.ChannelModel(id)
	if err != nil {
		return nil, MapError(err)
	}
	return modelSnapshot(row)
}
func (s *Store) ChannelModelByKey(channel, key string) (json.RawMessage, error) {
	row, err := s.repo.ChannelModelByKey(channel, key)
	if err != nil {
		return nil, MapError(err)
	}
	return modelSnapshot(row)
}

// JSON hides DeletedAt/CapabilityConfigJSON in the model API; preserve those
// internal selection facts explicitly, without exporting model.ChannelModel.
func modelSnapshot(row *model.ChannelModel) (json.RawMessage, error) {
	raw, err := json.Marshal(row)
	if err != nil {
		return nil, err
	}
	var facts map[string]json.RawMessage
	if err := json.Unmarshal(raw, &facts); err != nil {
		return nil, err
	}
	facts["DeletedAt"], err = json.Marshal(struct{ Valid bool }{row.DeletedAt.Valid})
	if err != nil {
		return nil, err
	}
	facts["CapabilityConfigJSON"], err = json.Marshal(row.CapabilityConfigJSON)
	if err != nil {
		return nil, err
	}
	return json.Marshal(facts)
}

func (s *Store) SystemChannelsByIDs(ids []string, disabled bool) ([]agentapp.ChannelFacts, error) {
	rows, err := s.repo.SystemChannelsByIDs(ids, disabled)
	if err != nil {
		return nil, MapError(err)
	}
	result := make([]agentapp.ChannelFacts, len(rows))
	for i, row := range rows {
		result[i] = agentapp.ChannelFacts{Enabled: row.Enabled}
	}
	return result, nil
}

type bindingStore struct{ repo *repository.Repository }

var _ agentapp.BindingStore = bindingStore{}

func (s bindingStore) SaveTask(row *model.Task) error { return s.repo.Save(row) }
func (s bindingStore) CreateTaskControlBinding(row *model.TaskControlBinding) error {
	return s.repo.CreateTaskControlBinding(row)
}

// NewTaskCreateHook adapts a domain binding hook to the repository task-create
// hook. The callback receives the original transaction-scoped repository from
// the creation owner; task authority and binding writes stay in that transaction.
func NewTaskCreateHook(hook agentapp.BindingHook) repository.TaskCreateHook {
	if hook == nil {
		return nil
	}
	return func(tx *repository.Repository, row *model.Task) error {
		if tx == nil {
			return agentapp.ErrUnavailable
		}
		return hook(bindingStore{repo: tx}, row)
	}
}

// Preserve the original error text and one unwrap chain. Domain identity is
// added by Is, while errors.Is/As keep traversing the repository cause.
type mappedError struct{ cause, domain error }

func (e mappedError) Error() string        { return e.cause.Error() }
func (e mappedError) Unwrap() error        { return e.cause }
func (e mappedError) Is(target error) bool { return target == e.domain }
