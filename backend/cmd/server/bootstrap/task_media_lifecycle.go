package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
)

// The pointer slot is resolved lazily to allow the one terminal/worker runtime
// and media runtime to be composed without manufacturing a second authority.
type mediaLifecycle struct{ Runtime func() *taskapp.Runtime }

func (h mediaLifecycle) runtime() (*taskapp.Runtime, error) {
	if h.Runtime == nil {
		return nil, taskapp.ErrMediaUnavailable
	}
	r := h.Runtime()
	if r == nil {
		return nil, taskapp.ErrMediaUnavailable
	}
	return r, nil
}
func (h mediaLifecycle) SaveMediaCompletion(t *model.Task, raw json.RawMessage) error {
	r, e := h.runtime()
	if e != nil {
		return e
	}
	return r.SaveTaskCompletionWithinStorageQuota(t, raw, nil, false)
}
func (h mediaLifecycle) ResultPersistenceFailure(t *model.Task, cause error) error {
	r, e := h.runtime()
	if e != nil {
		return e
	}
	_, e = r.HandleResultPersistenceFailure(t, cause)
	return e
}
func (h mediaLifecycle) MediaSuccess(t *model.Task, settle func() error) error {
	r, e := h.runtime()
	if e != nil {
		return e
	}
	return r.HandleSuccessWithSettlement(t, settle)
}
