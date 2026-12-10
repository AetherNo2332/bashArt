package bootstrap

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	agentapp "yingce/backend/internal/ecommerceagent/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type ecommerceAgentStore struct{ repo *repository.Repository }

var _ agentapp.StoreTxPort = (*ecommerceAgentStore)(nil)

func newEcommerceAgentRuntime(repo *repository.Repository, deps agentapp.Dependencies) (*agentapp.Runtime, error) {
	if repo == nil {
		return nil, agentapp.ErrUnavailable
	}
	deps.Store = &ecommerceAgentStore{repo: repo}
	return agentapp.New(deps)
}
func ecommerceAgentStoreError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return ecommerceAgentMappedError{cause: err, domain: agentapp.ErrNotFound}
	case errors.Is(err, repository.ErrInsufficientCredits):
		return ecommerceAgentMappedError{cause: err, domain: agentapp.ErrInsufficientCredits}
	default:
		return err
	}
}

func (s *ecommerceAgentStore) EcommerceAgentRunByKey(arg0 string, arg1 string) (*model.EcommerceAgentRun, error) {
	value, err := s.repo.EcommerceAgentRunByKey(arg0, arg1)
	return value, ecommerceAgentStoreError(err)
}

func (s *ecommerceAgentStore) EcommerceAgentAnalysis(arg0 string, arg1 string) (*model.EcommerceAgentAnalysis, error) {
	value, err := s.repo.EcommerceAgentAnalysis(arg0, arg1)
	return value, ecommerceAgentStoreError(err)
}

func (s *ecommerceAgentStore) SaveEcommerceAgentAnalysis(arg0 *model.EcommerceAgentAnalysis) error {
	return ecommerceAgentStoreError(s.repo.SaveEcommerceAgentAnalysis(arg0))
}

func (s *ecommerceAgentStore) EcommerceAgentRun(arg0 string, arg1 string) (*model.EcommerceAgentRun, error) {
	value, err := s.repo.EcommerceAgentRun(arg0, arg1)
	return value, ecommerceAgentStoreError(err)
}

func (s *ecommerceAgentStore) LatestEcommerceAgentRunByProject(arg0 string, arg1 string) (*model.EcommerceAgentRun, error) {
	value, err := s.repo.LatestEcommerceAgentRunByProject(arg0, arg1)
	return value, ecommerceAgentStoreError(err)
}

func (s *ecommerceAgentStore) RequestEcommerceAgentCancel(arg0 string, arg1 string) error {
	return ecommerceAgentStoreError(s.repo.RequestEcommerceAgentCancel(arg0, arg1))
}

func (s *ecommerceAgentStore) CreateEcommerceAgentRun(arg0 *model.EcommerceAgentRun, arg1 *model.EcommerceProject, arg2 *model.BillingOrder) error {
	return ecommerceAgentStoreError(s.repo.CreateEcommerceAgentRun(arg0, arg1, arg2))
}

func (s *ecommerceAgentStore) SaveEcommerceAgentPage(arg0 string, arg1 *model.EcommerceAgentPage) error {
	return ecommerceAgentStoreError(s.repo.SaveEcommerceAgentPage(arg0, arg1))
}

func (s *ecommerceAgentStore) EcommerceAgentPages(arg0 string, arg1 string) ([]model.EcommerceAgentPage, error) {
	value, err := s.repo.EcommerceAgentPages(arg0, arg1)
	return value, ecommerceAgentStoreError(err)
}

func (s *ecommerceAgentStore) SaveEcommerceAgentResult(arg0 string, arg1 string, arg2 string, arg3 string, arg4 string) error {
	return ecommerceAgentStoreError(s.repo.SaveEcommerceAgentResult(arg0, arg1, arg2, arg3, arg4))
}

func (s *ecommerceAgentStore) FinishEcommerceAgentRun(arg0 string, arg1 string, arg2 string, arg3 string) (*model.EcommerceAgentRun, error) {
	value, err := s.repo.FinishEcommerceAgentRun(arg0, arg1, arg2, arg3)
	return value, ecommerceAgentStoreError(err)
}

func (s *ecommerceAgentStore) SaveEcommerceAgentCanvas(arg0 string, arg1 string, arg2 string) (*model.EcommerceAgentCanvasVersion, error) {
	value, err := s.repo.SaveEcommerceAgentCanvas(arg0, arg1, arg2)
	return value, ecommerceAgentStoreError(err)
}

func (s *ecommerceAgentStore) EcommerceAgentCanvas(arg0 string, arg1 string) ([]model.EcommerceAgentCanvasVersion, error) {
	value, err := s.repo.EcommerceAgentCanvas(arg0, arg1)
	return value, ecommerceAgentStoreError(err)
}

func (s *ecommerceAgentStore) EcommerceProject(arg0 string, arg1 string) (*model.EcommerceProject, error) {
	value, err := s.repo.EcommerceProject(arg0, arg1)
	return value, ecommerceAgentStoreError(err)
}

func (s *ecommerceAgentStore) SaveEcommerceProject(arg0 *model.EcommerceProject, arg1 int64) error {
	return ecommerceAgentStoreError(s.repo.SaveEcommerceProject(arg0, arg1))
}

func (s *ecommerceAgentStore) EcommerceRecommendation(arg0 string, arg1 string) (*model.EcommerceCreativeRecommendation, error) {
	value, err := s.repo.EcommerceRecommendation(arg0, arg1)
	return value, ecommerceAgentStoreError(err)
}

func (s *ecommerceAgentStore) TaskControlBindingForTask(arg0 string) (*model.TaskControlBinding, error) {
	value, err := s.repo.TaskControlBindingForTask(arg0)
	return value, ecommerceAgentStoreError(err)
}

func (s *ecommerceAgentStore) TaskForControlOwner(arg0 string, arg1 string, arg2 string) (*model.Task, error) {
	value, err := s.repo.TaskForControlOwner(arg0, arg1, arg2)
	return value, ecommerceAgentStoreError(err)
}

func (s *ecommerceAgentStore) ChannelModel(id string) (json.RawMessage, error) {
	row, err := s.repo.ChannelModel(id)
	if err != nil {
		return nil, ecommerceAgentStoreError(err)
	}
	return ecommerceAgentModelSnapshot(row)
}
func (s *ecommerceAgentStore) ChannelModelByKey(channel, key string) (json.RawMessage, error) {
	row, err := s.repo.ChannelModelByKey(channel, key)
	if err != nil {
		return nil, ecommerceAgentStoreError(err)
	}
	return ecommerceAgentModelSnapshot(row)
}

// JSON hides DeletedAt/CapabilityConfigJSON in the model API; preserve those
// internal selection facts explicitly, without exporting model.ChannelModel.
func ecommerceAgentModelSnapshot(row *model.ChannelModel) (json.RawMessage, error) {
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
func (s *ecommerceAgentStore) SystemChannelsByIDs(ids []string, disabled bool) ([]agentapp.ChannelFacts, error) {
	rows, err := s.repo.SystemChannelsByIDs(ids, disabled)
	if err != nil {
		return nil, ecommerceAgentStoreError(err)
	}
	result := make([]agentapp.ChannelFacts, len(rows))
	for i, row := range rows {
		result[i] = agentapp.ChannelFacts{Enabled: row.Enabled}
	}
	return result, nil
}

type ecommerceAgentBindingStore struct{ repo *repository.Repository }

var _ agentapp.BindingStore = ecommerceAgentBindingStore{}

func (s ecommerceAgentBindingStore) SaveTask(row *model.Task) error { return s.repo.Save(row) }
func (s ecommerceAgentBindingStore) CreateTaskControlBinding(row *model.TaskControlBinding) error {
	return s.repo.CreateTaskControlBinding(row)
}

// The callback receives the original transaction-scoped Repository from the
// creation owner. Task authority and binding writes remain in that transaction.
func ecommerceAgentRepositoryHook(hook agentapp.BindingHook) repository.TaskCreateHook {
	if hook == nil {
		return nil
	}
	return func(tx *repository.Repository, row *model.Task) error {
		if tx == nil {
			return agentapp.ErrUnavailable
		}
		return hook(ecommerceAgentBindingStore{repo: tx}, row)
	}
}

// Preserve the original error text and one unwrap chain. Domain identity is
// added by Is, while errors.Is/As keep traversing the repository cause.
type ecommerceAgentMappedError struct{ cause, domain error }

func (e ecommerceAgentMappedError) Error() string        { return e.cause.Error() }
func (e ecommerceAgentMappedError) Unwrap() error        { return e.cause }
func (e ecommerceAgentMappedError) Is(target error) bool { return target == e.domain }
