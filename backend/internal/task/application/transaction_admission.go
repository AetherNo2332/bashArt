package application

import (
	"fmt"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// TransactionTaskStore is supplied by the already-open transaction's adapter.
// Its hook must run in that same transaction, including control binding writes.
type TransactionTaskStore interface {
	UserStorageUsage(string) (StorageUsage, error)
	CreateAdmittedTask(*model.Task, *model.BillingOrder, int, TaskCreatedEffect, *model.PlatformSubmission) error
}

// CommitTransactionTask is the semantic commit used by both ordinary admission
// and trusted Agent transactions. The caller owns the storage lock and commit;
// this operation neither opens an outer transaction nor wakes before it commits.
func CommitTransactionTask(store TransactionTaskStore, t *model.Task, order *model.BillingOrder, p Policy, effect TaskCreatedEffect, record *model.PlatformSubmission) error {
	if replayNil(store) || t == nil {
		return ErrUnavailable
	}
	usage, err := store.UserStorageUsage(t.UserID)
	if err != nil {
		return err
	}
	if usage.TaskCount >= p.Resource.TaskCount {
		return kernel.QuotaExceeded(fmt.Sprintf("账号任务历史已达到 %d 条上限，请联系管理员归档", p.Resource.TaskCount))
	}
	if err := validateGrowth(usage, int64(len(t.Prompt)+len(t.InputJSON)+len(t.Error)), p.Resource); err != nil {
		return err
	}
	return store.CreateAdmittedTask(t, order, p.ActiveTaskLimit, effect, record)
}
