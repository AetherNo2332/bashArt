package application

import (
	"encoding/json"
	"fmt"
	"strings"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
	"yingce/backend/internal/workbench"
)

func (s *GenerationRuntime) CreateWorkbenchTask(userID string, req workbench.TaskInput, traceID, requestID string) (*model.Task, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(req.EcommerceProjectID)
	if projectID != "" {
		if err := s.workbench.RequireOwnedEcommerceProject(userID, projectID); err != nil {
			return nil, err
		}
	}
	if err := s.workbench.RequireTaskGenerationFeaturesRaw(userID, projectID, "canvas_"+req.Kind, "", req.Kind, nil); err != nil {
		return nil, err
	}
	if req.Kind != workbench.KindImage && req.Kind != workbench.KindVideo {
		return nil, kernel.BadAuthRequest("工作台类型无效")
	}
	resolved, err := s.workbench.ResolveWorkbenchTask(userID, req)
	if err != nil {
		return nil, err
	}
	taskReq, err := workbenchTaskRequest(s, userID, projectID, req, resolved, traceID, requestID)
	if err != nil {
		return nil, err
	}
	submission := ResolvedSubmission{UserID: userID, Request: taskReq, Business: cp.BusinessRef{Application: "ecommerce", ProjectID: projectID, ObjectType: "workbench_" + req.Kind, ObjectID: req.ToolID}}
	// Batch retries replay accepted slots without creating tasks or freezing fees again.
	if req.Batch != nil && workbench.ValidTaskBatch(req.Batch.ID, req.Batch.Index, req.Batch.Count) {
		operation := fmt.Sprintf("%s:%d", req.Batch.ID, req.Batch.Index)
		submission.Key, submission.Business.ProjectID, submission.Business.OperationID = "workbench:"+operation, req.Batch.ID, operation
	} else if key := strings.TrimSpace(req.IdempotencyKey); key != "" {
		submission.Key, submission.Business.OperationID = "workbench:req:"+key, key
	}
	task, _, err := s.SubmitResolved(submission)
	return task, err
}

func (s *GenerationRuntime) WorkbenchTasks(userID, kind string, activeOnly bool, limit int) ([]taskmod.Summary, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if kind != workbench.KindImage && kind != workbench.KindVideo {
		return nil, kernel.BadAuthRequest("工作台类型无效")
	}
	return s.workbench.WorkbenchTasks(userID, kind, activeOnly, limit)
}

func workbenchTaskRequest(s *GenerationRuntime, userID, projectID string, req workbench.TaskInput, resolved *workbench.TaskResolution, traceID, requestID string) (TaskRequest, error) {
	platformReq, err := workbenchPlatformRequest(projectID, req, resolved)
	if err != nil {
		return TaskRequest{}, err
	}
	platformReq.TraceID = traceID
	taskReq, err := s.PlatformTaskRequestRaw(userID, marshalRaw(platformReq))
	if err != nil {
		return TaskRequest{}, err
	}
	var input map[string]any
	if err := json.Unmarshal(taskReq.Input, &input); err != nil {
		return TaskRequest{}, err
	}
	workbench.ApplyMetadataAndSlots(input, projectID, req, resolved)
	taskReq.Input = marshalRaw(input)
	taskReq.ProjectID = projectID
	taskReq.RequestID = requestID
	taskReq.RouteKind = "logical_model"
	if platformReq.Model.LogicalModelID == "" {
		taskReq.RouteKind = "system_channel"
	}
	taskReq.WorkbenchKind = req.Kind
	if strings.TrimSpace(taskReq.Model) == "" {
		taskReq.Model = strings.TrimSpace(resolved.Model)
	}
	return taskReq, nil
}

func workbenchPlatformRequest(projectID string, req workbench.TaskInput, resolved *workbench.TaskResolution) (cp.GenerationRequest, error) {
	if resolved == nil {
		return cp.GenerationRequest{}, kernel.BadAuthRequest("工作台任务解析失败")
	}
	params, err := workbench.PlatformParameters(req.Kind, resolved.Parameters)
	if err != nil {
		return cp.GenerationRequest{}, err
	}
	refs := make([]cp.ReferenceResource, 0, len(req.References))
	for _, ref := range req.References {
		refs = append(refs, cp.ReferenceResource{
			ResourceID: strings.TrimSpace(ref.ResourceID),
			Kind:       strings.TrimSpace(ref.Kind), Role: strings.TrimSpace(ref.Role),
		})
	}
	selection := cp.ModelSelection{LogicalModelID: strings.TrimSpace(resolved.LogicalModelID)}
	if selection.LogicalModelID == "" {
		channelID := strings.TrimSpace(resolved.ChannelID)
		modelName := strings.TrimSpace(resolved.Model)
		if channelID == "" || modelName == "" {
			return cp.GenerationRequest{}, kernel.BadAuthRequest("所选系统模型不可用")
		}
		selection = cp.ModelSelection{ChannelID: channelID, ModelKey: modelName}
	}
	return cp.GenerationRequest{
		ContractVersion: cp.ContractVersion, Capability: cp.Capability(req.Kind),
		Operation: resolved.Operation, Model: selection, Prompt: resolved.Prompt,
		Parameters: params, References: refs,
		Business: cp.BusinessRef{
			Application: "ecommerce", ProjectID: projectID,
			ObjectType: "workbench_" + req.Kind, ObjectID: req.ToolID,
		},
	}, nil
}
