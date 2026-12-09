package ecommerceagent

import (
	"encoding/json"
	"log/slog"
	"strings"
	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *CreativeApplication) validateEcommerceWorkbenchResult(userID string, input workbenchInput, result map[string]any) error {
	if stringValue(input.Metadata["ecommerceAgentAdapter"]) != "workbench-v1" {
		return nil
	}
	var draft ecommercecatalog.Draft
	raw, _ := json.Marshal(input.Metadata["ecommerceDraft"])
	if err := json.Unmarshal(raw, &draft); err != nil {
		return err
	}
	if stringValue(input.Metadata["stage"]) == "creative-directions" {
		return s.validateEcommerceDirectionsResult(userID, input, result, draft)
	}
	if stringValue(input.Metadata["stage"]) != "planning" {
		return nil
	}
	var plan model.EcommercePlan
	if err := ParseJSON(stringValue(result["text"]), &plan); err != nil {
		return err
	}
	if draft.ReferenceMode != "detail" && len(plan.Images) != draft.Count {
		return kernel.BadAuthRequest("策划图片数量与本轮请求不一致")
	}
	if plan.ConfirmedFacts == nil || plan.UncertainFacts == nil || plan.QualityChecks == nil {
		return kernel.BadAuthRequest("策划结果缺少事实或质检列表")
	}
	inferred := []string{}
	for i := range plan.Images {
		claims, err := normalizeEcommerceWorkbenchImage(draft, input, &plan, i)
		if err != nil {
			return err
		}
		inferred = append(inferred, claims...)
	}
	if err := FinalizePlanFacts(draft, &plan, inferred); err != nil {
		return err
	}
	if err := applyEcommerceShotAssignments(draft, input, &plan); err != nil {
		return err
	}
	if err := s.deps.Projects.ValidateEcommercePlan(userID, &plan); err != nil {
		return err
	}
	if err := s.deps.Projects.ValidateEcommerceReferencePlan(userID, draft, &plan); err != nil {
		return err
	}
	if draft.ImageType == "detail" {
		if err := ValidateDetailRhythm(draft, plan); err != nil {
			return err
		}
		AddDetailReview(&plan)
	}
	raw, err := json.Marshal(plan)
	if err == nil {
		result["text"] = string(raw)
	}
	return err
}

func (s *CreativeApplication) validateEcommerceDirectionsResult(userID string, input workbenchInput, result map[string]any, draft ecommercecatalog.Draft) error {
	var analysis Analysis
	text := stringValue(result["text"])
	recovered := false
	parseErr := ParseJSON(text, &analysis)
	if parseErr != nil {
		if repaired, ok := RepairDirectionsTerminalObject(text); ok {
			parseErr = ParseJSON(repaired, &analysis)
			if parseErr == nil {
				slog.Info("ecommerce directions terminal object repaired", "model", input.Config.Model)
			}
		}
	}
	if parseErr != nil {
		if fallback, ok := RecoverDirections(text, draft); ok {
			analysis, parseErr, recovered = fallback, nil, true
			slog.Info("ecommerce directions recovered from complete observations", "model", input.Config.Model)
		}
	}
	if parseErr == nil && len(analysis.Recommendations) < 4 {
		if completed, ok := CompleteDirections(analysis, draft); ok {
			analysis, recovered = completed, true
		}
	}
	if parseErr != nil {
		slog.Warn("ecommerce directions unparsable", "model", input.Config.Model, "chars", len(text), "head", LogExcerpt(text, 600), "tail", LogExcerpt(text[max(0, len(text)-300):], 300))
		if strings.TrimSpace(text) == "" {
			return kernel.BadAuthRequest("分析模型没有返回内容，请重试或更换模型")
		}
		return kernel.BadAuthRequest("分析模型返回的内容不是有效 JSON（可能被截断），请重试或更换模型")
	}
	response, err := s.storeEcommerceWorkbenchDirections(userID, stringValue(input.Metadata["ecommerceProjectId"]), draft, analysis)
	if err != nil {
		slog.Warn("ecommerce directions rejected", "model", input.Config.Model, "reason", err.Error(), "category", analysis.Brief.Category, "directions", len(analysis.Recommendations), "head", LogExcerpt(text, 600))
		return err
	}
	if recovered {
		response.RetrievalStatus = "degraded"
		result["ecommerceDirectionsRecovered"] = true
	}
	raw, err := json.Marshal(response)
	if err == nil {
		result["text"] = string(raw)
	}
	return err
}

func normalizeEcommerceWorkbenchImage(draft ecommercecatalog.Draft, input workbenchInput, plan *model.EcommercePlan, i int) ([]string, error) {
	image := &plan.Images[i]
	validType := false
	for _, kind := range []string{"main", "secondary", "sku", "white", "detail", "scene", "selling", "feature", "size", "three-view", "material", "package", "poster", "amazon-a-plus", "social", "single", "marketing"} {
		if image.ImageType == kind {
			validType = true
		}
	}
	if !validType || strings.TrimSpace(image.Prompt) == "" {
		return nil, kernel.BadAuthRequest("策划图片类型或提示词无效")
	}
	image.TaskID, image.ManualPrompt = "", false
	if image.ReferenceScreen != nil {
		image.ReferenceScreen.ResourceID = ""
	}
	if draft.ReferenceMode != "detail" {
		image.ReferenceScreen = nil
	}
	if draft.ImageType != "set" && image.ImageType != draft.ImageType {
		return nil, kernel.BadAuthRequest("策划图片类型与本轮请求不一致")
	}
	image.Platform, image.Language, image.ImageModel = draft.Platform, draft.Language, draft.ImageModel
	image.Ratio, image.Resolution = draft.Ratio, draft.Resolution
	ApplyImagePromptRules(image, input.Metadata)
	if image.ImageType == "detail" {
		if err := ValidateDetailFields(draft, image); err != nil {
			return nil, err
		}
	}
	// Listing main images (Amazon …) are pure white without text, so their
	// copy stays empty; this mirrors the web's commerceAllowsText.
	noText, err := ValidatePageCopy(draft, image)
	if err != nil {
		return nil, err
	}
	if draft.ImageType == "sku" {
		found := false
		for _, sku := range draft.Skus {
			if sku.ID == image.SkuID {
				found = true
			}
		}
		if !found {
			return nil, kernel.BadAuthRequest("策划结果引用了未知 SKU")
		}
	}
	// Advertising red lines (certification, health/medical/absolute safety)
	// are removed from this page; the page keeps its layout and copy.
	if removed := GroundPageClaims(draft, *plan, image, i); len(removed) > 0 {
		slog.Info("ecommerce plan claims removed", "page", i+1, "claims", strings.Join(removed, ","))
		if !noText && strings.TrimSpace(image.Copy) == "" {
			return nil, kernel.BadAuthRequest("策划结果去掉违规宣称后没有可上图的文案，请重新策划")
		}
	}
	// Inferred product information (capacity, function, material, specs)
	// stays on the page and is listed for the seller to verify.
	return InferredClaims(draft, *image), nil
}

func applyEcommerceShotAssignments(draft ecommercecatalog.Draft, input workbenchInput, plan *model.EcommercePlan) error {
	if raw, err := json.Marshal(input.Metadata["ecommerceShotAssignments"]); err == nil {
		var assignments []string
		if json.Unmarshal(raw, &assignments) == nil && len(assignments) == len(plan.Images) {
			copies := map[string]bool{}
			titles := map[string]bool{}
			for i := range plan.Images {
				image := &plan.Images[i]
				copyKey := strings.Join(strings.Fields(image.Copy), "")
				if len([]rune(copyKey)) >= 8 && copies[copyKey] {
					return kernel.BadAuthRequest("逐屏文案出现重复，请重新策划；未提交重复图片生成")
				}
				copies[copyKey] = true
				title := strings.TrimSpace(strings.Split(strings.TrimSpace(image.Copy), "\n")[0])
				brandLine := title == strings.TrimSpace(draft.Brand) || title == strings.TrimSpace(draft.ProductName)
				if !brandLine && len([]rune(title)) >= 4 && titles[title] {
					return kernel.BadAuthRequest("逐屏标题出现重复，请重新策划；未提交重复图片生成")
				}
				titles[title] = true
				image.DisplayAssignment = assignments[i]
				image.Prompt = "【本屏唯一拍摄要求】" + assignments[i] + "\n【本屏具体内容】" + image.Prompt
			}
		}
	}
	return nil
}
