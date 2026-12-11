// Package adapters binds the project runtime ports to the shared authorities the
// bootstrap composition root still owns.
package adapters

import (
	"context"
	"sync"

	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

// Options names each authority the composition root supplies. A missing
// authority keeps the original unavailable behavior instead of inventing a
// default.
type Options struct {
	Origin            OriginReader
	Tasks             func(string, projectapp.TaskQuery) ([]taskmod.Summary, error)
	Decrypt           func(string) (string, error)
	EnsureDramaBudget func(string) error
	CharacterLocker   sync.Locker
	// LogPorts is the task application's project log owner. AppendProjectLog
	// enriches metadata, truncates payloads at 4000 bytes and preserves the
	// persistence error chain, so adapters only forward the call.
	LogPorts taskapp.ProjectLogPorts
	Repair   func(context.Context, *model.Resource) bool
}

// Host implements projectapp.Host over those authorities.
type Host struct{ options Options }

var _ projectapp.Host = Host{}

// New binds the project host to the supplied authorities.
func New(options Options) Host { return Host{options: options} }

func (h Host) TasksWithOptions(userID string, query projectapp.TaskQuery) ([]taskmod.Summary, error) {
	if h.options.Tasks == nil {
		return nil, projectapp.ErrUnavailable
	}
	return h.options.Tasks(userID, query)
}

func (h Host) DecryptTaskInputJSON(raw string) (string, error) {
	if h.options.Decrypt == nil {
		return "", projectapp.ErrUnavailable
	}
	return h.options.Decrypt(raw)
}

func (h Host) EnsureDramaCanvasBudget(projectID string) error {
	if h.options.EnsureDramaBudget == nil {
		return projectapp.ErrUnavailable
	}
	return h.options.EnsureDramaBudget(projectID)
}

func (h Host) CharacterTaskLocker() sync.Locker { return h.options.CharacterLocker }

func (h Host) Log(userID, taskID, level, message, detail string) error {
	return taskapp.AppendProjectLog(h.options.LogPorts, userID, taskID, level, message, detail)
}

func (h Host) RepairResourceDimensions(ctx context.Context, resource *model.Resource) {
	if h.options.Repair != nil {
		h.options.Repair(ctx, resource)
	}
}
