package bootstrap

import (
	"fmt"
	"time"

	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/taskstore"
)

// taskRuntime is the process-level task control-plane assembly owned by
// taskstore. The alias keeps prepare.go's late-bound fields and methods
// source-compatible while the runtime construction lives with its owner.
type taskRuntime = taskstore.TaskRuntime

// newTaskRuntime constructs the one task runtime and supplies the Host-owned
// result materializers. The control plane, target registry, claim source,
// query adapter and result router are built together in taskstore.
func newTaskRuntime(svc *Host, repo *repository.Repository, now func() time.Time) (*taskRuntime, error) {
	if svc == nil || repo == nil {
		return nil, fmt.Errorf("task runtime: service and repository are required")
	}
	canvasSink := svc.CanvasResultSink
	if canvasSink == nil {
		return nil, fmt.Errorf("task runtime: canvas result sink: %w", canvasapp.ErrUnavailable)
	}
	return taskstore.NewTaskRuntime(taskstore.TaskRuntimeOptions{
		Repository:             repo,
		Now:                    now,
		CanvasSink:             canvasSink,
		EcommerceMaterializer:  svc.EcommerceTaskMaterializer(),
		DramaResultApplier:     svc.DramaTaskResultApplier(),
		ShortplayResultApplier: shortplayResultApplier{domain: svc.ShortplayService},
	})
}
