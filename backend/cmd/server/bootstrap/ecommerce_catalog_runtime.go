package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/ecommerceagent"
	catalogapp "yingce/backend/internal/ecommercecatalog/application"
	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

var _ ecommerceagent.CreativeProjectPort = (*catalogapp.Runtime)(nil)
var _ ecommerceagent.CreativeKnowledgePort = (*catalogapp.Runtime)(nil)
var _ ecommerceagent.CreativeDirectionPort = (*catalogapp.Runtime)(nil)

type ecommerceCatalogStore struct{ repo *repository.Repository }

var _ catalogapp.Store = (*ecommerceCatalogStore)(nil)
var _ catalogapp.StoreTxPort = (*ecommerceCatalogStore)(nil)
var _ ecommerceknowledge.Store = (*ecommerceCatalogStore)(nil)
var _ ecommerceknowledge.BootstrapStoreTxPort = (*ecommerceCatalogStore)(nil)

type ecommerceCatalogError struct{ cause, target error }

func (e *ecommerceCatalogError) Error() string { return e.cause.Error() }
func (e *ecommerceCatalogError) Unwrap() error { return e.cause }
func (e *ecommerceCatalogError) Is(target error) bool {
	if (e.target == catalogapp.ErrNotFound || e.target == ecommerceknowledge.ErrNotFound) &&
		(target == catalogapp.ErrNotFound || target == ecommerceknowledge.ErrNotFound) {
		return true
	}
	return target == e.target
}
func ecommerceCatalogStoreError(err error) error {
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
	return &ecommerceCatalogError{cause: err, target: target}
}

func newEcommerceCatalogRuntime(repo *repository.Repository, dataDir string, host catalogapp.Host) (*catalogapp.Runtime, error) {
	if repo == nil {
		return nil, catalogapp.ErrUnavailable
	}
	store := &ecommerceCatalogStore{repo: repo}
	if host.Skills == nil {
		host.Skills = &ecommerceCatalogSkills{service: skills.New(repo, dataDir, host.RunLoop)}
	}
	if host.NewID == nil {
		host.NewID = kernel.NewID
	}
	if host.NewAudit == nil {
		host.NewAudit = func(input catalogapp.AuditInput) (*model.AdminAuditEvent, error) {
			var metadata any
			if len(input.Metadata) > 0 {
				if !json.Valid(input.Metadata) {
					return nil, errors.New("invalid ecommerce audit metadata")
				}
				metadata = input.Metadata
			}
			return channeladmin.NewAdminAuditEvent(input.Actor, input.Action, input.TargetType, input.TargetID, input.Summary, metadata)
		}
	}
	knowledge := ecommerceknowledge.NewService(store, host.RequireAdmin, func(fn func(ecommerceknowledge.Store) error) error {
		return repo.Transaction(func(tx *repository.Repository) error { return fn(&ecommerceCatalogStore{repo: tx}) })
	})
	return catalogapp.New(catalogapp.Dependencies{Store: store, DataDir: dataDir, Host: host, Knowledge: knowledge,
		Tx: func(fn func(catalogapp.StoreTxPort) error) error {
			return repo.Transaction(func(tx *repository.Repository) error { return fn(&ecommerceCatalogStore{repo: tx}) })
		},
		BootstrapTx: func(fn func(ecommerceknowledge.BootstrapStoreTxPort) error) error {
			return repo.Transaction(func(tx *repository.Repository) error { return fn(&ecommerceCatalogStore{repo: tx}) })
		},
	})
}
func (s *ecommerceCatalogStore) AppendAdminAudit(event *model.AdminAuditEvent) error {
	return ecommerceCatalogStoreError(s.repo.AppendAdminAudit(event))
}

func (s *ecommerceCatalogStore) CompareAndSwapEcommerceSkill(key, previous, next string) (bool, error) {
	result, err := s.repo.CompareAndSwapEcommerceSkill(key, previous, next)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) ConvertEcommerceProjectRounds(userID, projectID string, expectedRevision int64) (*model.EcommerceProject, int, error) {
	result, count, err := s.repo.ConvertEcommerceProjectRounds(userID, projectID, expectedRevision)
	return result, count, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) CreateEcommerceKnowledgeEntry(entry *model.EcommerceKnowledgeEntry) error {
	return ecommerceCatalogStoreError(s.repo.CreateEcommerceKnowledgeEntry(entry))
}

func (s *ecommerceCatalogStore) CreateEcommerceKnowledgeSource(source *model.EcommerceKnowledgeSource) error {
	return ecommerceCatalogStoreError(s.repo.CreateEcommerceKnowledgeSource(source))
}

func (s *ecommerceCatalogStore) CreateEcommerceProject(project *model.EcommerceProject) error {
	return ecommerceCatalogStoreError(s.repo.CreateEcommerceProject(project))
}

func (s *ecommerceCatalogStore) CreateEcommerceRecommendation(item *model.EcommerceCreativeRecommendation) error {
	return ecommerceCatalogStoreError(s.repo.CreateEcommerceRecommendation(item))
}

func (s *ecommerceCatalogStore) DeleteEcommerceProjects(userID string, ids []string, all bool, expectedTotal int64) (int64, error) {
	result, err := s.repo.DeleteEcommerceProjects(userID, ids, all, expectedTotal)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceDirectionsTask(userID, projectID string, since time.Time) (*catalogapp.TaskFacts, error) {
	result, err := s.repo.EcommerceDirectionsTask(userID, projectID, since)
	if err != nil {
		return nil, ecommerceCatalogStoreError(err)
	}
	if result == nil {
		return nil, catalogapp.ErrUnavailable
	}
	return &catalogapp.TaskFacts{ID: result.ID, Type: result.Type, Status: result.Status, InputJSON: result.InputJSON}, nil
}

func (s *ecommerceCatalogStore) EcommerceKnowledgeCounts() (int64, int64, error) {
	result, count, err := s.repo.EcommerceKnowledgeCounts()
	return result, count, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceKnowledgeCoverage() (map[string]int64, int64, error) {
	result, count, err := s.repo.EcommerceKnowledgeCoverage()
	return result, count, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceKnowledgeDomainCoverage() (map[string]int64, error) {
	result, err := s.repo.EcommerceKnowledgeDomainCoverage()
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceKnowledgeDomainStatusCounts(sourcePrefix string) (map[string]map[string]int64, error) {
	result, err := s.repo.EcommerceKnowledgeDomainStatusCounts(sourcePrefix)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceKnowledgeEntryByID(id string) (*model.EcommerceKnowledgeEntry, error) {
	result, err := s.repo.EcommerceKnowledgeEntryByID(id)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceKnowledgeEntryExists(hash string) (bool, error) {
	result, err := s.repo.EcommerceKnowledgeEntryExists(hash)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceKnowledgeEntryPage(keyword, status string, page, limit int) ([]model.EcommerceKnowledgeEntry, int64, error) {
	result, count, err := s.repo.EcommerceKnowledgeEntryPage(keyword, status, page, limit)
	return result, count, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceKnowledgeSource(id string) (*model.EcommerceKnowledgeSource, error) {
	result, err := s.repo.EcommerceKnowledgeSource(id)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceKnowledgeSourceEntryCount(sourceID, commit string) (int64, error) {
	result, err := s.repo.EcommerceKnowledgeSourceEntryCount(sourceID, commit)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceKnowledgeSources() ([]model.EcommerceKnowledgeSource, error) {
	result, err := s.repo.EcommerceKnowledgeSources()
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceKnowledgeStatusCounts() (map[string]int64, error) {
	result, err := s.repo.EcommerceKnowledgeStatusCounts()
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceProject(userID, id string) (*model.EcommerceProject, error) {
	result, err := s.repo.EcommerceProject(userID, id)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceProjectPage(userID string, page, pageSize int) ([]model.EcommerceProject, int64, error) {
	result, count, err := s.repo.EcommerceProjectPage(userID, page, pageSize)
	return result, count, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceProjects(userID string) ([]model.EcommerceProject, error) {
	result, err := s.repo.EcommerceProjects(userID)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceRecommendation(userID, id string) (*model.EcommerceCreativeRecommendation, error) {
	result, err := s.repo.EcommerceRecommendation(userID, id)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceRound(userID, projectID, roundID string) (*model.EcommerceRound, error) {
	result, err := s.repo.EcommerceRound(userID, projectID, roundID)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceRoundCount(userID, projectID string) (int64, error) {
	result, err := s.repo.EcommerceRoundCount(userID, projectID)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceRoundCoverTaskIDs(userID, projectID string, limit int) ([]string, error) {
	result, err := s.repo.EcommerceRoundCoverTaskIDs(userID, projectID, limit)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceRoundPage(userID, projectID string, limit, before int) ([]model.EcommerceRound, int64, error) {
	result, count, err := s.repo.EcommerceRoundPage(userID, projectID, limit, before)
	return result, count, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) EcommerceRoundStats(userID, projectID string) (int64, int64, error) {
	result, count, err := s.repo.EcommerceRoundStats(userID, projectID)
	return result, count, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) InsertEcommerceKnowledgeEntries(entries []model.EcommerceKnowledgeEntry) (int64, error) {
	result, err := s.repo.InsertEcommerceKnowledgeEntries(entries)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) InsertEcommerceKnowledgeSources(sources []model.EcommerceKnowledgeSource) (int64, error) {
	result, err := s.repo.InsertEcommerceKnowledgeSources(sources)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) ResourceForUser(userID string, id string) (*model.Resource, error) {
	result, err := s.repo.ResourceForUser(userID, id)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) ReviewEcommerceKnowledgeEntry(id, status string) error {
	return ecommerceCatalogStoreError(s.repo.ReviewEcommerceKnowledgeEntry(id, status))
}

func (s *ecommerceCatalogStore) SaveEcommerceProject(project *model.EcommerceProject, expectedRevision int64) error {
	return ecommerceCatalogStoreError(s.repo.SaveEcommerceProject(project, expectedRevision))
}

func (s *ecommerceCatalogStore) SaveEcommerceProjectRounds(project *model.EcommerceProject, expectedRevision int64, opts catalogapp.RoundsSaveOptions) error {
	return ecommerceCatalogStoreError(s.repo.SaveEcommerceProjectRounds(project, expectedRevision, repository.EcommerceRoundsSaveOptions{RoundMode: opts.RoundMode, AdvanceRound: opts.AdvanceRound, ActiveRoundID: opts.ActiveRoundID}))
}

func (s *ecommerceCatalogStore) SaveSystemSetting(setting *model.SystemSetting) error {
	return ecommerceCatalogStoreError(s.repo.SaveSystemSetting(setting))
}

func (s *ecommerceCatalogStore) SelectEcommerceRecommendationDirection(userID, id, directionID string) error {
	return ecommerceCatalogStoreError(s.repo.SelectEcommerceRecommendationDirection(userID, id, directionID))
}

func (s *ecommerceCatalogStore) SetEcommerceKnowledgeSourceStatus(id, status string) error {
	return ecommerceCatalogStoreError(s.repo.SetEcommerceKnowledgeSourceStatus(id, status))
}

func (s *ecommerceCatalogStore) SystemSettingOptional(key string) (*model.SystemSetting, error) {
	result, err := s.repo.SystemSettingOptional(key)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) SystemSettingsWithPrefix(prefix string, limit int) ([]model.SystemSetting, error) {
	result, err := s.repo.SystemSettingsWithPrefix(prefix, limit)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) TaskForUser(userID string, id string) (*catalogapp.TaskFacts, error) {
	result, err := s.repo.TaskForUser(userID, id)
	if err != nil {
		return nil, ecommerceCatalogStoreError(err)
	}
	if result == nil {
		return nil, catalogapp.ErrUnavailable
	}
	return &catalogapp.TaskFacts{ID: result.ID, Type: result.Type, Status: result.Status, InputJSON: result.InputJSON}, nil
}

func (s *ecommerceCatalogStore) UpdateBuiltinEcommerceKnowledgeEntry(id, expectedHash string, entry *model.EcommerceKnowledgeEntry) (bool, error) {
	result, err := s.repo.UpdateBuiltinEcommerceKnowledgeEntry(id, expectedHash, entry)
	return result, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) UpdateBuiltinEcommerceKnowledgeSource(source *model.EcommerceKnowledgeSource) error {
	return ecommerceCatalogStoreError(s.repo.UpdateBuiltinEcommerceKnowledgeSource(source))
}

func (s *ecommerceCatalogStore) UpdateEcommerceRoundImage(userID, projectID, roundID, imageID string, update catalogapp.RoundImageUpdate) (*model.EcommerceRound, bool, error) {
	result, count, err := s.repo.UpdateEcommerceRoundImage(userID, projectID, roundID, imageID, repository.EcommerceRoundImageUpdate{ExpectedVersion: update.ExpectedVersion, Image: update.Image, Remove: update.Remove})
	return result, count, ecommerceCatalogStoreError(err)
}

func (s *ecommerceCatalogStore) UpsertEcommerceKnowledgeEntry(entry *model.EcommerceKnowledgeEntry) error {
	return ecommerceCatalogStoreError(s.repo.UpsertEcommerceKnowledgeEntry(entry))
}

func (s *ecommerceCatalogStore) UpsertEcommerceKnowledgeSource(source *model.EcommerceKnowledgeSource) error {
	return ecommerceCatalogStoreError(s.repo.UpsertEcommerceKnowledgeSource(source))
}

type ecommerceCatalogSkills struct{ service *skills.Service }

func (s *ecommerceCatalogSkills) SkillDetail(userID, id string) (*catalogapp.SkillDetail, error) {
	item, err := s.service.SkillDetail(userID, id)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, catalogapp.ErrUnavailable
	}
	return &catalogapp.SkillDetail{IsAdded: item.IsAdded, Status: item.Status, VersionID: item.VersionID, ContentHash: item.ContentHash, SkillName: item.SkillName}, nil
}
func (s *ecommerceCatalogSkills) SkillPackageFile(userID, id, path string) (*catalogapp.SkillFile, error) {
	item, err := s.service.SkillPackageFile(userID, id, path)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, catalogapp.ErrUnavailable
	}
	return &catalogapp.SkillFile{Content: item.Content, Binary: item.Binary}, nil
}
func (s *ecommerceCatalogSkills) SkillPackageFiles(userID, id string) ([]catalogapp.SkillPath, error) {
	items, err := s.service.SkillPackageFiles(userID, id)
	if err != nil {
		return nil, err
	}
	result := make([]catalogapp.SkillPath, len(items))
	for i, item := range items {
		result[i] = catalogapp.SkillPath{Path: item.Path}
	}
	return result, nil
}
func (s *ecommerceCatalogSkills) DiscoverGitHubSkills(ctx context.Context, userID string, req catalogapp.SkillDiscoverRequest) (*catalogapp.SkillDiscovery, error) {
	item, err := s.service.DiscoverGitHubSkills(ctx, userID, skills.SkillGitHubDiscoverRequest{URL: req.URL, Ref: req.Ref, Subdir: req.Subdir})
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, catalogapp.ErrUnavailable
	}
	result := &catalogapp.SkillDiscovery{SourceURL: item.SourceURL, SourceRef: item.SourceRef, SourceCommit: item.SourceCommit, Skills: make([]catalogapp.SkillCandidate, len(item.Skills))}
	for i, candidate := range item.Skills {
		result.Skills[i] = catalogapp.SkillCandidate{Name: candidate.Name, Subdir: candidate.Subdir}
	}
	return result, nil
}

func (s *ecommerceCatalogStore) BuiltinKnowledgeDomainStatusCounts(prefix string) (json.RawMessage, error) {
	counts, err := s.repo.EcommerceKnowledgeDomainStatusCounts(prefix)
	if err != nil {
		return nil, ecommerceCatalogStoreError(err)
	}
	return json.Marshal(counts)
}
