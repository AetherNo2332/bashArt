// Package sessiontask owns admission order and the atomic enqueue protocol.
package sessiontask

import (
	"errors"
	"math"
	"yingce/backend/internal/model"
)

var ErrUnavailable = errors.New("Agent task enqueue port is not configured")

type Admission struct {
	Media       bool
	MaxCredits  float64
	CreditScale int64
}
type EnqueuePorts struct {
	Orders        func() (map[string]model.BillingOrder, error)
	Exhausted     func() error
	PrepareMedia  func() (bool, error)
	Admit         func(remaining int64) (bool, error)
	Commit        func() error
	Atomic        func(func() error) error
	RollbackMedia func(error) error
}

func Enqueue(ports EnqueuePorts, input Admission) error {
	if ports.Orders == nil || ports.Exhausted == nil || ports.Admit == nil || ports.Commit == nil || ports.Atomic == nil {
		return ErrUnavailable
	}
	orders, err := ports.Orders()
	if err != nil {
		return err
	}
	remaining := int64(math.Floor(input.MaxCredits * float64(input.CreditScale)))
	for _, order := range orders {
		remaining -= order.AmountMicrocredits
	}
	if remaining < 0 {
		return ports.Exhausted()
	}
	if input.Media {
		if ports.PrepareMedia == nil || ports.RollbackMedia == nil {
			return ErrUnavailable
		}
		if done, err := ports.PrepareMedia(); done {
			return err
		}
	}
	if done, err := ports.Admit(remaining); done {
		return err
	}
	return ports.Atomic(func() error {
		err := ports.Commit()
		if err != nil && input.Media {
			return ports.RollbackMedia(err)
		}
		return err
	})
}

// CommitPorts are bound to one checkpoint transaction. No operation may open
// a root repository or commit independently inside this ordered protocol.
type CommitPorts struct {
	ValidateMedia func() error
	Insert        func() error
	RegisterMedia func() error
	AppendTask    func()
	RecordMedia   func() error
	RecordModel   func() error
	Save          func() error
}

func Commit(ports CommitPorts, media bool) error {
	if ports.Insert == nil || ports.AppendTask == nil || ports.Save == nil {
		return ErrUnavailable
	}
	if media {
		if ports.ValidateMedia == nil || ports.RegisterMedia == nil || ports.RecordMedia == nil {
			return ErrUnavailable
		}
		if err := ports.ValidateMedia(); err != nil {
			return err
		}
	} else if ports.RecordModel == nil {
		return ErrUnavailable
	}
	if err := ports.Insert(); err != nil {
		return err
	}
	if media {
		if err := ports.RegisterMedia(); err != nil {
			return err
		}
	}
	ports.AppendTask()
	if media {
		if err := ports.RecordMedia(); err != nil {
			return err
		}
	} else {
		if err := ports.RecordModel(); err != nil {
			return err
		}
	}
	return ports.Save()
}

type InsertPorts struct {
	Holding  func() error
	Ordinary func() error
	Advance  func()
}

func Insert(ports InsertPorts, awaiting bool, operation, modelStepOperation string) error {
	if awaiting && operation == modelStepOperation {
		if ports.Holding == nil || ports.Advance == nil {
			return ErrUnavailable
		}
		if err := ports.Holding(); err != nil {
			return err
		}
		ports.Advance()
		return nil
	}
	if ports.Ordinary == nil {
		return ErrUnavailable
	}
	return ports.Ordinary()
}
