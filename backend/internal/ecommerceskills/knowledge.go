package ecommerceskills

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/model"
)

// ManagedKnowledgeEntries builds the shipped KB15-KB17 entries from the
// reviewed managed catalog. They are creative methods, not SKU facts or current
// platform policy; the bootstrap copies them into the database so an
// administrator can disable or reject each source.
func ManagedKnowledgeEntries() []model.EcommerceKnowledgeEntry {
	var entries []model.EcommerceKnowledgeEntry
	for _, skill := range ManagedCatalog() {
		category := "general"
		if len(skill.Categories) == 1 {
			category = skill.Categories[0]
		}
		tags, _ := json.Marshal(append(append([]string{}, skill.Terms...), skill.Name, skill.ID))
		platforms, _ := json.Marshal(skill.Platforms)
		for _, part := range []struct{ domain, title, kind, guidance string }{
			{"KB15", "执行方法", "skill_method", skill.Method},
			{"KB16", "图片执行", "prompt_pattern", skill.ImageRule},
			{"KB17", "交付核对", "quality_rule", skill.Review},
		} {
			content, _ := json.Marshal(map[string]string{"guidance": part.guidance, "skillId": skill.ID, "sourceCommit": skill.SourceCommit, "scope": "reviewed creative method; not SKU facts or current platform policy"})
			entries = append(entries, model.EcommerceKnowledgeEntry{ID: strings.ToLower(part.domain) + "-" + skill.ID, SourceID: ecommerceknowledge.BuiltinSourceID(part.domain), KnowledgeDomain: part.domain, KnowledgeType: part.kind, Title: skill.Name + " · " + part.title, ContentJSON: string(content), Category: category, PlatformsJSON: string(platforms), TagsJSON: string(tags), SourceURL: skill.SourceURL, SourceCommit: skill.SourceCommit, Version: strings.ToLower(part.domain) + "-v1-20261101", License: skill.License, TrustLevel: "first_party", ReviewStatus: "approved"})
		}
	}
	return entries
}
