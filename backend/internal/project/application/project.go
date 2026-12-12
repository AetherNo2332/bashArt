package application

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
	"yingce/backend/internal/prompts"
	taskmod "yingce/backend/internal/task"
)

type CreateProjectRequest struct {
	Name              string `json:"name"`
	Type              string `json:"type"`
	AspectRatio       string `json:"aspectRatio"`
	SourceType        string `json:"sourceType"`
	Description       string `json:"description"`
	StylePresetID     string `json:"stylePresetId"`
	StyleProfileJSON  string `json:"styleProfileJson"`
	DefaultImageModel string `json:"defaultImageModel"`
	DefaultVideoModel string `json:"defaultVideoModel"`
}

type UpdateProjectRequest struct {
	Name              string  `json:"name"`
	Type              string  `json:"type"`
	AspectRatio       string  `json:"aspectRatio"`
	SourceType        string  `json:"sourceType"`
	Description       *string `json:"description"`
	CoverResourceID   *string `json:"coverResourceId"`
	StylePresetID     *string `json:"stylePresetId"`
	StyleProfileJSON  *string `json:"styleProfileJson"`
	DefaultImageModel *string `json:"defaultImageModel"`
	DefaultVideoModel *string `json:"defaultVideoModel"`
	Status            string  `json:"status"`
}

type CreateProjectUnitRequest struct {
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	SourceText string `json:"sourceText"`
	Position   int    `json:"position"`
}

type UpdateProjectUnitRequest struct {
	Title      string `json:"title"`
	SourceText string `json:"sourceText"`
	Status     string `json:"status"`
}

type ImportProjectUnitsRequest struct {
	Units []CreateProjectUnitRequest `json:"units"`
}

type ReorderProjectUnitsRequest struct {
	UnitIDs []string `json:"unitIds"`
}

type LinkCanvasUnitRequest struct {
	CanvasID string `json:"canvasId"`
	UnitID   string `json:"unitId"`
	Role     string `json:"role"`
}

type ProjectSummary struct {
	Project            model.Project `json:"project"`
	CanvasCount        int           `json:"canvasCount"`
	AssetCount         int64         `json:"assetCount"`
	UnitCount          int           `json:"unitCount"`
	CompletedUnitCount int           `json:"completedUnitCount"`
}

type ProjectListPage struct {
	Projects []ProjectSummary `json:"projects"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
	Total    int64            `json:"total"`
	HasMore  bool             `json:"hasMore"`
}

type ProjectDetail struct {
	Project         model.Project                 `json:"project"`
	Units           []model.ProjectUnit           `json:"units"`
	Canvases        []model.CanvasProject         `json:"canvases"`
	CanvasUnitLinks []model.CanvasUnitLink        `json:"canvasUnitLinks"`
	Assets          []ProjectAssetSummary         `json:"assets"`
	AssetFolders    []model.ProjectAssetFolder    `json:"assetFolders"`
	Workflows       []ProjectWorkflowDetail       `json:"workflows"`
	Shots           []model.Shot                  `json:"shots"`
	ShotRevisions   []model.ShotRevision          `json:"shotRevisions"`
	ShotArtifacts   []model.ShotArtifact          `json:"shotArtifacts"`
	ShotReferences  []model.ShotAssetReference    `json:"shotReferences"`
	AssetCandidates []model.ProjectAssetCandidate `json:"assetCandidates"`
	Tasks           []taskmod.Summary             `json:"tasks"`
}

func (s *Runtime) ListProjects(userID string) ([]ProjectSummary, error) {
	projects, err := s.store.Projects(userID)
	if err != nil {
		return nil, err
	}
	return s.summarizeProjects(userID, projects)
}

func (s *Runtime) ListProjectsPage(userID string, page int, pageSize int) (ProjectListPage, error) {
	projects, total, err := s.store.ProjectsPage(userID, page, pageSize)
	if err != nil {
		return ProjectListPage{}, err
	}
	result, err := s.summarizeProjects(userID, projects)
	if err != nil {
		return ProjectListPage{}, err
	}
	return ProjectListPage{Projects: result, Page: page, PageSize: pageSize, Total: total, HasMore: int64(page*pageSize) < total}, nil
}

func (s *Runtime) summarizeProjects(userID string, projects []model.Project) ([]ProjectSummary, error) {
	result := make([]ProjectSummary, 0, len(projects))
	for _, project := range projects {
		units, unitsErr := s.store.ProjectUnitSummaries(project.ID)
		if unitsErr != nil {
			return nil, unitsErr
		}
		canvases, canvasesErr := s.store.ProjectCanvasSummaries(userID, project.ID)
		if canvasesErr != nil {
			return nil, canvasesErr
		}
		assetCount, assetCountErr := s.store.ProjectAssetCount(project.ID)
		if assetCountErr != nil {
			return nil, assetCountErr
		}
		completed := 0
		for _, unit := range units {
			if unit.Status == model.ProjectUnitStatusCompleted {
				completed++
			}
		}
		result = append(result, ProjectSummary{Project: project, CanvasCount: len(canvases), AssetCount: assetCount, UnitCount: len(units), CompletedUnitCount: completed})
	}
	return result, nil
}

func (s *Runtime) ProjectDetail(userID string, id string) (ProjectDetail, error) {
	project, err := s.store.ProjectForUser(userID, id)
	if err != nil {
		return ProjectDetail{}, err
	}
	// 项目读取允许降级修复：旧任务可能已成功持久化图片，但浏览器刷新中断了角色版本绑定。
	if s.reconcileCharacterTurnaroundTasks(userID, project.ID) {
		project, err = s.store.ProjectForUser(userID, id)
		if err != nil {
			return ProjectDetail{}, err
		}
	}
	if tasks, tasksErr := s.store.SuccessfulWorkflowTasksForProject(userID, project.ID); tasksErr == nil {
		for _, task := range tasks {
			if err := s.RegisterTaskOutputFromTask(task); err != nil {
				_ = s.host.Log(userID, task.ID, "error", "项目读取时工作流产物补偿失败", err.Error())
			}
		}
	}
	// 项目工作台只返回章节摘要，长篇小说正文由单章接口按需读取。
	units, err := s.store.ProjectUnitSummaries(project.ID)
	if err != nil {
		return ProjectDetail{}, err
	}
	canvases, err := s.store.ProjectCanvasSummaries(userID, project.ID)
	if err != nil {
		return ProjectDetail{}, err
	}
	canvasUnitLinks, err := s.store.ProjectCanvasUnitLinks(project.ID)
	if err != nil {
		return ProjectDetail{}, err
	}
	assets, err := s.ProjectAssets(userID, project.ID)
	if err != nil {
		return ProjectDetail{}, err
	}
	assetFolders, err := s.ProjectAssetFolders(userID, project.ID)
	if err != nil {
		return ProjectDetail{}, err
	}
	workflows, err := s.ProjectWorkflows(project.ID)
	if err != nil {
		return ProjectDetail{}, err
	}
	shots, err := s.store.ProjectShots(project.ID)
	if err != nil {
		return ProjectDetail{}, err
	}
	shotRevisions, err := s.store.ProjectShotRevisions(project.ID)
	if err != nil {
		return ProjectDetail{}, err
	}
	shotArtifacts, err := s.store.ProjectShotArtifacts(project.ID)
	if err != nil {
		return ProjectDetail{}, err
	}
	shotReferences, err := s.store.ProjectShotAssetReferences(project.ID)
	if err != nil {
		return ProjectDetail{}, err
	}
	candidates, err := s.store.ProjectAssetCandidates(project.ID)
	if err != nil {
		return ProjectDetail{}, err
	}
	tasks, err := s.host.TasksWithOptions(userID, TaskQuery{Limit: 100, ProjectID: project.ID})
	if err != nil {
		return ProjectDetail{}, err
	}
	return ProjectDetail{Project: *project, Units: units, Canvases: canvases, CanvasUnitLinks: canvasUnitLinks, Assets: assets, AssetFolders: assetFolders, Workflows: workflows, Shots: shots, ShotRevisions: shotRevisions, ShotArtifacts: shotArtifacts, ShotReferences: shotReferences, AssetCandidates: candidates, Tasks: tasks}, nil
}

func (s *Runtime) CreateProject(userID string, req CreateProjectRequest) (model.Project, error) {
	if err := s.EnsureBuiltinProjectWorkflowTemplate(); err != nil {
		return model.Project{}, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return model.Project{}, kernel.BadAuthRequest("项目名称不能为空")
	}
	projectType := strings.TrimSpace(req.Type)
	if projectType == "" {
		projectType = "short-drama"
	}
	aspectRatio := strings.TrimSpace(req.AspectRatio)
	if aspectRatio == "" {
		aspectRatio = "9:16"
	}
	sourceType := strings.TrimSpace(req.SourceType)
	if sourceType == "" {
		sourceType = "blank"
	}
	styleProfileJSON, err := prompts.ValidateStyleProfileJSON(req.StyleProfileJSON)
	if err != nil {
		return model.Project{}, kernel.BadAuthRequest(err.Error())
	}
	stylePresetID := strings.TrimSpace(req.StylePresetID)
	if err := prompts.ValidateStyleProfilePreset(stylePresetID, styleProfileJSON); err != nil {
		return model.Project{}, kernel.BadAuthRequest(err.Error())
	}
	now := time.Now()
	defaultImageModel, err := projectmod.NormalizeDefaultModel(req.DefaultImageModel)
	if err != nil {
		return model.Project{}, kernel.BadAuthRequest(err.Error())
	}
	defaultVideoModel, err := projectmod.NormalizeDefaultModel(req.DefaultVideoModel)
	if err != nil {
		return model.Project{}, kernel.BadAuthRequest(err.Error())
	}
	project := model.Project{ID: kernel.NewID(), UserID: userID, Name: name, Type: projectType, AspectRatio: aspectRatio, SourceType: sourceType, Description: strings.TrimSpace(req.Description), StylePresetID: stylePresetID, StyleProfileJSON: styleProfileJSON, DefaultImageModel: defaultImageModel, DefaultVideoModel: defaultVideoModel, Status: model.ProjectStatusActive, Revision: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.store.CreateProject(&project); err != nil {
		if errors.Is(err, ErrProjectNameConflict) {
			// 项目名称冲突需要明确返回 409，页面才能按已有逻辑换一个名称重试。
			conflict := kernel.WrapAppError(http.StatusConflict, "项目名称已存在", err)
			conflict.Reason = kernel.ReasonProjectNameConflict
			return model.Project{}, conflict
		}
		return model.Project{}, err
	}
	if _, err := s.createProjectWorkflow(project.ID, "", "project"); err != nil {
		if deleteErr := s.store.DeleteProject(userID, project.ID, nil); deleteErr != nil {
			return model.Project{}, errors.Join(err, fmt.Errorf("项目初始化失败，回滚项目记录失败：%w", deleteErr))
		}
		return model.Project{}, err
	}
	project.Revision++
	project.UpdatedAt = time.Now()
	return project, nil
}

func (s *Runtime) UpdateProject(userID string, id string, req UpdateProjectRequest) (model.Project, error) {
	project, err := s.store.ProjectForUser(userID, id)
	if err != nil {
		return model.Project{}, err
	}
	if name := strings.TrimSpace(req.Name); name != "" {
		project.Name = name
	}
	if value := strings.TrimSpace(req.Type); value != "" {
		project.Type = value
	}
	if value := strings.TrimSpace(req.AspectRatio); value != "" {
		project.AspectRatio = value
	}
	if value := strings.TrimSpace(req.SourceType); value != "" {
		project.SourceType = value
	}
	if req.Description != nil {
		project.Description = strings.TrimSpace(*req.Description)
	}
	if err := s.updateProjectCover(userID, project, req.CoverResourceID); err != nil {
		return model.Project{}, err
	}
	if req.StylePresetID != nil {
		project.StylePresetID = strings.TrimSpace(*req.StylePresetID)
	}
	if req.StyleProfileJSON != nil {
		styleProfileJSON, profileErr := prompts.ValidateStyleProfileJSON(*req.StyleProfileJSON)
		if profileErr != nil {
			return model.Project{}, kernel.BadAuthRequest(profileErr.Error())
		}
		project.StyleProfileJSON = styleProfileJSON
	}
	if req.DefaultImageModel != nil {
		defaultImageModel, modelErr := projectmod.NormalizeDefaultModel(*req.DefaultImageModel)
		if modelErr != nil {
			return model.Project{}, kernel.BadAuthRequest(modelErr.Error())
		}
		project.DefaultImageModel = defaultImageModel
	}
	if req.DefaultVideoModel != nil {
		defaultVideoModel, modelErr := projectmod.NormalizeDefaultModel(*req.DefaultVideoModel)
		if modelErr != nil {
			return model.Project{}, kernel.BadAuthRequest(modelErr.Error())
		}
		project.DefaultVideoModel = defaultVideoModel
	}
	if err := prompts.ValidateStyleProfilePreset(project.StylePresetID, project.StyleProfileJSON); err != nil {
		return model.Project{}, kernel.BadAuthRequest(err.Error())
	}
	if status := model.ProjectStatus(strings.TrimSpace(req.Status)); status != "" {
		if !projectmod.ValidProjectStatus(status) {
			return model.Project{}, kernel.BadAuthRequest("不支持的项目状态")
		}
		project.Status = status
	}
	project.Revision++
	project.UpdatedAt = time.Now()
	if err := s.store.UpdateProject(project); err != nil {
		return model.Project{}, err
	}
	return *project, nil
}

func (s *Runtime) updateProjectCover(userID string, project *model.Project, requested *string) error {
	if requested != nil {
		coverResourceID := strings.TrimSpace(*requested)
		if coverResourceID != "" {
			resource, resourceErr := s.store.ResourceForUser(userID, coverResourceID)
			if resourceErr != nil {
				if errors.Is(resourceErr, ErrNotFound) {
					return kernel.BadAuthRequest("项目主图不存在或不属于当前用户")
				}
				return resourceErr
			}
			if resource.Status != model.ResourceStatusReady || resource.Kind != "image" {
				return kernel.BadAuthRequest("项目主图必须是已就绪的图片资源")
			}
		}
		project.CoverResourceID = coverResourceID
	}
	return nil
}
