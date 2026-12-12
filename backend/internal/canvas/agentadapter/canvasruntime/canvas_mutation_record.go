package canvasruntime

import (
	"fmt"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func cloudAgentMutationRecorderForRun(runID string) cloudAgentMutationRecorder {
	return func(repo *repository.Repository, input cloudAgentMutationInput) error {
		input.RunID = runID
		return recordCloudAgentCanvasMutation(repo, input)
	}
}

func recordCloudAgentCanvasMutation(repo *repository.Repository, input cloudAgentMutationInput) error {
	if input.RunID == "" || input.UserID == "" || input.CanvasID == "" || input.StepID == "" || input.Operation == "" {
		return BadAuthRequest("画布变更缺少可追踪的 Agent 操作信息")
	}
	// 写入前后的版本号是审计与新鲜度判定的锚点：写入前是 repository 的 revision CAS
	// 断言值，写入后由 CAS 就地推进。拿不到就明确报错，不退化成不可信的默认值。
	if input.BeforeRevision <= 0 || input.AfterRevision <= input.BeforeRevision {
		return fmt.Errorf("记录 Agent 画布变更缺少写入前后的画布版本号：operation=%s stepId=%s canvasId=%s before=%d after=%d（调用方必须在 saveCloudAgentDocument 前后分别读 canvas.Revision）", input.Operation, input.StepID, input.CanvasID, input.BeforeRevision, input.AfterRevision)
	}
	mutation := &model.CloudAgentCanvasMutation{
		ID:             kernel.NewID(),
		RunID:          input.RunID,
		UserID:         input.UserID,
		CanvasID:       input.CanvasID,
		StepID:         input.StepID,
		Operation:      input.Operation,
		BeforeRevision: input.BeforeRevision,
		AfterRevision:  input.AfterRevision,
		Status:         "applied",
		CreatedAt:      time.Now().UTC(),
	}
	return repo.CreateCloudAgentCanvasMutation(mutation)
}
