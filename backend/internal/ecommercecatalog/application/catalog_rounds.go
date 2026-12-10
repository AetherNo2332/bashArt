package application

import (
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// Round DTOs and projection are owned by ecommercecatalog.
type (
	EcommerceRoundView               = ecommercecatalog.RoundView
	EcommerceRoundPageResult         = ecommercecatalog.RoundPageResult
	EcommerceRoundConversion         = ecommercecatalog.RoundConversion
	EcommerceRoundImageUpdateRequest = ecommercecatalog.RoundImageUpdateRequest
)

const (
	ecommerceRoundPageMax     = ecommercecatalog.RoundPageMax
	ecommerceRoundPageDefault = ecommercecatalog.RoundPageDefault
)

func (s *Runtime) persistEcommerceProject(project *model.EcommerceProject, req SaveEcommerceProjectRequest) (*model.EcommerceProject, error) {
	if req.HistoryMode != "rounds" {
		if err := s.repo.SaveEcommerceProject(project, req.Revision); err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil, kernel.WrapAppError(400, "项目已更新，请刷新后重试", err)
			}
			return nil, err
		}
		return project, nil
	}
	err := s.repo.SaveEcommerceProjectRounds(project, req.Revision, RoundsSaveOptions{
		RoundMode: true, AdvanceRound: req.AdvanceRound, ActiveRoundID: req.ActiveRoundID,
	})
	if errors.Is(err, ErrRoundConflict) {
		return nil, kernel.WrapAppError(409, "项目已在其他窗口更新，请刷新后重试", err)
	}
	if err != nil {
		return nil, err
	}
	if count, err := s.repo.EcommerceRoundCount(project.UserID, project.ID); err == nil {
		project.RoundCount = count
	}
	return project, nil
}

func ecommerceRoundView(round *model.EcommerceRound) EcommerceRoundView {
	return ecommercecatalog.RoundViewFrom(round)
}

func (s *Runtime) EcommerceRoundPage(userID, projectID string, limit, before int) (*EcommerceRoundPageResult, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.requireFeature(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = ecommerceRoundPageDefault
	}
	if limit > ecommerceRoundPageMax {
		limit = ecommerceRoundPageMax
	}
	if before < 0 {
		return nil, kernel.BadAuthRequest("历史分页游标无效")
	}
	project, err := s.repo.EcommerceProject(userID, projectID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, kernel.WrapAppError(404, "电商项目不存在", err)
		}
		return nil, err
	}
	if project == nil {
		return nil, ErrUnavailable
	}
	rounds, total, err := s.repo.EcommerceRoundPage(userID, projectID, limit, before)
	if err != nil {
		return nil, err
	}
	result := &EcommerceRoundPageResult{Rounds: make([]EcommerceRoundView, 0, len(rounds)), Total: total}
	for i := range rounds {
		result.Rounds = append(result.Rounds, ecommerceRoundView(&rounds[i]))
	}
	if len(rounds) > 0 {
		result.HasMore = int64(rounds[len(rounds)-1].Ordinal) > 1
	}
	return result, nil
}

func (s *Runtime) ConvertEcommerceRounds(userID, projectID string, expectedRevision int64) (*model.EcommerceProject, EcommerceRoundConversion, error) {
	if err := s.Ready(); err != nil {
		return nil, EcommerceRoundConversion{}, err
	}
	var conversion EcommerceRoundConversion
	if err := s.requireFeature(); err != nil {
		return nil, conversion, err
	}
	project, created, err := s.repo.ConvertEcommerceProjectRounds(userID, projectID, expectedRevision)
	if errors.Is(err, ErrRoundConflict) {
		return nil, conversion, kernel.WrapAppError(409, "项目已在其他窗口更新，请刷新后重试", err)
	}
	if errors.Is(err, ErrNotFound) {
		return nil, conversion, kernel.WrapAppError(404, "电商项目不存在", err)
	}
	if err != nil {
		return nil, conversion, err
	}
	if project == nil {
		return nil, conversion, ErrUnavailable
	}
	conversion.CreatedRounds = created
	if total, images, err := s.repo.EcommerceRoundStats(userID, projectID); err == nil {
		conversion.TotalRounds = total
		conversion.TotalImages = images
	}
	project.RoundCount = conversion.TotalRounds
	s.fillEcommerceCoverTasks(userID, project)
	return project, conversion, nil
}

func (s *Runtime) UpdateEcommerceRoundImage(userID, projectID, roundID, imageID string, req EcommerceRoundImageUpdateRequest) (*EcommerceRoundView, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.requireFeature(); err != nil {
		return nil, err
	}
	if (req.Image == nil) == !req.Remove {
		return nil, kernel.BadAuthRequest("请指定要更新的图片或移除操作")
	}
	if strings.TrimSpace(imageID) == "" {
		return nil, kernel.BadAuthRequest("图片ID不能为空")
	}
	round, err := s.repo.EcommerceRound(userID, projectID, roundID)
	if errors.Is(err, ErrNotFound) {
		return nil, kernel.WrapAppError(404, "历史轮次不存在", err)
	}
	if err != nil {
		return nil, err
	}
	if round == nil {
		return nil, ErrUnavailable
	}
	if req.Image != nil {
		image := *req.Image
		if err := s.validateRoundImageUpdate(userID, imageID, round, image); err != nil {
			return nil, err
		}
		req.Image = &image
	}
	updated, _, err := s.repo.UpdateEcommerceRoundImage(userID, projectID, roundID, imageID, RoundImageUpdate{ExpectedVersion: req.Version, Image: req.Image, Remove: req.Remove})
	if errors.Is(err, ErrRoundConflict) {
		return nil, kernel.WrapAppError(409, "这轮历史已在其他窗口更新，请刷新后重试", err)
	}
	if errors.Is(err, ErrNotFound) {
		return nil, kernel.WrapAppError(400, "图片不在该历史轮次中", err)
	}
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return nil, ErrUnavailable
	}
	view := ecommerceRoundView(updated)
	return &view, nil
}

func (s *Runtime) validateRoundImageUpdate(userID, imageID string, round *model.EcommerceRound, image model.EcommercePlanTask) error {
	if image.ID != imageID {
		return kernel.BadAuthRequest("图片ID与路径不一致")
	}
	if len(image.Prompt) > 32000 {
		return kernel.BadAuthRequest("图片提示词过长")
	}
	if len(image.SourceDraft) > 128<<10 {
		return kernel.BadAuthRequest("历史图片参数快照过长")
	}
	if image.TaskID != "" {
		task, err := s.repo.TaskForUser(userID, image.TaskID)
		if err != nil || task == nil || task.Type != "canvas_image" {
			return kernel.WrapAppError(400, "生成任务不存在或不属于当前用户", err)
		}
		var plan model.EcommercePlan
		if json.Unmarshal([]byte(round.PlanJSON), &plan) == nil {
			for _, existing := range plan.Images {
				if existing.ID != imageID && existing.TaskID == image.TaskID {
					return kernel.BadAuthRequest("同一生成任务不能绑定多张策划图")
				}
			}
		}
	}
	return nil
}
