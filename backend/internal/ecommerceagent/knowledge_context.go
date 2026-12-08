package ecommerceagent

import (
	"encoding/json"

	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/model"
)

// KnowledgeContext projects selected knowledge entries into the stored
// strategy form: bounded guidance plus the source that proves its provenance.
func KnowledgeContext(entries []model.EcommerceKnowledgeEntry) []map[string]string {
	context := make([]map[string]string, 0, ecommerceknowledge.SelectionLimit)
	for _, entry := range entries {
		if len(context) == ecommerceknowledge.SelectionLimit {
			break
		}
		var content struct {
			Guidance string `json:"guidance"`
		}
		_ = json.Unmarshal([]byte(entry.ContentJSON), &content)
		guidance := []rune(content.Guidance)
		if len(guidance) > 600 {
			guidance = guidance[:600]
		}
		context = append(context, map[string]string{"id": entry.ID, "domain": EntryDomain(entry), "title": entry.Title, "type": entry.KnowledgeType, "content": string(guidance), "source": entry.SourceURL})
	}
	return context
}

// promptKnowledgeRunes caps each entry sent to the model. The stored strategy
// keeps the full context; the prompt only needs the method.
const promptKnowledgeRunes = 320

// PromptKnowledgeContext is the model-facing form of KnowledgeContext: the same
// entries and order, without source URLs and with shorter guidance, so the
// direction and planning prompts stay small and fast to answer.
func PromptKnowledgeContext(entries []model.EcommerceKnowledgeEntry) []map[string]string {
	context := KnowledgeContext(entries)
	for _, item := range context {
		delete(item, "source")
		if guidance := []rune(item["content"]); len(guidance) > promptKnowledgeRunes {
			item["content"] = string(guidance[:promptKnowledgeRunes]) + "…"
		}
	}
	return context
}
