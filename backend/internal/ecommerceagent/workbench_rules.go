package ecommerceagent

import (
	"regexp"
	"strings"

	catalog "yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/ecommerceskills"
	"yingce/backend/internal/model"
)

func ValidateDetailFields(draft catalog.Draft, image *model.EcommercePlanTask) error {
	// A detail draft keeps the strict planning contract after near-miss
	// labels are repaired. A detail page inside a set or other mixed
	// plan is filed under the closest category instead of failing the
	// whole plan, as the web planner does.
	strict := draft.ImageType == "detail"
	if strict && strings.TrimSpace(image.PerformanceAngle) == "" {
		return &ValidationError{Message: "详情策划缺少本页性能/体验角度，请由 Agent 补全后再试"}
	}
	image.PerformanceAngle = RepairPerformanceAngle(image.PerformanceAngle, !strict)
	if !PerformanceAnglePattern.MatchString(image.PerformanceAngle) {
		return &ValidationError{Message: "详情页性能/体验角度缺少策划分类，请由 Agent 补全后再试"}
	}
	component := strings.TrimSpace(image.InformationComponent)
	if strict && !regexp.MustCompile(`^(卖点总览|标题导语|细节放大窗|场景注释|侧栏目录|规格卡|步骤编号|双栏对照|图标组|留白收束|无文字陈列)[｜:：].{12,}`).MatchString(component) {
		return &ValidationError{Message: "详情页缺少具体的信息组件与版式设计，请由 Agent 补全后再试"}
	}
	return nil
}

func ValidatePageCopy(draft catalog.Draft, image *model.EcommercePlanTask) (bool, error) {
	purpose := draft.TypeOptions["purpose"]
	listingMain := ListingMainImage(draft.Platform, image.ImageType, purpose) || ListingMainImage(draft.Platform, draft.ImageType, purpose)
	noText := draft.NoText || listingMain || PlatformNoText(draft.Platform, image.ImageType, purpose) || image.ImageType == "white" || image.ImageType == "three-view" || draft.CloneOptions["copyMode"] == "none" || (draft.CreativeOptions != nil && draft.CreativeOptions.TextMode == "none")
	if noText {
		image.Copy = ""
	} else if strings.TrimSpace(image.Copy) == "" {
		return false, &ValidationError{Message: "策划结果缺少可直接上图的文案"}
	} else if ConsumerCopyHasDirections(image.Copy) {
		return false, &ValidationError{Message: "策划结果把镜头或排版说明写进了消费者文案，请重新策划"}
	}
	return noText, nil
}

func ApplyImagePromptRules(image *model.EcommercePlanTask, metadata map[string]any) {
	if !strings.Contains(image.Prompt, ProductAnchor) {
		image.Prompt = ProductAnchor + ", " + image.Prompt
	}
	if !strings.Contains(image.Prompt, HumanPhotographyKnowledge) {
		image.Prompt += "\n" + HumanPhotographyKnowledge
	}
	if !strings.Contains(image.Prompt, LayoutSafetyRule) {
		image.Prompt += "\n" + LayoutSafetyRule
	}
	if rules := ecommerceskills.ImageRulesFromMetadata(metadata); rules != "" && !strings.Contains(image.Prompt, rules) {
		image.Prompt += "\n" + rules
	}
	// The confirmed direction's visual lock is enforced server-side, so the
	// image task always carries the selected palette, light and layout even
	// when the model paraphrased or dropped it.
	if lock := stringValue(metadata["ecommerceDirectionLock"]); lock != "" && !strings.Contains(image.Prompt, lock) {
		image.Prompt = strings.TrimSpace(image.Prompt) + "\n" + lock
	}
}

func FinalizePlanFacts(draft catalog.Draft, plan *model.EcommercePlan, inferred []string) error {
	if draft.ImageType == "sku" {
		for _, sku := range draft.Skus {
			count := 0
			for _, image := range plan.Images {
				if image.SkuID == sku.ID {
					count++
				}
			}
			if count != sku.Count {
				return &ValidationError{Message: "策划结果中的 SKU 张数不匹配"}
			}
		}
	}
	if draft.ImageType == "detail" && len(plan.UncertainFacts) > 0 {
		// Detail pages keep the Agent's inferred product information; the
		// open questions become items for the seller to verify instead of
		// being stripped from the copy before generation.
		inferred = append(inferred, plan.UncertainFacts...)
		plan.UncertainFacts = []string{}
	}
	if inferred = UniqueStrings(inferred); len(inferred) > 0 {
		plan.QualityChecks = append(plan.QualityChecks, "发布前请商家核对 Agent 推断的商品信息（与实物不符请修改该页文案后重新生成）："+strings.Join(inferred, "、"))
	}
	if policy, ok := PlatformKnowledgeFor(draft.Platform); ok {
		plan.QualityChecks = append(plan.QualityChecks, "发布前核对站点、类目、成片文字与实物、图片文件规格及商品资质；平台资料适用范围："+policy.Scope)
		if policy.ID == "etsy" && len(policy.OfficialRules) > 0 {
			plan.QualityChecks = append(plan.QualityChecks, policy.OfficialRules[0])
		}
	}
	return nil
}
