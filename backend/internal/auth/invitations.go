package auth

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// InvitationRequired 判断注册是否强制邀请码。
//
// 生产编排显式开启；老部署可以不配（此时填了邀请码仍会被校验，只是不强制）。
func InvitationRequired() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("CANVAS_INVITATION_REQUIRED")))
	return v == "true" || v == "1" || v == "yes"
}

const invitationCodePrefix = "ST-"

// registrationInvitation 校验注册时提交的邀请码，返回它的摘要。
//
// 不需要邀请码且没填时返回空串；需要邀请码而没填、或填了无效码，都返回同一句
// 「邀请码无效…」——不区分「没填」和「填错」，避免把有效码空间暴露给试探者。
func (s *Service) registrationInvitation(raw string) (string, error) {
	if !InvitationRequired() && strings.TrimSpace(raw) == "" {
		return "", nil
	}
	code := strings.ToUpper(strings.TrimSpace(raw))
	// 24 字节十六进制 + 前缀，长度固定，先挡掉明显不合形状的输入。
	if len(code) != 51 || !strings.HasPrefix(code, invitationCodePrefix) {
		return "", kernel.BadAuthRequest(repository.ErrInvitationInvalid.Error())
	}
	hash, err := s.verificationHash("studio-invitation:" + code)
	if err != nil {
		return "", err
	}
	if err = s.repo.ActiveInvitation(hash, time.Now()); err != nil {
		if errors.Is(err, repository.ErrInvitationInvalid) {
			return "", kernel.BadAuthRequest(err.Error())
		}
		return "", err
	}
	return hash, nil
}

type CreateInvitationRequest struct {
	Label         string `json:"label"`
	PricingTier   string `json:"pricingTier"`
	MaxUses       int    `json:"maxUses"`
	ExpiresInDays int    `json:"expiresInDays"`
}

type CreatedInvitation struct {
	Invitation model.Invitation `json:"invitation"`
	Code       string           `json:"code"`
}

type InvitationPage struct {
	Items []model.Invitation `json:"items"`
	Total int64              `json:"total"`
}

func (s *Service) requireInvitationAdmin(actor *model.User) error {
	if actor == nil || actor.Role != model.UserRoleAdmin || actor.Status != model.UserStatusActive {
		return kernel.Forbidden("仅管理员可管理邀请码")
	}
	return s.host.RequireAdmin(actor)
}

func (s *Service) AdminInvitations(actor *model.User, page, limit int) (*InvitationPage, error) {
	if err := s.requireInvitationAdmin(actor); err != nil {
		return nil, err
	}
	if page < 1 || page > 100000 || limit < 1 || limit > 100 {
		return nil, kernel.BadAuthRequest("分页参数无效")
	}
	items, total, err := s.repo.Invitations(limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	return &InvitationPage{Items: items, Total: total}, nil
}

func (s *Service) AdminInvitationUses(actor *model.User, id string) ([]model.InvitationUse, error) {
	if err := s.requireInvitationAdmin(actor); err != nil {
		return nil, err
	}
	return s.repo.InvitationUses(id)
}

func (s *Service) CreateInvitation(actor *model.User, req CreateInvitationRequest) (*CreatedInvitation, error) {
	if err := s.requireInvitationAdmin(actor); err != nil {
		return nil, err
	}
	req.Label = strings.TrimSpace(req.Label)
	req.PricingTier = strings.TrimSpace(req.PricingTier)
	if req.PricingTier == "" {
		req.PricingTier = model.UserPricingTierStandard
	}
	if req.PricingTier != model.UserPricingTierStandard && req.PricingTier != model.UserPricingTierSpecialInvited {
		return nil, kernel.BadAuthRequest("邀请码类型无效")
	}
	if req.Label == "" || utf8.RuneCountInString(req.Label) > 120 ||
		req.MaxUses < 1 || req.MaxUses > 1000 || req.ExpiresInDays < 1 || req.ExpiresInDays > 365 {
		return nil, kernel.BadAuthRequest("请填写备注，次数为 1–1000，有效期为 1–365 天")
	}
	random := make([]byte, 24)
	if _, err := rand.Read(random); err != nil {
		return nil, err
	}
	code := invitationCodePrefix + strings.ToUpper(hex.EncodeToString(random))
	hash, err := s.verificationHash("studio-invitation:" + code)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	invite := model.Invitation{
		ID:          kernel.NewID(),
		CodeHash:    hash,
		Label:       req.Label,
		PricingTier: req.PricingTier,
		MaxUses:     req.MaxUses,
		ExpiresAt:   now.Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour),
		CreatedBy:   actor.ID,
		CreatedAt:   now,
	}
	metadata, err := json.Marshal(map[string]string{"pricingTier": invite.PricingTier})
	if err != nil {
		return nil, err
	}
	event := model.AdminAuditEvent{
		ID: kernel.NewID(), ActorUserID: actor.ID, Action: "invitation.create",
		TargetType: "invitation", TargetID: invite.ID, Summary: "创建注册邀请码",
		MetadataJSON: string(metadata), CreatedAt: now,
	}
	if err := s.repo.CreateInvitation(&invite, &event); err != nil {
		return nil, err
	}
	return &CreatedInvitation{Invitation: invite, Code: code}, nil
}

func (s *Service) RevokeInvitation(actor *model.User, id string) error {
	if err := s.requireInvitationAdmin(actor); err != nil {
		return err
	}
	event := model.AdminAuditEvent{
		ID: kernel.NewID(), ActorUserID: actor.ID, Action: "invitation.revoke",
		TargetType: "invitation", TargetID: id, Summary: "撤销注册邀请码",
		MetadataJSON: "{}", CreatedAt: time.Now(),
	}
	return s.repo.RevokeInvitation(id, &event)
}
