package main

import (
	"context"
	"errors"
	"gorm.io/gorm"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	cpstore "yingce/backend/internal/creationplatform/store"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

type platformSubmissions struct {
	repo *repository.Repository
	svc  *service.Service
}

func (a platformSubmissions) SubmissionForTask(userID, taskID string) (cp.SubmissionFacts, bool, error) {
	record, err := a.repo.PlatformSubmissionForTask(userID, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cp.SubmissionFacts{}, false, nil
	}
	if err != nil {
		return cp.SubmissionFacts{}, false, err
	}
	return cpstore.SubmissionFacts(*record), true, nil
}

func (a platformSubmissions) SubmissionByKey(userID, application, key string) (cp.SubmissionFacts, bool, error) {
	record, err := a.repo.PlatformSubmissionByKey(userID, application, key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cp.SubmissionFacts{}, false, nil
	}
	if err != nil {
		return cp.SubmissionFacts{}, false, err
	}
	return cpstore.SubmissionFacts(*record), true, nil
}

// platformTasks 实现 cp.TaskStore：任务与费用事实按用户过滤。
type platformTasks struct {
	repo *repository.Repository
	svc  *service.Service
}

func (a platformTasks) Revision(taskID string) (int64, error) {
	return a.repo.PlatformTaskRevision(taskID)
}

func (a platformTasks) FactsForUser(userID, taskID string) (cp.TaskFacts, bool, error) {
	task, err := a.repo.TaskForUser(userID, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cp.TaskFacts{}, false, nil
	}
	if err != nil {
		return cp.TaskFacts{}, false, err
	}
	return cpstore.TaskFacts(*task), true, nil
}

func (a platformTasks) BillingOrder(orderID string) (cp.BillingFacts, bool, error) {
	order, err := a.repo.BillingOrder(orderID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cp.BillingFacts{}, false, nil
	}
	if err != nil {
		return cp.BillingFacts{}, false, err
	}
	return cpstore.BillingFacts(*order), true, nil
}

// platformEventStore 实现 cp.EventStore：事件查询始终带调用者身份。
type platformEventStore struct {
	repo *repository.Repository
	svc  *service.Service
}

func (a platformEventStore) Watermarks() (int64, int64, error) {
	return a.repo.PlatformEventWatermarks()
}

func (a platformEventStore) Events(scope cp.EventScope) ([]cp.EventFacts, error) {
	rows, err := a.repo.PlatformEvents(repository.PlatformEventQuery{
		UserID: scope.UserID, TaskID: scope.TaskID, Application: scope.Application,
		ProjectRef: scope.ProjectID, After: scope.After, Limit: scope.Limit,
	})
	if err != nil {
		return nil, err
	}
	facts := make([]cp.EventFacts, 0, len(rows))
	for _, row := range rows {
		facts = append(facts, cpstore.EventFacts(row))
	}
	return facts, nil
}

// platformControl 实现 cp.TaskControl：动作仍进入既有取消、重试与媒体恢复入口。
type platformControl struct {
	repo *repository.Repository
	svc  *service.Service
}

func (a platformControl) Cancel(ctx context.Context, userID, taskID string) error {
	_, err := a.svc.CancelTask(ctx, userID, taskID)
	return cpapp.PlatformActionError(err)
}

func (a platformControl) Retry(_ context.Context, userID, taskID string) error {
	_, err := a.svc.RetryTask(userID, taskID)
	return cpapp.PlatformActionError(err)
}

func (a platformControl) RecoverMedia(_ context.Context, userID, taskID string) error {
	_, err := a.svc.RecoverTaskMedia(userID, taskID)
	return cpapp.PlatformActionError(err)
}

func (a platformControl) WakeDispatcher() { a.svc.WakeTaskDispatcher() }

// platformAccounts 实现 cp.AccountStore：额度与费用汇总都按用户范围读取。
type platformAccounts struct {
	repo *repository.Repository
	svc  *service.Service
}

func (a platformAccounts) Balance(userID string) (cp.CreditBalance, error) {
	account, err := a.repo.CreditAccount(userID)
	if err != nil {
		return cp.CreditBalance{}, cpapp.PlatformError(err)
	}
	return cp.CreditBalance{
		AvailableMicrocredits: account.AvailableMicrocredits,
		ReservedMicrocredits:  account.ReservedMicrocredits,
	}, nil
}

func (a platformAccounts) BillingAggregate(userID, application, projectID string) (cp.BillingAggregate, error) {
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

type step15PlatformResources struct{ repo *repository.Repository }

func (a step15PlatformResources) ResourceForUser(userID, resourceID string) (*model.Resource, error) {
	resource, err := a.repo.ResourceForUser(userID, resourceID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, cp.ErrReferenceNotFound
	}
	return resource, err
}
