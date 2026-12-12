package ecommerceagent

import (
	"encoding/json"
	"slices"
	"strings"

	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/ecommerceskills"
	"yingce/backend/internal/model"
)

// KnowledgeSkillEnabled applies the managed-skill policy to one shipped
// knowledge entry. A disabled skill removes its KB15-KB17 entries; an entry
// without a skill id is always allowed.
func KnowledgeSkillEnabled(entry model.EcommerceKnowledgeEntry, policy map[string]bool, req DirectionsRequest) bool {
	var data struct {
		SkillID string `json:"skillId"`
	}
	if json.Unmarshal([]byte(entry.ContentJSON), &data) != nil || data.SkillID == "" {
		return true
	}
	enabled, exists := policy[data.SkillID]
	if exists && !enabled {
		return false
	}
	for _, skill := range ecommerceskills.ManagedCatalog() {
		if skill.ID != data.SkillID {
			continue
		}
		return knowledgeSkillMatches(skill, req)
	}
	return false
}

func knowledgeSkillMatches(skill ecommerceskills.ManagedSkill, req DirectionsRequest) bool {
	if len(skill.RootIDs) > 0 {
		root := ecommercecatalog.ResolveProduct(req.Category, req.ProductName).Node.RootID
		if !slices.Contains(skill.RootIDs, root) {
			return false
		}
	}
	if len(skill.Types) > 0 && req.ImageType != "" && !slices.Contains(skill.Types, req.ImageType) {
		return false
	}
	if len(skill.Modes) > 0 && !slices.Contains(skill.Modes, req.ReferenceMode) {
		return false
	}
	if skill.NeedsText && (req.ImageType == "white" || req.ImageType == "three-view") {
		return false
	}
	if skill.NeedsSpecs && strings.TrimSpace(req.Specifications) == "" {
		return false
	}
	if skill.RequireTerms {
		text := strings.ToLower(req.Category + " " + req.ProductName + " " + req.Description + " " + req.Instruction)
		for _, term := range skill.Terms {
			if strings.Contains(text, strings.ToLower(term)) {
				return true
			}
		}
		return false
	}
	return true
}
