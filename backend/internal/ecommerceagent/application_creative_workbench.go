package ecommerceagent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const ecommerceProductAnchor = ProductAnchor

// Vision and art direction share one paid task and one durable result.
func ecommerceWorkbenchDirectionsPrompt(draft ecommercecatalog.Draft) (string, string) {
	p := ecommerceWorkbenchPlatform(draft)
	ratio := draft.Ratio
	if ratio == "" {
		ratio = p.DetailRatio
	}
	return WorkbenchDirectionsSystem,
		BuildStyleRecommendRequest(p, draft.Language, draft.ImageType, draft.Count, ratio, draft.ReferenceMode, draft)
}

func ecommerceFastDirectionsRequest(draft ecommercecatalog.Draft) string {
	p := ecommerceWorkbenchPlatform(draft)
	ratio := draft.Ratio
	if ratio == "" {
		ratio = p.DetailRatio
	}
	facts := map[string]string{"商品名": draft.ProductName, "品类": draft.Category, "品牌": draft.Brand, "描述": draft.Description, "已确认卖点": draft.Claims, "材质": draft.Materials, "颜色": draft.Colors, "规格": draft.Specifications}
	noText := draft.NoText || (draft.CreativeOptions != nil && draft.CreativeOptions.TextMode == "none")
	return FastDirectionsRequest(p, draft.Language, DirectionsContentType(draft), draft.Count, ratio, facts, draft.Instruction, noText, draft.StylePrompt)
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

func ecommerceDirectionVisualFrom(rec Recommendation) *DirectionVisual {
	return DirectionVisualFrom(rec)
}

// prepareEcommerceDirections repairs the minor gaps fast models leave (an
// empty sub-field, a paraphrased product anchor, a claim word) and rejects only
// directions without a name, description or palette, naming the gap.
func prepareEcommerceDirections(recs []Recommendation, draft ecommercecatalog.Draft, ratio string) error {
	for i := range recs {
		rec := &recs[i]
		if filled := RepairStyleRecommendation(rec); len(filled) > 0 {
			slog.Info("ecommerce direction repaired", "index", i+1, "fields", strings.Join(filled, ","))
		}
		if !CompleteStyleRecommendation(*rec) || !SafeRecommendationPrompt(rec.PreviewPrompt) {
			missing := "风格名称或描述"
			if rec.Label != "" && rec.Style != "" {
				missing = "至少两个配色"
			}
			return kernel.BadAuthRequest(fmt.Sprintf("第 %d 套创意方向缺少%s，模型输出不完整，请重新获取方向", i+1, missing))
		}
		rec.Pages, rec.AspectRatio = draft.Count, ratio
		if draft.NoText || draft.ImageType == "white" || draft.ImageType == "three-view" || (draft.CreativeOptions != nil && draft.CreativeOptions.TextMode == "none") {
			rec.NeedText = false
		}
	}
	return nil
}

func (s *CreativeApplication) storeEcommerceWorkbenchDirections(userID, projectID string, draft ecommercecatalog.Draft, analysis Analysis) (*DirectionsResponse, error) {
	if _, err := s.deps.Projects.EcommerceProject(userID, projectID); err != nil {
		return nil, err
	}
	if len(analysis.Recommendations) > 4 {
		analysis.Recommendations = analysis.Recommendations[:4]
	}
	if strings.TrimSpace(analysis.Brief.Category) == "" {
		return nil, kernel.BadAuthRequest("分析模型没有识别出商品品类，请换一张更清晰的商品图后重试")
	}
	if len(analysis.Recommendations) != 4 {
		return nil, kernel.BadAuthRequest(fmt.Sprintf("分析模型只返回了 %d 套创意方向（需要 4 套），请重试或更换模型", len(analysis.Recommendations)))
	}
	if err := prepareEcommerceDirections(analysis.Recommendations, draft, draft.Ratio); err != nil {
		return nil, err
	}
	req := ecommerceWorkbenchDirectionsRequest(projectID, draft)
	knowledgeRequest := req
	knowledgeRequest.Category = analysis.Brief.Category
	_, knowledge, err := s.CreativeContext(knowledgeRequest)
	if err != nil {
		return nil, err
	}
	item := &model.EcommerceCreativeRecommendation{ID: "ecr-" + s.deps.NewID(), UserID: userID, ProjectID: projectID, InputSignature: RecommendationSignature(req), ProductCategory: analysis.Brief.Category, Platform: draft.Platform, Region: draft.Region, Language: draft.Language, Status: "ready"}
	directions := make([]Direction, 0, 4)
	stored := make([]StoredDirection, 0, 4)
	productAnalysis := RunProductAnalysis(ProductCategory(knowledgeRequest), req, knowledge)
	plans := PlanDirectionInputs(WorkbenchDirectionInputs(analysis.Recommendations), knowledge, productAnalysis, "creative-directions")
	for i, rec := range analysis.Recommendations {
		id := fmt.Sprintf("%s-direction-%d", item.ID, i+1)
		strategy := map[string]any{"engine": "ecommerce-agent", "brief": analysis.Brief, "direction": rec, "contentType": draft.ImageType, "imageCount": draft.Count, "verifiedFacts": NonEmptyFacts(req), "platform": draft.Platform, "instruction": draft.Instruction, "knowledgeEntryIds": KnowledgeIDs(knowledge), "knowledgeContext": KnowledgeContext(knowledge), "knowledgeVersion": CreativeKnowledgeVersion}
		plans[i].Attach(strategy)
		tags := append(append([]string{}, rec.VisualSystem.Palette...), rec.AspectRatio)
		summary := rec.Style + "；" + rec.Why
		visual := ecommerceDirectionVisualFrom(rec)
		directions = append(directions, Direction{ID: id, Name: rec.Label, Summary: summary, Tags: tags, CategoryFit: analysis.Brief.Category, Visual: visual})
		stored = append(stored, StoredDirection{ID: id, Name: rec.Label, Summary: summary, Tags: tags, CategoryFit: analysis.Brief.Category, Visual: visual, Strategy: strategy})
	}
	raw, _ := json.Marshal(stored)
	evidence := []KnowledgeEvidence{}
	for _, entry := range knowledge {
		evidence = append(evidence, KnowledgeEvidence{ID: entry.ID, Title: entry.Title, KnowledgeDomain: entry.KnowledgeDomain, KnowledgeType: entry.KnowledgeType, SourceURL: entry.SourceURL, License: entry.License, TrustLevel: entry.TrustLevel})
	}
	evidenceJSON, _ := json.Marshal(evidence)
	item.DirectionsJSON, item.EvidenceJSON = string(raw), string(evidenceJSON)
	if err := s.repo.CreateEcommerceRecommendation(item); err != nil {
		return nil, err
	}
	draft.Category = analysis.Brief.Category
	return &DirectionsResponse{RecommendationID: item.ID, Directions: directions, Evidence: evidence, RetrievalStatus: "ready", ProductCategory: item.ProductCategory, StyleLibrary: ecommerceStyleLibraryDirections(draft)}, nil
}

func ecommerceWorkbenchDirectionsRequest(projectID string, draft ecommercecatalog.Draft) DirectionsRequest {
	return DirectionsRequest{ProjectID: projectID, ProductName: draft.ProductName, Category: draft.Category, Description: draft.Description, Claims: draft.Claims, Materials: draft.Materials, Colors: draft.Colors, Specifications: draft.Specifications, Platform: draft.Platform, Region: draft.Region, Language: draft.Language, ImageType: draft.ImageType, Count: draft.Count, Instruction: draft.Instruction, Style: draft.Style, StylePrompt: draft.StylePrompt, ReferenceMode: draft.ReferenceMode, Distribution: draft.TypeOptions["distribution"]}
}

// ecommerceStyleLibraryDirections lists the style library for the picker.
// White-background and three-view sets keep their fixed look, so they get none.
func ecommerceStyleLibraryDirections(draft ecommercecatalog.Draft) []Direction {
	if draft.ImageType == "white" || draft.ImageType == "three-view" {
		return nil
	}
	library := make([]Direction, 0, len(StyleLibrary))
	for _, preset := range ProductStyleLibrary(draft.Category) {
		rec := preset.Recommendation()
		library = append(library, Direction{ID: "preset:" + preset.Key, Group: preset.Group, Name: rec.Label, Summary: rec.Style + "；" + rec.Why, Tags: append([]string{}, rec.VisualSystem.Palette...), Visual: ecommerceDirectionVisualFrom(rec)})
	}
	return library
}

// Preserve the workbench's platform identity, including platforms outside the
// standalone Agent catalogue. Never apply another marketplace's rules by default.
func ecommerceWorkbenchPlatform(draft ecommercecatalog.Draft) Platform {
	aliases := map[string]string{"taobao": "淘宝", "tmall": "淘宝", "1688": "1688", "pdd": "拼多多", "pinduoduo": "拼多多", "amazon": "Amazon", "temu": "Temu", "shopee": "Shopee", "tiktok": "TikTok Shop", "tiktok-shop": "TikTok Shop", "aliexpress": "AliExpress", "ozon": "OZON"}
	name := draft.Platform
	if p, ok := PlatformFor(name); ok {
		return p
	}
	if alias := aliases[strings.ToLower(name)]; alias != "" {
		name = alias
	}
	if p, ok := PlatformFor(name); ok {
		return p
	}
	ratio := draft.Ratio
	if ratio == "" {
		ratio = "1:1"
	}
	return Platform{Label: draft.Platform, Ratio: ratio, DetailRatio: ratio, TitleMax: 120, BulletMax: 5, Tone: "忠于商品资料与目标语言", Rules: []string{"平台最新规则以官方要求为准，不推测未核实的平台强制要求", "不编造价格、认证、参数、功效或内部结构"}}
}

func (s *CreativeApplication) RecommendEcommerceCreativeDirectionsContext(ctx context.Context, userID string, req DirectionsRequest) (*DirectionsResponse, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.deps.RequireFeature(); err != nil {
		return nil, err
	}
	if req.AgentModel != nil {
		return nil, kernel.InvalidModelSelection("电商 Agent 模型已改为后台统一指定，请刷新页面后重试")
	}
	if !s.ecommerceWorkbenchEnabled() {
		return s.recommendCreativeDirections(userID, req)
	}
	project, err := s.deps.Projects.EcommerceProject(userID, req.ProjectID)
	if err != nil {
		return nil, err
	}
	var draft ecommercecatalog.Draft
	if err := json.Unmarshal([]byte(project.DraftJSON), &draft); err != nil {
		return nil, kernel.BadAuthRequest("商品草稿数据损坏")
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
	knowledge, _, err := s.CreativeContext(req)
	if err != nil {
		return nil, err
	}
	p := ecommerceWorkbenchPlatform(draft)
	cfg, err := s.deps.Provider.CreativeVisionSession(userID)
	if err != nil {
		return nil, err
	}
	signatureInput, _ := json.Marshal([]any{CreativeKnowledgeVersion, knowledge, requirements, draft.References, cfg.Mode, cfg.TextModel})
	signature := fmt.Sprintf("%x", sha256.Sum256(signatureInput))
	var analysis Analysis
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

func (s *CreativeApplication) loadEcommerceWorkbenchAnalysis(ctx context.Context, userID string, req DirectionsRequest, draft ecommercecatalog.Draft, p Platform, cfg CreativeTextSession, knowledge, signature string) (Analysis, error) {
	var analysis Analysis
	// Resolve binary references only for a cache miss. A repeated analysis
	// should return the stored, already-reviewed directions without reading
	// every product file again.
	images := []string{}
	for _, ref := range draft.References {
		if ref.Role == "model" || ref.Role == "style" || ref.Role == "competitor" {
			continue
		}
		uri, err := s.deps.Provider.CreativeReference(userID, "/api/resources/"+ref.ResourceID+"/file")
		if err != nil {
			return Analysis{}, err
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
			return Analysis{}, err
		}
		if strings.TrimSpace(analysis.Brief.Category) == "" {
			return Analysis{}, kernel.BadAuthRequest("商品理解未返回品类，请重试")
		}
		if len(analysis.Recommendations) != 4 {
			return Analysis{}, kernel.BadAuthRequest("创意方向数量不符合要求，请重试")
		}
		if err := prepareEcommerceDirections(analysis.Recommendations, draft, ratio); err != nil {
			return Analysis{}, err
		}
		verified = len(images) > 0
	} else {
		query, _ := json.Marshal(req)
		brief := MockBrief(string(query))
		recs := MockStyleRecommendations(brief, p, draft.ImageType, draft.Count, ratio)
		analysis = Analysis{Brief: brief, Recommendations: recs[:4]}
	}
	if verified {
		raw, _ := json.Marshal(analysis)
		if err := s.repo.SaveEcommerceAgentAnalysis(&model.EcommerceAgentAnalysis{ID: s.deps.NewID(), UserID: userID, Signature: signature, PayloadJSON: string(raw)}); err != nil {
			return Analysis{}, err
		}
	}
	return analysis, nil
}
