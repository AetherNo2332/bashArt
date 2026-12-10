package bootstrap

import (
	"bytes"
	"context"
	"testing"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/identity"
	taskmod "yingce/backend/internal/task"
	ecommerceadapter "yingce/backend/internal/taskadapters/ecommerce"

	"encoding/json"
	"errors"
	"gorm.io/gorm"
	agentapp "yingce/backend/internal/ecommerceagent/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type ecommerceAgentTestStore struct{ repo *repository.Repository }

var _ agentapp.StoreTxPort = (*ecommerceAgentTestStore)(nil)

func newEcommerceAgentTestRuntime(repo *repository.Repository, deps agentapp.Dependencies) (*agentapp.Runtime, error) {
	if repo == nil {
		return nil, agentapp.ErrUnavailable
	}
	deps.Store = &ecommerceAgentTestStore{repo: repo}
	return agentapp.New(deps)
}
func ecommerceAgentTestStoreError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return ecommerceAgentTestMappedError{cause: err, domain: agentapp.ErrNotFound}
	case errors.Is(err, repository.ErrInsufficientCredits):
		return ecommerceAgentTestMappedError{cause: err, domain: agentapp.ErrInsufficientCredits}
	default:
		return err
	}
}

func (s *ecommerceAgentTestStore) EcommerceAgentRunByKey(arg0 string, arg1 string) (*model.EcommerceAgentRun, error) {
	value, err := s.repo.EcommerceAgentRunByKey(arg0, arg1)
	return value, ecommerceAgentTestStoreError(err)
}

func (s *ecommerceAgentTestStore) EcommerceAgentAnalysis(arg0 string, arg1 string) (*model.EcommerceAgentAnalysis, error) {
	value, err := s.repo.EcommerceAgentAnalysis(arg0, arg1)
	return value, ecommerceAgentTestStoreError(err)
}

func (s *ecommerceAgentTestStore) SaveEcommerceAgentAnalysis(arg0 *model.EcommerceAgentAnalysis) error {
	return ecommerceAgentTestStoreError(s.repo.SaveEcommerceAgentAnalysis(arg0))
}

func (s *ecommerceAgentTestStore) EcommerceAgentRun(arg0 string, arg1 string) (*model.EcommerceAgentRun, error) {
	value, err := s.repo.EcommerceAgentRun(arg0, arg1)
	return value, ecommerceAgentTestStoreError(err)
}

func (s *ecommerceAgentTestStore) LatestEcommerceAgentRunByProject(arg0 string, arg1 string) (*model.EcommerceAgentRun, error) {
	value, err := s.repo.LatestEcommerceAgentRunByProject(arg0, arg1)
	return value, ecommerceAgentTestStoreError(err)
}

func (s *ecommerceAgentTestStore) RequestEcommerceAgentCancel(arg0 string, arg1 string) error {
	return ecommerceAgentTestStoreError(s.repo.RequestEcommerceAgentCancel(arg0, arg1))
}

func (s *ecommerceAgentTestStore) CreateEcommerceAgentRun(arg0 *model.EcommerceAgentRun, arg1 *model.EcommerceProject, arg2 *model.BillingOrder) error {
	return ecommerceAgentTestStoreError(s.repo.CreateEcommerceAgentRun(arg0, arg1, arg2))
}

func (s *ecommerceAgentTestStore) SaveEcommerceAgentPage(arg0 string, arg1 *model.EcommerceAgentPage) error {
	return ecommerceAgentTestStoreError(s.repo.SaveEcommerceAgentPage(arg0, arg1))
}

func (s *ecommerceAgentTestStore) EcommerceAgentPages(arg0 string, arg1 string) ([]model.EcommerceAgentPage, error) {
	value, err := s.repo.EcommerceAgentPages(arg0, arg1)
	return value, ecommerceAgentTestStoreError(err)
}

func (s *ecommerceAgentTestStore) SaveEcommerceAgentResult(arg0 string, arg1 string, arg2 string, arg3 string, arg4 string) error {
	return ecommerceAgentTestStoreError(s.repo.SaveEcommerceAgentResult(arg0, arg1, arg2, arg3, arg4))
}

func (s *ecommerceAgentTestStore) FinishEcommerceAgentRun(arg0 string, arg1 string, arg2 string, arg3 string) (*model.EcommerceAgentRun, error) {
	value, err := s.repo.FinishEcommerceAgentRun(arg0, arg1, arg2, arg3)
	return value, ecommerceAgentTestStoreError(err)
}

func (s *ecommerceAgentTestStore) SaveEcommerceAgentCanvas(arg0 string, arg1 string, arg2 string) (*model.EcommerceAgentCanvasVersion, error) {
	value, err := s.repo.SaveEcommerceAgentCanvas(arg0, arg1, arg2)
	return value, ecommerceAgentTestStoreError(err)
}

func (s *ecommerceAgentTestStore) EcommerceAgentCanvas(arg0 string, arg1 string) ([]model.EcommerceAgentCanvasVersion, error) {
	value, err := s.repo.EcommerceAgentCanvas(arg0, arg1)
	return value, ecommerceAgentTestStoreError(err)
}

func (s *ecommerceAgentTestStore) EcommerceProject(arg0 string, arg1 string) (*model.EcommerceProject, error) {
	value, err := s.repo.EcommerceProject(arg0, arg1)
	return value, ecommerceAgentTestStoreError(err)
}

func (s *ecommerceAgentTestStore) SaveEcommerceProject(arg0 *model.EcommerceProject, arg1 int64) error {
	return ecommerceAgentTestStoreError(s.repo.SaveEcommerceProject(arg0, arg1))
}

func (s *ecommerceAgentTestStore) EcommerceRecommendation(arg0 string, arg1 string) (*model.EcommerceCreativeRecommendation, error) {
	value, err := s.repo.EcommerceRecommendation(arg0, arg1)
	return value, ecommerceAgentTestStoreError(err)
}

func (s *ecommerceAgentTestStore) TaskControlBindingForTask(arg0 string) (*model.TaskControlBinding, error) {
	value, err := s.repo.TaskControlBindingForTask(arg0)
	return value, ecommerceAgentTestStoreError(err)
}

func (s *ecommerceAgentTestStore) TaskForControlOwner(arg0 string, arg1 string, arg2 string) (*model.Task, error) {
	value, err := s.repo.TaskForControlOwner(arg0, arg1, arg2)
	return value, ecommerceAgentTestStoreError(err)
}

func (s *ecommerceAgentTestStore) ChannelModel(id string) (json.RawMessage, error) {
	row, err := s.repo.ChannelModel(id)
	if err != nil {
		return nil, ecommerceAgentTestStoreError(err)
	}
	return ecommerceAgentTestModelSnapshot(row)
}
func (s *ecommerceAgentTestStore) ChannelModelByKey(channel, key string) (json.RawMessage, error) {
	row, err := s.repo.ChannelModelByKey(channel, key)
	if err != nil {
		return nil, ecommerceAgentTestStoreError(err)
	}
	return ecommerceAgentTestModelSnapshot(row)
}

// JSON hides DeletedAt/CapabilityConfigJSON in the model API; preserve those
// internal selection facts explicitly, without exporting model.ChannelModel.
func ecommerceAgentTestModelSnapshot(row *model.ChannelModel) (json.RawMessage, error) {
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
func (s *ecommerceAgentTestStore) SystemChannelsByIDs(ids []string, disabled bool) ([]agentapp.ChannelFacts, error) {
	rows, err := s.repo.SystemChannelsByIDs(ids, disabled)
	if err != nil {
		return nil, ecommerceAgentTestStoreError(err)
	}
	result := make([]agentapp.ChannelFacts, len(rows))
	for i, row := range rows {
		result[i] = agentapp.ChannelFacts{Enabled: row.Enabled}
	}
	return result, nil
}

type ecommerceAgentTestBindingStore struct{ repo *repository.Repository }

var _ agentapp.BindingStore = ecommerceAgentTestBindingStore{}

func (s ecommerceAgentTestBindingStore) SaveTask(row *model.Task) error { return s.repo.Save(row) }
func (s ecommerceAgentTestBindingStore) CreateTaskControlBinding(row *model.TaskControlBinding) error {
	return s.repo.CreateTaskControlBinding(row)
}

// The callback receives the original transaction-scoped Repository from the
// creation owner. Task authority and binding writes remain in that transaction.
func ecommerceAgentTestRepositoryHook(hook agentapp.BindingHook) repository.TaskCreateHook {
	if hook == nil {
		return nil
	}
	return func(tx *repository.Repository, row *model.Task) error {
		if tx == nil {
			return agentapp.ErrUnavailable
		}
		return hook(ecommerceAgentTestBindingStore{repo: tx}, row)
	}
}

// Preserve the original error text and one unwrap chain. Domain identity is
// added by Is, while errors.Is/As keep traversing the repository cause.
type ecommerceAgentTestMappedError struct{ cause, domain error }

func (e ecommerceAgentTestMappedError) Error() string        { return e.cause.Error() }
func (e ecommerceAgentTestMappedError) Unwrap() error        { return e.cause }
func (e ecommerceAgentTestMappedError) Is(target error) bool { return target == e.domain }

func injectEcommerceAgentTestRuntime(t *testing.T, s *Host) {
	t.Helper()
	injectModelTestRuntime(t, s)
	injectStep16ProviderTestExecution(t, s)
	s.EcommerceTaskHookFactory = ecommerceAgentTestRepositoryHook
	if s.EcommerceAgentRuntime != nil {
		return
	}
	runtime, err := newEcommerceAgentTestRuntime(s.repo, agentapp.Dependencies{
		RequireFeature: s.Platform().RequireFeature,
		ImportImage: func(owner, url string) (*model.Resource, error) {
			return s.ImportResourceURL(owner, url, "image", 0, 0, 0)
		},
		OpenResource: s.OpenResource,
		UploadImage: func(owner, name string, data []byte) (*model.Resource, error) {
			return s.UploadResourceFile(owner, name, int64(len(data)), "image", 0, 0, 0, bytes.NewReader(data))
		},
		SystemChannel: func(id string) (agentapp.ChannelConnection, error) {
			row, err := s.SystemChannel(id)
			if err != nil {
				return agentapp.ChannelConnection{}, err
			}
			return agentapp.ChannelConnection{BaseURL: row.BaseURL, APIKey: row.APIKey}, nil
		},
		AgentSetting: func() (ecommerceagent.AgentSetting, error) {
			if s.EcommerceCreativeApplication == nil {
				return ecommerceagent.AgentSetting{}, agentapp.ErrUnavailable
			}
			return s.EcommerceCreativeApplication.EcommerceAgentSetting()
		},
		RequireUserAccess:     func(owner string) error { _, err := s.ModelUserAccess(owner); return err },
		RequireChannelForUser: s.ModelRuntime.RequireChannelForUser, ResolveLogicalModelRaw: s.ModelRuntime.ResolveLogicalModelRaw,
		ResolveProviderSnapshot: func(raw json.RawMessage) (json.RawMessage, error) { return step16TestResolveProviderSnapshot(s, raw) }, NormalizedChannelModelCapabilityRaw: s.ModelRuntime.NormalizedChannelModelCapabilityRaw,
		RunTextJSON: func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			return step16TestRunTextJSON(s, ctx, raw)
		},
		PostProviderForm: func(ctx context.Context, raw json.RawMessage, path, contentType string, body []byte) (json.RawMessage, error) {
			return step16TestPostProviderForm(s, ctx, raw, path, contentType, body)
		},
		NewEcommerceBillingDraft: s.NewEcommerceBillingDraft, MarkBillingRunning: s.repo.MarkBillingRunning,
		RegisterActiveTask:   func(id string, cancel context.CancelFunc) { s.TaskApplication.RegisterActiveTask(id, cancel) },
		UnregisterActiveTask: func(id string) { s.TaskApplication.UnregisterActiveTask(id) },
		CancelActiveTask:     func(id string) { s.TaskApplication.CancelActiveTask(id) },
		TaskPrincipal: func(owner string) (identity.Principal, error) {
			principal, err := s.TaskPrincipal(owner)
			switch {
			case errors.Is(err, errTaskPrincipalUnavailable):
				return identity.Principal{}, ecommerceadapter.ErrUnavailable
			case errors.Is(err, errTaskPrincipalAccount):
				return identity.Principal{}, ecommerceadapter.ErrPrincipalRequired
			case errors.Is(err, modelaccess.ErrUnsupportedRole):
				return identity.Principal{}, authz.ErrInvalidUserFacts
			default:
				return principal, err
			}
		},
		GrantForTarget: func(ctx context.Context, p identity.Principal, target taskmod.TargetRef) (identity.Grant, error) {
			if s.taskControl == nil {
				return identity.Grant{}, agentapp.ErrTaskControlUnavailable
			}
			return s.taskControl.GrantForTarget(ctx, p, target)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.EcommerceAgentRuntime = runtime
}
