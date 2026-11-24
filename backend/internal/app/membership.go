package app

import (
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// 会员视图：等级取当前有效的最高档，并把同档位连续预续期的到期时间合并展示。
// 计费与额度不在这里决定——会员只影响可访问内容，不参与结算。

type MembershipStatus struct {
	Tier       string                  `json:"tier"`
	ExpiresAt  *time.Time              `json:"expiresAt,omitempty"`
	Grants     []model.MembershipGrant `json:"grants"`
	ServerTime time.Time               `json:"serverTime"`
}

func (s *Service) Membership(actor *model.User) (*MembershipStatus, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	grants, err := s.repo.MembershipGrants(actor.ID)
	if err != nil {
		return nil, err
	}
	result := &MembershipStatus{Tier: "free", Grants: grants, ServerTime: time.Now()}
	for _, grant := range grants {
		result.applyGrant(grant)
	}
	result.extendContiguousRenewals(grants)
	return result, nil
}

// applyGrant 只在授权已生效且未过期、且等级高于当前时提升档位。
func (status *MembershipStatus) applyGrant(grant model.MembershipGrant) {
	if grant.StartsAt.After(status.ServerTime) || !grant.ExpiresAt.After(status.ServerTime) {
		return
	}
	if model.MembershipRank(grant.Tier) <= 0 || model.MembershipRank(grant.Tier) < model.MembershipRank(status.Tier) {
		return
	}
	expiry := grant.ExpiresAt
	if model.MembershipRank(grant.Tier) > model.MembershipRank(status.Tier) {
		status.Tier = grant.Tier
		status.ExpiresAt = &expiry
	}
	if grant.Tier != status.Tier || status.ExpiresAt == nil || grant.ExpiresAt.After(*status.ExpiresAt) {
		status.ExpiresAt = &expiry
	}
}

// extendContiguousRenewals 把同档位、首尾相接的预付费续期合并，展示真正的到期时间。
func (status *MembershipStatus) extendContiguousRenewals(grants []model.MembershipGrant) {
	if status.ExpiresAt == nil {
		return
	}
	for changed := true; changed; {
		changed = false
		for _, grant := range grants {
			if grant.Tier != status.Tier || grant.StartsAt.After(*status.ExpiresAt) {
				continue
			}
			if !grant.ExpiresAt.After(*status.ExpiresAt) {
				continue
			}
			expiry := grant.ExpiresAt
			status.ExpiresAt = &expiry
			changed = true
		}
	}
}

func (s *Service) MembershipContents(actor *model.User, admin bool) ([]model.MembershipContent, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	if admin {
		if err := s.RequireAdmin(actor); err != nil {
			return nil, err
		}
	}
	return s.repo.MembershipContents(admin)
}

type MembershipContentView struct {
	model.MembershipContent
	Content string `json:"content"`
}

// MembershipContent 是非管理员唯一能读到正文的地方：先看启用状态，再比会员等级。
func (s *Service) MembershipContent(actor *model.User, id string) (*MembershipContentView, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	row, err := s.repo.MembershipContent(strings.TrimSpace(id))
	if err != nil {
		return nil, NotFound("内容不存在")
	}
	if s.RequireAdmin(actor) != nil {
		if !row.Enabled {
			return nil, NotFound("内容不存在")
		}
		status, err := s.Membership(actor)
		if err != nil {
			return nil, err
		}
		if model.MembershipRank(row.Tier) == 0 || model.MembershipRank(status.Tier) < model.MembershipRank(row.Tier) {
			return nil, Forbidden("当前会员等级无法访问此内容，请开通相应会员")
		}
	}
	return &MembershipContentView{MembershipContent: *row, Content: row.Body}, nil
}

type MembershipContentRequest struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Tier    string `json:"tier"`
	Content string `json:"content"`
	Enabled bool   `json:"enabled"`
}

func (s *Service) SaveMembershipContent(actor *model.User, id string, request MembershipContentRequest) (*model.MembershipContent, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	request.Title = strings.TrimSpace(request.Title)
	request.Summary = strings.TrimSpace(request.Summary)
	if request.Title == "" || len([]rune(request.Title)) > 120 || len([]rune(request.Summary)) > 500 ||
		len(request.Content) > 200000 || strings.TrimSpace(request.Content) == "" ||
		model.MembershipRank(request.Tier) == 0 {
		return nil, BadAuthRequest("请填写标题、简介、正文和有效的会员等级；正文最大 200 KB")
	}
	create := id == ""
	if create {
		id = kernel.NewID()
	} else if _, err := s.repo.MembershipContent(id); err != nil {
		return nil, NotFound("内容不存在")
	}
	row := &model.MembershipContent{
		ID: id, Title: request.Title, Summary: request.Summary, Tier: request.Tier,
		Body: request.Content, Enabled: request.Enabled, CreatedBy: actor.ID,
	}
	if err := s.repo.SaveMembershipContent(row, create); err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "membership.content.save", "membership_content", id, "维护会员内容",
		map[string]any{"enabled": row.Enabled, "tier": row.Tier}); err != nil {
		return nil, err
	}
	return row, nil
}
