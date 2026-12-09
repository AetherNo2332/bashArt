package application

import (
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Runtime) DeleteProject(userID string, id string) error {
	if _, err := s.store.ProjectForUser(userID, id); err != nil {
		return err
	}
	canvases, err := s.store.ProjectCanvasDocuments(userID, id)
	if err != nil {
		return err
	}
	projectScopeIDs := make([]string, 0, len(canvases)+1)
	projectScopeIDs = append(projectScopeIDs, id)
	canvasUpdates := make([]model.CanvasProject, 0, len(canvases))
	deleteTime := time.Now()
	for _, canvas := range canvases {
		if docErr := s.store.ValidateCanvasDocument(&canvas); docErr != nil {
			return kernel.BadAuthRequest("画布数据格式错误，无法解除项目关系")
		}
		canvas.UpdatedAt = deleteTime
		canvasUpdates = append(canvasUpdates, canvas)
		projectScopeIDs = append(projectScopeIDs, canvas.ID)
	}
	activeTaskCount, err := s.store.ActiveTaskCountForProjectIDs(userID, projectScopeIDs)
	if err != nil {
		return err
	}
	if activeTaskCount > 0 {
		return kernel.BadAuthRequest("项目仍有进行中的生成任务，请等待任务完成或取消后再删除")
	}
	if err := s.store.DeleteProject(userID, id, canvasUpdates); err != nil {
		if errors.Is(err, ErrProjectHasActiveTasks) {
			return kernel.BadAuthRequest("项目仍有进行中的生成任务，请等待任务完成或取消后再删除")
		}
		return err
	}
	return nil
}

func (s *Runtime) activeProjectForUser(userID string, projectID string) (*model.Project, error) {
	project, err := s.store.ProjectForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	if project.Status == model.ProjectStatusArchived {
		return nil, kernel.BadAuthRequest("项目已归档，不能修改短剧生产数据")
	}
	return project, nil
}

func (s *Runtime) CreateProjectUnit(userID string, projectID string, req CreateProjectUnitRequest) (model.ProjectUnit, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return model.ProjectUnit{}, err
	}
	unit, err := newProjectUnit(projectID, req, req.Position)
	if err != nil {
		return model.ProjectUnit{}, err
	}
	if err := s.store.CreateProjectUnit(&unit); err != nil {
		return model.ProjectUnit{}, err
	}
	if err := s.store.BumpProjectRevision(projectID); err != nil {
		return model.ProjectUnit{}, err
	}
	return unit, nil
}

func (s *Runtime) GetProjectUnit(userID string, projectID string, unitID string) (model.ProjectUnit, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return model.ProjectUnit{}, err
	}
	unit, err := s.store.ProjectUnit(projectID, strings.TrimSpace(unitID))
	if err != nil {
		return model.ProjectUnit{}, err
	}
	return *unit, nil
}

func (s *Runtime) ImportProjectUnits(userID string, projectID string, req ImportProjectUnitsRequest) ([]model.ProjectUnit, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return nil, err
	}
	if len(req.Units) == 0 || len(req.Units) > 2500 {
		return nil, kernel.BadAuthRequest("一次导入的章节数量必须在 1 到 2500 之间")
	}
	existing, err := s.store.ProjectUnits(projectID)
	if err != nil {
		return nil, err
	}
	units := make([]model.ProjectUnit, 0, len(req.Units))
	for index, input := range req.Units {
		unit, unitErr := newProjectUnit(projectID, input, len(existing)+index)
		if unitErr != nil {
			return nil, unitErr
		}
		units = append(units, unit)
	}
	if err := s.store.ImportProjectUnits(projectID, units); err != nil {
		return nil, err
	}
	return units, nil
}

func (s *Runtime) ReorderProjectUnits(userID string, projectID string, req ReorderProjectUnitsRequest) error {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return err
	}
	units, err := s.store.ProjectUnits(projectID)
	if err != nil {
		return err
	}
	if len(req.UnitIDs) != len(units) {
		return kernel.BadAuthRequest("章节排序列表不完整")
	}
	existing := make(map[string]struct{}, len(units))
	for _, unit := range units {
		existing[unit.ID] = struct{}{}
	}
	seen := make(map[string]struct{}, len(req.UnitIDs))
	normalizedIDs := make([]string, 0, len(req.UnitIDs))
	for _, rawID := range req.UnitIDs {
		id := strings.TrimSpace(rawID)
		if _, ok := existing[id]; !ok {
			return kernel.BadAuthRequest("章节排序包含无效章节")
		}
		if _, duplicate := seen[id]; duplicate {
			return kernel.BadAuthRequest("章节排序包含重复章节")
		}
		seen[id] = struct{}{}
		normalizedIDs = append(normalizedIDs, id)
	}
	return s.store.ReorderProjectUnits(projectID, normalizedIDs)
}

func (s *Runtime) DeleteProjectUnit(userID string, projectID string, unitID string) error {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return err
	}
	if _, err := s.store.ProjectUnit(projectID, unitID); err != nil {
		return err
	}
	return s.store.DeleteProjectUnit(projectID, unitID)
}

func newProjectUnit(projectID string, req CreateProjectUnitRequest, position int) (model.ProjectUnit, error) {
	kind := model.ProjectUnitKind(strings.TrimSpace(req.Kind))
	if kind == "" {
		kind = model.ProjectUnitKindChapter
	}
	if kind != model.ProjectUnitKindChapter && kind != model.ProjectUnitKindEpisode {
		return model.ProjectUnit{}, kernel.BadAuthRequest("不支持的项目单元类型")
	}
	title := model.NormalizeProjectUnitTitle(req.Title)
	if title == "" {
		return model.ProjectUnit{}, kernel.BadAuthRequest("章节标题不能为空")
	}
	if !model.ValidProjectUnitTitle(title) {
		return model.ProjectUnit{}, kernel.BadAuthRequest("章节标题不能超过 240 个字符")
	}
	if position < 0 {
		position = 0
	}
	now := time.Now()
	unit := model.ProjectUnit{ID: kernel.NewID(), ProjectID: projectID, Kind: kind, Title: title, SourceText: req.SourceText, WordCount: model.ProjectUnitWordCount(req.SourceText), Status: model.ProjectUnitStatusDraft, Position: position, CreatedAt: now, UpdatedAt: now}
	return unit, nil
}

func (s *Runtime) UpdateProjectUnit(userID string, projectID string, unitID string, req UpdateProjectUnitRequest) (model.ProjectUnit, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return model.ProjectUnit{}, err
	}
	unit, err := s.store.ProjectUnit(projectID, unitID)
	if err != nil {
		return model.ProjectUnit{}, err
	}
	sourceChanged := unit.SourceText != req.SourceText
	if title := model.NormalizeProjectUnitTitle(req.Title); title != "" {
		if !model.ValidProjectUnitTitle(title) {
			return model.ProjectUnit{}, kernel.BadAuthRequest("章节标题不能超过 240 个字符")
		}
		unit.Title = title
	}
	unit.SourceText = req.SourceText
	unit.WordCount = model.ProjectUnitWordCount(req.SourceText)
	if status := model.ProjectUnitStatus(strings.TrimSpace(req.Status)); status != "" {
		if status != model.ProjectUnitStatusDraft && status != model.ProjectUnitStatusReady && status != model.ProjectUnitStatusCompleted {
			return model.ProjectUnit{}, kernel.BadAuthRequest("不支持的章节状态")
		}
		unit.Status = status
	}
	unit.UpdatedAt = time.Now()
	if err := s.store.UpdateProjectUnit(unit, sourceChanged); err != nil {
		return model.ProjectUnit{}, err
	}
	return *unit, nil
}

func (s *Runtime) LinkCanvasUnit(userID string, projectID string, req LinkCanvasUnitRequest) (model.CanvasUnitLink, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return model.CanvasUnitLink{}, err
	}
	canvasID := strings.TrimSpace(req.CanvasID)
	unitID := strings.TrimSpace(req.UnitID)
	if canvasID == "" || unitID == "" {
		return model.CanvasUnitLink{}, kernel.BadAuthRequest("画布和章节不能为空")
	}
	if _, err := s.store.CanvasProjectForUser(userID, canvasID); err != nil {
		return model.CanvasUnitLink{}, err
	}
	if _, err := s.store.ProjectUnit(projectID, unitID); err != nil {
		return model.CanvasUnitLink{}, err
	}
	if err := s.store.AssignCanvasToProject(userID, canvasID, projectID); err != nil {
		return model.CanvasUnitLink{}, err
	}
	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = "storyboard"
	}
	now := time.Now()
	link := model.CanvasUnitLink{ID: kernel.NewID(), ProjectID: projectID, CanvasID: canvasID, UnitID: unitID, Role: role, CreatedAt: now}
	if err := s.store.UpsertCanvasUnitLink(&link); err != nil {
		return model.CanvasUnitLink{}, err
	}
	if err := s.store.BumpProjectRevision(projectID); err != nil {
		return model.CanvasUnitLink{}, err
	}
	return link, nil
}

func (s *Runtime) UnlinkCanvasUnit(userID string, projectID string, canvasID string, unitID string) error {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return err
	}
	canvas, err := s.store.CanvasProjectForUser(userID, strings.TrimSpace(canvasID))
	if err != nil {
		return err
	}
	if canvas.ProjectID != projectID {
		return kernel.BadAuthRequest("画布不属于当前项目")
	}
	if _, err := s.store.CanvasUnitLink(projectID, canvas.ID, strings.TrimSpace(unitID)); err != nil {
		return err
	}
	return s.store.DeleteCanvasUnitLink(projectID, canvas.ID, strings.TrimSpace(unitID))
}

func (s *Runtime) UnlinkCanvasProject(userID string, projectID string, canvasID string) error {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return err
	}
	canvas, err := s.store.CanvasProjectSnapshot(userID, strings.TrimSpace(canvasID))
	if err != nil {
		return err
	}
	if canvas.ProjectID != projectID {
		return kernel.BadAuthRequest("画布不属于当前项目")
	}
	now := time.Now()
	// 关系列、同步快照和更新时间必须原子更新，否则浏览器会用旧 projectId 把关系重新写回。
	return s.store.UnassignCanvasFromProject(userID, projectID, canvas.ID, now, canvas.Revision)
}

func IsProjectNotFound(err error) bool {
	return errors.Is(err, ErrNotFound)
}

func (s *Runtime) ensureTaskProjectActive(userID string, canvasOrProjectID string) error {
	id := strings.TrimSpace(canvasOrProjectID)
	if id == "" {
		return nil
	}
	if canvas, err := s.store.CanvasProjectForUser(userID, id); err == nil {
		if canvas.ProjectID == "" {
			return nil
		}
		project, projectErr := s.store.ProjectForUser(userID, canvas.ProjectID)
		if projectErr != nil {
			return projectErr
		}
		if project.Status == model.ProjectStatusArchived {
			return kernel.BadAuthRequest("项目已归档，无法创建生成任务")
		}
		// 关联短剧的精修画布：生成花费计入作品预算，预算用完后画布上也不能再提交。
		return s.host.EnsureDramaCanvasBudget(project.ID)
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	project, err := s.store.ProjectForUser(userID, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	if project.Status == model.ProjectStatusArchived {
		return kernel.BadAuthRequest("项目已归档，无法创建生成任务")
	}
	return nil
}
