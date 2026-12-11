// Package media adapts the task media runtime's lifecycle, billing and
// generation-provider ports. Capability code observes only task application
// types; the bootstrap composition root supplies every Host-bound callback.
package media

import (
	"encoding/json"

	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
)

// Lifecycle resolves the single task application runtime lazily. The slot must
// stay a resolver so media composition can run before task core is published,
// and both sides always resolve the same authority.
type Lifecycle struct{ Runtime func() *taskapp.Runtime }

var _ taskapp.MediaLifecyclePort = Lifecycle{}

func (h Lifecycle) runtime() (*taskapp.Runtime, error) {
	if h.Runtime == nil {
		return nil, taskapp.ErrMediaUnavailable
	}
	r := h.Runtime()
	if r == nil {
		return nil, taskapp.ErrMediaUnavailable
	}
	return r, nil
}

func (h Lifecycle) SaveMediaCompletion(t *model.Task, raw json.RawMessage) error {
	r, e := h.runtime()
	if e != nil {
		return e
	}
	return r.SaveTaskCompletionWithinStorageQuota(t, raw, nil, false)
}

func (h Lifecycle) ResultPersistenceFailure(t *model.Task, cause error) error {
	r, e := h.runtime()
	if e != nil {
		return e
	}
	_, e = r.HandleResultPersistenceFailure(t, cause)
	return e
}

func (h Lifecycle) MediaSuccess(t *model.Task, settle func() error) error {
	r, e := h.runtime()
	if e != nil {
		return e
	}
	return r.HandleSuccessWithSettlement(t, settle)
}
