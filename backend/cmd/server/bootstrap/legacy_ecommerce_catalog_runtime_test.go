package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"testing"
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/ecommercecatalog"
	catalogapp "yingce/backend/internal/ecommercecatalog/application"
	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/ecommerceskills"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

type ecommerceCatalogTestStore struct{ repo *repository.Repository }

var _ catalogapp.Store = (*ecommerceCatalogTestStore)(nil)
var _ catalogapp.StoreTxPort = (*ecommerceCatalogTestStore)(nil)
var _ ecommerceknowledge.Store = (*ecommerceCatalogTestStore)(nil)
var _ ecommerceknowledge.BootstrapStoreTxPort = (*ecommerceCatalogTestStore)(nil)

type ecommerceCatalogTestError struct{ cause, target error }

func (e *ecommerceCatalogTestError) Error() string { return e.cause.Error() }
func (e *ecommerceCatalogTestError) Unwrap() error { return e.cause }
func (e *ecommerceCatalogTestError) Is(target error) bool {
	return target == e.target || ((e.target == catalogapp.ErrNotFound || e.target == ecommerceknowledge.ErrNotFound) && (target == catalogapp.ErrNotFound || target == ecommerceknowledge.ErrNotFound))
}

type ecommerceCatalogTypedMissing struct{ error }

func (e *ecommerceCatalogTypedMissing) Unwrap() error { return e.error }
func TestEcommerceCatalogStoreErrorPreservesCause(t *testing.T) {
	original := &ecommerceCatalogTypedMissing{error: gorm.ErrRecordNotFound}
	mapped := ecommerceCatalogTestStoreError(original)
	if mapped.Error() != original.Error() || errors.Unwrap(mapped) != original {
		t.Fatal("original message/cause changed")
	}
	for _, target := range []error{catalogapp.ErrNotFound, ecommerceknowledge.ErrNotFound, gorm.ErrRecordNotFound, original} {
		if !errors.Is(mapped, target) {
			t.Fatalf("lost identity %v", target)
		}
	}
	var typed *ecommerceCatalogTypedMissing
	if !errors.As(mapped, &typed) || typed != original {
		t.Fatal("lost typed cause")
	}
	unrelated := errors.New("database unavailable")
	if ecommerceCatalogTestStoreError(unrelated) != unrelated {
		t.Fatal("unrelated error replaced")
	}
}
func ecommerceCatalogTestStoreError(err error) error {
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
	return &ecommerceCatalogTestError{cause: err, target: target}
}

func newEcommerceCatalogTestRuntime(repo *repository.Repository, dataDir string, host catalogapp.Host) (*catalogapp.Runtime, error) {
	if repo == nil {
		return nil, catalogapp.ErrUnavailable
	}
	store := &ecommerceCatalogTestStore{repo: repo}
	if host.Skills == nil {
		host.Skills = &ecommerceCatalogTestSkills{service: skills.New(repo, dataDir, host.RunLoop)}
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
		return repo.Transaction(func(tx *repository.Repository) error { return fn(&ecommerceCatalogTestStore{repo: tx}) })
	})
	return catalogapp.New(catalogapp.Dependencies{Store: store, DataDir: dataDir, Host: host, Knowledge: knowledge,
		Tx: func(fn func(catalogapp.StoreTxPort) error) error {
			return repo.Transaction(func(tx *repository.Repository) error { return fn(&ecommerceCatalogTestStore{repo: tx}) })
		},
		BootstrapTx: func(fn func(ecommerceknowledge.BootstrapStoreTxPort) error) error {
			return repo.Transaction(func(tx *repository.Repository) error { return fn(&ecommerceCatalogTestStore{repo: tx}) })
		},
	})
}
func (s *ecommerceCatalogTestStore) AppendAdminAudit(event *model.AdminAuditEvent) error {
	return ecommerceCatalogTestStoreError(s.repo.AppendAdminAudit(event))
}

func (s *ecommerceCatalogTestStore) CompareAndSwapEcommerceSkill(key, previous, next string) (bool, error) {
	result, err := s.repo.CompareAndSwapEcommerceSkill(key, previous, next)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) ConvertEcommerceProjectRounds(userID, projectID string, expectedRevision int64) (*model.EcommerceProject, int, error) {
	result, count, err := s.repo.ConvertEcommerceProjectRounds(userID, projectID, expectedRevision)
	return result, count, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) CreateEcommerceKnowledgeEntry(entry *model.EcommerceKnowledgeEntry) error {
	return ecommerceCatalogTestStoreError(s.repo.CreateEcommerceKnowledgeEntry(entry))
}

func (s *ecommerceCatalogTestStore) CreateEcommerceKnowledgeSource(source *model.EcommerceKnowledgeSource) error {
	return ecommerceCatalogTestStoreError(s.repo.CreateEcommerceKnowledgeSource(source))
}

func (s *ecommerceCatalogTestStore) CreateEcommerceProject(project *model.EcommerceProject) error {
	return ecommerceCatalogTestStoreError(s.repo.CreateEcommerceProject(project))
}

func (s *ecommerceCatalogTestStore) CreateEcommerceRecommendation(item *model.EcommerceCreativeRecommendation) error {
	return ecommerceCatalogTestStoreError(s.repo.CreateEcommerceRecommendation(item))
}

func (s *ecommerceCatalogTestStore) DeleteEcommerceProjects(userID string, ids []string, all bool, expectedTotal int64) (int64, error) {
	result, err := s.repo.DeleteEcommerceProjects(userID, ids, all, expectedTotal)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceDirectionsTask(userID, projectID string, since time.Time) (*catalogapp.TaskFacts, error) {
	result, err := s.repo.EcommerceDirectionsTask(userID, projectID, since)
	if err != nil {
		return nil, ecommerceCatalogTestStoreError(err)
	}
	if result == nil {
		return nil, catalogapp.ErrUnavailable
	}
	return &catalogapp.TaskFacts{ID: result.ID, Type: result.Type, Status: result.Status, InputJSON: result.InputJSON}, nil
}

func (s *ecommerceCatalogTestStore) EcommerceKnowledgeCounts() (int64, int64, error) {
	result, count, err := s.repo.EcommerceKnowledgeCounts()
	return result, count, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceKnowledgeCoverage() (map[string]int64, int64, error) {
	result, count, err := s.repo.EcommerceKnowledgeCoverage()
	return result, count, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceKnowledgeDomainCoverage() (map[string]int64, error) {
	result, err := s.repo.EcommerceKnowledgeDomainCoverage()
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceKnowledgeDomainStatusCounts(sourcePrefix string) (map[string]map[string]int64, error) {
	result, err := s.repo.EcommerceKnowledgeDomainStatusCounts(sourcePrefix)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceKnowledgeEntryByID(id string) (*model.EcommerceKnowledgeEntry, error) {
	result, err := s.repo.EcommerceKnowledgeEntryByID(id)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceKnowledgeEntryExists(hash string) (bool, error) {
	result, err := s.repo.EcommerceKnowledgeEntryExists(hash)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceKnowledgeEntryPage(keyword, status string, page, limit int) ([]model.EcommerceKnowledgeEntry, int64, error) {
	result, count, err := s.repo.EcommerceKnowledgeEntryPage(keyword, status, page, limit)
	return result, count, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceKnowledgeSource(id string) (*model.EcommerceKnowledgeSource, error) {
	result, err := s.repo.EcommerceKnowledgeSource(id)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceKnowledgeSourceEntryCount(sourceID, commit string) (int64, error) {
	result, err := s.repo.EcommerceKnowledgeSourceEntryCount(sourceID, commit)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceKnowledgeSources() ([]model.EcommerceKnowledgeSource, error) {
	result, err := s.repo.EcommerceKnowledgeSources()
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceKnowledgeStatusCounts() (map[string]int64, error) {
	result, err := s.repo.EcommerceKnowledgeStatusCounts()
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceProject(userID, id string) (*model.EcommerceProject, error) {
	result, err := s.repo.EcommerceProject(userID, id)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceProjectPage(userID string, page, pageSize int) ([]model.EcommerceProject, int64, error) {
	result, count, err := s.repo.EcommerceProjectPage(userID, page, pageSize)
	return result, count, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceProjects(userID string) ([]model.EcommerceProject, error) {
	result, err := s.repo.EcommerceProjects(userID)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceRecommendation(userID, id string) (*model.EcommerceCreativeRecommendation, error) {
	result, err := s.repo.EcommerceRecommendation(userID, id)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceRound(userID, projectID, roundID string) (*model.EcommerceRound, error) {
	result, err := s.repo.EcommerceRound(userID, projectID, roundID)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceRoundCount(userID, projectID string) (int64, error) {
	result, err := s.repo.EcommerceRoundCount(userID, projectID)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceRoundCoverTaskIDs(userID, projectID string, limit int) ([]string, error) {
	result, err := s.repo.EcommerceRoundCoverTaskIDs(userID, projectID, limit)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceRoundPage(userID, projectID string, limit, before int) ([]model.EcommerceRound, int64, error) {
	result, count, err := s.repo.EcommerceRoundPage(userID, projectID, limit, before)
	return result, count, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) EcommerceRoundStats(userID, projectID string) (int64, int64, error) {
	result, count, err := s.repo.EcommerceRoundStats(userID, projectID)
	return result, count, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) InsertEcommerceKnowledgeEntries(entries []model.EcommerceKnowledgeEntry) (int64, error) {
	result, err := s.repo.InsertEcommerceKnowledgeEntries(entries)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) InsertEcommerceKnowledgeSources(sources []model.EcommerceKnowledgeSource) (int64, error) {
	result, err := s.repo.InsertEcommerceKnowledgeSources(sources)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) ResourceForUser(userID string, id string) (*model.Resource, error) {
	result, err := s.repo.ResourceForUser(userID, id)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) ReviewEcommerceKnowledgeEntry(id, status string) error {
	return ecommerceCatalogTestStoreError(s.repo.ReviewEcommerceKnowledgeEntry(id, status))
}

func (s *ecommerceCatalogTestStore) SaveEcommerceProject(project *model.EcommerceProject, expectedRevision int64) error {
	return ecommerceCatalogTestStoreError(s.repo.SaveEcommerceProject(project, expectedRevision))
}

func (s *ecommerceCatalogTestStore) SaveEcommerceProjectRounds(project *model.EcommerceProject, expectedRevision int64, opts catalogapp.RoundsSaveOptions) error {
	return ecommerceCatalogTestStoreError(s.repo.SaveEcommerceProjectRounds(project, expectedRevision, repository.EcommerceRoundsSaveOptions{RoundMode: opts.RoundMode, AdvanceRound: opts.AdvanceRound, ActiveRoundID: opts.ActiveRoundID}))
}

func (s *ecommerceCatalogTestStore) SaveSystemSetting(setting *model.SystemSetting) error {
	return ecommerceCatalogTestStoreError(s.repo.SaveSystemSetting(setting))
}

func (s *ecommerceCatalogTestStore) SelectEcommerceRecommendationDirection(userID, id, directionID string) error {
	return ecommerceCatalogTestStoreError(s.repo.SelectEcommerceRecommendationDirection(userID, id, directionID))
}

func (s *ecommerceCatalogTestStore) SetEcommerceKnowledgeSourceStatus(id, status string) error {
	return ecommerceCatalogTestStoreError(s.repo.SetEcommerceKnowledgeSourceStatus(id, status))
}

func (s *ecommerceCatalogTestStore) SystemSettingOptional(key string) (*model.SystemSetting, error) {
	result, err := s.repo.SystemSettingOptional(key)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) SystemSettingsWithPrefix(prefix string, limit int) ([]model.SystemSetting, error) {
	result, err := s.repo.SystemSettingsWithPrefix(prefix, limit)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) TaskForUser(userID string, id string) (*catalogapp.TaskFacts, error) {
	result, err := s.repo.TaskForUser(userID, id)
	if err != nil {
		return nil, ecommerceCatalogTestStoreError(err)
	}
	if result == nil {
		return nil, catalogapp.ErrUnavailable
	}
	return &catalogapp.TaskFacts{ID: result.ID, Type: result.Type, Status: result.Status, InputJSON: result.InputJSON}, nil
}

func (s *ecommerceCatalogTestStore) UpdateBuiltinEcommerceKnowledgeEntry(id, expectedHash string, entry *model.EcommerceKnowledgeEntry) (bool, error) {
	result, err := s.repo.UpdateBuiltinEcommerceKnowledgeEntry(id, expectedHash, entry)
	return result, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) UpdateBuiltinEcommerceKnowledgeSource(source *model.EcommerceKnowledgeSource) error {
	return ecommerceCatalogTestStoreError(s.repo.UpdateBuiltinEcommerceKnowledgeSource(source))
}

func (s *ecommerceCatalogTestStore) UpdateEcommerceRoundImage(userID, projectID, roundID, imageID string, update catalogapp.RoundImageUpdate) (*model.EcommerceRound, bool, error) {
	result, count, err := s.repo.UpdateEcommerceRoundImage(userID, projectID, roundID, imageID, repository.EcommerceRoundImageUpdate{ExpectedVersion: update.ExpectedVersion, Image: update.Image, Remove: update.Remove})
	return result, count, ecommerceCatalogTestStoreError(err)
}

func (s *ecommerceCatalogTestStore) UpsertEcommerceKnowledgeEntry(entry *model.EcommerceKnowledgeEntry) error {
	return ecommerceCatalogTestStoreError(s.repo.UpsertEcommerceKnowledgeEntry(entry))
}

func (s *ecommerceCatalogTestStore) UpsertEcommerceKnowledgeSource(source *model.EcommerceKnowledgeSource) error {
	return ecommerceCatalogTestStoreError(s.repo.UpsertEcommerceKnowledgeSource(source))
}

type ecommerceCatalogTestSkills struct{ service *skills.Service }

func (s *ecommerceCatalogTestSkills) SkillDetail(userID, id string) (*catalogapp.SkillDetail, error) {
	item, err := s.service.SkillDetail(userID, id)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, catalogapp.ErrUnavailable
	}
	return &catalogapp.SkillDetail{IsAdded: item.IsAdded, Status: item.Status, VersionID: item.VersionID, ContentHash: item.ContentHash, SkillName: item.SkillName}, nil
}
func (s *ecommerceCatalogTestSkills) SkillPackageFile(userID, id, path string) (*catalogapp.SkillFile, error) {
	item, err := s.service.SkillPackageFile(userID, id, path)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, catalogapp.ErrUnavailable
	}
	return &catalogapp.SkillFile{Content: item.Content, Binary: item.Binary}, nil
}
func (s *ecommerceCatalogTestSkills) SkillPackageFiles(userID, id string) ([]catalogapp.SkillPath, error) {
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
func (s *ecommerceCatalogTestSkills) DiscoverGitHubSkills(ctx context.Context, userID string, req catalogapp.SkillDiscoverRequest) (*catalogapp.SkillDiscovery, error) {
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

func injectEcommerceCatalogTestRuntime(t *testing.T, s *Host) {
	t.Helper()
	runtime, err := newEcommerceCatalogTestRuntime(s.repo, s.dataDir, catalogapp.Host{
		RequireFeature: func() error { return s.Platform().RequireFeature(FeatureEcommerce) }, RequireAdmin: s.RequireAdmin, OpenResource: s.OpenResource, RunLoop: s.Process.GoLoop,
		RetrieveKnowledge: func(raw json.RawMessage) (*catalogapp.KnowledgeRetrieval, error) {
			if s.EcommerceCreativeApplication == nil {
				return nil, catalogapp.ErrUnavailable
			}
			var req ecommerceagent.DirectionsRequest
			if err := json.Unmarshal(raw, &req); err != nil {
				return nil, err
			}
			result, err := s.EcommerceCreativeApplication.RetrieveKnowledge(req)
			if err != nil {
				return nil, err
			}
			if result == nil {
				return nil, catalogapp.ErrUnavailable
			}
			return &catalogapp.KnowledgeRetrieval{Category: result.Category, Selected: result.Selected, SourcesBlocked: result.SourcesBlocked}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.EcommerceCatalogRuntime = runtime
}

const industryTaxonomySourceID = ecommercecatalog.TaxonomySourceID
const ecommerceKnowledgeBundleReceiptKey = ecommerceknowledge.BundleReceiptKey
const ecommerceInstalledPrefix = ecommerceskills.InstalledPrefix

var ecommerceBuiltinSourceSpecs = ecommerceknowledge.BuiltinSourceSpecs
var ecommerceBuiltinSourceID = ecommerceknowledge.BuiltinSourceID
var ecommerceBuiltinKnowledgeEntries = catalogapp.BuiltinKnowledgeEntries
var ecommerceBuiltinKnowledgeFallback = catalogapp.BuiltinKnowledgeFallback
var ecommerceKnowledgeContentHash = ecommerceknowledge.ContentHash
var ecommerceKnowledgeVersionNewer = ecommerceknowledge.VersionNewer
var ecommerceRecommendationSignature = catalogapp.RecommendationSignature
var ecommerceKnowledgeContentType = ecommerceagent.KnowledgeContentType

type ecommerceInstalledSkill = ecommerceskills.InstalledSkill

func (s *ecommerceCatalogTestStore) BuiltinKnowledgeDomainStatusCounts(prefix string) (json.RawMessage, error) {
	counts, err := s.repo.EcommerceKnowledgeDomainStatusCounts(prefix)
	if err != nil {
		return nil, ecommerceCatalogTestStoreError(err)
	}
	return json.Marshal(counts)
}

type ecommerceStoredDirection = ecommerceagent.StoredDirection
type ecommerceDirectionSeed = ecommerceagent.DirectionSeed

// Legacy test DTO names point directly to their domain owners. These aliases
// are deliberately test-only; production consumers use the owner packages.
type (
	EcommerceCreativeOptions            = ecommercecatalog.CreativeOptions
	EcommerceReference                  = ecommercecatalog.Reference
	EcommerceSku                        = ecommercecatalog.Sku
	SaveEcommerceProjectRequest         = ecommercecatalog.SaveProjectRequest
	DeleteEcommerceProjectsRequest      = ecommercecatalog.DeleteProjectsRequest
	EcommerceRoundView                  = ecommercecatalog.RoundView
	EcommerceRoundPageResult            = ecommercecatalog.RoundPageResult
	EcommerceRoundConversion            = ecommercecatalog.RoundConversion
	EcommerceRoundImageUpdateRequest    = ecommercecatalog.RoundImageUpdateRequest
	EcommerceCreativeDirectionsRequest  = ecommerceagent.DirectionsRequest
	EcommerceAgentModelSelection        = ecommerceagent.AgentModelSelection
	EcommerceCreativeDirection          = ecommerceagent.Direction
	EcommerceKnowledgeEvidence          = ecommerceagent.KnowledgeEvidence
	EcommerceCreativeDirectionsResponse = ecommerceagent.DirectionsResponse
	EcommerceCreativeDirectionSelection = ecommerceagent.DirectionSelection
	EcommerceManagedSkill               = catalogapp.EcommerceManagedSkill
	EcommerceKnowledgeBootstrapReport   = ecommerceknowledge.BootstrapReport
	EcommerceKnowledgeBundleReport      = ecommerceknowledge.BundleReport
	IndustryTaxonomyReport              = ecommerceknowledge.IndustryTaxonomyReport
)

const EcommerceSkillMaxBytes = ecommerceskills.MaxPackageBytes
