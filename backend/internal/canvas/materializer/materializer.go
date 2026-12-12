package materializer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/canvas/mediaversions"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// materialization is the durable state one Materialize call works from. The
// outcome travels with it because media version settlement and previs
// application report their own durable reason.
type materialization struct {
	taskID    string
	job       *model.CanvasMaterializationJob
	task      *model.Task
	binding   *model.CanvasTaskBinding
	consumer  consumer
	outputs   []model.CanvasTaskOutput
	base      mediaversions.Base
	versioned bool
	outcome   string
}

// Outputs/asset registration is durable before canvas application. A crash
// between these stages retries ONLY the command, never the provider request.
// Leased callers must use MaterializeLeased; this direct entry point remains a
// migration bridge for the materialization worker and cloud agent paths. Its
// owner-wide fallback is ID-03 debt and must not be copied into new call sites.
func (s *Service) Materialize(ctx context.Context, taskID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	s.materializeMu.Lock()
	defer s.materializeMu.Unlock()
	m, err := loadMaterialization(ctx, s.repo, s.options, taskID)
	if err != nil || m == nil {
		return err
	}
	fresh, err := s.applyMaterialization(ctx, m)
	if err != nil {
		if !unchangedOutcome(err) {
			return err
		}
		if e, ok := err.(*commands.Error); ok {
			m.outcome = e.Reason
		}
		if m.versioned {
			return s.settleMediaVersionBinding(ctx, m)
		}
	} else if fresh {
		// Completed atomically with the command. A recovery may have requeued
		// this task after commit; never finish that newer attempt here.
		return nil
	}
	// Receipt replay skips the mutation callback, so close a duplicate delivery
	// with the same resolution fence rather than leaving its job pending forever.
	if err == nil && m.job.Outcome != "" {
		m.outcome = m.job.Outcome
	}
	return s.repo.FinishCanvasMaterialization(taskID, m.outcome, m.binding.ResolutionVersion)
}

// DrainMaterializations retries the pending queue with the same idempotent
// writeback as a live delivery.
func (s *Service) DrainMaterializations(ctx context.Context) error {
	if err := s.ready(); err != nil {
		return err
	}
	jobs, err := s.repo.PendingCanvasMaterializations(50)
	if err != nil {
		return err
	}
	var first error
	for _, j := range jobs {
		if err := s.Materialize(ctx, j.TaskID); err != nil {
			if ctx.Err() == nil {
				_ = s.repo.RecordCanvasMaterializationFailure(j.TaskID)
			}
			if first == nil {
				first = err
			}
		}
	}
	return first
}

// loadMaterialization validates the job, task, owner and binding before any
// canvas command is attempted. A finished job returns (nil, nil).
func loadMaterialization(ctx context.Context, repo *repository.Repository, options Options, taskID string) (*materialization, error) {
	job, err := repo.CanvasMaterialization(taskID)
	if err != nil {
		return nil, err
	}
	if job.State == "done" {
		return nil, nil
	}
	task, err := repo.Task(taskID)
	if err != nil {
		return nil, err
	}
	if !terminal(task.Status) {
		return nil, fmt.Errorf("task is not terminal")
	}
	binding, err := repo.CanvasTaskBinding(taskID)
	if err != nil {
		return nil, err
	}
	if task.UserID != binding.OwnerID {
		return nil, fmt.Errorf("task binding owner mismatch")
	}
	if task.Status == model.TaskStatusSucceeded && options.PrepareOutput != nil {
		transformed, err := options.PrepareOutput(ctx, *task, *binding)
		if err != nil {
			return nil, err
		}
		task = &transformed
	}
	var c consumer
	if err := json.Unmarshal([]byte(binding.ConsumerJSON), &c); err != nil {
		return nil, err
	}
	var outputs []model.CanvasTaskOutput
	// Whole-table splitting consumes structured JSON directly and creates no
	// resource asset. Invalid model JSON must reach terminal writeback handling.
	if c.Kind != "storyboard_document" {
		outputs, err = materializeOutputs(ctx, repo, options, *task)
		if err != nil {
			return nil, err
		}
	}
	base, versioned, err := mediaversions.BindingBase(binding)
	if err != nil {
		return nil, err
	}
	return &materialization{
		taskID: taskID, job: job, task: task, binding: binding, consumer: c,
		outputs: outputs, base: base, versioned: versioned, outcome: "applied",
	}, nil
}

// applyMaterialization replays the durable result through one host-policy
// command. The operation ID carries the resolution fence so a newer resolution
// never reuses the receipt of an older attempt.
func (s *Service) applyMaterialization(ctx context.Context, m *materialization) (bool, error) {
	p, origin := materializationAuthority(m.binding, materializationLeaseFrom(ctx))
	req := commands.Command{Protocol: 1, CanvasID: m.binding.CanvasID, DocumentEpoch: m.binding.Epoch, ClientID: p.ClientID, OperationID: "task-result:" + m.taskID}
	if m.binding.ResolutionVersion > 0 {
		req.OperationID += fmt.Sprintf(":resolution:%d", m.binding.ResolutionVersion)
	}
	payload := map[string]any{"taskId": m.taskID, "status": m.task.Status, "resultJson": m.task.ResultJSON, "error": m.task.Error}
	_, fresh, err := s.commands.ExecuteHostPolicy(ctx, p, req, commands.HostPolicy{AllowSourceAttribution: true}, "task_result", payload, true, m.apply, origin)
	return fresh, err
}

// settleMediaVersionBinding records a writeback that leaves the canvas
// unchanged in its own transaction, so the job still closes at the same
// resolution fence without producing an empty canvas revision.
func (s *Service) settleMediaVersionBinding(ctx context.Context, m *materialization) error {
	m.base.Settled = true
	return s.repo.CommandTransaction(ctx, func(tx *repository.Repository) error {
		if err := tx.LockCanvasWrite(m.binding.OwnerID, m.binding.CanvasID); err != nil {
			return err
		}
		if err := tx.UpdateCanvasTaskBindingMediaVersion(m.taskID, m.binding.OwnerID, m.base.Encode()); err != nil {
			return err
		}
		return tx.FinishCanvasMaterialization(m.taskID, m.outcome, m.binding.ResolutionVersion)
	})
}

// unchangedOutcome reports a materialization that intentionally leaves the
// canvas document untouched: media version ownership moved or the target
// disappeared.
func unchangedOutcome(err error) bool {
	if errors.Is(err, errMediaVersionUnchanged) {
		return true
	}
	e, ok := err.(*commands.Error)
	return ok && (e.Reason == "document_epoch_mismatch" || e.Reason == "entity_deleted")
}

func terminal(status model.TaskStatus) bool {
	return status == model.TaskStatusSucceeded || status == model.TaskStatusFailed || status == model.TaskStatusCancelled || status == model.TaskStatusSubmissionUncertain
}

func resultStatus(status model.TaskStatus) string {
	if status == model.TaskStatusSucceeded {
		return "success"
	}
	return "error"
}

func safeError(task model.Task) string {
	if task.Error == "submission_uncertainty_acknowledged" {
		return "主机已核对上游并结束本地等待；上游任务状态以服务商记录为准"
	}
	if task.Status == model.TaskStatusSubmissionUncertain {
		return "上游接单状态尚未确认，请核对原任务；已停止自动重提"
	}
	if task.Status == model.TaskStatusCancelled {
		return "任务已取消"
	}
	return "生成任务失败，请查看任务中心"
}
