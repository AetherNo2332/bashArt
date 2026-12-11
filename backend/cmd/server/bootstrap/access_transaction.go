package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/accessstore"
	taskapp "yingce/backend/internal/task/application"
)

// accessTaskStore keeps transaction model runtime work on the supplied
// transaction repository. Attempt creation and channel-selection reads must
// never reach the root bootstrap task store or Host.
type accessTaskStore struct {
	Next    func(string) (string, error)
	Create  func(*model.RouteAttempt) error
	Channel func(string) (*model.ModelChannel, error)
	State   func(string, string) (json.RawMessage, error)
}

func newAccessTaskStore(repo *repository.Repository) accessTaskStore {
	return accessTaskStore{
		Next:    repo.NextPrefixedID,
		Create:  repo.CreateRouteAttempt,
		Channel: repo.SystemChannel,
		State: func(channel, key string) (json.RawMessage, error) {
			m, err := repo.ChannelModelByKey(channel, key)
			if err != nil {
				return nil, err
			}
			return encodeChannelModel(*m)
		},
	}
}

func (s accessTaskStore) NextPrefixedID(prefix string) (string, error) { return s.Next(prefix) }
func (s accessTaskStore) CreateRouteAttempt(row *model.RouteAttempt) error {
	return s.Create(row)
}
func (s accessTaskStore) SystemChannel(id string) (*model.ModelChannel, error) {
	return s.Channel(id)
}
func (s accessTaskStore) ChannelModelState(channel, key string) (json.RawMessage, error) {
	return s.State(channel, key)
}

var (
	_ taskapp.AttemptStore         = accessTaskStore{}
	_ taskapp.SystemSelectionStore = accessTaskStore{}
)

// Transaction reads get a fresh model cache and the caller's store. They never
// consult the root catalog/version cache or root credit-policy store.
func newTransactionModelRuntime(repo *repository.Repository, deps logicalmodel.RuntimeDependencies) (*logicalmodel.Runtime, error) {
	if repo == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	store := newAccessTaskStore(repo)
	deps.CreditPolicy = func() (billing.CreditPolicy, error) { return billing.LoadCreditPolicy(repo) }
	deps.Coordinator = nil
	deps.FeatureEnabled = platform.New(repo, nil, nil).FeatureEnabled
	deps.CreateDirectAttempt = func(t *model.Task) (*model.RouteAttempt, error) {
		return taskapp.CreateDirectAttempt(store, t)
	}
	var runtime *logicalmodel.Runtime
	project := func(snapshot *modelaccess.GroupAccess) (*logicalmodel.Access, error) {
		access := &logicalmodel.Access{UserID: snapshot.UserID(), AllowsChannel: snapshot.AllowsChannel, Pricing: snapshot.Pricing}
		access.ResolveSelection = func(raw json.RawMessage, kind, op string) (json.RawMessage, error) {
			if runtime == nil {
				return nil, logicalmodel.ErrRuntimeUnavailable
			}
			selection, err := taskapp.NewSystemSelection(store, runtime.NormalizedChannelModelCapabilityRaw)
			if err != nil {
				return nil, err
			}
			return selection.ResolveRaw(access, raw, kind, op)
		}
		return access, nil
	}
	store := accessstore.New(repo)
	deps.UserAccess = func(user string) (*logicalmodel.Access, error) {
		snapshot, err := modelaccess.UserAccessFromStore(store, user)
		if err != nil {
			return nil, err
		}
		return project(snapshot)
	}
	deps.SystemAccess = func() (*logicalmodel.Access, error) {
		snapshot, err := modelaccess.SystemAccessFromStore(store)
		if err != nil {
			return nil, err
		}
		return project(snapshot)
	}
	var err error
	runtime, err = newModelRuntime(repo, nil, deps)
	return runtime, err
}
