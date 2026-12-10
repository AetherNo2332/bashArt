package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
)

// The pointer slot is resolved lazily to allow the one terminal/worker runtime
// and media runtime to be composed without manufacturing a second authority.
type step16MediaLifecycle struct{ Runtime func() *taskapp.Runtime }

func (h step16MediaLifecycle) runtime() (*taskapp.Runtime, error) {
	if h.Runtime == nil {
		return nil, taskapp.ErrMediaUnavailable
	}
	r := h.Runtime()
	if r == nil {
		return nil, taskapp.ErrMediaUnavailable
	}
	return r, nil
}
func (h step16MediaLifecycle) SaveMediaCompletion(t *model.Task, raw json.RawMessage) error {
	r, e := h.runtime()
	if e != nil {
		return e
	}
	return r.SaveTaskCompletionWithinStorageQuota(t, raw, nil, false)
}
func (h step16MediaLifecycle) ResultPersistenceFailure(t *model.Task, cause error) error {
	r, e := h.runtime()
	if e != nil {
		return e
	}
	_, e = r.HandleResultPersistenceFailure(t, cause)
	return e
}
func (h step16MediaLifecycle) MediaSuccess(t *model.Task, settle func() error) error {
	r, e := h.runtime()
	if e != nil {
		return e
	}
	return r.HandleSuccessWithSettlement(t, settle)
}
