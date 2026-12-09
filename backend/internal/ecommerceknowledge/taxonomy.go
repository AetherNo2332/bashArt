package ecommerceknowledge

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const industryTaxonomyReceiptKey = "ecommerce_industry_taxonomy_receipt"

// IndustryTaxonomyReport reports one batched taxonomy dictionary import.
type IndustryTaxonomyReport struct {
	Shipped          int   `json:"shipped"`
	Inserted         int64 `json:"inserted"`
	AlreadyInstalled bool  `json:"alreadyInstalled"`
}

// EnsureIndustryTaxonomy installs the full industry/category dictionary. It is
// a separate batched import so the 64k-row classification index stays out of
// the small per-entry editorial bootstrap. Existing rows always win.
func (s *Service) EnsureIndustryTaxonomy() (*IndustryTaxonomyReport, error) {
	if s == nil || s.repo == nil || s.tx == nil {
		return nil, kernel.NewAppError(503, "电商知识服务不可用")
	}
	meta := ecommercecatalog.Metadata()
	report := &IndustryTaxonomyReport{Shipped: meta.Nodes}
	receipt, _ := json.Marshal(map[string]string{"commit": meta.Commit})
	installed := func(store Store) (bool, error) {
		row, err := store.SystemSettingOptional(industryTaxonomyReceiptKey)
		return row != nil && row.ValueJSON == string(receipt), err
	}
	if ready, err := installed(s.repo); err != nil {
		return nil, err
	} else if ready {
		report.AlreadyInstalled = true
		return report, nil
	}
	now := time.Now().UTC()
	entries := ecommercecatalog.TaxonomyKnowledgeEntries(now)
	err := s.tx(func(tx Store) error {
		if ready, err := installed(tx); err != nil {
			return err
		} else if ready {
			report.AlreadyInstalled = true
			return nil
		}
		source, err := tx.EcommerceKnowledgeSource(ecommercecatalog.TaxonomySourceID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			source = &model.EcommerceKnowledgeSource{ID: ecommercecatalog.TaxonomySourceID, Name: "Shopify 全行业中英文分类字典", Status: "ready"}
		} else if err != nil {
			return err
		}
		source.URL, source.Repository, source.Commit, source.License, source.Version, source.LastSyncedAt = meta.URL, "Shopify/product-taxonomy", meta.Commit, "MIT", meta.Version, &now
		source.LicenseText = ecommercecatalog.LicenseText()
		if err := tx.UpsertEcommerceKnowledgeSource(source); err != nil {
			return err
		}
		if report.Inserted, err = tx.InsertEcommerceKnowledgeEntries(entries); err != nil {
			return err
		}
		return tx.SaveSystemSetting(&model.SystemSetting{Key: industryTaxonomyReceiptKey, ValueJSON: string(receipt)})
	})
	return report, err
}

// IndustryCoverage reports how much of the shipped dictionary is indexed.
func (s *Service) IndustryCoverage() (map[string]any, error) {
	if s == nil || s.repo == nil {
		return nil, kernel.NewAppError(503, "电商知识服务不可用")
	}
	meta := ecommercecatalog.Metadata()
	count, err := s.repo.EcommerceKnowledgeSourceEntryCount(ecommercecatalog.TaxonomySourceID, meta.Commit)
	if err != nil {
		return nil, err
	}
	return map[string]any{"source": meta, "indexedNodes": count, "industryMethods": len(ecommercecatalog.RootPlaybooks), "specializedAncestors": len(ecommercecatalog.FamilyPlaybooks), "coverageBoundary": "分类目录完整覆盖；创作方法按最近祖先继承，不代表所有叶级品类已逐一生成验收"}, nil
}

// IndustryCategories browses the shipped taxonomy for administrators.
func (s *Service) IndustryCategories(actor *model.User, parent, query string, page, limit int) (map[string]any, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	if len([]rune(query)) > 128 {
		return nil, kernel.BadAuthRequest("分类搜索词过长")
	}
	if parent != "" {
		if _, ok := ecommercecatalog.Lookup(parent); !ok {
			return nil, kernel.BadAuthRequest("分类不存在")
		}
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	rows, total := ecommercecatalog.Browse(parent, strings.TrimSpace(query), page, limit)
	coverage, err := s.IndustryCoverage()
	if err != nil {
		return nil, err
	}
	return map[string]any{"nodes": rows, "total": total, "page": page, "limit": limit, "lineage": ecommercecatalog.Lineage(parent), "coverage": coverage}, nil
}
