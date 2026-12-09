package application

import (
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Runtime) validateEcommerceDraftLimits(userID string, req *SaveEcommerceProjectRequest) error {
	if req.Draft.Count < 1 || req.Draft.Count > 30 {
		return kernel.BadAuthRequest("生成数量须为1到30张")
	}
	if len(req.Draft.References)+len(req.Draft.LayoutReferences) > 24 || len(req.Draft.Skus) > 30 {
		return kernel.BadAuthRequest("参考图片或SKU数量超出限制")
	}
	if len(req.Draft.SkillIDs) > 8 {
		return kernel.BadAuthRequest("每轮最多选择 8 个 Skills")
	}
	if err := validateEcommerceCreativeOptions(req.Draft.CreativeOptions); err != nil {
		return err
	}
	if err := s.validateEcommerceReferenceDraft(userID, &req.Draft, req.Plan != nil); err != nil {
		return err
	}

	return nil
}

func (s *Runtime) validateEcommerceDraftText(req *SaveEcommerceProjectRequest) error {
	if len(req.Draft.TypeOptions) > 16 {
		return kernel.BadAuthRequest("创作类型参数超出限制")
	}
	for key, value := range req.Draft.TypeOptions {
		if len(key) > 80 || len(value) > 4000 {
			return kernel.BadAuthRequest("创作类型参数过长")
		}
	}
	if len(strings.TrimSpace(req.Draft.ProductName)) > 160 || len(req.Draft.Instruction) > 8000 {
		return kernel.BadAuthRequest("商品名称或策划要求过长")
	}

	return nil
}

func (s *Runtime) validateEcommerceDraftDirection(userID string, req *SaveEcommerceProjectRequest) error {
	if req.Draft.CreativeRecommendationID != "" || req.Draft.CreativeDirectionID != "" {
		selection, err := s.repo.EcommerceRecommendation(userID, req.Draft.CreativeRecommendationID)
		if err != nil || selection == nil || selection.SelectedDirectionID == "" || selection.SelectedDirectionID != req.Draft.CreativeDirectionID {
			return kernel.WrapAppError(400, "所选创意方向不存在或不属于当前用户", err)
		}
	}
	if req.Draft.Platform == "" || req.Draft.ImageType == "" {
		return kernel.BadAuthRequest("请选择平台和图片类型")
	}

	return nil
}

func (s *Runtime) validateEcommerceDraftImages(userID string, req *SaveEcommerceProjectRequest) error {
	for _, ref := range append(append([]EcommerceReference{}, req.Draft.References...), req.Draft.LayoutReferences...) {
		if !validEcommerceReferenceRole(ref.Role) {
			return kernel.BadAuthRequest("参考图片用途无效")
		}
		resource, e := s.repo.ResourceForUser(userID, ref.ResourceID)
		if e != nil || !readyImageResource(resource) {
			return kernel.WrapAppError(400, "参考图片不存在或不可用", e)
		}
	}
	if req.Draft.ModelEnabled && req.Draft.PrimaryModelResourceID != "" {
		found := false
		for _, ref := range req.Draft.References {
			if ref.Role == "model" && ref.ResourceID == req.Draft.PrimaryModelResourceID {
				found = true
				break
			}
		}
		if !found {
			return kernel.BadAuthRequest("主模特必须属于已添加的模特参考图")
		}
	}

	return nil
}

func (s *Runtime) validateEcommerceDraftSkus(userID string, req *SaveEcommerceProjectRequest) error {
	for _, sku := range req.Draft.Skus {
		if sku.Count < 0 || sku.Count > 30 {
			return kernel.BadAuthRequest("SKU生成数量无效")
		}
		if sku.ResourceID != "" {
			resource, e := s.repo.ResourceForUser(userID, sku.ResourceID)
			if e != nil || !readyImageResource(resource) {
				return kernel.WrapAppError(400, "SKU参考图不存在或不可用", e)
			}
			linked := false
			for _, ref := range req.Draft.References {
				if ref.Role == "sku" && ref.ResourceID == sku.ResourceID {
					linked = true
					break
				}
			}
			if !linked {
				return kernel.BadAuthRequest("SKU参考图须加入商品参考图列表")
			}
		}
	}

	return nil
}

func (s *Runtime) validateEcommerceDraftTasks(id string, userID string, req *SaveEcommerceProjectRequest) error {
	if req.Draft.PlanningTaskID != "" {
		task, e := s.repo.TaskForUser(userID, req.Draft.PlanningTaskID)
		if e != nil || task == nil || task.Type != "canvas_text" {
			return kernel.WrapAppError(400, "策划任务不存在或不属于当前用户", e)
		}
	}
	if req.Draft.DirectionsTaskID != "" {
		task, e := s.repo.TaskForUser(userID, req.Draft.DirectionsTaskID)
		var input struct {
			Metadata struct {
				ProjectID string `json:"ecommerceProjectId"`
				Stage     string `json:"stage"`
			} `json:"metadata"`
		}
		if e != nil || task == nil || task.Type != "canvas_text" {
			return kernel.WrapAppError(400, "商品分析任务不存在或不属于当前项目", e)
		}
		if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
			return kernel.WrapAppError(400, "商品分析任务不存在或不属于当前项目", err)
		}
		if input.Metadata.ProjectID != id || input.Metadata.Stage != "creative-directions" {
			return kernel.BadAuthRequest("商品分析任务不存在或不属于当前项目")
		}
	}

	return nil
}

func (s *Runtime) validateEcommercePlanHistory(userID string, req *SaveEcommerceProjectRequest) error {
	if req.HistoryMode != "" && req.HistoryMode != "rounds" {
		return kernel.BadAuthRequest("不支持的保存历史模式")
	}
	if req.HistoryMode == "rounds" {
		return validateEcommerceActivePlan(req.Plan)
	}
	if req.Plan != nil {
		if len(req.Plan.Images) == 0 && len(req.Plan.PreviousImages) == 0 {
			return kernel.BadAuthRequest("策划图片不能为空")
		}
		if len(req.Plan.PreviousImages)+len(req.Plan.Images) > 500 {
			return kernel.BadAuthRequest("当前画布已达500张历史图片，请新建项目继续")
		}
		seen := map[string]bool{}
		for _, image := range append(append([]model.EcommercePlanTask{}, req.Plan.PreviousImages...), req.Plan.Images...) {
			if image.ID == "" || seen[image.ID] {
				return kernel.BadAuthRequest("画布图片ID重复或为空")
			}
			seen[image.ID] = true
		}
		for _, image := range req.Plan.PreviousImages {
			if len(image.SourceDraft) > 128<<10 {
				return kernel.BadAuthRequest("历史图片参数快照过长")
			}
			task, err := s.repo.TaskForUser(userID, image.TaskID)
			if image.TaskID == "" || err != nil || task == nil || task.Type != "canvas_image" {
				return kernel.WrapAppError(400, "历史生成任务不存在或不属于当前用户", err)
			}
		}
	}

	return nil
}

func validateEcommerceActivePlan(plan *model.EcommercePlan) error {
	if err := ecommercecatalog.ValidateActivePlan(plan); err != nil {
		if errors.Is(err, ecommercecatalog.ErrPlanInlineHistory) {
			return kernel.WrapAppError(400, "历史轮次由服务端单独保存，请刷新页面后重试", err)
		}
		return kernel.WrapAppError(400, "画布图片ID重复或为空", err)
	}
	return nil
}

func (s *Runtime) validateEcommercePlannedDraft(userID string, req *SaveEcommerceProjectRequest) error {
	if req.Plan != nil && len(req.Plan.Images) > 0 {
		if err := s.validateEcommercePlan(userID, req.Plan); err != nil {
			return err
		}
		if err := s.validateEcommerceReferencePlan(userID, req.Draft, req.Plan); err != nil {
			return err
		}
		if len(req.Plan.Images) != req.Draft.Count {
			return kernel.BadAuthRequest("策划图片数量与当前设置不一致，请重新策划")
		}
		if req.Draft.ImageType == "sku" {
			counts := make(map[string]int, len(req.Draft.Skus))
			for _, sku := range req.Draft.Skus {
				if sku.ID == "" || strings.TrimSpace(sku.Name) == "" {
					return kernel.BadAuthRequest("SKU名称或ID不能为空")
				}
				if _, exists := counts[sku.ID]; exists {
					return kernel.BadAuthRequest("SKU ID不能重复")
				}
				counts[sku.ID] = 0
			}
			for _, image := range req.Plan.Images {
				if _, exists := counts[image.SkuID]; !exists {
					return kernel.BadAuthRequest("SKU策划图未关联有效SKU")
				}
				counts[image.SkuID]++
			}
			for _, sku := range req.Draft.Skus {
				if counts[sku.ID] != sku.Count {
					return kernel.BadAuthRequest("SKU策划张数与商品设置不一致")
				}
			}
		}
	}
	return nil
}

// Creative options are persisted with the same draft snapshot consumed by
// planning; the DTO and its value contract are owned by ecommercecatalog.
type EcommerceCreativeOptions = ecommercecatalog.CreativeOptions

func validateEcommerceCreativeOptions(options *EcommerceCreativeOptions) error {
	if err := ecommercecatalog.ValidateCreativeOptions(options); err != nil {
		return kernel.WrapAppError(400, err.Error(), err)
	}
	return nil
}
