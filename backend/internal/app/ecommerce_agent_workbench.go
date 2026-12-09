package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/model"
)

const ecommerceProductAnchor = ecommerceagent.ProductAnchor

// Vision and art direction share one paid task and one durable result.
func ecommerceWorkbenchDirectionsPrompt(draft EcommerceDraft) (string, string) {
	p := ecommerceWorkbenchPlatform(draft)
	ratio := draft.Ratio
	if ratio == "" {
		ratio = p.DetailRatio
	}
	return ecommerceagent.WorkbenchDirectionsSystem,
		ecommerceagent.BuildStyleRecommendRequest(p, draft.Language, draft.ImageType, draft.Count, ratio, draft.ReferenceMode, draft)
}

func ecommerceFastDirectionsRequest(draft EcommerceDraft) string {
	p := ecommerceWorkbenchPlatform(draft)
	ratio := draft.Ratio
	if ratio == "" {
		ratio = p.DetailRatio
	}
	facts := map[string]string{"商品名": draft.ProductName, "品类": draft.Category, "品牌": draft.Brand, "描述": draft.Description, "已确认卖点": draft.Claims, "材质": draft.Materials, "颜色": draft.Colors, "规格": draft.Specifications}
	noText := draft.NoText || (draft.CreativeOptions != nil && draft.CreativeOptions.TextMode == "none")
	return ecommerceagent.FastDirectionsRequest(p, draft.Language, ecommerceagent.DirectionsContentType(draft), draft.Count, ratio, facts, draft.Instruction, noText, draft.StylePrompt)
}

// ecommerceCompactStrategy keeps the parts of a confirmed direction that shape
// the plan (product brief, the direction's visual system and lock, request
// facts) and drops stored knowledge copies, skill outputs and traces, which
// otherwise repeat the knowledge block and the lock sentence many times.
func ecommerceCompactStrategy(strategy map[string]any) map[string]any {
	if strategy == nil {
		return nil
	}
	compact := map[string]any{}
	for _, key := range []string{"brief", "contentType", "imageCount", "platform", "instruction", "verifiedFacts", "visualLock"} {
		if value, ok := strategy[key]; ok {
			compact[key] = value
		}
	}
	if direction, ok := strategy["direction"].(map[string]any); ok {
		kept := map[string]any{}
		for _, key := range []string{"label", "style", "why", "visualSystem"} {
			if value, ok := direction[key]; ok {
				kept[key] = value
			}
		}
		compact["direction"] = kept
	} else if direction, ok := strategy["direction"]; ok {
		compact["direction"] = direction
	}
	return compact
}

func ecommerceTruncate(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}

func ecommerceDirectionVisualFrom(rec ecommerceagent.Recommendation) *ecommerceagent.DirectionVisual {
	return ecommerceagent.DirectionVisualFrom(rec)
}

// prepareEcommerceDirections repairs the minor gaps fast models leave (an
// empty sub-field, a paraphrased product anchor, a claim word) and rejects only
// directions without a name, description or palette, naming the gap.
func prepareEcommerceDirections(recs []ecommerceagent.Recommendation, draft EcommerceDraft, ratio string) error {
	for i := range recs {
		rec := &recs[i]
		if filled := ecommerceagent.RepairStyleRecommendation(rec); len(filled) > 0 {
			slog.Info("ecommerce direction repaired", "index", i+1, "fields", strings.Join(filled, ","))
		}
		if !ecommerceagent.CompleteStyleRecommendation(*rec) || !ecommerceagent.SafeRecommendationPrompt(rec.PreviewPrompt) {
			missing := "风格名称或描述"
			if rec.Label != "" && rec.Style != "" {
				missing = "至少两个配色"
			}
			return BadAuthRequest(fmt.Sprintf("第 %d 套创意方向缺少%s，模型输出不完整，请重新获取方向", i+1, missing))
		}
		rec.Pages, rec.AspectRatio = draft.Count, ratio
		if draft.NoText || draft.ImageType == "white" || draft.ImageType == "three-view" || (draft.CreativeOptions != nil && draft.CreativeOptions.TextMode == "none") {
			rec.NeedText = false
		}
	}
	return nil
}

func (s *Service) storeEcommerceWorkbenchDirections(userID, projectID string, draft EcommerceDraft, analysis ecommerceagent.Analysis) (*EcommerceCreativeDirectionsResponse, error) {
	if _, err := s.EcommerceProject(userID, projectID); err != nil {
		return nil, err
	}
	if len(analysis.Recommendations) > 4 {
		analysis.Recommendations = analysis.Recommendations[:4]
	}
	if strings.TrimSpace(analysis.Brief.Category) == "" {
		return nil, BadAuthRequest("分析模型没有识别出商品品类，请换一张更清晰的商品图后重试")
	}
	if len(analysis.Recommendations) != 4 {
		return nil, BadAuthRequest(fmt.Sprintf("分析模型只返回了 %d 套创意方向（需要 4 套），请重试或更换模型", len(analysis.Recommendations)))
	}
	if err := prepareEcommerceDirections(analysis.Recommendations, draft, draft.Ratio); err != nil {
		return nil, err
	}
	req := ecommerceWorkbenchDirectionsRequest(projectID, draft)
	knowledgeRequest := req
	knowledgeRequest.Category = analysis.Brief.Category
	_, knowledge, err := s.ecommerceCreativeContext(knowledgeRequest)
	if err != nil {
		return nil, err
	}
	item := &model.EcommerceCreativeRecommendation{ID: "ecr-" + newID(), UserID: userID, ProjectID: projectID, InputSignature: ecommerceRecommendationSignature(req), ProductCategory: analysis.Brief.Category, Platform: draft.Platform, Region: draft.Region, Language: draft.Language, Status: "ready"}
	directions := make([]EcommerceCreativeDirection, 0, 4)
	stored := make([]ecommerceStoredDirection, 0, 4)
	productAnalysis := ecommerceagent.RunProductAnalysis(ecommerceagent.ProductCategory(knowledgeRequest), req, knowledge)
	plans := ecommerceagent.PlanDirectionInputs(ecommerceagent.WorkbenchDirectionInputs(analysis.Recommendations), knowledge, productAnalysis, "creative-directions")
	for i, rec := range analysis.Recommendations {
		id := fmt.Sprintf("%s-direction-%d", item.ID, i+1)
		strategy := map[string]any{"engine": "ecommerce-agent", "brief": analysis.Brief, "direction": rec, "contentType": draft.ImageType, "imageCount": draft.Count, "verifiedFacts": ecommerceagent.NonEmptyFacts(req), "platform": draft.Platform, "instruction": draft.Instruction, "knowledgeEntryIds": ecommerceagent.KnowledgeIDs(knowledge), "knowledgeContext": ecommerceagent.KnowledgeContext(knowledge), "knowledgeVersion": ecommerceagent.CreativeKnowledgeVersion}
		plans[i].Attach(strategy)
		tags := append(append([]string{}, rec.VisualSystem.Palette...), rec.AspectRatio)
		summary := rec.Style + "；" + rec.Why
		visual := ecommerceDirectionVisualFrom(rec)
		directions = append(directions, EcommerceCreativeDirection{ID: id, Name: rec.Label, Summary: summary, Tags: tags, CategoryFit: analysis.Brief.Category, Visual: visual})
		stored = append(stored, ecommerceStoredDirection{ID: id, Name: rec.Label, Summary: summary, Tags: tags, CategoryFit: analysis.Brief.Category, Visual: visual, Strategy: strategy})
	}
	raw, _ := json.Marshal(stored)
	evidence := []EcommerceKnowledgeEvidence{}
	for _, entry := range knowledge {
		evidence = append(evidence, EcommerceKnowledgeEvidence{ID: entry.ID, Title: entry.Title, KnowledgeDomain: entry.KnowledgeDomain, KnowledgeType: entry.KnowledgeType, SourceURL: entry.SourceURL, License: entry.License, TrustLevel: entry.TrustLevel})
	}
	evidenceJSON, _ := json.Marshal(evidence)
	item.DirectionsJSON, item.EvidenceJSON = string(raw), string(evidenceJSON)
	if err := s.repo.CreateEcommerceRecommendation(item); err != nil {
		return nil, err
	}
	draft.Category = analysis.Brief.Category
	return &EcommerceCreativeDirectionsResponse{RecommendationID: item.ID, Directions: directions, Evidence: evidence, RetrievalStatus: "ready", ProductCategory: item.ProductCategory, StyleLibrary: ecommerceStyleLibraryDirections(draft)}, nil
}

func ecommerceWorkbenchDirectionsRequest(projectID string, draft EcommerceDraft) EcommerceCreativeDirectionsRequest {
	return EcommerceCreativeDirectionsRequest{ProjectID: projectID, ProductName: draft.ProductName, Category: draft.Category, Description: draft.Description, Claims: draft.Claims, Materials: draft.Materials, Colors: draft.Colors, Specifications: draft.Specifications, Platform: draft.Platform, Region: draft.Region, Language: draft.Language, ImageType: draft.ImageType, Count: draft.Count, Instruction: draft.Instruction, Style: draft.Style, StylePrompt: draft.StylePrompt, ReferenceMode: draft.ReferenceMode, Distribution: draft.TypeOptions["distribution"]}
}

// ecommerceStyleLibraryDirections lists the style library for the picker.
// White-background and three-view sets keep their fixed look, so they get none.
func ecommerceStyleLibraryDirections(draft EcommerceDraft) []EcommerceCreativeDirection {
	if draft.ImageType == "white" || draft.ImageType == "three-view" {
		return nil
	}
	library := make([]EcommerceCreativeDirection, 0, len(ecommerceagent.StyleLibrary))
	for _, preset := range ecommerceagent.ProductStyleLibrary(draft.Category) {
		rec := preset.Recommendation()
		library = append(library, EcommerceCreativeDirection{ID: "preset:" + preset.Key, Group: preset.Group, Name: rec.Label, Summary: rec.Style + "；" + rec.Why, Tags: append([]string{}, rec.VisualSystem.Palette...), Visual: ecommerceDirectionVisualFrom(rec)})
	}
	return library
}

func ecommerceWorkbenchEnabled() bool {
	mode := ecommerceConfig().Mode
	return mode == "live" || mode == "mock"
}

// Preserve the workbench's platform identity, including platforms outside the
// standalone Agent catalogue. Never apply another marketplace's rules by default.
func ecommerceWorkbenchPlatform(draft EcommerceDraft) ecommerceagent.Platform {
	aliases := map[string]string{"taobao": "淘宝", "tmall": "淘宝", "1688": "1688", "pdd": "拼多多", "pinduoduo": "拼多多", "amazon": "Amazon", "temu": "Temu", "shopee": "Shopee", "tiktok": "TikTok Shop", "tiktok-shop": "TikTok Shop", "aliexpress": "AliExpress", "ozon": "OZON"}
	name := draft.Platform
	if p, ok := ecommerceagent.PlatformFor(name); ok {
		return p
	}
	if alias := aliases[strings.ToLower(name)]; alias != "" {
		name = alias
	}
	if p, ok := ecommerceagent.PlatformFor(name); ok {
		return p
	}
	ratio := draft.Ratio
	if ratio == "" {
		ratio = "1:1"
	}
	return ecommerceagent.Platform{Label: draft.Platform, Ratio: ratio, DetailRatio: ratio, TitleMax: 120, BulletMax: 5, Tone: "忠于商品资料与目标语言", Rules: []string{"平台最新规则以官方要求为准，不推测未核实的平台强制要求", "不编造价格、认证、参数、功效或内部结构"}}
}

func (s *Service) RecommendEcommerceCreativeDirectionsContext(ctx context.Context, userID string, req EcommerceCreativeDirectionsRequest) (*EcommerceCreativeDirectionsResponse, error) {
	if err := s.Platform().RequireFeature(FeatureEcommerce); err != nil {
		return nil, err
	}
	if req.AgentModel != nil {
		return nil, InvalidModelSelection("电商 Agent 模型已改为后台统一指定，请刷新页面后重试")
	}
	if !ecommerceWorkbenchEnabled() {
		return s.RecommendEcommerceCreativeDirections(userID, req)
	}
	project, err := s.EcommerceProject(userID, req.ProjectID)
	if err != nil {
		return nil, err
	}
	var draft EcommerceDraft
	if err := json.Unmarshal([]byte(project.DraftJSON), &draft); err != nil {
		return nil, BadAuthRequest("商品草稿数据损坏")
	}
	// The endpoint carries the current text fields; only the owned saved project
	// supplies resource identities. Layout/model references never become product facts.
	draft.ProductName, draft.Category, draft.Description = req.ProductName, req.Category, req.Description
	draft.Claims, draft.Materials, draft.Colors, draft.Specifications = req.Claims, req.Materials, req.Colors, req.Specifications
	draft.Platform, draft.Language, draft.Instruction = req.Platform, req.Language, req.Instruction
	draft.Style, draft.StylePrompt = req.Style, req.StylePrompt
	draft.ImageType, draft.Count, draft.ReferenceMode = req.ImageType, req.Count, req.ReferenceMode
	if draft.Count < 1 || draft.Count > 30 {
		draft.Count = 3
		if draft.ImageType == "detail" {
			draft.Count = 9
		}
	}
	requirements := map[string]any{"request": req, "typeOptions": draft.TypeOptions, "creativeOptions": draft.CreativeOptions, "cloneOptions": draft.CloneOptions, "noText": draft.NoText, "modelEnabled": draft.ModelEnabled, "brand": draft.Brand, "audience": draft.Audience, "scene": draft.Scene, "lockedDetails": draft.LockedDetails, "ratio": draft.Ratio}
	req.Distribution = draft.TypeOptions["distribution"]
	knowledge, _, err := s.ecommerceCreativeContext(req)
	if err != nil {
		return nil, err
	}
	p := ecommerceWorkbenchPlatform(draft)
	cfg, err := s.ecommerceVisionText(userID, ecommerceConfig())
	if err != nil {
		return nil, err
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	signatureInput, _ := json.Marshal([]any{ecommerceagent.CreativeKnowledgeVersion, knowledge, requirements, draft.References, cfg.Mode, cfg.TextModel})
	signature := fmt.Sprintf("%x", sha256.Sum256(signatureInput))
	var analysis ecommerceagent.Analysis
	cached := false
	if cfg.Mode == "live" {
		if item, err := s.repo.EcommerceAgentAnalysis(userID, signature); err == nil && time.Since(item.CreatedAt) < time.Hour {
			cached = json.Unmarshal([]byte(item.PayloadJSON), &analysis) == nil && len(analysis.Recommendations) >= 4
		}
	}
	if !cached {
		analysis, err = s.loadEcommerceWorkbenchAnalysis(ctx, userID, req, draft, p, cfg, knowledge, signature)
		if err != nil {
			return nil, err
		}
	}
	return s.storeEcommerceWorkbenchDirections(userID, project.ID, draft, analysis)
}

// Prepare before billing/admission so the persisted task, model routing and
// worker use one input snapshot and one normal task charge. No nested Agent run.

func (s *Service) loadEcommerceWorkbenchAnalysis(ctx context.Context, userID string, req EcommerceCreativeDirectionsRequest, draft EcommerceDraft, p ecommerceagent.Platform, cfg ecommerceProviderConfig, knowledge, signature string) (ecommerceagent.Analysis, error) {
	var analysis ecommerceagent.Analysis
	// Resolve binary references only for a cache miss. A repeated analysis
	// should return the stored, already-reviewed directions without reading
	// every product file again.
	images := []string{}
	for _, ref := range draft.References {
		if ref.Role == "model" || ref.Role == "style" || ref.Role == "competitor" {
			continue
		}
		uri, _, _, err := s.ecommerceReference(userID, "/api/resources/"+ref.ResourceID+"/file")
		if err != nil {
			return ecommerceagent.Analysis{}, err
		}
		images = append(images, uri)
	}
	ratio := draft.Ratio
	if ratio == "" {
		ratio = p.DetailRatio
	}
	verified := false
	if cfg.Mode == "live" {
		system, prompt := ecommerceWorkbenchDirectionsPrompt(draft)
		prompt += "\n" + knowledge
		if err := s.ecommerceChatJSON(ctx, cfg, "workbench-analysis", system, prompt, images, &analysis); err != nil {
			return ecommerceagent.Analysis{}, err
		}
		if strings.TrimSpace(analysis.Brief.Category) == "" {
			return ecommerceagent.Analysis{}, BadAuthRequest("商品理解未返回品类，请重试")
		}
		if len(analysis.Recommendations) != 4 {
			return ecommerceagent.Analysis{}, BadAuthRequest("创意方向数量不符合要求，请重试")
		}
		if err := prepareEcommerceDirections(analysis.Recommendations, draft, ratio); err != nil {
			return ecommerceagent.Analysis{}, err
		}
		verified = len(images) > 0
	} else {
		query, _ := json.Marshal(req)
		brief := ecommerceagent.MockBrief(string(query))
		recs := ecommerceagent.MockStyleRecommendations(brief, p, draft.ImageType, draft.Count, ratio)
		analysis = ecommerceagent.Analysis{Brief: brief, Recommendations: recs[:4]}
	}
	if verified {
		raw, _ := json.Marshal(analysis)
		if err := s.repo.SaveEcommerceAgentAnalysis(&model.EcommerceAgentAnalysis{ID: newID(), UserID: userID, Signature: signature, PayloadJSON: string(raw)}); err != nil {
			return ecommerceagent.Analysis{}, err
		}
	}
	return analysis, nil
}
