package app

import (
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/workbench"

	"golang.org/x/sync/errgroup"
)

type ProjectCore struct {
	Project model.Project `json:"project"`
}

type ProjectUnitSummaries struct {
	Units        []model.ProjectUnit `json:"units"`
	CanvasCounts map[string]int64    `json:"canvasCounts"`
}

type ProjectOverview struct {
	Metrics ProjectOverviewMetrics `json:"metrics"`
	Units   []ProjectOverviewUnit  `json:"units"`
}

type ProjectOverviewMetrics struct {
	UnitCount             int64 `json:"unitCount"`
	CompletedUnitCount    int64 `json:"completedUnitCount"`
	TotalWordCount        int64 `json:"totalWordCount"`
	UnitsWithoutText      int64 `json:"unitsWithoutText"`
	UnitsWithoutShots     int64 `json:"unitsWithoutShots"`
	CanvasCount           int64 `json:"canvasCount"`
	AssetCount            int64 `json:"assetCount"`
	ShotCount             int64 `json:"shotCount"`
	PendingCandidateCount int64 `json:"pendingCandidateCount"`
	ReadyStoryboardCount  int64 `json:"readyStoryboardCount"`
	ReadyPrevizCount      int64 `json:"readyPrevizCount"`
	ReadyVideoCount       int64 `json:"readyVideoCount"`
	RenderSucceededCount  int64 `json:"renderSucceededCount"`
	StaleArtifactCount    int64 `json:"staleArtifactCount"`
}

type ProjectOverviewUnit struct {
	Unit           model.ProjectUnit `json:"unit"`
	ShotCount      int64             `json:"shotCount"`
	CandidateCount int64             `json:"candidateCount"`
	CanvasCount    int64             `json:"canvasCount"`
}

type ProjectUnitWorkspace struct {
	Unit            model.ProjectUnit             `json:"unit"`
	Workflows       []ProjectWorkflowDetail       `json:"workflows"`
	Shots           []model.Shot                  `json:"shots"`
	ShotRevisions   []model.ShotRevision          `json:"shotRevisions"`
	ShotArtifacts   []model.ShotArtifact          `json:"shotArtifacts"`
	ShotReferences  []ProjectShotAssetReference   `json:"shotReferences"`
	AssetCandidates []model.ProjectAssetCandidate `json:"assetCandidates"`
	Assets          []ProjectAssetSummary         `json:"assets"`
	Tasks           []TaskSummary                 `json:"tasks"`
}

// ProjectShotAssetReference keeps the immutable visual version selected by the
// shot while also exposing the asset's current card configuration (notably its
// voice binding) for generation-time prompt assembly.
type ProjectShotAssetReference struct {
	model.ShotAssetReference
	Asset             ProjectAssetSummary              `json:"asset"`
	ReferencedVersion ProjectShotAssetReferenceVersion `json:"referencedVersion"`
}

type ProjectShotAssetReferenceVersion struct {
	ID              string                           `json:"id"`
	AssetID         string                           `json:"assetId"`
	Version         int                              `json:"version"`
	Representations []CharacterRepresentationSummary `json:"representations"`
}

type ProjectCanvasPage struct {
	Canvases        []model.CanvasProject  `json:"canvases"`
	CanvasUnitLinks []model.CanvasUnitLink `json:"canvasUnitLinks"`
	Page            int                    `json:"page"`
	PageSize        int                    `json:"pageSize"`
	Total           int64                  `json:"total"`
	HasMore         bool                   `json:"hasMore"`
}

type ProjectAssetCandidatePage struct {
	Candidates []model.ProjectAssetCandidate `json:"candidates"`
	Page       int                           `json:"page"`
	PageSize   int                           `json:"pageSize"`
	Total      int64                         `json:"total"`
	HasMore    bool                          `json:"hasMore"`
}

type ProjectAssetPage struct {
	Assets         []ProjectAssetSummary `json:"assets"`
	CategoryCounts map[string]int64      `json:"categoryCounts"`
	FolderCounts   map[string]int64      `json:"folderCounts"`
	Page           int                   `json:"page"`
	PageSize       int                   `json:"pageSize"`
	Total          int64                 `json:"total"`
	HasMore        bool                  `json:"hasMore"`
}

func (s *Service) ProjectCore(userID string, projectID string) (ProjectCore, error) {
	project, err := s.repo.ProjectForUser(userID, projectID)
	if err != nil {
		return ProjectCore{}, err
	}
	if s.reconcileCharacterTurnaroundTasks(userID, project.ID) {
		project, err = s.repo.ProjectForUser(userID, projectID)
		if err != nil {
			return ProjectCore{}, err
		}
	}
	return ProjectCore{Project: *project}, nil
}

func (s *Service) ProjectUnitSummaries(userID string, projectID string) (ProjectUnitSummaries, error) {
	if _, err := s.repo.ProjectForUser(userID, projectID); err != nil {
		return ProjectUnitSummaries{}, err
	}
	var units []model.ProjectUnit
	var canvasCounts map[string]int64
	var group errgroup.Group
	group.Go(func() error {
		var err error
		units, err = s.repo.ProjectUnitSummaries(projectID)
		return err
	})
	group.Go(func() error {
		var err error
		canvasCounts, err = s.repo.ProjectUnitCanvasCounts(projectID)
		return err
	})
	if err := group.Wait(); err != nil {
		return ProjectUnitSummaries{}, err
	}
	return ProjectUnitSummaries{Units: units, CanvasCounts: canvasCounts}, nil
}

func (s *Service) ProjectOverview(userID string, projectID string) (ProjectOverview, error) {
	if _, err := s.repo.ProjectForUser(userID, projectID); err != nil {
		return ProjectOverview{}, err
	}
	var metrics ProjectOverviewMetrics
	var units []ProjectOverviewUnit
	var group errgroup.Group
	group.Go(func() error {
		row, err := s.repo.ProjectOverviewMetrics(projectID)
		if err != nil {
			return err
		}
		metrics = projectOverviewMetricsForOutput(workbench.BuildOverviewMetrics(workbench.OverviewMetricRow{
			UnitCount: row.UnitCount, CompletedUnitCount: row.CompletedUnitCount, TotalWordCount: row.TotalWordCount,
			UnitsWithoutText: row.UnitsWithoutText, UnitsWithoutShots: row.UnitsWithoutShots, CanvasCount: row.CanvasCount,
			AssetCount: row.AssetCount, ShotCount: row.ShotCount, PendingCandidateCount: row.PendingCandidateCount,
			ReadyStoryboardCount: row.ReadyStoryboardCount, ReadyPrevizCount: row.ReadyPrevizCount, ReadyVideoCount: row.ReadyVideoCount,
			TimelineRenderSucceededCount: row.TimelineRenderSucceededCount, StaleArtifactCount: row.StaleArtifactCount,
		}))
		return nil
	})
	group.Go(func() error {
		rows, err := s.repo.ProjectOverviewUnits(projectID, 8)
		if err != nil {
			return err
		}
		projectionRows := make([]workbench.OverviewUnitRow, len(rows))
		for index, row := range rows {
			projectionRows[index] = workbench.OverviewUnitRow{
				Unit: row.ProjectUnit, ShotCount: row.ShotCount, CandidateCount: row.CandidateCount, CanvasCount: row.CanvasCount,
			}
		}
		units = projectOverviewUnitsForOutput(workbench.BuildOverviewUnits(projectionRows))
		return nil
	})
	if err := group.Wait(); err != nil {
		return ProjectOverview{}, err
	}
	return ProjectOverview{Metrics: metrics, Units: units}, nil
}

func (s *Service) ProjectUnitWorkspace(userID string, projectID string, unitID string) (ProjectUnitWorkspace, error) {
	if _, err := s.repo.ProjectForUser(userID, projectID); err != nil {
		return ProjectUnitWorkspace{}, err
	}
	unit, err := s.repo.ProjectUnit(projectID, unitID)
	if err != nil {
		return ProjectUnitWorkspace{}, err
	}
	result := ProjectUnitWorkspace{Unit: *unit}
	var projectTasks []TaskSummary
	var shotReferences []model.ShotAssetReference
	var group errgroup.Group
	group.Go(func() error {
		var err error
		result.Shots, err = s.repo.ProjectUnitShots(projectID, unitID)
		return err
	})
	group.Go(func() error {
		var err error
		result.ShotRevisions, err = s.repo.ProjectUnitShotRevisions(projectID, unitID)
		return err
	})
	group.Go(func() error {
		var err error
		result.ShotArtifacts, err = s.repo.ProjectUnitShotArtifacts(projectID, unitID)
		return err
	})
	group.Go(func() error {
		var err error
		shotReferences, err = s.repo.ProjectUnitShotAssetReferences(projectID, unitID)
		return err
	})
	group.Go(func() error {
		var err error
		result.AssetCandidates, err = s.repo.ProjectUnitAssetCandidates(projectID, unitID)
		return err
	})
	group.Go(func() error {
		assets, err := s.repo.ProjectUnitAssets(userID, projectID, unitID)
		if err != nil {
			return err
		}
		result.Assets = make([]ProjectAssetSummary, len(assets))
		var summaries errgroup.Group
		summaries.SetLimit(8)
		for index := range assets {
			index := index
			summaries.Go(func() error {
				summary, summaryErr := s.projectAssetSummary(userID, projectID, &assets[index])
				if summaryErr == nil {
					result.Assets[index] = summary
				}
				return summaryErr
			})
		}
		return summaries.Wait()
	})
	group.Go(func() error {
		instances, err := s.repo.ProjectWorkflowInstancesForUnit(projectID, unitID)
		if err != nil {
			return err
		}
		result.Workflows = make([]ProjectWorkflowDetail, 0, len(instances))
		for _, instance := range instances {
			steps, stepsErr := s.repo.WorkflowSteps(instance.ID)
			if stepsErr != nil {
				return stepsErr
			}
			result.Workflows = append(result.Workflows, ProjectWorkflowDetail{Instance: instance, Steps: steps})
		}
		return nil
	})
	group.Go(func() error {
		recent, err := s.TasksWithOptions(userID, TaskListOptions{Limit: 100, ProjectID: projectID})
		if err != nil {
			return err
		}
		active, err := s.TasksWithOptions(userID, TaskListOptions{Limit: 100, ProjectID: projectID, ActiveOnly: true})
		if err != nil {
			return err
		}
		seen := make(map[string]struct{}, len(recent)+len(active))
		projectTasks = make([]TaskSummary, 0, len(recent)+len(active))
		for _, task := range append(active, recent...) {
			if _, exists := seen[task.ID]; exists {
				continue
			}
			seen[task.ID] = struct{}{}
			projectTasks = append(projectTasks, task)
		}
		return nil
	})
	if err := group.Wait(); err != nil {
		return ProjectUnitWorkspace{}, err
	}
	assetByID := make(map[string]ProjectAssetSummary, len(result.Assets))
	for _, asset := range result.Assets {
		assetByID[asset.ID] = asset
	}
	versionIDs := workbench.ShotReferenceVersionIDs(shotReferences)
	versions, err := s.repo.ProjectAssetVersionsByIDs(projectID, versionIDs)
	if err != nil {
		return ProjectUnitWorkspace{}, err
	}
	storedRepresentations, err := s.repo.AssetRepresentationsByVersionIDs(versionIDs)
	if err != nil {
		return ProjectUnitWorkspace{}, err
	}
	assembledReferences, err := workbench.AssembleShotReferences(shotReferences, versions, storedRepresentations, assetByID)
	if err != nil {
		return ProjectUnitWorkspace{}, projectShotReferenceError(err)
	}
	result.ShotReferences = make([]ProjectShotAssetReference, len(assembledReferences))
	for index, reference := range assembledReferences {
		representations := make([]CharacterRepresentationSummary, len(reference.ReferencedVersion.Representations))
		for representationIndex, representation := range reference.ReferencedVersion.Representations {
			representations[representationIndex] = CharacterRepresentationSummary{
				ID: representation.ID, ResourceID: representation.ResourceID, MediaType: representation.MediaType, Role: representation.Role,
			}
		}
		result.ShotReferences[index] = ProjectShotAssetReference{
			ShotAssetReference: reference.Reference,
			Asset:              reference.Asset,
			ReferencedVersion: ProjectShotAssetReferenceVersion{
				ID: reference.ReferencedVersion.ID, AssetID: reference.ReferencedVersion.AssetID,
				Version: reference.ReferencedVersion.Version, Representations: representations,
			},
		}
	}
	result.Tasks = workbench.FilterTasksByUnit(projectTasks, unitID, workbench.ShotIDs(result.Shots), func(task TaskSummary) (workbench.UnitTaskContext, bool) {
		if task.ClientContext == nil {
			return workbench.UnitTaskContext{}, false
		}
		return workbench.UnitTaskContext{ChapterID: task.ClientContext.ChapterID, ShotID: task.ClientContext.ShotID}, true
	})
	return result, nil
}

func (s *Service) ProjectCanvasesPage(userID string, projectID string, page int, pageSize int) (ProjectCanvasPage, error) {
	if _, err := s.repo.ProjectForUser(userID, projectID); err != nil {
		return ProjectCanvasPage{}, err
	}
	page, pageSize = workbench.NormalizePage(page, pageSize, 100)
	canvases, total, err := s.repo.ProjectCanvasSummariesPage(userID, projectID, page, pageSize)
	if err != nil {
		return ProjectCanvasPage{}, err
	}
	ids := make([]string, 0, len(canvases))
	for _, canvas := range canvases {
		ids = append(ids, canvas.ID)
	}
	links, err := s.repo.ProjectCanvasUnitLinksForCanvases(projectID, ids)
	if err != nil {
		return ProjectCanvasPage{}, err
	}
	state := workbench.NewPageState(page, pageSize, total)
	return ProjectCanvasPage{Canvases: canvases, CanvasUnitLinks: links, Page: state.Page, PageSize: state.PageSize, Total: state.Total, HasMore: state.HasMore}, nil
}

func (s *Service) ProjectAssetCandidatesPage(userID string, projectID string, page int, pageSize int, unitID string, status string, category string, query string) (ProjectAssetCandidatePage, error) {
	if _, err := s.repo.ProjectForUser(userID, projectID); err != nil {
		return ProjectAssetCandidatePage{}, err
	}
	page, pageSize = workbench.NormalizePage(page, pageSize, 200)
	candidates, total, err := s.repo.ProjectAssetCandidatesPage(projectID, page, pageSize, unitID, status, category, query)
	if err != nil {
		return ProjectAssetCandidatePage{}, err
	}
	state := workbench.NewPageState(page, pageSize, total)
	return ProjectAssetCandidatePage{Candidates: candidates, Page: state.Page, PageSize: state.PageSize, Total: state.Total, HasMore: state.HasMore}, nil
}

func (s *Service) ProjectAssetsPage(userID string, projectID string, page int, pageSize int, category string, mediaType string, status string, folderID *string, query string) (ProjectAssetPage, error) {
	if _, err := s.repo.ProjectForUser(userID, projectID); err != nil {
		return ProjectAssetPage{}, err
	}
	page, pageSize = workbench.NormalizePage(page, pageSize, 80)
	assets, total, err := s.repo.ProjectAssetsPage(userID, projectID, page, pageSize, category, mediaType, status, folderID, query)
	if err != nil {
		return ProjectAssetPage{}, err
	}
	summaries := make([]ProjectAssetSummary, len(assets))
	var group errgroup.Group
	group.SetLimit(8)
	for index := range assets {
		index := index
		group.Go(func() error {
			summary, summaryErr := s.projectAssetSummary(userID, projectID, &assets[index])
			if summaryErr != nil {
				return summaryErr
			}
			summaries[index] = summary
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return ProjectAssetPage{}, err
	}
	categoryRows, folderRows, err := s.repo.ProjectAssetFacets(projectID)
	if err != nil {
		return ProjectAssetPage{}, err
	}
	categoryInputs := make([]workbench.AssetCountRow, len(categoryRows))
	for index, row := range categoryRows {
		categoryInputs[index] = workbench.AssetCountRow{Key: row.Key, Count: row.Count}
	}
	folderInputs := make([]workbench.AssetCountRow, len(folderRows))
	for index, row := range folderRows {
		folderInputs[index] = workbench.AssetCountRow{Key: row.Key, Count: row.Count}
	}
	categoryCounts, folderCounts := workbench.BuildAssetFacetCounts(categoryInputs, folderInputs)
	state := workbench.NewPageState(page, pageSize, total)
	return ProjectAssetPage{Assets: summaries, CategoryCounts: categoryCounts, FolderCounts: folderCounts, Page: state.Page, PageSize: state.PageSize, Total: state.Total, HasMore: state.HasMore}, nil
}

func normalizeProjectPage(page int, pageSize int, maximum int) (int, int) {
	return workbench.NormalizePage(page, pageSize, maximum)
}

func projectOverviewMetricsForOutput(values workbench.OverviewMetrics) ProjectOverviewMetrics {
	return ProjectOverviewMetrics{
		UnitCount: values.UnitCount, CompletedUnitCount: values.CompletedUnitCount, TotalWordCount: values.TotalWordCount,
		UnitsWithoutText: values.UnitsWithoutText, UnitsWithoutShots: values.UnitsWithoutShots, CanvasCount: values.CanvasCount,
		AssetCount: values.AssetCount, ShotCount: values.ShotCount, PendingCandidateCount: values.PendingCandidateCount,
		ReadyStoryboardCount: values.ReadyStoryboardCount, ReadyPrevizCount: values.ReadyPrevizCount, ReadyVideoCount: values.ReadyVideoCount,
		RenderSucceededCount: values.RenderSucceededCount, StaleArtifactCount: values.StaleArtifactCount,
	}
}

func projectOverviewUnitsForOutput(units []workbench.OverviewUnit) []ProjectOverviewUnit {
	result := make([]ProjectOverviewUnit, len(units))
	for index, unit := range units {
		result[index] = ProjectOverviewUnit{Unit: unit.Unit, ShotCount: unit.ShotCount, CandidateCount: unit.CandidateCount, CanvasCount: unit.CanvasCount}
	}
	return result
}

func projectShotReferenceError(err error) error {
	if errors.Is(err, workbench.ErrShotAssetVersionUnavailable) || errors.Is(err, workbench.ErrShotProjectAssetUnavailable) {
		return BadAuthRequest(err.Error())
	}
	return err
}

// 资产文件夹的 CRUD 规则在 internal/project；这里的类型别名保持 HTTP 与 service
// 门面稳定，Service 只提供仓储端口并收敛业务错误。
type CreateProjectAssetFolderRequest = projectmod.CreateAssetFolderInput
type UpdateProjectAssetFolderRequest = projectmod.UpdateAssetFolderInput

func (s *Service) projectAssetFolders() *projectmod.AssetFolderService {
	return projectmod.NewAssetFolderService(projectAssetFolderStore{repo: s.repo})
}

func (s *Service) ProjectAssetFolders(userID string, projectID string) ([]model.ProjectAssetFolder, error) {
	folders, err := s.projectAssetFolders().List(userID, projectID)
	return folders, projectAssetFolderError(err)
}

func (s *Service) CreateProjectAssetFolder(userID string, projectID string, req CreateProjectAssetFolderRequest) (model.ProjectAssetFolder, error) {
	folder, err := s.projectAssetFolders().Create(userID, projectID, req)
	return folder, projectAssetFolderError(err)
}

func (s *Service) UpdateProjectAssetFolder(userID string, projectID string, folderID string, req UpdateProjectAssetFolderRequest) (model.ProjectAssetFolder, error) {
	folder, err := s.projectAssetFolders().Update(userID, projectID, folderID, req)
	return folder, projectAssetFolderError(err)
}

func (s *Service) DeleteProjectAssetFolder(userID string, projectID string, folderID string) error {
	return projectAssetFolderError(s.projectAssetFolders().Delete(userID, projectID, folderID))
}

func (s *Service) resolveProjectAssetFolderID(projectID string, requested *string) (string, error) {
	folderID, err := s.projectAssetFolders().ResolveID(projectID, requested)
	return folderID, projectAssetFolderError(err)
}

// projectAssetFolderError 把域内校验错误与存储端口归一冲突映射为 400；归属与存储错误原样返回。
func projectAssetFolderError(err error) error {
	var invalid *projectmod.ValidationError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &invalid):
		return BadAuthRequest(invalid.Error())
	case errors.Is(err, projectmod.ErrAssetFolderNameConflict):
		return BadAuthRequest("同级目录下已存在同名文件夹")
	case errors.Is(err, projectmod.ErrAssetFolderNotEmpty):
		return BadAuthRequest("文件夹非空，请先移动其中的素材和子文件夹")
	default:
		return err
	}
}

// projectAssetFolderStore 实现 project.AssetFolderStore：查询按用户过滤，唯一索引与
// 非空删除在这里归一为域内哨兵错误，域包不解释数据库错误文本。
type projectAssetFolderStore struct {
	repo *repository.Repository
}

func (a projectAssetFolderStore) ProjectForUser(userID, projectID string) (*model.Project, error) {
	return a.repo.ProjectForUser(userID, projectID)
}

func (a projectAssetFolderStore) AssetFolders(projectID string) ([]model.ProjectAssetFolder, error) {
	return a.repo.ProjectAssetFolders(projectID)
}

func (a projectAssetFolderStore) AssetFolder(projectID, folderID string) (*model.ProjectAssetFolder, error) {
	return a.repo.ProjectAssetFolder(projectID, folderID)
}

func (a projectAssetFolderStore) CreateAssetFolder(folder *model.ProjectAssetFolder) error {
	if err := a.repo.CreateProjectAssetFolder(folder); err != nil {
		if isProjectAssetFolderNameConflict(err) {
			return projectmod.ErrAssetFolderNameConflict
		}
		return err
	}
	return nil
}

func (a projectAssetFolderStore) UpdateAssetFolder(folder *model.ProjectAssetFolder) error {
	if err := a.repo.UpdateProjectAssetFolder(folder); err != nil {
		if isProjectAssetFolderNameConflict(err) {
			return projectmod.ErrAssetFolderNameConflict
		}
		return err
	}
	return nil
}

func (a projectAssetFolderStore) DeleteAssetFolder(projectID, folderID string) error {
	err := a.repo.DeleteProjectAssetFolder(projectID, folderID)
	if errors.Is(err, repository.ErrProjectAssetFolderNotEmpty) {
		return projectmod.ErrAssetFolderNotEmpty
	}
	return err
}

func isProjectAssetFolderNameConflict(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "idx_project_asset_folders_sibling_name") || strings.Contains(message, "unique constraint") || strings.Contains(message, "duplicate key")
}

func (s *Service) projectAssetSummary(userID string, projectID string, asset *model.Asset) (ProjectAssetSummary, error) {
	versions, err := s.repo.AssetVersions(asset.ID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	usages, err := s.repo.ProjectAssetUsageRoles(projectID, asset.ID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	link, err := s.repo.ProjectAssetLink(projectID, asset.ID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	storageKey, previewText, source, durationMs := projectmod.AssetPreview(asset.PayloadJSON)
	summary := ProjectAssetSummary{ID: asset.ID, Title: asset.Title, MediaType: asset.Kind, Category: asset.Category, Status: asset.Status, PrimaryVersionID: asset.PrimaryVersionID, VersionCount: len(versions), Usages: usages, FolderID: link.FolderID, Position: link.Position, StorageKey: storageKey, PreviewText: previewText, DurationMs: durationMs, UpdatedAt: asset.UpdatedAt, Source: source}
	if asset.Category == model.AssetCategoryCharacter && asset.PrimaryVersionID != "" {
		card, cardErr := s.characterCard(userID, asset)
		if cardErr != nil {
			return ProjectAssetSummary{}, cardErr
		}
		summary.Character = &card
	}
	if projectVisualCategory(asset.Category) && asset.PrimaryVersionID != "" {
		for _, version := range versions {
			if version.ID != asset.PrimaryVersionID {
				continue
			}
			var definition map[string]any
			if err := json.Unmarshal([]byte(version.DefinitionJSON), &definition); err != nil {
				return ProjectAssetSummary{}, err
			}
			if asset.Kind == "entity" || definition["prompt"] != nil {
				status := "missing"
				if asset.Kind == "image" && storageKey != "" {
					status = "ready"
				}
				summary.Visual = &ProjectAssetVisualSummary{Definition: definition, Status: status}
			}
			break
		}
	}
	return summary, nil
}
