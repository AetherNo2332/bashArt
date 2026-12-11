package bootstrap

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func newStep17StoryboardExecution(repo *repository.Repository, svc *Host) func(*model.CloudAgentExecution, json.RawMessage, runops.StoryboardBridge) (runops.StoryboardExecution, error) {
	if svc == nil {
		return func(*model.CloudAgentExecution, json.RawMessage, runops.StoryboardBridge) (runops.StoryboardExecution, error) {
			return nil, runops.ErrUnavailable
		}
	}
	return runops.NewStoryboardExecution(runops.StoryboardExecutionPorts{
		Repo:    repo,
		Adapter: svc.AgentStoryboardAdapter,
		SplitModels: func(userID string) runops.SplitModelReader {
			if svc.AgentCanvasSplitModels == nil {
				return nil
			}
			return svc.AgentCanvasSplitModels(userID)
		},
		Policy: func() (platform.RuntimePolicySetting, error) {
			return svc.Platform().RuntimePolicy()
		},
		Locker: svc.ResourceStorageLocker,
		PrepareSplit: func(ctx context.Context, userID, canvasID string, req canvasapp.StoryboardSplitRequest, admission runops.StoryboardSplitAdmission) (*canvasapp.StoryboardSplitPlan, error) {
			return runops.PrepareStoryboardSplit(svc, ctx, userID, canvasID, req, admission)
		},
		VerifyQuote: func(hash, key string) error {
			return svc.VerifyStoryboardQuote(hash, key)
		},
		Submit: func(ctx context.Context, tx *repository.Repository, plan *canvasapp.StoryboardSplitPlan) (string, error) {
			if svc.SubmitCanvasStoryboardInTx == nil {
				return "", runops.ErrUnavailable
			}
			handle, err := svc.SubmitCanvasStoryboardInTx(ctx, tx, plan)
			if err != nil {
				return "", err
			}
			plan.Result.TaskID = handle.TaskID
			return handle.TaskID, nil
		},
		Wake: svc.WakeTaskDispatcher,
	})
}
