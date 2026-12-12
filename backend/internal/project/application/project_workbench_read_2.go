package application

import (
	"encoding/json"
	"errors"
	"golang.org/x/sync/errgroup"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
	"yingce/backend/internal/workbench"
)

func (s *Runtime) ProjectAssetsPage(userID string, projectID string, page int, pageSize int, category string, mediaType string, status string, folderID *string, query string) (ProjectAssetPage, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return ProjectAssetPage{}, err
	}
	page, pageSize = workbench.NormalizePage(page, pageSize, 80)
	assets, total, err := s.store.ProjectAssetsPage(userID, projectID, page, pageSize, category, mediaType, status, folderID, query)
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
	categoryRows, folderRows, err := s.store.ProjectAssetFacets(projectID)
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
		return kernel.BadAuthRequest(err.Error())
	}
	return err
}

type CreateProjectAssetFolderRequest = projectmod.CreateAssetFolderInput

type UpdateProjectAssetFolderRequest = projectmod.UpdateAssetFolderInput

func (s *Runtime) ProjectAssetFolders(userID string, projectID string) ([]model.ProjectAssetFolder, error) {
	folders, err := s.folders.List(userID, projectID)
	return folders, projectAssetFolderError(err)
}

func (s *Runtime) CreateProjectAssetFolder(userID string, projectID string, req CreateProjectAssetFolderRequest) (model.ProjectAssetFolder, error) {
	folder, err := s.folders.Create(userID, projectID, req)
	return folder, projectAssetFolderError(err)
}

func (s *Runtime) UpdateProjectAssetFolder(userID string, projectID string, folderID string, req UpdateProjectAssetFolderRequest) (model.ProjectAssetFolder, error) {
	folder, err := s.folders.Update(userID, projectID, folderID, req)
	return folder, projectAssetFolderError(err)
}

func (s *Runtime) DeleteProjectAssetFolder(userID string, projectID string, folderID string) error {
	return projectAssetFolderError(s.folders.Delete(userID, projectID, folderID))
}

func (s *Runtime) resolveProjectAssetFolderID(projectID string, requested *string) (string, error) {
	folderID, err := s.folders.ResolveID(projectID, requested)
	return folderID, projectAssetFolderError(err)
}

func projectAssetFolderError(err error) error {
	var invalid *projectmod.ValidationError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &invalid):
		return kernel.WrapAppError(400, invalid.Error(), err)
	case errors.Is(err, projectmod.ErrAssetFolderNameConflict):
		return kernel.WrapAppError(400, "同级目录下已存在同名文件夹", err)
	case errors.Is(err, projectmod.ErrAssetFolderNotEmpty):
		return kernel.WrapAppError(400, "文件夹非空，请先移动其中的素材和子文件夹", err)
	default:
		return err
	}
}

func (s *Runtime) projectAssetSummary(userID string, projectID string, asset *model.Asset) (ProjectAssetSummary, error) {
	versions, err := s.store.AssetVersions(asset.ID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	usages, err := s.store.ProjectAssetUsageRoles(projectID, asset.ID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	link, err := s.store.ProjectAssetLink(projectID, asset.ID)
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
			if err := decodeJSON([]byte(version.DefinitionJSON), &definition); err != nil {
				return ProjectAssetSummary{}, err
			}
			if asset.Kind == "entity" || definition["prompt"] != nil {
				status := "missing"
				if asset.Kind == "image" && storageKey != "" {
					status = "ready"
				}
				summary.Visual = &ProjectAssetVisualSummary{Definition: json.RawMessage(version.DefinitionJSON), Status: status}
			}
			break
		}
	}
	return summary, nil
}
