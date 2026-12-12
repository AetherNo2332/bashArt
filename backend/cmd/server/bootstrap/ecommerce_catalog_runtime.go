package bootstrap

import (
	"context"
	"encoding/json"
	"errors"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/ecommerceagent"
	catalogapp "yingce/backend/internal/ecommercecatalog/application"
	catalogstore "yingce/backend/internal/ecommercecatalog/store"
	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

var _ ecommerceagent.CreativeProjectPort = (*catalogapp.Runtime)(nil)
var _ ecommerceagent.CreativeKnowledgePort = (*catalogapp.Runtime)(nil)
var _ ecommerceagent.CreativeDirectionPort = (*catalogapp.Runtime)(nil)

func newEcommerceCatalogRuntime(repo *repository.Repository, dataDir string, host catalogapp.Host) (*catalogapp.Runtime, error) {
	if repo == nil {
		return nil, catalogapp.ErrUnavailable
	}
	store := catalogstore.New(repo)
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
		return repo.Transaction(func(tx *repository.Repository) error { return fn(catalogstore.New(tx)) })
	})
	return catalogapp.New(catalogapp.Dependencies{Store: store, DataDir: dataDir, Host: host, Knowledge: knowledge,
		Tx: func(fn func(catalogapp.StoreTxPort) error) error {
			return repo.Transaction(func(tx *repository.Repository) error { return fn(catalogstore.New(tx)) })
		},
		BootstrapTx: func(fn func(ecommerceknowledge.BootstrapStoreTxPort) error) error {
			return repo.Transaction(func(tx *repository.Repository) error { return fn(catalogstore.New(tx)) })
		},
	})
}

// ecommerceCatalogStoreError keeps the existing bootstrap error-mapping test on
// the domain store's mapping.
func ecommerceCatalogStoreError(err error) error { return catalogstore.MapError(err) }

// ecommerceCatalogSkills projects the shared skills service into the catalog
// skill port; it stays in the composition layer because it carries no
// persistence translation.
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
