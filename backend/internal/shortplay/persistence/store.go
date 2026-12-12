package persistence

import (
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"

	"gorm.io/gorm"
)

// Store 实现 shortplay.Store：直接复用 repository 的同名查询，
// 只覆盖错误归一、类型转换与写错误映射。
// 放在子包是为了让领域包不反向 import repository（repository 依赖 shortplay 的规则常量）。
type Store struct {
	*repository.Repository
}

func (s Store) Transaction(fn func(shortplay.Store) error) error {
	return s.Repository.Transaction(func(repo *repository.Repository) error {
		return fn(Store{Repository: repo})
	})
}

func (s Store) ListItems(userID string) ([]shortplay.ShortplayListItem, error) {
	rows, err := s.Repository.ListShortplayItems(userID)
	if err != nil {
		return nil, err
	}
	items := make([]shortplay.ShortplayListItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, shortplay.ShortplayListItem{
			ProjectID: row.ProjectID, ShortplayID: row.ShortplayID, Name: row.Name,
			AspectRatio: row.AspectRatio, EpisodeCount: row.EpisodeCount,
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	return items, nil
}

func (s Store) CreateShortplayProject(project *model.Project, row *model.Shortplay, episodes []model.ShortplayEpisode) error {
	err := s.Repository.CreateShortplayProject(project, row, episodes)
	if errors.Is(err, repository.ErrShortplayNameTaken) || errors.Is(err, repository.ErrProjectNameConflict) {
		return shortplay.ErrNameTaken
	}
	return err
}

func (s Store) ProjectForUser(userID, projectID string) (*model.Project, error) {
	row, err := s.Repository.ProjectForUser(userID, projectID)
	return row, notFound(err)
}

func (s Store) ShortplayByID(id string) (*model.Shortplay, error) {
	row, err := s.Repository.ShortplayByID(id)
	return row, notFound(err)
}

func (s Store) ShortplayByProject(projectID string) (*model.Shortplay, error) {
	row, err := s.Repository.ShortplayByProject(projectID)
	return row, notFound(err)
}

func (s Store) ShortplayEpisodeByID(shortplayID, episodeID string) (*model.ShortplayEpisode, error) {
	row, err := s.Repository.ShortplayEpisodeByID(shortplayID, episodeID)
	return row, notFound(err)
}

func (s Store) ShortplayEpisodeByCanvas(canvasID string) (*model.ShortplayEpisode, error) {
	row, err := s.Repository.ShortplayEpisodeByCanvas(canvasID)
	return row, notFound(err)
}

func (s Store) ShortplayAssetByID(shortplayID string, id int) (*model.ShortplayAsset, error) {
	row, err := s.Repository.ShortplayAssetByID(shortplayID, id)
	return row, notFound(err)
}

func (s Store) CreateShortplayAsset(row *model.ShortplayAsset) error {
	if err := s.Repository.CreateShortplayAsset(row); err != nil {
		if isUniqueViolation(err) {
			return shortplay.ErrAssetDuplicate
		}
		return err
	}
	return nil
}

func (s Store) ShortplayAssetImageWrite(shortplayID string, assetID int, write shortplay.AssetImageWrite, allowed []string) (bool, error) {
	return s.Repository.SetShortplayAssetImageFrom(shortplayID, assetID, repository.ShortplayAssetImageWrite{
		ResourceID: write.ResourceID, SourceImageID: write.SourceImageID,
		Prompt: write.Prompt, Appearance: write.Appearance,
	}, allowed)
}

func (s Store) RecordShortplayAssetImageFailure(shortplayID string, assetID int, write shortplay.AssetImageWrite) error {
	return s.Repository.RecordShortplayAssetImageFailure(shortplayID, assetID, repository.ShortplayAssetImageWrite{
		ResourceID: write.ResourceID, SourceImageID: write.SourceImageID,
		Prompt: write.Prompt, Appearance: write.Appearance,
	})
}

func (s Store) ShortplayAssetAudioWrite(shortplayID string, assetID int, write shortplay.AssetAudioWrite, allowed []string) (bool, error) {
	return s.Repository.SetShortplayAssetAudioFrom(shortplayID, assetID, repository.ShortplayAssetAudioWrite{
		ResourceID: write.ResourceID, SourceAudioID: write.SourceAudioID, Prompt: write.Prompt,
	}, allowed)
}

func (s Store) RecordShortplayAssetAudioFailure(shortplayID string, assetID int, write shortplay.AssetAudioWrite) error {
	return s.Repository.RecordShortplayAssetAudioFailure(shortplayID, assetID, repository.ShortplayAssetAudioWrite{
		ResourceID: write.ResourceID, SourceAudioID: write.SourceAudioID, Prompt: write.Prompt,
	})
}

func (s Store) CanvasProjectForUser(userID, canvasID string) (*model.CanvasProject, error) {
	row, err := s.Repository.CanvasProjectForUser(userID, canvasID)
	return row, notFound(err)
}

func (s Store) CanvasDocumentRaw(userID, canvasID string) (json.RawMessage, error) {
	_, _, doc, err := s.Repository.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, notFound(err)
	}
	return json.Marshal(doc)
}

func (s Store) CanvasDocumentForProjectRaw(project *model.CanvasProject) (json.RawMessage, error) {
	doc, _, err := s.Repository.CanvasDocumentForProject(project)
	if err != nil {
		return nil, notFound(err)
	}
	return json.Marshal(doc)
}

func (s Store) Task(id string) (*model.Task, error) {
	row, err := s.Repository.Task(id)
	return row, notFound(err)
}

func (s Store) ResourceForUser(userID, id string) (*model.Resource, error) {
	row, err := s.Repository.ResourceForUser(userID, id)
	return row, notFound(err)
}

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, repository.ErrShortplayNotFound) ||
		errors.Is(err, repository.ErrShortplayAssetNotFound) {
		return shortplay.ErrNotFound
	}
	return err
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint") || strings.Contains(message, "duplicate key") ||
		strings.Contains(message, "idx_shortplay_jobs_dedupe_active")
}
