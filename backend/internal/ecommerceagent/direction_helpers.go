package ecommerceagent

import (
	"strings"

	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/model"
)

// DraftKnowledgeRequest maps a project draft to the direction request used for
// knowledge retrieval and planning.
func DraftKnowledgeRequest(draft ecommercecatalog.Draft) DirectionsRequest {
	return DirectionsRequest{
		ProductName: draft.ProductName, Category: draft.Category, Description: draft.Description,
		Claims: draft.Claims, Materials: draft.Materials, Colors: draft.Colors,
		Specifications: draft.Specifications, Platform: draft.Platform, Region: draft.Region,
		Language: draft.Language, ImageType: draft.ImageType, Count: draft.Count,
		Instruction: draft.Instruction, Style: draft.Style, StylePrompt: draft.StylePrompt,
		ReferenceMode: draft.ReferenceMode, Distribution: draft.TypeOptions["distribution"],
	}
}

// EntryDomain resolves the KB domain an entry belongs to.
func EntryDomain(entry model.EcommerceKnowledgeEntry) string {
	if entry.KnowledgeDomain != "" {
		return entry.KnowledgeDomain
	}
	return ecommerceknowledge.DomainFor(entry.KnowledgeType, entry.Category)
}

// KnowledgeIDs lists the ids of the given entries in order.
func KnowledgeIDs(entries []model.EcommerceKnowledgeEntry) []string {
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}
	return ids
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []byte:
		return string(typed)
	default:
		return ""
	}
}

func truncate(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}
