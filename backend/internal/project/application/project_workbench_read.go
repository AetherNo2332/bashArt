package application

import (
	"golang.org/x/sync/errgroup"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
	"yingce/backend/internal/workbench"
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
	Tasks           []taskmod.Summary             `json:"tasks"`
}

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

func (s *Runtime) ProjectCore(userID string, projectID string) (ProjectCore, error) {
	project, err := s.store.ProjectForUser(userID, projectID)
	if err != nil {
		return ProjectCore{}, err
	}
	if s.reconcileCharacterTurnaroundTasks(userID, project.ID) {
		project, err = s.store.ProjectForUser(userID, projectID)
		if err != nil {
			return ProjectCore{}, err
		}
	}
	return ProjectCore{Project: *project}, nil
}

func (s *Runtime) ProjectUnitSummaries(userID string, projectID string) (ProjectUnitSummaries, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return ProjectUnitSummaries{}, err
	}
	var units []model.ProjectUnit
	var canvasCounts map[string]int64
	var group errgroup.Group
	group.Go(func() error {
		var err error
		units, err = s.store.ProjectUnitSummaries(projectID)
		return err
	})
	group.Go(func() error {
		var err error
		canvasCounts, err = s.store.ProjectUnitCanvasCounts(projectID)
		return err
	})
	if err := group.Wait(); err != nil {
		return ProjectUnitSummaries{}, err
	}
	return ProjectUnitSummaries{Units: units, CanvasCounts: canvasCounts}, nil
}

func (s *Runtime) ProjectOverview(userID string, projectID string) (ProjectOverview, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return ProjectOverview{}, err
	}
	var metrics ProjectOverviewMetrics
	var units []ProjectOverviewUnit
	var group errgroup.Group
	group.Go(func() error {
		row, err := s.store.ProjectOverviewMetrics(projectID)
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
		rows, err := s.store.ProjectOverviewUnits(projectID, 8)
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

func (s *Runtime) ProjectUnitWorkspace(userID string, projectID string, unitID string) (ProjectUnitWorkspace, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return ProjectUnitWorkspace{}, err
	}
	unit, err := s.store.ProjectUnit(projectID, unitID)
	if err != nil {
		return ProjectUnitWorkspace{}, err
	}
	result := ProjectUnitWorkspace{Unit: *unit}
	var projectTasks []taskmod.Summary
	var shotReferences []model.ShotAssetReference
	var group errgroup.Group
	group.Go(func() error {
		var err error
		result.Shots, err = s.store.ProjectUnitShots(projectID, unitID)
		return err
	})
	group.Go(func() error {
		var err error
		result.ShotRevisions, err = s.store.ProjectUnitShotRevisions(projectID, unitID)
		return err
	})
	group.Go(func() error {
		var err error
		result.ShotArtifacts, err = s.store.ProjectUnitShotArtifacts(projectID, unitID)
		return err
	})
	group.Go(func() error {
		var err error
		shotReferences, err = s.store.ProjectUnitShotAssetReferences(projectID, unitID)
		return err
	})
	group.Go(func() error {
		var err error
		result.AssetCandidates, err = s.store.ProjectUnitAssetCandidates(projectID, unitID)
		return err
	})
	group.Go(func() error {
		assets, err := s.store.ProjectUnitAssets(userID, projectID, unitID)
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
		instances, err := s.store.ProjectWorkflowInstancesForUnit(projectID, unitID)
		if err != nil {
			return err
		}
		result.Workflows = make([]ProjectWorkflowDetail, 0, len(instances))
		for _, instance := range instances {
			steps, stepsErr := s.store.WorkflowSteps(instance.ID)
			if stepsErr != nil {
				return stepsErr
			}
			result.Workflows = append(result.Workflows, ProjectWorkflowDetail{Instance: instance, Steps: steps})
		}
		return nil
	})
	group.Go(func() error {
		recent, err := s.host.TasksWithOptions(userID, TaskQuery{Limit: 100, ProjectID: projectID})
		if err != nil {
			return err
		}
		active, err := s.host.TasksWithOptions(userID, TaskQuery{Limit: 100, ProjectID: projectID, ActiveOnly: true})
		if err != nil {
			return err
		}
		seen := make(map[string]struct{}, len(recent)+len(active))
		projectTasks = make([]taskmod.Summary, 0, len(recent)+len(active))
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
	if err := s.assembleWorkspaceReferences(projectID, shotReferences, &result); err != nil {
		return ProjectUnitWorkspace{}, err
	}
	result.Tasks = workbench.FilterTasksByUnit(projectTasks, unitID, workbench.ShotIDs(result.Shots), func(task taskmod.Summary) (workbench.UnitTaskContext, bool) {
		if task.ClientContext == nil {
			return workbench.UnitTaskContext{}, false
		}
		return workbench.UnitTaskContext{ChapterID: task.ClientContext.ChapterID, ShotID: task.ClientContext.ShotID}, true
	})
	return result, nil
}

func (s *Runtime) ProjectCanvasesPage(userID string, projectID string, page int, pageSize int) (ProjectCanvasPage, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return ProjectCanvasPage{}, err
	}
	page, pageSize = workbench.NormalizePage(page, pageSize, 100)
	canvases, total, err := s.store.ProjectCanvasSummariesPage(userID, projectID, page, pageSize)
	if err != nil {
		return ProjectCanvasPage{}, err
	}
	ids := make([]string, 0, len(canvases))
	for _, canvas := range canvases {
		ids = append(ids, canvas.ID)
	}
	links, err := s.store.ProjectCanvasUnitLinksForCanvases(projectID, ids)
	if err != nil {
		return ProjectCanvasPage{}, err
	}
	state := workbench.NewPageState(page, pageSize, total)
	return ProjectCanvasPage{Canvases: canvases, CanvasUnitLinks: links, Page: state.Page, PageSize: state.PageSize, Total: state.Total, HasMore: state.HasMore}, nil
}

func (s *Runtime) ProjectAssetCandidatesPage(userID string, projectID string, page int, pageSize int, unitID string, status string, category string, query string) (ProjectAssetCandidatePage, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return ProjectAssetCandidatePage{}, err
	}
	page, pageSize = workbench.NormalizePage(page, pageSize, 200)
	candidates, total, err := s.store.ProjectAssetCandidatesPage(projectID, page, pageSize, unitID, status, category, query)
	if err != nil {
		return ProjectAssetCandidatePage{}, err
	}
	state := workbench.NewPageState(page, pageSize, total)
	return ProjectAssetCandidatePage{Candidates: candidates, Page: state.Page, PageSize: state.PageSize, Total: state.Total, HasMore: state.HasMore}, nil
}

func (s *Runtime) assembleWorkspaceReferences(projectID string, shotReferences []model.ShotAssetReference, result *ProjectUnitWorkspace) error {
	assetByID := make(map[string]ProjectAssetSummary, len(result.Assets))
	for _, asset := range result.Assets {
		assetByID[asset.ID] = asset
	}
	versionIDs := workbench.ShotReferenceVersionIDs(shotReferences)
	versions, err := s.store.ProjectAssetVersionsByIDs(projectID, versionIDs)
	if err != nil {
		return err
	}
	storedRepresentations, err := s.store.AssetRepresentationsByVersionIDs(versionIDs)
	if err != nil {
		return err
	}
	assembledReferences, err := workbench.AssembleShotReferences(shotReferences, versions, storedRepresentations, assetByID)
	if err != nil {
		return projectShotReferenceError(err)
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
	return nil
}
