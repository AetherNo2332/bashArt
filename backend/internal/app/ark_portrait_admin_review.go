package app

import (
	"context"

	"yingce/backend/internal/ark"
	"yingce/backend/internal/model"
)

func (s *Service) AdminArkReviewQueue(actor *model.User, status string, page int, pageSize int) (*ark.AdminArkReviewPage, error) {
	return s.arkService().AdminArkReviewQueue(actor, status, page, pageSize)
}

func (s *Service) AdminApproveArkAssets(ctx context.Context, actor *model.User, ids []string) (*ark.AdminArkReviewResult, error) {
	return s.arkService().AdminApproveArkAssets(ctx, actor, ids)
}

func (s *Service) AdminRejectArkAssets(actor *model.User, ids []string, reason string) (*ark.AdminArkReviewResult, error) {
	return s.arkService().AdminRejectArkAssets(actor, ids, reason)
}
