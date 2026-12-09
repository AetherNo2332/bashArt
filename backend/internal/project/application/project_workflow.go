package application

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
)

type ProjectWorkflowDetail struct {
	Instance model.WorkflowInstance       `json:"instance"`
	Steps    []model.WorkflowStepInstance `json:"steps"`
}

type UpdateWorkflowStepRequest struct {
	Status     string `json:"status"`
	OutputJSON string `json:"outputJson"`
	Error      string `json:"error"`
}

type RegisterTaskOutputRequest struct {
	TaskID         string `json:"taskId"`
	CanvasID       string `json:"canvasId"`
	UnitID         string `json:"unitId"`
	ShotID         string `json:"shotId"`
	ShotRevisionID string `json:"shotRevisionId"`
	ArtifactType   string `json:"artifactType"`
	AssetVersionID string `json:"assetVersionId"`
	ResourceID     string `json:"resourceId"`
	MediaType      string `json:"mediaType"`
	Role           string `json:"role"`
	MetadataJSON   string `json:"metadataJson"`
	OutputJSON     string `json:"outputJson"`
}

func (s *Runtime) EnsureBuiltinProjectWorkflowTemplate() error {
	if _, err := s.store.WorkflowTemplateVersion(projectmod.BuiltinShortDramaWorkflowKey, projectmod.BuiltinShortDramaWorkflowVersion); err == nil {
		return nil
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	definition, err := json.Marshal(map[string]any{"scope": []string{"project", "unit"}, "steps": projectmod.BuiltinShortDramaSteps})
	if err != nil {
		return err
	}
	template := model.WorkflowTemplateVersion{ID: kernel.NewID(), TemplateKey: projectmod.BuiltinShortDramaWorkflowKey, Name: "短剧分镜工作流", Version: projectmod.BuiltinShortDramaWorkflowVersion, DefinitionJSON: string(definition), CreatedAt: time.Now()}
	return s.store.CreateWorkflowTemplateVersion(&template)
}

func (s *Runtime) createProjectWorkflow(projectID string, unitID string, scope string) (ProjectWorkflowDetail, error) {
	template, err := s.store.WorkflowTemplateVersion(projectmod.BuiltinShortDramaWorkflowKey, projectmod.BuiltinShortDramaWorkflowVersion)
	if err != nil {
		return ProjectWorkflowDetail{}, err
	}
	if existing, existingErr := s.store.WorkflowInstanceForScope(projectID, unitID, template.ID); existingErr == nil {
		steps, stepsErr := s.store.WorkflowSteps(existing.ID)
		return ProjectWorkflowDetail{Instance: *existing, Steps: steps}, stepsErr
	} else if !errors.Is(existingErr, ErrNotFound) {
		return ProjectWorkflowDetail{}, existingErr
	}
	now := time.Now()
	instance := model.WorkflowInstance{ID: kernel.NewID(), ProjectID: projectID, UnitID: unitID, TemplateVersionID: template.ID, Scope: scope, Status: model.WorkflowStatusActive, Revision: 1, CreatedAt: now, UpdatedAt: now}
	steps := make([]model.WorkflowStepInstance, 0, len(projectmod.BuiltinShortDramaSteps))
	for index, definition := range projectmod.BuiltinShortDramaSteps {
		status := model.WorkflowStepStatusPending
		if index == 0 {
			status = model.WorkflowStepStatusReady
		}
		steps = append(steps, model.WorkflowStepInstance{ID: kernel.NewID(), WorkflowInstanceID: instance.ID, StepKey: definition.Key, Name: definition.Name, Position: index, Status: status, InputJSON: "{}", OutputJSON: "{}", CreatedAt: now, UpdatedAt: now})
	}
	if err := s.store.CreateWorkflowInstance(&instance, steps); err != nil {
		return ProjectWorkflowDetail{}, err
	}
	if err := s.store.BumpProjectRevision(projectID); err != nil {
		return ProjectWorkflowDetail{}, err
	}
	return ProjectWorkflowDetail{Instance: instance, Steps: steps}, nil
}

func (s *Runtime) ProjectWorkflows(projectID string) ([]ProjectWorkflowDetail, error) {
	instances, err := s.store.ProjectWorkflowInstances(projectID)
	if err != nil {
		return nil, err
	}
	result := make([]ProjectWorkflowDetail, 0, len(instances))
	for _, instance := range instances {
		steps, stepsErr := s.store.WorkflowSteps(instance.ID)
		if stepsErr != nil {
			return nil, stepsErr
		}
		result = append(result, ProjectWorkflowDetail{Instance: instance, Steps: steps})
	}
	return result, nil
}

func (s *Runtime) CreateUnitWorkflow(userID string, projectID string, unitID string) (ProjectWorkflowDetail, error) {
	if _, err := s.activeProjectForUser(userID, projectID); err != nil {
		return ProjectWorkflowDetail{}, err
	}
	if _, err := s.store.ProjectUnit(projectID, unitID); err != nil {
		return ProjectWorkflowDetail{}, err
	}
	return s.createProjectWorkflow(projectID, unitID, "unit")
}

func (s *Runtime) UpdateWorkflowStep(userID string, projectID string, stepID string, req UpdateWorkflowStepRequest) (model.WorkflowStepInstance, error) {
	if _, err := s.activeProjectForUser(userID, projectID); err != nil {
		return model.WorkflowStepInstance{}, err
	}
	step, err := s.store.WorkflowStepForProject(projectID, stepID)
	if err != nil {
		return model.WorkflowStepInstance{}, err
	}
	status := model.WorkflowStepStatus(strings.TrimSpace(req.Status))
	if !projectmod.ValidWorkflowStepStatus(status) {
		return model.WorkflowStepInstance{}, kernel.BadAuthRequest("不支持的工作流步骤状态")
	}
	if !projectmod.CanTransitionWorkflowStep(step.Status, status) {
		return model.WorkflowStepInstance{}, kernel.BadAuthRequest("当前工作流步骤不能直接切换到目标状态")
	}
	now := time.Now()
	step.Status = status
	step.OutputJSON = req.OutputJSON
	if strings.TrimSpace(step.OutputJSON) == "" {
		step.OutputJSON = "{}"
	}
	step.Error = strings.TrimSpace(req.Error)
	if status == model.WorkflowStepStatusRunning && step.StartedAt == nil {
		step.StartedAt = &now
	}
	if status == model.WorkflowStepStatusCompleted || status == model.WorkflowStepStatusSkipped {
		step.CompletedAt = &now
	} else {
		step.CompletedAt = nil
	}
	step.UpdatedAt = now
	instance, err := s.store.WorkflowInstance(step.WorkflowInstanceID)
	if err != nil {
		return model.WorkflowStepInstance{}, err
	}
	if status == model.WorkflowStepStatusCompleted {
		if err := s.validateWorkflowStepCompletion(projectID, instance, step); err != nil {
			return model.WorkflowStepInstance{}, err
		}
	}
	instance.Status = model.WorkflowStatusActive
	instance.Revision++
	instance.UpdatedAt = now
	var next *model.WorkflowStepInstance
	if status == model.WorkflowStepStatusCompleted || status == model.WorkflowStepStatusSkipped {
		next, err = s.store.NextWorkflowStep(step.WorkflowInstanceID, step.Position)
		if errors.Is(err, ErrNotFound) {
			next = nil
			instance.Status = model.WorkflowStatusCompleted
		} else if err != nil {
			return model.WorkflowStepInstance{}, err
		} else if next.Status == model.WorkflowStepStatusPending {
			next.Status = model.WorkflowStepStatusReady
			next.UpdatedAt = now
		}
	} else if status == model.WorkflowStepStatusFailed {
		instance.Status = model.WorkflowStatusFailed
	}
	if err := s.store.UpdateWorkflowProgress(step, next, instance, projectID); err != nil {
		return model.WorkflowStepInstance{}, err
	}
	return *step, nil
}

func (s *Runtime) RegisterTaskOutput(userID string, projectID string, stepID string, req RegisterTaskOutputRequest) (model.WorkflowStepInstance, error) {
	if _, err := s.activeProjectForUser(userID, projectID); err != nil {
		return model.WorkflowStepInstance{}, err
	}
	task, err := s.store.TaskForUser(userID, strings.TrimSpace(req.TaskID))
	if err != nil {
		return model.WorkflowStepInstance{}, err
	}
	canvasID, err := s.taskOutputCanvas(userID, projectID, task, req.CanvasID)
	if err != nil {
		return model.WorkflowStepInstance{}, err
	}
	step, err := s.store.WorkflowStepForProject(projectID, stepID)
	if err != nil {
		return model.WorkflowStepInstance{}, err
	}
	if step.Status == model.WorkflowStepStatusFailed {
		return model.WorkflowStepInstance{}, kernel.BadAuthRequest("失败步骤不能登记成功产物")
	}
	shot, unitID, shotID, shotRevisionID, err := s.taskOutputReferences(userID, projectID, req)
	if err != nil {
		return model.WorkflowStepInstance{}, err
	}
	metadata := strings.TrimSpace(req.MetadataJSON)
	if metadata == "" {
		metadata = "{}"
	}
	if !json.Valid([]byte(metadata)) {
		return model.WorkflowStepInstance{}, kernel.BadAuthRequest("产物元数据必须是有效 JSON")
	}
	now := time.Now()
	instance, next, err := s.prepareTaskOutputProgress(step, task, req.OutputJSON, now)
	if err != nil {
		return model.WorkflowStepInstance{}, err
	}
	representation, err := taskOutputRepresentation(task.ID, req, metadata, now)
	if err != nil {
		return model.WorkflowStepInstance{}, err
	}
	link := &model.WorkflowStepTask{ID: kernel.NewID(), WorkflowStepID: step.ID, TaskID: task.ID, CreatedAt: now}
	artifactType := strings.TrimSpace(req.ArtifactType)
	if artifactType == "" && shotID != "" && strings.TrimSpace(req.ResourceID) != "" {
		artifactType = projectmod.WorkflowArtifactType(step.StepKey)
	}
	productionLink := &model.ProductionTaskLink{ID: kernel.NewID(), TaskID: task.ID, ProjectID: projectID, CanvasID: canvasID, UnitID: unitID, ShotID: shotID, WorkflowStepID: step.ID, ArtifactType: artifactType, CreatedAt: now, UpdatedAt: now}
	var artifact *model.ShotArtifact
	if shot != nil && strings.TrimSpace(req.ResourceID) != "" && artifactType != "" {
		artifact = &model.ShotArtifact{ID: kernel.NewID(), ProjectID: projectID, UnitID: shot.UnitID, ShotID: shot.ID, RevisionID: shotRevisionID, TaskID: task.ID, Type: artifactType, ResourceID: strings.TrimSpace(req.ResourceID), Status: "ready", Selected: true, MetadataJSON: metadata, CreatedAt: now, UpdatedAt: now}
	}
	// 单镜产物成功只代表该镜头完成，不能提前放行整个章节阶段。
	if shot != nil {
		step.Status = model.WorkflowStepStatusRunning
		step.CompletedAt = nil
		instance.Status = model.WorkflowStatusActive
		next = nil
	}
	if err := s.store.RegisterWorkflowTaskOutput(step, next, instance, projectID, link, representation, productionLink, artifact); err != nil {
		return model.WorkflowStepInstance{}, err
	}
	return *step, nil
}

func (s *Runtime) taskOutputCanvas(userID, projectID string, task *model.Task, requestedCanvasID string) (string, error) {
	canvasID := strings.TrimSpace(requestedCanvasID)
	if task.ProjectID != projectID {
		canvas, canvasErr := s.store.CanvasProjectForUser(userID, task.ProjectID)
		if canvasErr != nil || canvas.ProjectID != projectID {
			return "", kernel.WrapAppError(400, "任务不属于当前项目", canvasErr)
		}
		if canvasID != "" && canvasID != canvas.ID {
			return "", kernel.BadAuthRequest("任务画布与产物画布不一致")
		}
		canvasID = canvas.ID
	}
	if canvasID != "" {
		canvas, canvasErr := s.store.CanvasProjectForUser(userID, canvasID)
		if canvasErr != nil || canvas.ProjectID != projectID {
			return "", kernel.WrapAppError(400, "画布不属于当前项目", canvasErr)
		}
	}
	if task.Status != model.TaskStatusSucceeded {
		return "", kernel.BadAuthRequest("只有成功任务才能登记产物")
	}
	return canvasID, nil
}

func (s *Runtime) taskOutputReferences(userID, projectID string, req RegisterTaskOutputRequest) (*model.Shot, string, string, string, error) {
	var err error
	unitID := strings.TrimSpace(req.UnitID)
	shotID := strings.TrimSpace(req.ShotID)
	var shot *model.Shot
	if shotID != "" {
		shot, err = s.store.ShotForProject(projectID, shotID)
		if err != nil {
			return nil, "", "", "", err
		}
		if unitID == "" {
			unitID = shot.UnitID
		} else if unitID != shot.UnitID {
			return nil, "", "", "", kernel.BadAuthRequest("镜头不属于指定章节")
		}
	} else if unitID != "" {
		if _, err := s.store.ProjectUnit(projectID, unitID); err != nil {
			return nil, "", "", "", err
		}
	}
	shotRevisionID := strings.TrimSpace(req.ShotRevisionID)
	if shot != nil {
		if shotRevisionID == "" {
			shotRevisionID = shot.CurrentRevisionID
		} else if _, revisionErr := s.store.ShotRevisionForShot(shot.ID, shotRevisionID); revisionErr != nil {
			return nil, "", "", "", revisionErr
		}
	} else if shotRevisionID != "" {
		return nil, "", "", "", kernel.BadAuthRequest("镜头版本缺少所属镜头")
	}
	if versionID := strings.TrimSpace(req.AssetVersionID); versionID != "" {
		if _, err := s.store.AssetVersionForProject(projectID, versionID); err != nil {
			return nil, "", "", "", err
		}
	}
	if resourceID := strings.TrimSpace(req.ResourceID); resourceID != "" {
		if _, err := s.store.ResourceForUser(userID, resourceID); err != nil {
			return nil, "", "", "", err
		}
	}
	return shot, unitID, shotID, shotRevisionID, nil
}

func (s *Runtime) prepareTaskOutputProgress(step *model.WorkflowStepInstance, task *model.Task, outputJSON string, now time.Time) (*model.WorkflowInstance, *model.WorkflowStepInstance, error) {
	step.Status = model.WorkflowStepStatusCompleted
	step.OutputJSON = strings.TrimSpace(outputJSON)
	if step.OutputJSON == "" {
		step.OutputJSON = task.ResultJSON
	}
	if strings.TrimSpace(step.OutputJSON) == "" {
		step.OutputJSON = "{}"
	}
	step.Error = ""
	step.CompletedAt = &now
	step.UpdatedAt = now
	instance, err := s.store.WorkflowInstance(step.WorkflowInstanceID)
	if err != nil {
		return nil, nil, err
	}
	instance.Revision++
	instance.Status = model.WorkflowStatusActive
	instance.UpdatedAt = now
	next, nextErr := s.store.NextWorkflowStep(step.WorkflowInstanceID, step.Position)
	if errors.Is(nextErr, ErrNotFound) {
		instance.Status = model.WorkflowStatusCompleted
		next = nil
	} else if nextErr != nil {
		return nil, nil, nextErr
	} else if next.Status == model.WorkflowStepStatusPending {
		next.Status = model.WorkflowStepStatusReady
		next.UpdatedAt = now
	}
	return instance, next, nil
}

func taskOutputRepresentation(taskID string, req RegisterTaskOutputRequest, metadata string, now time.Time) (*model.AssetRepresentation, error) {
	var representation *model.AssetRepresentation
	if strings.TrimSpace(req.AssetVersionID) != "" {
		role := strings.TrimSpace(req.Role)
		if role == "" {
			role = "output"
		}
		if !projectmod.ValidShotAssetRole(role) {
			return nil, kernel.BadAuthRequest("不支持的产物用途")
		}
		representation = &model.AssetRepresentation{ID: kernel.NewID(), TaskID: taskID, AssetVersionID: strings.TrimSpace(req.AssetVersionID), ResourceID: strings.TrimSpace(req.ResourceID), MediaType: strings.TrimSpace(req.MediaType), Role: role, MetadataJSON: metadata, CreatedAt: now}
	}
	return representation, nil
}
