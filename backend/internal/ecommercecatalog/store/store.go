// Package store binds the ecommerce catalog and knowledge persistence ports to
// the owner-scoped repository. Catalog rules stay in ecommercecatalog/application
// and ecommerceknowledge; this package owns persistence translation and sentinel
// mapping only.
package store

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	catalogapp "yingce/backend/internal/ecommercecatalog/application"
	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Store implements the catalog, knowledge and bootstrap transaction ports.
type Store struct{ repo *repository.Repository }

var _ catalogapp.Store = (*Store)(nil)
var _ catalogapp.StoreTxPort = (*Store)(nil)
var _ ecommerceknowledge.Store = (*Store)(nil)
var _ ecommerceknowledge.BootstrapStoreTxPort = (*Store)(nil)

// New binds the catalog store to the owner-scoped repository.
func New(repo *repository.Repository) *Store { return &Store{repo: repo} }

type mappedError struct{ cause, target error }

func (e *mappedError) Error() string { return e.cause.Error() }
func (e *mappedError) Unwrap() error { return e.cause }
func (e *mappedError) Is(target error) bool {
	if (e.target == catalogapp.ErrNotFound || e.target == ecommerceknowledge.ErrNotFound) &&
		(target == catalogapp.ErrNotFound || target == ecommerceknowledge.ErrNotFound) {
		return true
	}
	return target == e.target
}

// MapError maps repository sentinels onto their catalog and knowledge owners.
// Record-not-found keeps both not-found identities through mappedError.Is.
func MapError(err error) error {
	var target error
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		target = catalogapp.ErrNotFound
	case errors.Is(err, repository.ErrEcommerceRoundConflict):
		target = catalogapp.ErrRoundConflict
	case errors.Is(err, repository.ErrEcommerceProjectSelectionChanged):
		target = catalogapp.ErrProjectSelectionChanged
	default:
		return err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		target = ecommerceknowledge.ErrNotFound
	}
	return &mappedError{cause: err, target: target}
}

func (s *Store) AppendAdminAudit(event *model.AdminAuditEvent) error {
	return MapError(s.repo.AppendAdminAudit(event))
}

func (s *Store) CompareAndSwapEcommerceSkill(key, previous, next string) (bool, error) {
	result, err := s.repo.CompareAndSwapEcommerceSkill(key, previous, next)
	return result, MapError(err)
}

func (s *Store) ConvertEcommerceProjectRounds(userID, projectID string, expectedRevision int64) (*model.EcommerceProject, int, error) {
	result, count, err := s.repo.ConvertEcommerceProjectRounds(userID, projectID, expectedRevision)
	return result, count, MapError(err)
}

func (s *Store) CreateEcommerceKnowledgeEntry(entry *model.EcommerceKnowledgeEntry) error {
	return MapError(s.repo.CreateEcommerceKnowledgeEntry(entry))
}

func (s *Store) CreateEcommerceKnowledgeSource(source *model.EcommerceKnowledgeSource) error {
	return MapError(s.repo.CreateEcommerceKnowledgeSource(source))
}

func (s *Store) CreateEcommerceProject(project *model.EcommerceProject) error {
	return MapError(s.repo.CreateEcommerceProject(project))
}

func (s *Store) CreateEcommerceRecommendation(item *model.EcommerceCreativeRecommendation) error {
	return MapError(s.repo.CreateEcommerceRecommendation(item))
}

func (s *Store) DeleteEcommerceProjects(userID string, ids []string, all bool, expectedTotal int64) (int64, error) {
	result, err := s.repo.DeleteEcommerceProjects(userID, ids, all, expectedTotal)
	return result, MapError(err)
}

func (s *Store) EcommerceDirectionsTask(userID, projectID string, since time.Time) (*catalogapp.TaskFacts, error) {
	result, err := s.repo.EcommerceDirectionsTask(userID, projectID, since)
	if err != nil {
		return nil, MapError(err)
	}
	if result == nil {
		return nil, catalogapp.ErrUnavailable
	}
	return &catalogapp.TaskFacts{ID: result.ID, Type: result.Type, Status: result.Status, InputJSON: result.InputJSON}, nil
}

func (s *Store) EcommerceKnowledgeCounts() (int64, int64, error) {
	result, count, err := s.repo.EcommerceKnowledgeCounts()
	return result, count, MapError(err)
}

func (s *Store) EcommerceKnowledgeCoverage() (map[string]int64, int64, error) {
	result, count, err := s.repo.EcommerceKnowledgeCoverage()
	return result, count, MapError(err)
}

func (s *Store) EcommerceKnowledgeDomainCoverage() (map[string]int64, error) {
	result, err := s.repo.EcommerceKnowledgeDomainCoverage()
	return result, MapError(err)
}

func (s *Store) EcommerceKnowledgeDomainStatusCounts(sourcePrefix string) (map[string]map[string]int64, error) {
	result, err := s.repo.EcommerceKnowledgeDomainStatusCounts(sourcePrefix)
	return result, MapError(err)
}

func (s *Store) EcommerceKnowledgeEntryByID(id string) (*model.EcommerceKnowledgeEntry, error) {
	result, err := s.repo.EcommerceKnowledgeEntryByID(id)
	return result, MapError(err)
}

func (s *Store) EcommerceKnowledgeEntryExists(hash string) (bool, error) {
	result, err := s.repo.EcommerceKnowledgeEntryExists(hash)
	return result, MapError(err)
}

func (s *Store) EcommerceKnowledgeEntryPage(keyword, status string, page, limit int) ([]model.EcommerceKnowledgeEntry, int64, error) {
	result, count, err := s.repo.EcommerceKnowledgeEntryPage(keyword, status, page, limit)
	return result, count, MapError(err)
}

func (s *Store) EcommerceKnowledgeSource(id string) (*model.EcommerceKnowledgeSource, error) {
	result, err := s.repo.EcommerceKnowledgeSource(id)
	return result, MapError(err)
}

func (s *Store) EcommerceKnowledgeSourceEntryCount(sourceID, commit string) (int64, error) {
	result, err := s.repo.EcommerceKnowledgeSourceEntryCount(sourceID, commit)
	return result, MapError(err)
}

func (s *Store) EcommerceKnowledgeSources() ([]model.EcommerceKnowledgeSource, error) {
	result, err := s.repo.EcommerceKnowledgeSources()
	return result, MapError(err)
}

func (s *Store) EcommerceKnowledgeStatusCounts() (map[string]int64, error) {
	result, err := s.repo.EcommerceKnowledgeStatusCounts()
	return result, MapError(err)
}

func (s *Store) EcommerceProject(userID, id string) (*model.EcommerceProject, error) {
	result, err := s.repo.EcommerceProject(userID, id)
	return result, MapError(err)
}

func (s *Store) EcommerceProjectPage(userID string, page, pageSize int) ([]model.EcommerceProject, int64, error) {
	result, count, err := s.repo.EcommerceProjectPage(userID, page, pageSize)
	return result, count, MapError(err)
}

func (s *Store) EcommerceProjects(userID string) ([]model.EcommerceProject, error) {
	result, err := s.repo.EcommerceProjects(userID)
	return result, MapError(err)
}

func (s *Store) EcommerceRecommendation(userID, id string) (*model.EcommerceCreativeRecommendation, error) {
	result, err := s.repo.EcommerceRecommendation(userID, id)
	return result, MapError(err)
}

func (s *Store) EcommerceRound(userID, projectID, roundID string) (*model.EcommerceRound, error) {
	result, err := s.repo.EcommerceRound(userID, projectID, roundID)
	return result, MapError(err)
}

func (s *Store) EcommerceRoundCount(userID, projectID string) (int64, error) {
	result, err := s.repo.EcommerceRoundCount(userID, projectID)
	return result, MapError(err)
}

func (s *Store) EcommerceRoundCoverTaskIDs(userID, projectID string, limit int) ([]string, error) {
	result, err := s.repo.EcommerceRoundCoverTaskIDs(userID, projectID, limit)
	return result, MapError(err)
}

func (s *Store) EcommerceRoundPage(userID, projectID string, limit, before int) ([]model.EcommerceRound, int64, error) {
	result, count, err := s.repo.EcommerceRoundPage(userID, projectID, limit, before)
	return result, count, MapError(err)
}

func (s *Store) EcommerceRoundStats(userID, projectID string) (int64, int64, error) {
	result, count, err := s.repo.EcommerceRoundStats(userID, projectID)
	return result, count, MapError(err)
}

func (s *Store) InsertEcommerceKnowledgeEntries(entries []model.EcommerceKnowledgeEntry) (int64, error) {
	result, err := s.repo.InsertEcommerceKnowledgeEntries(entries)
	return result, MapError(err)
}

func (s *Store) InsertEcommerceKnowledgeSources(sources []model.EcommerceKnowledgeSource) (int64, error) {
	result, err := s.repo.InsertEcommerceKnowledgeSources(sources)
	return result, MapError(err)
}

func (s *Store) ResourceForUser(userID string, id string) (*model.Resource, error) {
	result, err := s.repo.ResourceForUser(userID, id)
	return result, MapError(err)
}

func (s *Store) ReviewEcommerceKnowledgeEntry(id, status string) error {
	return MapError(s.repo.ReviewEcommerceKnowledgeEntry(id, status))
}

func (s *Store) SaveEcommerceProject(project *model.EcommerceProject, expectedRevision int64) error {
	return MapError(s.repo.SaveEcommerceProject(project, expectedRevision))
}

func (s *Store) SaveEcommerceProjectRounds(project *model.EcommerceProject, expectedRevision int64, opts catalogapp.RoundsSaveOptions) error {
	return MapError(s.repo.SaveEcommerceProjectRounds(project, expectedRevision, repository.EcommerceRoundsSaveOptions{RoundMode: opts.RoundMode, AdvanceRound: opts.AdvanceRound, ActiveRoundID: opts.ActiveRoundID}))
}

func (s *Store) SaveSystemSetting(setting *model.SystemSetting) error {
	return MapError(s.repo.SaveSystemSetting(setting))
}

func (s *Store) SelectEcommerceRecommendationDirection(userID, id, directionID string) error {
	return MapError(s.repo.SelectEcommerceRecommendationDirection(userID, id, directionID))
}

func (s *Store) SetEcommerceKnowledgeSourceStatus(id, status string) error {
	return MapError(s.repo.SetEcommerceKnowledgeSourceStatus(id, status))
}

func (s *Store) SystemSettingOptional(key string) (*model.SystemSetting, error) {
	result, err := s.repo.SystemSettingOptional(key)
	return result, MapError(err)
}

func (s *Store) SystemSettingsWithPrefix(prefix string, limit int) ([]model.SystemSetting, error) {
	result, err := s.repo.SystemSettingsWithPrefix(prefix, limit)
	return result, MapError(err)
}

func (s *Store) TaskForUser(userID string, id string) (*catalogapp.TaskFacts, error) {
	result, err := s.repo.TaskForUser(userID, id)
	if err != nil {
		return nil, MapError(err)
	}
	if result == nil {
		return nil, catalogapp.ErrUnavailable
	}
	return &catalogapp.TaskFacts{ID: result.ID, Type: result.Type, Status: result.Status, InputJSON: result.InputJSON}, nil
}

func (s *Store) UpdateBuiltinEcommerceKnowledgeEntry(id, expectedHash string, entry *model.EcommerceKnowledgeEntry) (bool, error) {
	result, err := s.repo.UpdateBuiltinEcommerceKnowledgeEntry(id, expectedHash, entry)
	return result, MapError(err)
}

func (s *Store) UpdateBuiltinEcommerceKnowledgeSource(source *model.EcommerceKnowledgeSource) error {
	return MapError(s.repo.UpdateBuiltinEcommerceKnowledgeSource(source))
}

func (s *Store) UpdateEcommerceRoundImage(userID, projectID, roundID, imageID string, update catalogapp.RoundImageUpdate) (*model.EcommerceRound, bool, error) {
	result, count, err := s.repo.UpdateEcommerceRoundImage(userID, projectID, roundID, imageID, repository.EcommerceRoundImageUpdate{ExpectedVersion: update.ExpectedVersion, Image: update.Image, Remove: update.Remove})
	return result, count, MapError(err)
}

func (s *Store) UpsertEcommerceKnowledgeEntry(entry *model.EcommerceKnowledgeEntry) error {
	return MapError(s.repo.UpsertEcommerceKnowledgeEntry(entry))
}

func (s *Store) UpsertEcommerceKnowledgeSource(source *model.EcommerceKnowledgeSource) error {
	return MapError(s.repo.UpsertEcommerceKnowledgeSource(source))
}

func (s *Store) BuiltinKnowledgeDomainStatusCounts(prefix string) (json.RawMessage, error) {
	counts, err := s.repo.EcommerceKnowledgeDomainStatusCounts(prefix)
	if err != nil {
		return nil, MapError(err)
	}
	return json.Marshal(counts)
}
