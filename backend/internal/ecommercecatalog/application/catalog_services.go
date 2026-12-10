package application

import (
	"context"

	"fmt"
	"io"
	"strings"

	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Runtime) EcommerceKnowledgeStats() (map[string]any, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.knowledge.Stats()
}

func (s *Runtime) EcommerceKnowledgeEntryPage(actor *model.User, keyword, status string, page, limit int) (map[string]any, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.knowledge.EntryPage(actor, keyword, status, page, limit)
}

func (s *Runtime) ReviewEcommerceKnowledgeEntry(actor *model.User, id, status string) error {
	if err := s.Ready(); err != nil {
		return err
	}
	return s.knowledge.ReviewEntry(actor, id, status)
}

func (s *Runtime) SetEcommerceKnowledgeSourceEnabled(actor *model.User, id string, enabled bool) error {
	if err := s.Ready(); err != nil {
		return err
	}
	return s.knowledge.SetSourceEnabled(actor, id, enabled)
}

func (s *Runtime) SyncEcommerceKnowledge(ctx context.Context, actor *model.User) (map[string]any, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.knowledge.Sync(ctx, actor)
}

// EcommerceKnowledgeBundleReport stays an alias so cmd/server bootstrapping
// keeps one stable report contract while the domain package owns installation.
type EcommerceKnowledgeBundleReport = ecommerceknowledge.BundleReport

const ecommerceKnowledgeBundleReceiptKey = ecommerceknowledge.BundleReceiptKey

// industryTaxonomySourceID is read by the creative context and tests; the
// catalog owns its value.
const industryTaxonomySourceID = ecommercecatalog.TaxonomySourceID

func (s *Runtime) EnsureBundledEcommerceKnowledge() (*EcommerceKnowledgeBundleReport, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.knowledge.EnsureBundle()
}

// IndustryTaxonomyReport stays an alias so the composition root keeps one
// bootstrap report contract while the domain package owns installation.
type IndustryTaxonomyReport = ecommerceknowledge.IndustryTaxonomyReport

// industryBranchKnowledge feeds the per-entry editorial bootstrap that stays
// in this package; the catalog owns the shipped rows.
func industryBranchKnowledge() []model.EcommerceKnowledgeEntry {
	return ecommercecatalog.IndustryBranchKnowledgeEntries()
}

func (s *Runtime) EnsureIndustryTaxonomyKnowledge() (*IndustryTaxonomyReport, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.knowledge.EnsureIndustryTaxonomy()
}

func (s *Runtime) EcommerceIndustryCoverage() (map[string]any, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.knowledge.IndustryCoverage()
}

func (s *Runtime) EcommerceIndustryCategories(actor *model.User, parent, query string, page, limit int) (map[string]any, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.knowledge.IndustryCategories(actor, parent, query, page, limit)
}

func (s *Runtime) EcommerceDownloadResources(userID string, ids []string) ([]model.Resource, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.downloads.Resources(userID, ids)
}

func (s *Runtime) WriteEcommerceDownload(ctx context.Context, userID string, files []model.Resource, out io.Writer) error {
	if err := s.Ready(); err != nil {
		return err
	}
	return s.downloads.WriteZIP(ctx, userID, files, out)
}

// Ecommerce project DTOs are owned by ecommercecatalog. The aliases keep the
// service facade stable while the app package keeps only orchestration.
type (
	EcommerceReference             = ecommercecatalog.Reference
	EcommerceSku                   = ecommercecatalog.Sku
	EcommerceDraft                 = ecommercecatalog.Draft
	SaveEcommerceProjectRequest    = ecommercecatalog.SaveProjectRequest
	DeleteEcommerceProjectsRequest = ecommercecatalog.DeleteProjectsRequest
)

// EcommerceSkillPrompt reads only installed, active skills owned by this user.
func (s *Runtime) EcommerceSkillPrompt(userID string, ids []string) (string, error) {
	if err := s.Ready(); err != nil {
		return "", err
	}
	if len(ids) > 8 {
		return "", kernel.BadAuthRequest("每轮最多选择 8 个 Skills")
	}
	seen := make(map[string]bool, len(ids))
	parts := make([]string, 0, len(ids))
	total := 0
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return "", kernel.BadAuthRequest("技能 ID 不能为空或重复")
		}
		seen[id] = true
		skill, err := s.host.Skills.SkillDetail(userID, id)
		if err != nil {
			return "", err
		}
		if skill == nil {
			return "", ErrUnavailable
		}
		if !skill.IsAdded || skill.Status != 1 {
			return "", kernel.BadAuthRequest("只能使用已安装且启用的技能")
		}
		file, err := s.host.Skills.SkillPackageFile(userID, id, "SKILL.md")
		if err != nil {
			return "", err
		}
		body, err := s.ecommerceSkillContext(userID, id, file)
		if err != nil {
			return "", err
		}
		latest, err := s.host.Skills.SkillDetail(userID, id)
		if err != nil {
			return "", err
		}
		if latest == nil {
			return "", ErrUnavailable
		}
		if !latest.IsAdded || latest.Status != 1 || latest.VersionID != skill.VersionID || latest.ContentHash != skill.ContentHash {
			return "", conflict("技能在读取时已更新，请重新策划")
		}
		total += len(body)
		if total > 32000 {
			return "", kernel.BadAuthRequest("所选技能正文超过策划上下文上限，请减少选择")
		}
		parts = append(parts, fmt.Sprintf("技能 %q（版本 %s）：\n%s", skill.SkillName, skill.VersionID, body))
	}
	return strings.Join(parts, "\n\n"), nil
}
