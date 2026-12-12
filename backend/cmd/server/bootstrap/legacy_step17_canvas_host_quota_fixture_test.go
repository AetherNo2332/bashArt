package bootstrap

import (
	"context"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

// Each read constructs only the policy owner on tx, never an app.Service copy.
// The fresh instance cannot use a root connection's policy cache.
func legacyFixtureStep17CanvasPolicy(tx *repository.Repository) (platform.RuntimePolicySetting, error) {
	if tx == nil {
		return platform.RuntimePolicySetting{}, canvasapp.ErrUnavailable
	}
	return platform.New(tx, nil, nil).RuntimePolicy()
}

func (h *legacyFixtureStep17CanvasHost) structuredWriteQuota(tx *repository.Repository, ownerID, kind string, countDelta, deltaBytes int64) error {
	if h == nil || h.repo == nil || tx == nil {
		return canvasapp.ErrUnavailable
	}
	policy, err := legacyFixtureStep17CanvasPolicy(tx)
	if err != nil {
		return err
	}
	usage, err := tx.UserStructuredStorageUsage(ownerID)
	if err != nil {
		return err
	}
	if countDelta <= 0 {
		return taskmod.ValidateStructuredQuota(usage, kind, false, deltaBytes, policy.Resource)
	}
	count, bytes := usage.CanvasCount+countDelta, usage.CanvasBytes+deltaBytes
	if kind == "asset" {
		count, bytes = usage.AssetCount+countDelta, usage.AssetBytes+deltaBytes
	}
	return taskmod.ValidateStructuredReplacementQuota(usage, kind, int(count), bytes, policy.Resource)
}

// createHoldingRun keeps admission and the holding task/run/order under the
// existing process storage lock; the repository supplies the atomic DB write.
func (h *legacyFixtureStep17CanvasHost) createHoldingRun(run *model.CloudAgentExecution, task *model.Task, order *model.BillingOrder, policy platform.RuntimePolicySetting, skillRows ...[]model.AgentConversationSkill) error {
	if h == nil || h.repo == nil || legacyFixtureStep17CanvasNil(h.storage) || run == nil || task == nil {
		return canvasapp.ErrUnavailable
	}
	h.storage.Lock()
	defer h.storage.Unlock()
	usage, err := h.repo.UserStorageUsage(task.UserID)
	if err != nil {
		return err
	}
	incoming := int64(len([]byte(task.Prompt)) + len([]byte(task.InputJSON)) + len([]byte(task.Error)))
	if err = taskmod.ValidateTaskQuota(usage, incoming, policy.Resource); err != nil {
		return err
	}
	return h.repo.CreateCloudAgentHoldingTask(task, order, run, policy.Task.ActiveTaskLimit, skillRows...)
}

func (h *legacyFixtureStep17CanvasHost) commandQuota(tx *repository.Repository, ownerID string, creating bool, delta int64) error {
	count := int64(0)
	if creating {
		count = 1
	}
	return h.structuredWriteQuota(tx, ownerID, "canvas", count, delta)
}

// withDocumentTx joins checkpoint transactions; all authz/usage/write reads use tx.
func (h *legacyFixtureStep17CanvasHost) withDocumentTx(ctx context.Context, ownerID, canvasID string, fn func(*repository.Repository) error) error {
	if h == nil || h.repo == nil || ctx == nil || fn == nil {
		return canvasapp.ErrUnavailable
	}
	return h.repo.CanvasAtomicWrite(ctx, ownerID, canvasID, fn)
}
