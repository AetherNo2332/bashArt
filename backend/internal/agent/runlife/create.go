package runlife

import (
	"errors"
	"fmt"
	"yingce/backend/internal/kernel"
)

// Create delegates domain-specific snapshots to their owners while keeping
// admission ordering, identity checks and replay policy in one run use case.
type Existing[V any] struct {
	Fingerprint string
	Read        func() (V, error)
}
type Creation[D, V any] struct {
	Check                 func(*D) error
	PrewarmBeforeIdentity func(*D) error
	Identify              func(*D) error
	Lookup                func(*D) (Existing[V], error)
	Missing               func(error) bool
	Fingerprint           func(*D) string
	AdmitSDK              func(*D) error
	HasParent             func(*D) bool
	Inherit               func(*D) error
	Freeze                func(*D) error
	Prompt                func(*D) error
	Admit                 func(*D) (V, error)
	IdempotencyConflict   func(string) error
}

func Create[D, V any](draft *D, port Creation[D, V]) (value V, err error) {
	stage := "check"
	defer func() {
		var appErr *kernel.AppError
		if err != nil && !errors.As(err, &appErr) {
			err = fmt.Errorf("create agent run stage=%s: %w", stage, err)
		}
	}()
	if draft == nil || !port.ready() {
		return value, ErrUnavailable
	}
	if err = port.Check(draft); err != nil {
		return value, err
	}
	if err = port.PrewarmBeforeIdentity(draft); err != nil {
		return value, err
	}
	if err = port.Identify(draft); err != nil {
		return value, err
	}
	existing, lookupErr := port.Lookup(draft)
	if lookupErr == nil {
		if existing.Fingerprint == "" || existing.Fingerprint != port.Fingerprint(draft) {
			return value, port.IdempotencyConflict("幂等键已用于不同请求，请使用新的幂等键")
		}
		if existing.Read == nil {
			return value, ErrUnavailable
		}
		return existing.Read()
	}
	if !port.Missing(lookupErr) {
		return value, lookupErr
	}
	if err = port.AdmitSDK(draft); err != nil {
		return value, err
	}
	stage = "inherit"
	if port.HasParent(draft) {
		if err = port.Inherit(draft); err != nil {
			return value, err
		}
	}
	stage = "freeze_inputs"
	if err = port.Freeze(draft); err != nil {
		return value, err
	}
	stage = "build_prompt"
	if err = port.Prompt(draft); err != nil {
		return value, err
	}
	stage = "admit"
	return port.Admit(draft)
}
func (p Creation[D, V]) ready() bool {
	return p.Check != nil && p.PrewarmBeforeIdentity != nil && p.Identify != nil && p.Lookup != nil && p.Missing != nil && p.Fingerprint != nil && p.AdmitSDK != nil && p.HasParent != nil && p.Inherit != nil && p.Freeze != nil && p.Prompt != nil && p.Admit != nil && p.IdempotencyConflict != nil
}
