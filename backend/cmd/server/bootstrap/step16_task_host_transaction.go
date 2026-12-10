package bootstrap

import (
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

func step16TaskRouteFailureFacts(err error) logicalmodel.FailureFacts {
	code, _ := platform.ChannelSlotFailureDetails(err)
	return taskapp.RouteFailureFactsWithAdmission(err, taskapp.RouteAdmissionFailure{Code: code})
}

// Inject this into Service.CommitTransactionTask. repo is the supplied Agent
// transaction; no closure captures or falls back to the root repository.
func step16CommitTransactionTask(repo *repository.Repository, t *model.Task, order *model.BillingOrder, p platform.RuntimePolicySetting, hook repository.TaskCreateHook, records ...*model.PlatformSubmission) error {
	if repo == nil {
		return taskapp.ErrUnavailable
	}
	// The legacy wire is variadic. Preserve every record in the actual mutation,
	// while the owner sees only semantic quota and the first submission marker.
	var record *model.PlatformSubmission
	if len(records) > 0 {
		record = records[0]
	}
	store := step16TransactionTaskStore{step16TaskStore: step16TaskStore{Repository: repo}, records: records}
	return taskapp.CommitTransactionTask(store, t, order, step16TaskPolicy(p), step16TaskEffect(hook), record)
}

type step16TransactionTaskStore struct {
	step16TaskStore
	records []*model.PlatformSubmission
}

func (s step16TransactionTaskStore) CreateAdmittedTask(t *model.Task, o *model.BillingOrder, limit int, effect taskapp.TaskCreatedEffect, _ *model.PlatformSubmission) error {
	return s.createAdmittedTask(t, o, limit, effect, s.records...)
}
