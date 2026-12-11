package bootstrap

import (
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/taskstore"
	taskapp "yingce/backend/internal/task/application"
)

func taskRouteFailureFacts(err error) logicalmodel.FailureFacts {
	code, _ := platform.ChannelSlotFailureDetails(err)
	return taskapp.RouteFailureFactsWithAdmission(err, taskapp.RouteAdmissionFailure{Code: code})
}

// Inject this into Service.CommitTransactionTask. repo is the supplied Agent
// transaction; no closure captures or falls back to the root repository.
func commitTransactionTask(repo *repository.Repository, t *model.Task, order *model.BillingOrder, p platform.RuntimePolicySetting, hook repository.TaskCreateHook, records ...*model.PlatformSubmission) error {
	return taskstore.CommitTransaction(repo, t, order, taskPolicy(p), hook, records...)
}
