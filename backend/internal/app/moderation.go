package app

// 内容审核：原始举报与只追加的处置事件。
//
// 三条不变量：
//  1. 举报本身不可改写，处置只能追加事件；案件行带版本号做乐观锁。
//  2. 证据与资源一旦「留证保留」，资源删除必须先经过 RequireNoModerationHolds。
//  3. 面向用户的列表会清掉证据、快照与举报人，避免举报内容外泄。

import (
	"encoding/json"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const moderationSettingKey = "content_moderation"

type ModerationSettings struct {
	ReportEmail         string `json:"reportEmail"`
	ReportPhone         string `json:"reportPhone"`
	ResponsiblePerson   string `json:"responsiblePerson"`
	PatrolIntervalHours int    `json:"patrolIntervalHours"`
}

type ModerationReportRequest struct {
	Category    string   `json:"category"`
	Description string   `json:"description"`
	Location    string   `json:"location"`
	Contact     string   `json:"contact"`
	ResourceID  string   `json:"resourceId"`
	EvidenceIDs []string `json:"evidenceIds"`
}

type ModerationActionRequest struct {
	Version     int    `json:"version"`
	Action      string `json:"action"`
	Note        string `json:"note"`
	PublicReply string `json:"publicReply"`
	ResourceID  string `json:"resourceId"`
	Destination string `json:"destination"`
	Reference   string `json:"reference"`
}

type ModerationPage struct {
	Items []model.ModerationCase `json:"items"`
	Total int64                  `json:"total"`
	Page  int                    `json:"page"`
	Limit int                    `json:"limit"`
}

type ModerationDetail struct {
	Case    *model.ModerationCase   `json:"case"`
	Events  []model.ModerationEvent `json:"events"`
	Blocked bool                    `json:"blocked"`
}

type ModerationEvidence struct {
	ResourceID string    `json:"resourceId"`
	Kind       string    `json:"kind"`
	MimeType   string    `json:"mimeType"`
	Size       int64     `json:"size"`
	CreatedAt  time.Time `json:"createdAt"`
}

func moderationEvidence(r *model.Resource) ModerationEvidence {
	return ModerationEvidence{ResourceID: r.ID, Kind: r.Kind, MimeType: r.MimeType, Size: r.Size, CreatedAt: r.CreatedAt}
}

func moderationJSON(value any) string { b, _ := json.Marshal(value); return string(b) }

func moderationText(value string, max int) bool { return utf8.RuneCountInString(value) <= max }

func (s *Service) ModerationSettings(actor *model.User) (*ModerationSettings, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	return s.moderationSettings()
}

func (s *Service) moderationSettings() (*ModerationSettings, error) {
	value := &ModerationSettings{PatrolIntervalHours: 24}
	row, err := s.repo.SystemSetting(moderationSettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return value, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(row.ValueJSON), value); err != nil {
		return nil, err
	}
	return value, nil
}

func (s *Service) PublicModerationContact() (map[string]string, error) {
	value, err := s.moderationSettings()
	if err != nil {
		return nil, err
	}
	return map[string]string{"reportEmail": value.ReportEmail, "reportPhone": value.ReportPhone}, nil
}

func (s *Service) SaveModerationSettings(actor *model.User, value ModerationSettings) (*ModerationSettings, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	value.ReportEmail = strings.TrimSpace(value.ReportEmail)
	value.ReportPhone = strings.TrimSpace(value.ReportPhone)
	value.ResponsiblePerson = strings.TrimSpace(value.ResponsiblePerson)
	if value.ReportEmail != "" {
		address, err := mail.ParseAddress(value.ReportEmail)
		if err != nil || address.Address != value.ReportEmail || len(value.ReportEmail) > 200 {
			return nil, BadAuthRequest("请填写有效的举报邮箱")
		}
	}
	if !moderationText(value.ReportPhone, 50) || !moderationText(value.ResponsiblePerson, 80) ||
		value.PatrolIntervalHours < 1 || value.PatrolIntervalHours > 168 {
		return nil, BadAuthRequest("请检查电话、负责人及巡查间隔（1–168 小时）")
	}
	if strings.ContainsAny(value.ReportPhone, "\r\n") {
		return nil, BadAuthRequest("举报电话格式不正确")
	}
	event := s.moderationEvent(actor, "", "settings", "更新举报联系方式与巡查设置")
	err := s.repo.Transaction(func(tx *repository.Repository) error {
		if err := tx.SaveSystemSetting(&model.SystemSetting{
			Key: moderationSettingKey, ValueJSON: moderationJSON(value), UpdatedBy: actor.ID,
		}); err != nil {
			return err
		}
		return tx.AppendModerationEvent(event)
	})
	return &value, err
}

// SubmitModerationReport 提交举报。管理员提交记为巡查来源，可关联他人资源。
func (s *Service) SubmitModerationReport(actor *model.User, req ModerationReportRequest) (*model.ModerationCase, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录后提交举报，或通过公示邮箱联系")
	}
	valid := map[string]bool{
		"illegal": true, "sexual": true, "violence": true, "fraud": true,
		"privacy": true, "copyright": true, "other": true,
	}
	req.Description = strings.TrimSpace(req.Description)
	req.Location = strings.TrimSpace(req.Location)
	req.Contact = strings.TrimSpace(req.Contact)
	req.ResourceID = strings.TrimSpace(req.ResourceID)
	if !valid[req.Category] || utf8.RuneCountInString(req.Description) < 5 ||
		!moderationText(req.Description, 4000) || !moderationText(req.Location, 1000) ||
		!moderationText(req.Contact, 200) || len(req.ResourceID) > 36 || len(req.EvidenceIDs) > 6 {
		return nil, BadAuthRequest("请填写举报类别及 5–4000 字说明，证据最多 6 份")
	}
	if req.Location == "" && req.ResourceID == "" {
		return nil, BadAuthRequest("请填写问题所在页面、任务编号或资源编号")
	}
	now := time.Now().UTC()
	row := &model.ModerationCase{
		ID: kernel.NewID(), ReporterID: actor.ID, Category: req.Category, Description: req.Description,
		Location: req.Location, Contact: req.Contact, ResourceID: req.ResourceID,
		Status: "pending", Source: "user", Version: 1, EvidenceJSON: "[]", CreatedAt: now, UpdatedAt: now,
	}
	admin := s.RequireAdmin(actor) == nil
	if admin {
		row.Source = "patrol"
	}
	err := s.repo.Transaction(func(tx *repository.Repository) error {
		return s.fillReportEvidence(tx, row, req, actor.ID, admin)
	})
	return row, err
}

// fillReportEvidence 在同一个事务里落库举报、关联资源并记录证据清单。
func (s *Service) fillReportEvidence(tx *repository.Repository, row *model.ModerationCase, req ModerationReportRequest, reporterID string, admin bool) error {
	if err := tx.CreateModerationCase(row); err != nil {
		return err
	}
	if req.ResourceID != "" {
		owner := reporterID
		if admin {
			owner = ""
		}
		resource, err := tx.HoldModerationResource(req.ResourceID, owner, nil)
		if err != nil {
			return err
		}
		row.ResourceSnapshot = moderationJSON(moderationEvidence(resource))
	}
	evidence := []ModerationEvidence{}
	seen := map[string]bool{}
	for _, id := range req.EvidenceIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		if len(id) > 36 {
			return BadAuthRequest("证据编号无效")
		}
		resource, err := tx.HoldModerationResource(id, reporterID, nil)
		if err != nil {
			return err
		}
		if resource.Size > 20*1024*1024 || (resource.Kind != "image" && resource.Kind != "video") {
			return BadAuthRequest("证据仅支持不超过 20MB 的图片或视频")
		}
		evidence = append(evidence, moderationEvidence(resource))
	}
	row.EvidenceJSON = moderationJSON(evidence)
	if err := tx.SetModerationEvidence(row); err != nil {
		return err
	}
	return tx.AppendModerationEvent(s.moderationEvent(&model.User{ID: reporterID}, row.ID, "submitted",
		"提交举报，保留原始描述与证据关联"))
}

func (s *Service) moderationEvent(actor *model.User, id, action, note string) *model.ModerationEvent {
	return &model.ModerationEvent{
		ID: kernel.NewID(), CaseID: id, ActorID: actor.ID, ActorName: actor.Username,
		Action: action, Note: note, CreatedAt: time.Now().UTC(),
	}
}

// ListModerationCases 普通用户只看自己的举报，且列表里不含证据与快照。
func (s *Service) ListModerationCases(actor *model.User, admin bool, status string, page, limit int) (*ModerationPage, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	owner := actor.ID
	if admin {
		if err := s.RequireAdmin(actor); err != nil {
			return nil, err
		}
		owner = ""
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	switch status {
	case "", "pending", "processing", "resolved", "dismissed":
	default:
		return nil, BadAuthRequest("审核状态无效")
	}
	rows, total, err := s.repo.ModerationCases(owner, status, page, limit)
	if err != nil {
		return nil, err
	}
	if !admin {
		for i := range rows {
			rows[i].ResourceSnapshot = ""
			rows[i].EvidenceJSON = ""
			rows[i].ReporterID = ""
		}
	}
	return &ModerationPage{Items: rows, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) AdminModerationDetail(actor *model.User, id string) (*ModerationDetail, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	row, err := s.repo.ModerationCase(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, NotFound("举报记录不存在")
	}
	if err != nil {
		return nil, err
	}
	events, err := s.repo.ModerationEvents(id)
	if err != nil {
		return nil, err
	}
	blocked := false
	if row.ResourceID != "" {
		blocked, _, err = s.repo.ModerationResourceFlags(row.ResourceID)
		if err != nil {
			return nil, err
		}
	}
	return &ModerationDetail{Case: row, Events: events, Blocked: blocked}, nil
}

func (s *Service) ActOnModeration(actor *model.User, id string, req ModerationActionRequest) (*ModerationDetail, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	req.Note = strings.TrimSpace(req.Note)
	req.PublicReply = strings.TrimSpace(req.PublicReply)
	if req.Version < 1 || utf8.RuneCountInString(req.Note) < 3 || !moderationText(req.Note, 4000) ||
		!moderationText(req.PublicReply, 2000) || !moderationText(req.Destination, 200) ||
		!moderationText(req.Reference, 200) || len(req.ResourceID) > 36 {
		return nil, BadAuthRequest("请填写至少 3 字的处理说明，并检查字段长度")
	}
	err := s.repo.Transaction(func(tx *repository.Repository) error {
		row, err := tx.ModerationCase(id)
		if err != nil {
			return NotFound("举报记录不存在")
		}
		if row.Version != req.Version {
			return NewAppError(409, "记录已更新，请刷新后处理")
		}
		if err := moderationTransition(tx, row, req); err != nil {
			return err
		}
		if req.PublicReply != "" {
			row.PublicReply = req.PublicReply
		}
		if err := tx.UpdateModerationCase(row, req.Version); err != nil {
			return err
		}
		if req.Action == "quarantine" || req.Action == "release" {
			if err := tx.SyncModerationBlock(row.ResourceID); err != nil {
				return err
			}
		}
		event := s.moderationEvent(actor, id, req.Action, req.Note)
		event.Destination = req.Destination
		event.Reference = req.Reference
		if err := tx.AppendModerationEvent(event); err != nil {
			return err
		}
		audit, err := newAdminAuditEvent(actor, "moderation."+req.Action, "moderation_case", id, "内容审核处置",
			map[string]any{"resourceId": row.ResourceID, "version": row.Version})
		if err != nil {
			return err
		}
		return tx.AppendAdminAudit(audit)
	})
	if err != nil {
		return nil, err
	}
	return s.AdminModerationDetail(actor, id)
}

// moderationTransition 只负责把请求动作映射成案件状态与隔离标记，不碰事件与审计。
func moderationTransition(tx *repository.Repository, row *model.ModerationCase, req ModerationActionRequest) error {
	switch req.Action {
	case "processing":
		row.Status = "processing"
	case "resolve", "dismiss":
		if req.PublicReply == "" {
			return BadAuthRequest("结案时请填写给举报人的回复")
		}
		if req.Action == "resolve" {
			row.Status = "resolved"
		} else {
			row.Status = "dismissed"
		}
	case "note":
	case "bind":
		if row.ResourceID != "" || strings.TrimSpace(req.ResourceID) == "" {
			return BadAuthRequest("请为尚未关联的举报填写资源编号")
		}
		resource, err := tx.HoldModerationResource(req.ResourceID, "", nil)
		if err != nil {
			return err
		}
		row.ResourceID = resource.ID
		row.ResourceSnapshot = moderationJSON(moderationEvidence(resource))
	case "quarantine", "release":
		if row.ResourceID == "" {
			return BadAuthRequest("请先关联待审核资源")
		}
		row.Quarantined = req.Action == "quarantine"
		if _, err := tx.HoldModerationResource(row.ResourceID, "", nil); err != nil {
			return err
		}
		if row.Quarantined {
			row.Status = "processing"
		}
	case "reported":
		if strings.TrimSpace(req.Destination) == "" || strings.TrimSpace(req.Reference) == "" {
			return BadAuthRequest("请填写实际报送对象和回执/记录编号；本平台不自动对外报送")
		}
	default:
		return BadAuthRequest("不支持的审核操作")
	}
	return nil
}

func (s *Service) AdminModerationPatrols(actor *model.User) ([]model.ModerationEvent, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	return s.repo.ModerationRecentPatrols()
}

func (s *Service) RecordModerationPatrol(actor *model.User, note string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	if utf8.RuneCountInString(strings.TrimSpace(note)) < 5 || !moderationText(note, 4000) {
		return BadAuthRequest("请填写巡查范围、发现和处理情况（5–4000 字）")
	}
	return s.repo.AppendModerationEvent(s.moderationEvent(actor, "", "patrol", strings.TrimSpace(note)))
}

func (s *Service) ExportModerationCase(actor *model.User, id string) (*ModerationDetail, error) {
	detail, err := s.AdminModerationDetail(actor, id)
	if err != nil {
		return nil, err
	}
	if err := s.repo.AppendModerationEvent(s.moderationEvent(actor, id, "export", "导出审核记录用于人工核查或报送")); err != nil {
		return nil, err
	}
	return detail, nil
}

// requireResourceNotQuarantined 是隔离对**读取**的拦截。
//
// 只在用户侧投递路径调用：管理员查看证据走 PrepareResourceDeliveryAsAdmin，
// 那条路径必须能读到被隔离的资源，否则审核没法工作。
func (s *Service) requireResourceNotQuarantined(resource *model.Resource) error {
	if resource == nil {
		return NotFound("资源不存在")
	}
	blocked, _, err := s.repo.ModerationResourceFlags(resource.ID)
	if err != nil {
		return err
	}
	if blocked {
		return Forbidden("该内容已被隔离审核，暂不可访问；如有异议请通过举报与申诉入口联系")
	}
	return nil
}

// PrepareModerationEvidence 是管理员查看举报证据的唯一入口。
//
// 这是对隔离的**有意旁路**：只有通过某条审核记录（案件资源或证据清单）授权过的
// 管理员才能读到字节，且每次读取都会追加 evidence_view 事件。不做任何公共 CDN
// 或签名地址重定向——证据不经过第三方。
func (s *Service) PrepareModerationEvidence(actor *model.User, id, resourceID, rangeHeader string) (*ResourceDelivery, error) {
	detail, err := s.AdminModerationDetail(actor, id)
	if err != nil {
		return nil, err
	}
	allowed := detail.Case.ResourceID == resourceID
	if !allowed {
		var evidence []ModerationEvidence
		if err := json.Unmarshal([]byte(detail.Case.EvidenceJSON), &evidence); err != nil {
			return nil, err
		}
		for _, item := range evidence {
			if item.ResourceID == resourceID {
				allowed = true
				break
			}
		}
	}
	if !allowed {
		return nil, NotFound("证据不属于此审核记录")
	}
	resource, err := s.repo.Resource(resourceID)
	if err != nil {
		return nil, NotFound("证据文件不存在")
	}
	if err := s.repo.AppendModerationEvent(s.moderationEvent(actor, id, "evidence_view", "查看证据资源 "+resourceID)); err != nil {
		return nil, err
	}
	stream, err := s.openResourceRange(resource.UserID, resource, rangeHeader)
	if err != nil {
		return nil, err
	}
	return &ResourceDelivery{
		Resource: resource,
		Stream:   stream,
		Access:   &assets.ResourceAccess{Delivery: assets.DeliveryLocal},
	}, nil
}
