package app

import (
	"fmt"
	"strings"

	"yingce/backend/internal/assets"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/model"
	"yingce/backend/internal/workbench"
)

const (
	WorkbenchKindImage = workbench.KindImage
	WorkbenchKindVideo = workbench.KindVideo
)

type (
	WorkbenchToolInput   = workbench.ToolInput
	WorkbenchPresetInput = workbench.PresetInput
	WorkbenchToolView    = workbench.ToolView
	WorkbenchPresetView  = workbench.PresetView
	WorkbenchTaskInput   = workbench.TaskInput
)

type workbenchAdminGate struct{ svc *Service }

func (g workbenchAdminGate) RequireAdmin(user *model.User) error {
	if g.svc == nil {
		return Unauthorized("请先登录")
	}
	return g.svc.RequireAdmin(user)
}
func (g workbenchAdminGate) AppendAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	if g.svc == nil {
		return Unauthorized("请先登录")
	}
	return g.svc.appendAdminAudit(actor, action, targetType, targetID, summary, metadata)
}

func (g workbenchAdminGate) WorkbenchResourceAccess(resourceID string) (string, error) {
	if g.svc == nil {
		return "", Unauthorized("请先登录")
	}
	resource, err := g.svc.repo.Resource(strings.TrimSpace(resourceID))
	if err != nil {
		return "", NotFound("工具展示资源不存在")
	}
	if resource.Kind != "image" && resource.Kind != "video" && resource.Kind != "audio" || resource.Status != model.ResourceStatusReady {
		return "", BadAuthRequest("工具展示资源不可用")
	}
	access, err := g.svc.resolveResourceAccess(resource, ResourceAccessOptions{Purpose: assets.PurposeDisplay})
	if err != nil {
		return "", err
	}
	return access.URL, nil
}

func (s *Service) workbenchDomain() *workbench.Service {
	if s == nil {
		return workbench.New(nil, nil, nil)
	}
	if s.workbench != nil {
		return s.workbench
	}
	return workbench.New(s.repo, workbenchAdminGate{svc: s}, workbenchAdminGate{svc: s})
}

func (s *Service) EnsureBuiltinWorkbenchCatalog() error {
	return s.workbenchDomain().EnsureBuiltinCatalog()
}

func (s *Service) PublicWorkbenchTools(kind string) ([]WorkbenchToolView, error) {
	if kind == workbench.KindImage {
		if err := s.RequireFeature(FeatureImageWorkbench); err != nil {
			return nil, err
		}
	} else if kind == workbench.KindVideo {
		if err := s.RequireFeature(FeatureVideoWorkbench); err != nil {
			return nil, err
		}
	} else {
		return nil, BadAuthRequest("工作台类型无效")
	}
	return s.workbenchDomain().PublicTools(kind)
}

func (s *Service) AdminWorkbenchTools(actor *model.User, kind string) ([]WorkbenchToolView, error) {
	return s.workbenchDomain().AdminTools(actor, kind)
}
func (s *Service) CreateWorkbenchTool(actor *model.User, req WorkbenchToolInput) (*WorkbenchToolView, error) {
	return s.workbenchDomain().CreateTool(actor, req)
}
func (s *Service) UpdateWorkbenchTool(actor *model.User, id string, req WorkbenchToolInput) (*WorkbenchToolView, error) {
	return s.workbenchDomain().UpdateTool(actor, id, req)
}
func (s *Service) SetWorkbenchToolEnabled(actor *model.User, id string, enabled bool) error {
	return s.workbenchDomain().SetToolEnabled(actor, id, enabled)
}
func (s *Service) CreateWorkbenchPreset(actor *model.User, req WorkbenchPresetInput) (*WorkbenchPresetView, error) {
	return s.workbenchDomain().CreatePreset(actor, req)
}
func (s *Service) UpdateWorkbenchPreset(actor *model.User, id string, req WorkbenchPresetInput) (*WorkbenchPresetView, error) {
	return s.workbenchDomain().UpdatePreset(actor, id, req)
}
func (s *Service) SetWorkbenchPresetEnabled(actor *model.User, id string, enabled bool) error {
	return s.workbenchDomain().SetPresetEnabled(actor, id, enabled)
}

func (s *Service) CreateWorkbenchTask(userID string, req WorkbenchTaskInput, traceID, requestID string) (*model.Task, error) {
	projectID := strings.TrimSpace(req.EcommerceProjectID)
	if projectID != "" {
		if err := s.requireOwnedEcommerceProject(userID, projectID); err != nil {
			return nil, err
		}
	}
	if err := s.requireTaskGenerationFeatures(userID, projectID, "canvas_"+req.Kind, "", req.Kind, nil); err != nil {
		return nil, err
	}
	if req.Kind != WorkbenchKindImage && req.Kind != WorkbenchKindVideo {
		return nil, BadAuthRequest("工作台类型无效")
	}
	resolved, err := s.workbenchDomain().ResolveTask(userID, req)
	if err != nil {
		return nil, err
	}
	taskReq, err := workbenchTaskRequest(s, userID, projectID, req, resolved, traceID, requestID)
	if err != nil {
		return nil, err
	}
	submission := adapterSubmission{UserID: userID, TaskReq: taskReq, Business: cp.BusinessRef{Application: "ecommerce", ProjectID: projectID, ObjectType: "workbench_" + req.Kind, ObjectID: req.ToolID}}
	// 批次项按“批次 + 序号”幂等：整批重提时已接受的项回放原任务，不重新建任务或冻结费用；
	// 非批次单次提交在调用方提供 idempotencyKey 时同样支持重试回放。
	if req.Batch != nil && workbench.ValidTaskBatch(req.Batch.ID, req.Batch.Index, req.Batch.Count) {
		operation := fmt.Sprintf("%s:%d", req.Batch.ID, req.Batch.Index)
		submission.Key, submission.Business.ProjectID, submission.Business.OperationID = "workbench:"+operation, req.Batch.ID, operation
	} else if key := strings.TrimSpace(req.IdempotencyKey); key != "" {
		submission.Key, submission.Business.OperationID = "workbench:req:"+key, key
	}
	task, _, err := (&creationPlatform{s: s}).submitResolved(submission)
	return task, err
}

func (s *Service) WorkbenchTasks(userID, kind string, activeOnly bool, limit int) ([]TaskSummary, error) {
	if kind != WorkbenchKindImage && kind != WorkbenchKindVideo {
		return nil, BadAuthRequest("工作台类型无效")
	}
	return s.TasksWithOptions(userID, TaskListOptions{Limit: limit, ActiveOnly: activeOnly, WorkbenchKind: kind})
}

func workbenchPlatformParameters(kind string, parameters map[string]any) (map[string]any, error) {
	if kind != WorkbenchKindImage && kind != WorkbenchKindVideo {
		return nil, BadAuthRequest("工作台类型无效")
	}
	out := map[string]any{}
	if kind == WorkbenchKindImage {
		for _, key := range []string{"size", "quality", "imageResolution", "count"} {
			if value, exists := parameters[key]; exists {
				out[key] = value
			}
		}
		return out, nil
	}
	aliases := map[string]string{
		"seconds": "videoSeconds", "ratio": "size", "resolution": "vquality",
		"generateAudio": "videoGenerateAudio", "watermark": "videoWatermark",
	}
	for inputKey, targetKey := range aliases {
		if value, exists := parameters[inputKey]; exists {
			out[targetKey] = value
		}
	}
	return out, nil
}

func workbenchPlatformRequest(projectID string, req WorkbenchTaskInput, resolved *workbench.TaskResolution) (cp.GenerationRequest, string, error) {
	if resolved == nil {
		return cp.GenerationRequest{}, "", BadAuthRequest("工作台任务解析失败")
	}
	params, err := workbenchPlatformParameters(req.Kind, resolved.Parameters)
	if err != nil {
		return cp.GenerationRequest{}, "", err
	}
	refs := make([]cp.ReferenceResource, 0, len(req.References))
	for _, ref := range req.References {
		refs = append(refs, cp.ReferenceResource{
			ResourceID: strings.TrimSpace(ref.ResourceID),
			Kind:       strings.TrimSpace(ref.Kind),
			Role:       strings.TrimSpace(ref.Role),
		})
	}
	var selection cp.ModelSelection
	routeKind := TaskRouteLogicalModel
	if strings.TrimSpace(resolved.LogicalModelID) != "" {
		selection = cp.ModelSelection{LogicalModelID: strings.TrimSpace(resolved.LogicalModelID)}
	} else {
		channelID := strings.TrimSpace(resolved.ChannelID)
		modelName := strings.TrimSpace(resolved.Model)
		if channelID == "" || modelName == "" {
			return cp.GenerationRequest{}, "", BadAuthRequest("所选系统模型不可用")
		}
		selection = cp.ModelSelection{ChannelID: channelID, ModelKey: modelName}
		routeKind = TaskRouteSystemChannel
	}
	return cp.GenerationRequest{
		ContractVersion: cp.ContractVersion,
		Capability:      cp.Capability(req.Kind),
		Operation:       resolved.Operation,
		Model:           selection,
		Prompt:          resolved.Prompt,
		Parameters:      params,
		References:      refs,
		Business: cp.BusinessRef{
			Application: "ecommerce",
			ProjectID:   projectID,
			ObjectType:  "workbench_" + req.Kind,
			ObjectID:    req.ToolID,
		},
	}, routeKind, nil
}

func workbenchTaskRequest(s *Service, userID, projectID string, req WorkbenchTaskInput, resolved *workbench.TaskResolution, traceID, requestID string) (CreateTaskRequest, error) {
	platformReq, routeKind, err := workbenchPlatformRequest(projectID, req, resolved)
	if err != nil {
		return CreateTaskRequest{}, err
	}
	platformReq.TraceID = traceID
	taskReq, err := (&creationPlatform{s: s}).platformTaskRequest(userID, platformReq)
	if err != nil {
		return CreateTaskRequest{}, err
	}
	applyWorkbenchMetadataAndSlots(taskReq.Input, projectID, req, resolved)
	taskReq.ProjectID = projectID
	taskReq.RequestID = requestID
	taskReq.RouteKind = routeKind
	taskReq.workbenchKind = req.Kind
	if strings.TrimSpace(taskReq.Model) == "" {
		taskReq.Model = strings.TrimSpace(resolved.Model)
	}
	return taskReq, nil
}

func applyWorkbenchMetadataAndSlots(input map[string]any, projectID string, req WorkbenchTaskInput, resolved *workbench.TaskResolution) {
	if input == nil {
		return
	}
	metadata, _ := input["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
		input["metadata"] = metadata
	}
	if resolved != nil && resolved.Input != nil {
		if resolvedMeta, ok := resolved.Input["metadata"].(map[string]any); ok {
			for k, v := range resolvedMeta {
				metadata[k] = v
			}
		}
	}
	if projectID != "" {
		metadata["ecommerceProjectId"] = projectID
	}
	slotByResource := map[string]string{}
	for _, ref := range req.References {
		if key := strings.TrimSpace(ref.SlotKey); key != "" {
			slotByResource[strings.TrimSpace(ref.ResourceID)] = key
		}
	}
	if len(slotByResource) == 0 {
		return
	}
	for _, field := range []string{"referenceImages", "referenceVideos", "referenceAudios"} {
		list, _ := input[field].([]any)
		for _, raw := range list {
			entry, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if slot := slotByResource[stringValue(entry["resourceId"])]; slot != "" {
				entry["slotKey"] = slot
			}
		}
	}
}
