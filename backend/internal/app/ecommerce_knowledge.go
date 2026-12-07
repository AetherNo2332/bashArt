package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/model"
)

// Direction DTOs are owned by ecommerceagent. The aliases keep the service
// facade stable while the app package keeps only orchestration.
type (
	EcommerceCreativeDirectionsRequest  = ecommerceagent.DirectionsRequest
	EcommerceAgentModelSelection        = ecommerceagent.AgentModelSelection
	EcommerceCreativeDirection          = ecommerceagent.Direction
	ecommerceStoredDirection            = ecommerceagent.StoredDirection
	EcommerceKnowledgeEvidence          = ecommerceagent.KnowledgeEvidence
	EcommerceCreativeDirectionsResponse = ecommerceagent.DirectionsResponse
	EcommerceCreativeDirectionSelection = ecommerceagent.DirectionSelection
	ecommerceDirectionSeed              = ecommerceagent.DirectionSeed
)

// ecommerceKnowledgeContentType is the content type whose knowledge applies:
// the 主副图 quick type (a two-image set of 主图 + 副图) reads the main-image
// guidance instead of the product-set one.
func ecommerceKnowledgeContentType(req EcommerceCreativeDirectionsRequest) string {
	return ecommerceagent.KnowledgeContentType(req)
}

func ecommerceKnowledgeDomain(kind, category string) string {
	return ecommerceknowledge.DomainFor(kind, category)
}

func ecommerceEntryDomain(entry model.EcommerceKnowledgeEntry) string {
	return ecommerceagent.EntryDomain(entry)
}

func jsonArrayContains(raw, value string) bool {
	var values []string
	if json.Unmarshal([]byte(raw), &values) != nil || len(values) == 0 {
		return true
	}
	for _, item := range values {
		if strings.EqualFold(item, value) {
			return true
		}
	}
	return false
}

func (s *Service) RecommendEcommerceCreativeDirections(userID string, req EcommerceCreativeDirectionsRequest) (*EcommerceCreativeDirectionsResponse, error) {
	if err := s.RequireFeature(FeatureEcommerce); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.ProjectID) == "" {
		return nil, BadAuthRequest("推荐任务缺少项目 ID")
	}
	if _, err := s.EcommerceProject(userID, req.ProjectID); err != nil {
		return nil, err
	}
	if req.Count < 1 || req.Count > 30 {
		req.Count = 3
	}
	retrieval, err := s.retrieveEcommerceKnowledge(req)
	if err != nil {
		return nil, err
	}
	// An explicitly disabled source set blocks a source-only request, preserving
	// the admin's disable switch and avoiding silent use of stale imported data.
	if retrieval.SourcesBlocked {
		return nil, fmt.Errorf("当前没有已审核且适用的电商知识，请管理员先同步知识源")
	}
	category, matched := retrieval.Category, retrieval.Selected
	platform := strings.TrimSpace(req.Platform)
	if platform == "" {
		platform = "general"
	}
	recommendation := &model.EcommerceCreativeRecommendation{ID: "ecr-" + newID(), UserID: userID, ProjectID: req.ProjectID, InputSignature: ecommerceRecommendationSignature(req), ProductCategory: category, Platform: platform, Region: req.Region, Language: req.Language, Status: "ready"}
	analysis := ecommerceagent.RunProductAnalysis(category, req, matched)
	seeds := ecommerceagent.PickDirections(category, req, matched)
	plans := ecommerceagent.PlanDirections(seeds, matched, analysis)
	directions := make([]EcommerceCreativeDirection, 0, 4)
	for index, plan := range plans {
		id := fmt.Sprintf("%s-direction-%d", recommendation.ID, index+1)
		strategy := map[string]any{"mode": plan.Seed.Mode, "category": category, "platform": platform, "knowledgeEntryIds": knowledgeIDs(matched), "knowledgeContext": knowledgeContext(matched), "verifiedFacts": ecommerceagent.NonEmptyFacts(req), "instruction": strings.TrimSpace(req.Instruction)}
		plan.Attach(strategy)
		directions = append(directions, EcommerceCreativeDirection{ID: id, Name: plan.Seed.Name, Summary: plan.Seed.Summary, Tags: plan.Seed.Tags, CategoryFit: category, Strategy: strategy})
	}
	storedDirections := make([]ecommerceStoredDirection, 0, len(directions))
	for _, direction := range directions {
		storedDirections = append(storedDirections, ecommerceStoredDirection{ID: direction.ID, Name: direction.Name, Summary: direction.Summary, Tags: direction.Tags, CategoryFit: direction.CategoryFit, Strategy: direction.Strategy})
	}
	directionsJSON, _ := json.Marshal(storedDirections)
	evidence := make([]EcommerceKnowledgeEvidence, 0, len(matched))
	for _, entry := range matched {
		evidence = append(evidence, EcommerceKnowledgeEvidence{ID: entry.ID, Title: entry.Title, KnowledgeDomain: entry.KnowledgeDomain, KnowledgeType: entry.KnowledgeType, SourceURL: entry.SourceURL, License: entry.License, TrustLevel: entry.TrustLevel})
	}
	evidenceJSON, _ := json.Marshal(evidence)
	recommendation.DirectionsJSON, recommendation.EvidenceJSON = string(directionsJSON), string(evidenceJSON)
	if err := s.repo.CreateEcommerceRecommendation(recommendation); err != nil {
		return nil, err
	}
	return &EcommerceCreativeDirectionsResponse{RecommendationID: recommendation.ID, Directions: directions, Evidence: evidence, RetrievalStatus: "ready", ProductCategory: category}, nil
}

func ecommerceRecommendationSignature(req EcommerceCreativeDirectionsRequest) string {
	b, _ := json.Marshal(req)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func knowledgeIDs(entries []model.EcommerceKnowledgeEntry) []string {
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}
	return ids
}

func knowledgeContext(entries []model.EcommerceKnowledgeEntry) []map[string]string {
	context := make([]map[string]string, 0, ecommerceKnowledgeSelectionLimit)
	for _, entry := range entries {
		if len(context) == ecommerceKnowledgeSelectionLimit {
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
		context = append(context, map[string]string{"id": entry.ID, "domain": ecommerceEntryDomain(entry), "title": entry.Title, "type": entry.KnowledgeType, "content": string(guidance), "source": entry.SourceURL})
	}
	return context
}

// ecommercePromptKnowledgeRunes caps each entry sent to the model. The stored
// strategy keeps the full knowledgeContext; the prompt only needs the method.
const ecommercePromptKnowledgeRunes = 320

// promptKnowledgeContext is the model-facing form of knowledgeContext: the same
// entries and order, without source URLs and with shorter guidance, so the
// direction and planning prompts stay small and fast to answer.
func promptKnowledgeContext(entries []model.EcommerceKnowledgeEntry) []map[string]string {
	context := knowledgeContext(entries)
	for _, item := range context {
		delete(item, "source")
		if guidance := []rune(item["content"]); len(guidance) > ecommercePromptKnowledgeRunes {
			item["content"] = string(guidance[:ecommercePromptKnowledgeRunes]) + "…"
		}
	}
	return context
}

func (s *Service) SelectEcommerceCreativeDirection(userID, recommendationID, directionID string) (*EcommerceCreativeDirectionSelection, error) {
	if err := s.RequireFeature(FeatureEcommerce); err != nil {
		return nil, err
	}
	item, err := s.repo.EcommerceRecommendation(userID, recommendationID)
	if err != nil {
		return nil, NotFound("推荐任务不存在")
	}
	if item.SelectedDirectionID != "" && item.SelectedDirectionID != directionID {
		return nil, BadAuthRequest("该推荐任务已经选择了其他方向，请重新获取推荐")
	}
	var directions []ecommerceStoredDirection
	if err := json.Unmarshal([]byte(item.DirectionsJSON), &directions); err != nil {
		return nil, BadAuthRequest("推荐任务数据损坏")
	}
	var selected *ecommerceStoredDirection
	for _, direction := range directions {
		if direction.ID == directionID {
			copy := direction
			selected = &copy
			break
		}
	}
	if selected == nil {
		return nil, BadAuthRequest("创意方向不存在")
	}
	if err := s.repo.SelectEcommerceRecommendationDirection(userID, recommendationID, directionID); err != nil {
		return nil, err
	}
	return ecommerceDirectionSelection(recommendationID, *selected), nil
}

func ecommerceDirectionSelection(recommendationID string, stored ecommerceStoredDirection) *EcommerceCreativeDirectionSelection {
	direction := &EcommerceCreativeDirection{ID: stored.ID, Name: stored.Name, Summary: stored.Summary, Tags: stored.Tags, CategoryFit: stored.CategoryFit, Visual: stored.Visual}
	return &EcommerceCreativeDirectionSelection{RecommendationID: recommendationID, DirectionID: stored.ID, Status: "selected", PlanningContext: stored.Strategy, Direction: direction}
}

func (s *Service) EcommerceKnowledgeStats() (map[string]any, error) {
	sources, err := s.repo.EcommerceKnowledgeSources()
	if err != nil {
		return nil, err
	}
	total, approved, err := s.repo.EcommerceKnowledgeCounts()
	if err != nil {
		return nil, err
	}
	statuses, err := s.repo.EcommerceKnowledgeStatusCounts()
	if err != nil {
		return nil, err
	}
	coverage, expired, err := s.repo.EcommerceKnowledgeCoverage()
	if err != nil {
		return nil, err
	}
	domainCoverage, err := s.repo.EcommerceKnowledgeDomainCoverage()
	if err != nil {
		return nil, err
	}
	var lastSyncDuplicates int64
	for _, source := range sources {
		lastSyncDuplicates += source.LastDuplicateCount
	}
	return map[string]any{"sourceCount": len(sources), "entryCount": total, "approvedCount": approved, "pendingCount": statuses["pending"], "rejectedCount": statuses["rejected"], "expiredCount": expired, "categoryCoverage": coverage, "domainCoverage": domainCoverage, "lastSyncDuplicateCount": lastSyncDuplicates, "sources": sources}, nil
}

func (s *Service) EcommerceKnowledgeEntryPage(actor *model.User, keyword, status string, page, limit int) (map[string]any, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if page < 1 || limit < 1 || limit > 100 {
		return nil, BadAuthRequest("知识分页参数无效")
	}
	entries, total, err := s.repo.EcommerceKnowledgeEntryPage(strings.TrimSpace(keyword), strings.TrimSpace(status), page, limit)
	if err != nil {
		return nil, err
	}
	return map[string]any{"entries": entries, "total": total, "page": page, "limit": limit}, nil
}

func (s *Service) ReviewEcommerceKnowledgeEntry(actor *model.User, id, status string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	if status != "approved" && status != "rejected" && status != "pending" {
		return BadAuthRequest("审核状态无效")
	}
	return s.repo.ReviewEcommerceKnowledgeEntry(id, status)
}

func (s *Service) SetEcommerceKnowledgeSourceEnabled(actor *model.User, id string, enabled bool) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	source, err := s.repo.EcommerceKnowledgeSource(id)
	if err != nil {
		return NotFound("知识源不存在")
	}
	status := "disabled"
	if enabled {
		status = "stale"
		if source.LastSyncedAt != nil {
			status = "ready"
		}
	}
	return s.repo.SetEcommerceKnowledgeSourceStatus(id, status)
}
