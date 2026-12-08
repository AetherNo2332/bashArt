package app

import (
	"fmt"
	"strings"

	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/model"
)

func isEcommerceLayoutRole(role string) bool {
	return ecommercecatalog.IsLayoutRole(role)
}

func ecommerceLayoutSources(draft EcommerceDraft) []EcommerceReference {
	return ecommercecatalog.LayoutSources(draft)
}

func (s *Service) validateEcommerceReferenceDraft(userID string, draft *EcommerceDraft, hasPlan bool) error {
	switch draft.ReferenceMode {
	case "", "product", "style", "detail":
	default:
		return BadAuthRequest("参考模式无效，请重新选择")
	}
	active := draft.ReferenceMode == "style" || draft.ReferenceMode == "detail"
	separated := draft.LayoutReferences != nil
	references, err := ecommercecatalog.ValidateReferenceGroups(*draft)
	if err != nil {
		return BadAuthRequest(err.Error())
	}
	if draft.LayoutReferenceID != "" && !references.Found {
		if active && !separated {
			return BadAuthRequest("版式参考图必须属于本项目已添加的参考图片")
		}
		resource, err := s.repo.ResourceForUser(userID, draft.LayoutReferenceID)
		if err != nil || resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
			return BadAuthRequest("版式参考图不存在或不属于当前用户")
		}
		// Removing an inactive source should not leave a dangling deletion-protection reference.
		draft.LayoutReferenceID = ""
	}
	if active && !separated && (references.SourceRole == "model" || references.SourceRole == "logo") {
		return BadAuthRequest("模特图或品牌标识不能作为版式参考来源")
	}
	if hasPlan && active {
		if len(ecommerceLayoutSources(*draft)) == 0 {
			return BadAuthRequest("参考方案缺少独立借鉴图片，请添加后重新策划")
		}
		if separated && !references.HasPrimary {
			return BadAuthRequest("请先上传商品主图，借鉴图片不能代替真实商品素材")
		}
	}
	return nil
}

func (s *Service) validateEcommerceReferencePlan(userID string, draft EcommerceDraft, plan *model.EcommercePlan) error {
	active := draft.ReferenceMode == "style" || draft.ReferenceMode == "detail"
	if len(plan.ReferenceSummary) > 32000 {
		return BadAuthRequest("参考图分析摘要过长")
	}
	if active && strings.TrimSpace(plan.ReferenceSummary) == "" {
		return BadAuthRequest("参考方案缺少借鉴图片分析摘要，请重新策划")
	}
	sources := ecommerceLayoutSources(draft)
	references := make(map[string]int, len(sources))
	for index, reference := range sources {
		if _, duplicate := references[reference.ResourceID]; duplicate {
			return BadAuthRequest("借鉴图片不能重复")
		}
		references[reference.ResourceID] = index
	}
	detail := draft.ReferenceMode == "detail"
	coverage := ecommercecatalog.NewReferenceCoverage()
	for index, image := range plan.Images {
		screen := image.ReferenceScreen
		if screen == nil {
			if detail {
				return BadAuthRequest(fmt.Sprintf("第%d屏缺少详情参考分析，请重新策划", index+1))
			}
			continue
		}
		position, found := references[screen.SourceResourceID]
		if screen.SourceResourceID == "" || !found {
			return BadAuthRequest(fmt.Sprintf("第%d屏的来源与所选参考图不一致", index+1))
		}
		if err := ecommercecatalog.ValidateReferenceScreen(screen, index, detail); err != nil {
			return BadAuthRequest(err.Error())
		}
		if detail {
			if err := coverage.Include(position, screen); err != nil {
				return BadAuthRequest(err.Error())
			}
		}
		if err := s.validateEcommerceScreenResource(userID, screen.ResourceID, index); err != nil {
			return err
		}
	}
	if detail && !coverage.CoverageComplete(len(sources)) {
		return BadAuthRequest("详情参考须完整覆盖每张借鉴图片及其底部，请重新策划")
	}
	return nil
}

func (s *Service) validateEcommerceScreenResource(userID, resourceID string, index int) error {
	if resourceID == "" {
		return nil
	}
	resource, err := s.repo.ResourceForUser(userID, resourceID)
	if err != nil || resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
		return BadAuthRequest(fmt.Sprintf("第%d屏的裁剪图片不存在或不属于当前用户", index+1))
	}
	return nil
}
