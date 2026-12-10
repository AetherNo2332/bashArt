package application

import (
	"encoding/json"
	"errors"
	"fmt"

	"strings"

	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/model"
)

func (s *Runtime) CreateEcommerceProject(userID string) (*model.EcommerceProject, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.requireFeature(); err != nil {
		return nil, err
	}
	project := &model.EcommerceProject{ID: s.host.NewID(), UserID: userID, Name: "未命名商品", Status: "draft", DraftJSON: "{}", PlanJSON: "{}", ActiveRoundID: s.host.NewID(), Revision: 1}
	if err := s.repo.CreateEcommerceProject(project); err != nil {
		return nil, err
	}
	return project, nil
}

func (s *Runtime) EcommerceProject(userID, id string) (*model.EcommerceProject, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.EcommerceProjectView(userID, id, false)
}

// EcommerceProjectView optionally returns only the bounded active round. This
// is a read-only projection: legacy inline history is never converted here.
func (s *Runtime) EcommerceProjectView(userID, id string, activeOnly bool) (*model.EcommerceProject, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	project, err := s.repo.EcommerceProject(userID, id)
	if errors.Is(err, ErrNotFound) {
		return nil, kernel.WrapAppError(404, "电商项目不存在", err)
	}
	if err == nil && project == nil {
		return nil, ErrUnavailable
	}
	if err == nil {
		s.refreshEcommerceStatus(userID, project)
		var draft EcommerceDraft
		if json.Unmarshal([]byte(project.DraftJSON), &draft) == nil && draft.DirectionsTaskID == "" && draft.CreativeDirectionID == "" {
			if task, taskErr := s.repo.EcommerceDirectionsTask(userID, id, project.CreatedAt); taskErr == nil && task != nil {
				var input struct {
					Metadata map[string]json.RawMessage `json:"metadata"`
				}
				var source EcommerceDraft
				if json.Unmarshal([]byte(task.InputJSON), &input) == nil {
					raw := input.Metadata["ecommerceDraft"]
					if json.Unmarshal(raw, &source) == nil {
						source.DirectionsTaskID, source.PlanningTaskID = "", ""
						current := draft
						current.DirectionsTaskID, current.PlanningTaskID = "", ""
						a, _ := json.Marshal(source)
						b, _ := json.Marshal(current)
						if string(a) == string(b) {
							draft.DirectionsTaskID = task.ID
							raw, _ = json.Marshal(draft)
							project.DraftJSON = string(raw)
						}
					}
				}
			}
		}
	}
	if err == nil {
		if activeOnly {
			project.PlanJSON = ecommerceActivePlanJSON(project.PlanJSON)
		} else if project.ActiveRoundID != "" {
			// Bounded compatibility view: clients that do not request the active
			// plan still see the newest rounds, never the full history.
			project.PlanJSON = s.ecommercePlanWithRecentRounds(userID, project)
		}
		if count, countErr := s.repo.EcommerceRoundCount(userID, project.ID); countErr == nil {
			project.RoundCount = count
		}
		s.fillEcommerceCoverTasks(userID, project)
	}
	return project, err
}

func ecommerceActivePlanJSON(planJSON string) string {
	return ecommercecatalog.ActivePlanJSON(planJSON)
}

// ecommercePlanWithRecentRounds keeps old clients working: they get the active
// plan plus a bounded page of newer history instead of the whole archive.
func (s *Runtime) ecommercePlanWithRecentRounds(userID string, project *model.EcommerceProject) string {
	var plan model.EcommercePlan
	if json.Unmarshal([]byte(project.PlanJSON), &plan) != nil {
		return project.PlanJSON
	}
	plan.PreviousImages = nil
	rounds, _, err := s.repo.EcommerceRoundPage(userID, project.ID, ecommerceRoundPageDefault, 0)
	if err != nil {
		return project.PlanJSON
	}
	previous := make([]model.EcommercePlanTask, 0)
	for i := len(rounds) - 1; i >= 0; i-- {
		var archived model.EcommercePlan
		if json.Unmarshal([]byte(rounds[i].PlanJSON), &archived) != nil {
			continue
		}
		for _, image := range archived.Images {
			image.RoundID = rounds[i].ID
			previous = append(previous, image)
		}
	}
	if len(previous) > 0 {
		plan.PreviousImages = previous
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return project.PlanJSON
	}
	return string(raw)
}

func (s *Runtime) fillEcommerceCoverTasks(userID string, project *model.EcommerceProject) {
	if project == nil {
		return
	}
	ids := make([]string, 0, 4)
	var plan model.EcommercePlan
	if json.Unmarshal([]byte(project.PlanJSON), &plan) == nil {
		for _, image := range plan.Images {
			if image.TaskID != "" {
				ids = append(ids, image.TaskID)
			}
		}
	}
	if len(ids) < 4 {
		if more, err := s.repo.EcommerceRoundCoverTaskIDs(userID, project.ID, 4-len(ids)); err == nil {
			ids = append(ids, more...)
		}
	}
	project.CoverTaskIDs = ids
}

func (s *Runtime) EcommerceProjects(userID string) ([]model.EcommerceProject, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	projects, err := s.repo.EcommerceProjects(userID)
	if err != nil {
		return nil, err
	}
	for index := range projects {
		s.refreshEcommerceStatus(userID, &projects[index])
		s.fillEcommerceListMeta(userID, &projects[index])
	}
	return projects, nil
}

func (s *Runtime) EcommerceProjectPage(userID string, page, pageSize int) ([]model.EcommerceProject, int64, error) {
	if err := s.Ready(); err != nil {
		return nil, 0, err
	}
	projects, total, err := s.repo.EcommerceProjectPage(userID, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	for index := range projects {
		s.refreshEcommerceStatus(userID, &projects[index])
		s.fillEcommerceListMeta(userID, &projects[index])
	}
	return projects, total, nil
}

func (s *Runtime) fillEcommerceListMeta(userID string, project *model.EcommerceProject) {
	if count, err := s.repo.EcommerceRoundCount(userID, project.ID); err == nil {
		project.RoundCount = count
	}
	s.fillEcommerceCoverTasks(userID, project)
}

func (s *Runtime) DeleteEcommerceProjects(userID string, req DeleteEcommerceProjectsRequest) (int64, error) {
	if err := s.Ready(); err != nil {
		return 0, err
	}
	if err := s.requireFeature(); err != nil {
		return 0, err
	}
	if req.ExpectedTotal == nil || *req.ExpectedTotal < 1 || (req.All && len(req.IDs) != 0) || (!req.All && (len(req.IDs) == 0 || len(req.IDs) > 1000)) {
		return 0, kernel.BadAuthRequest("删除项目参数无效")
	}
	if !req.All {
		if *req.ExpectedTotal != int64(len(req.IDs)) {
			return 0, kernel.BadAuthRequest("删除项目数量无效")
		}
		seen := make(map[string]bool, len(req.IDs))
		for _, id := range req.IDs {
			if id == "" || len(id) > 64 || seen[id] {
				return 0, kernel.BadAuthRequest("项目 ID 为空、重复或过长")
			}
			seen[id] = true
		}
	}
	deleted, err := s.repo.DeleteEcommerceProjects(userID, req.IDs, req.All, *req.ExpectedTotal)
	if errors.Is(err, ErrProjectSelectionChanged) {
		return 0, kernel.WrapAppError(409, "项目列表已变化，请刷新后重新确认删除", err)
	}
	return deleted, err
}
func (s *Runtime) SaveEcommerceProject(userID, id string, req SaveEcommerceProjectRequest) (*model.EcommerceProject, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.requireFeature(); err != nil {
		return nil, err
	}
	project, err := s.EcommerceProject(userID, id)
	if err != nil {
		return nil, err
	}
	if req.Revision != project.Revision {
		return nil, kernel.BadAuthRequest("项目已在其他窗口更新，请刷新后重试")
	}
	if err := s.validateEcommerceDraftLimits(userID, &req); err != nil {
		return nil, err
	}
	if err := s.validateEcommerceDraftText(&req); err != nil {
		return nil, err
	}
	if err := s.validateEcommerceDraftDirection(userID, &req); err != nil {
		return nil, err
	}
	if err := s.validateEcommerceDraftImages(userID, &req); err != nil {
		return nil, err
	}
	if err := s.validateEcommerceDraftSkus(userID, &req); err != nil {
		return nil, err
	}
	if err := s.validateEcommerceDraftTasks(id, userID, &req); err != nil {
		return nil, err
	}
	if err := s.validateEcommercePlanHistory(userID, &req); err != nil {
		return nil, err
	}
	if err := s.validateEcommercePlannedDraft(userID, &req); err != nil {
		return nil, err
	}
	draftJSON, err := json.Marshal(req.Draft)
	if err != nil {
		return nil, err
	}
	planJSON := []byte("{}")
	if req.Plan != nil {
		planJSON, err = json.Marshal(req.Plan)
		if err != nil {
			return nil, err
		}
	}
	project.Name, err = ecommerceProjectName(req)
	if err != nil {
		return nil, err
	}
	project.DraftJSON = string(draftJSON)
	project.PlanJSON = string(planJSON)
	project.Status = "draft"
	if req.Draft.PlanningTaskID != "" {
		project.Status = "planning"
	} else if req.Plan != nil {
		project.Status = "awaiting_confirmation"
	}
	s.refreshEcommerceStatus(userID, project)
	return s.persistEcommerceProject(project, req)
}

func ecommerceProjectName(req SaveEcommerceProjectRequest) (string, error) {
	name, ok := ecommercecatalog.NormalizeProjectName(req.Name, req.Draft.ProductName)
	if !ok {
		return "", kernel.BadAuthRequest("项目名称过长")
	}
	return name, nil
}

func (s *Runtime) refreshEcommerceStatus(userID string, project *model.EcommerceProject) {
	var draft EcommerceDraft
	if json.Unmarshal([]byte(project.DraftJSON), &draft) != nil {
		return
	}
	if s.refreshEcommerceDraftTaskStatus(userID, project, draft) {
		return
	}
	var plan model.EcommercePlan
	if json.Unmarshal([]byte(project.PlanJSON), &plan) != nil || len(plan.Images) == 0 {
		project.Status = "draft"
		return
	}
	queued, running, succeeded, failed, cancelled := 0, 0, 0, 0, 0
	for _, image := range plan.Images {
		if image.TaskID == "" {
			continue
		}
		task, err := s.repo.TaskForUser(userID, image.TaskID)
		if err != nil || task == nil {
			continue
		}
		switch task.Status {
		case model.TaskStatusSucceeded:
			succeeded++
		case model.TaskStatusFailed:
			failed++
		case model.TaskStatusCancelled:
			cancelled++
		case model.TaskStatusRunning:
			running++
		default:
			queued++
		}
	}
	switch {
	case succeeded == len(plan.Images):
		project.Status = "completed"
	case running > 0:
		project.Status = "running"
	case queued > 0:
		project.Status = "queued"
	case succeeded > 0 && failed+cancelled > 0:
		project.Status = "partial_success"
	case failed > 0:
		project.Status = "failed"
	case cancelled > 0:
		project.Status = "cancelled"
	default:
		project.Status = "awaiting_confirmation"
	}
}

func validEcommerceReferenceRole(role string) bool {
	return ecommercecatalog.ValidReferenceRole(role)
}

func (s *Runtime) validateEcommercePlan(userID string, plan *model.EcommercePlan) error {
	if len(plan.InputSignature) > 128000 {
		return kernel.BadAuthRequest("策划参数快照过长")
	}
	if len(plan.Images) < 1 || len(plan.Images) > 30 {
		return kernel.BadAuthRequest("策划图片数量须为1到30张")
	}
	if strings.TrimSpace(plan.ProductSummary) == "" || strings.TrimSpace(plan.VisualStrategy) == "" {
		return kernel.BadAuthRequest("策划缺少商品分析或视觉策略")
	}
	seen := make(map[string]bool, len(plan.Images))
	seenTasks := make(map[string]bool, len(plan.Images))
	for index, image := range plan.Images {
		if image.ID == "" || seen[image.ID] {
			return kernel.BadAuthRequest(fmt.Sprintf("第%d张图片的策划ID无效", index+1))
		}
		seen[image.ID] = true
		for _, value := range []string{image.ImageType, image.Platform, image.Language, image.Goal, image.Theme, image.Composition, image.MainVisual, image.Fidelity, image.Prompt, image.ImageModel, image.Ratio, image.Resolution} {
			if value == "" {
				return kernel.BadAuthRequest(fmt.Sprintf("第%d张图片的策划字段不完整", index+1))
			}
		}
		if len(image.Prompt) > 32000 {
			return kernel.BadAuthRequest("图片提示词过长")
		}
		if image.TaskID == "" {
			if ecommerceagent.PlatformNoText(image.Platform, image.ImageType, "") && strings.TrimSpace(image.Copy) != "" {
				return kernel.BadAuthRequest(fmt.Sprintf("第%d张按所选平台采用无新增文字方案，请清空文案后再生成", index+1))
			}
			if phrase := ecommerceagent.RestrictedListingPhrase(image.Copy); phrase != "" {
				return kernel.BadAuthRequest(fmt.Sprintf("第%d张文案含高风险宣传词「%s」，请改为有依据的具体描述", index+1, phrase))
			}
		}
		if err := s.validatePlanImageTask(userID, image.TaskID, seenTasks); err != nil {
			return err
		}
	}
	return nil
}

func (s *Runtime) refreshEcommerceDraftTaskStatus(userID string, project *model.EcommerceProject, draft EcommerceDraft) bool {
	if draft.PlanningTaskID != "" {
		if task, err := s.repo.TaskForUser(userID, draft.PlanningTaskID); err == nil && task != nil {
			switch task.Status {
			case model.TaskStatusFailed:
				project.Status = "failed"
			case model.TaskStatusCancelled:
				project.Status = "cancelled"
			default:
				project.Status = "planning"
			}
		}
		return true
	}
	if draft.DirectionsTaskID != "" && draft.CreativeDirectionID == "" {
		if task, err := s.repo.TaskForUser(userID, draft.DirectionsTaskID); err == nil && task != nil {
			switch task.Status {
			case model.TaskStatusFailed:
				project.Status = "failed"
			case model.TaskStatusCancelled:
				project.Status = "cancelled"
			case model.TaskStatusSucceeded:
				project.Status = "awaiting_confirmation"
			default:
				project.Status = "planning"
			}
			return true
		}
	}
	return false
}

func (s *Runtime) validatePlanImageTask(userID, taskID string, seen map[string]bool) error {
	if taskID == "" {
		return nil
	}
	if seen[taskID] {
		return kernel.BadAuthRequest("同一生成任务不能绑定多张策划图")
	}
	seen[taskID] = true
	item, err := s.repo.TaskForUser(userID, taskID)
	if err != nil {
		return kernel.WrapAppError(400, "生成任务不存在或不属于当前用户", err)
	}
	if item == nil {
		return ErrUnavailable
	}
	if item.Type != "canvas_image" {
		return kernel.BadAuthRequest("生成任务不存在或不属于当前用户")
	}
	return nil
}
