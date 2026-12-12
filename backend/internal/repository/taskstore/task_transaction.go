package taskstore

import (
	"context"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

// Tx is the concrete StoreTxPort passed to task effects. The repository stays
// private so a domain callback cannot replace it with the root handle.
type Tx struct{ repo *repository.Repository }

func (t Tx) CreateControlBinding(b *model.TaskControlBinding) error {
	if t.repo == nil {
		return taskapp.ErrUnavailable
	}
	return t.repo.CreateTaskControlBinding(b)
}

// RepoFromTxPort returns the exact transaction repository carried by port. ok
// is false for any other port; callers must not fall back to another handle.
func RepoFromTxPort(port taskapp.StoreTxPort) (*repository.Repository, bool) {
	tx, ok := port.(Tx)
	if !ok || tx.repo == nil {
		return nil, false
	}
	return tx.repo, true
}

// TaskEffect adapts a trusted repository hook to the task effect port without
// exposing the repository to the domain. The concrete transaction is checked
// and never replaced by a root handle.
func TaskEffect(hook repository.TaskCreateHook) taskapp.TaskCreatedEffect {
	if hook == nil {
		return nil
	}
	return func(_ context.Context, port taskapp.StoreTxPort, t *model.Task) error {
		repo, ok := RepoFromTxPort(port)
		if !ok {
			return taskapp.ErrUnavailable
		}
		return hook(repo, t)
	}
}

// TransactionTaskStore keeps the legacy variadic submission markers while the
// task owner sees only the semantic first record.
type TransactionTaskStore struct {
	TaskStore
	records []*model.PlatformSubmission
}

// NewTransactionTaskStore returns a transaction-scoped store that applies every
// supplied submission record in the actual mutation.
func NewTransactionTaskStore(repo *repository.Repository, records ...*model.PlatformSubmission) TransactionTaskStore {
	return TransactionTaskStore{TaskStore: NewTaskStore(repo), records: records}
}

func (s TransactionTaskStore) CreateAdmittedTask(t *model.Task, o *model.BillingOrder, limit int, effect taskapp.TaskCreatedEffect, _ *model.PlatformSubmission) error {
	return s.createAdmittedTask(t, o, limit, effect, s.records...)
}

// CommitTransaction commits through the supplied repository. The caller owns
// the outer transaction and the storage lock; this operation neither opens an
// outer transaction nor wakes before it commits.
func CommitTransaction(repo *repository.Repository, t *model.Task, order *model.BillingOrder, p taskapp.Policy, hook repository.TaskCreateHook, records ...*model.PlatformSubmission) error {
	if repo == nil {
		return taskapp.ErrUnavailable
	}
	// The legacy wire is variadic. Preserve every record in the actual
	// mutation, while the owner sees only the first submission marker.
	var record *model.PlatformSubmission
	if len(records) > 0 {
		record = records[0]
	}
	return taskapp.CommitTransactionTask(NewTransactionTaskStore(repo, records...), t, order, p, TaskEffect(hook), record)
}
