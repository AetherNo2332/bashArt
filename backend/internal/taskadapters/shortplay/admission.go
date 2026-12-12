package shortplay

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

// AdmissionHost is the host's existing task authority and atomic creation path.
type AdmissionHost interface {
	TaskPrincipal(string) (identity.Principal, error)
	GrantTaskTarget(context.Context, identity.Principal, taskmod.TargetRef) (identity.Grant, error)
	CreateTaskWithCommit(string, json.RawMessage, TaskCreatedEffect) (*model.Task, error)
}

type Admission struct{ Host AdmissionHost }

func (a Admission) Submit(userID, shortplayID string, raw json.RawMessage, effect TaskCreatedEffect) (*model.Task, error) {
	if a.Host == nil || effect == nil {
		return nil, errors.New("shortplay: task creation host is not configured")
	}
	bindingEffect, err := a.PrepareBinding(userID, shortplayID)
	if err != nil {
		return nil, err
	}
	return a.Host.CreateTaskWithCommit(userID, raw, func(tx CreationTxPort, task *model.Task) error {
		if tx == nil {
			return errors.New("shortplay: creation transaction is unavailable")
		}
		if err := bindingEffect(tx, task); err != nil {
			return err
		}
		return effect(tx, task)
	})
}

// PrepareBinding mints the same grant before admission and writes only in its transaction.
func (a Admission) PrepareBinding(userID, shortplayID string) (TaskCreatedEffect, error) {
	if a.Host == nil {
		return nil, errors.New("shortplay: task authority is not configured")
	}
	principal, err := a.Host.TaskPrincipal(userID)
	if err != nil {
		return nil, err
	}
	grant, err := a.Host.GrantTaskTarget(context.Background(), principal, Target(shortplayID))
	if err != nil {
		return nil, err
	}
	return func(tx CreationTxPort, task *model.Task) error {
		if tx == nil {
			return errors.New("shortplay: creation transaction is unavailable")
		}
		binding, err := Binding(task, grant, time.Now())
		if err != nil {
			return err
		}
		return tx.CreateTaskControlBinding(binding)
	}, nil
}
