package skills

import (
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// AdminGate is supplied by the composition root for authorization and audit.
type AdminGate interface {
	RequireAdmin(*model.User) error
	AppendAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error
}

// AdminService owns privileged skill operations and their audit events.
type AdminService struct {
	skills *Service
	gate   AdminGate
}

func NewAdminService(catalog *Service, gate AdminGate) *AdminService {
	return &AdminService{skills: catalog, gate: gate}
}

func (s *AdminService) requireAdmin(actor *model.User) error {
	if actor == nil || actor.ID == "" {
		return kernel.Unauthorized("请先登录")
	}
	if s == nil || s.gate == nil {
		return kernel.NewAppError(500, "技能管理权限与审计依赖未配置")
	}
	if err := s.gate.RequireAdmin(actor); err != nil {
		return err
	}
	if s.skills == nil {
		return kernel.NewAppError(500, "技能目录依赖未配置")
	}
	return nil
}
