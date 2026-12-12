package store

import (
	"errors"

	"gorm.io/gorm"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Submissions reads idempotent submission records scoped to the caller.
type Submissions struct{ repo *repository.Repository }

var _ cp.SubmissionStore = (*Submissions)(nil)

func NewSubmissions(repo *repository.Repository) *Submissions { return &Submissions{repo: repo} }

func (a *Submissions) SubmissionForTask(userID, taskID string) (cp.SubmissionFacts, bool, error) {
	record, err := a.repo.PlatformSubmissionForTask(userID, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cp.SubmissionFacts{}, false, nil
	}
	if err != nil {
		return cp.SubmissionFacts{}, false, err
	}
	return SubmissionFacts(*record), true, nil
}

func (a *Submissions) SubmissionByKey(userID, application, key string) (cp.SubmissionFacts, bool, error) {
	record, err := a.repo.PlatformSubmissionByKey(userID, application, key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cp.SubmissionFacts{}, false, nil
	}
	if err != nil {
		return cp.SubmissionFacts{}, false, err
	}
	return SubmissionFacts(*record), true, nil
}

// Tasks implements the task and billing fact reads, always filtered by user.
type Tasks struct{ repo *repository.Repository }

var _ cp.TaskStore = (*Tasks)(nil)

func NewTasks(repo *repository.Repository) *Tasks { return &Tasks{repo: repo} }

func (a *Tasks) Revision(taskID string) (int64, error) {
	return a.repo.PlatformTaskRevision(taskID)
}

func (a *Tasks) FactsForUser(userID, taskID string) (cp.TaskFacts, bool, error) {
	task, err := a.repo.TaskForUser(userID, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cp.TaskFacts{}, false, nil
	}
	if err != nil {
		return cp.TaskFacts{}, false, err
	}
	return TaskFacts(*task), true, nil
}

func (a *Tasks) BillingOrder(orderID string) (cp.BillingFacts, bool, error) {
	order, err := a.repo.BillingOrder(orderID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cp.BillingFacts{}, false, nil
	}
	if err != nil {
		return cp.BillingFacts{}, false, err
	}
	return BillingFacts(*order), true, nil
}

// Events implements event reads; every query carries the caller identity.
type Events struct{ repo *repository.Repository }

var _ cp.EventStore = (*Events)(nil)

func NewEvents(repo *repository.Repository) *Events { return &Events{repo: repo} }

func (a *Events) Watermarks() (int64, int64, error) {
	return a.repo.PlatformEventWatermarks()
}

func (a *Events) Events(scope cp.EventScope) ([]cp.EventFacts, error) {
	rows, err := a.repo.PlatformEvents(repository.PlatformEventQuery{
		UserID: scope.UserID, TaskID: scope.TaskID, Application: scope.Application,
		ProjectRef: scope.ProjectID, After: scope.After, Limit: scope.Limit,
	})
	if err != nil {
		return nil, err
	}
	facts := make([]cp.EventFacts, 0, len(rows))
	for _, row := range rows {
		facts = append(facts, EventFacts(row))
	}
	return facts, nil
}

// Accounts implements credit and billing aggregate reads scoped to the user.
type Accounts struct{ repo *repository.Repository }

var _ cp.AccountStore = (*Accounts)(nil)

func NewAccounts(repo *repository.Repository) *Accounts { return &Accounts{repo: repo} }

func (a *Accounts) Balance(userID string) (cp.CreditBalance, error) {
	account, err := a.repo.CreditAccount(userID)
	if err != nil {
		return cp.CreditBalance{}, cpapp.PlatformError(err)
	}
	return cp.CreditBalance{
		AvailableMicrocredits: account.AvailableMicrocredits,
		ReservedMicrocredits:  account.ReservedMicrocredits,
	}, nil
}

func (a *Accounts) BillingAggregate(userID, application, projectID string) (cp.BillingAggregate, error) {
	totals, err := a.repo.PlatformBillingTotals(userID, application, projectID)
	if err != nil {
		return cp.BillingAggregate{}, cpapp.PlatformError(err)
	}
	return cp.BillingAggregate{
		Application: application, ProjectID: projectID, TaskCount: totals.TaskCount,
		ReservedMicrocredits: totals.ReservedMicrocredits, ChargedMicrocredits: totals.ChargedMicrocredits,
		RefundedMicrocredits: totals.RefundedMicrocredits, PendingReviewCount: totals.PendingReviewCount,
	}, nil
}

// Resources is the reference-resource lookup port; missing rows map to the
// platform's reference error instead of leaking persistence details.
type Resources struct{ repo *repository.Repository }

var _ cp.ReferenceStore = (*Resources)(nil)

func NewResources(repo *repository.Repository) *Resources { return &Resources{repo: repo} }

func (a *Resources) ResourceForUser(userID, resourceID string) (*model.Resource, error) {
	resource, err := a.repo.ResourceForUser(userID, resourceID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, cp.ErrReferenceNotFound
	}
	return resource, err
}
