package app

import (
	"context"
	"time"

	"yingce/backend/internal/audit"
	"yingce/backend/internal/correlation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func (req ChannelRequest) presentationOnly() bool {
	return req.SortOrder != nil && req.Name == "" && req.BaseURL == "" && req.APIKey == "" && req.SecretKey == "" && req.ConcurrencyLimit == nil && req.UseGlobalConcurrency == nil && req.Models == nil && req.Headers == nil && req.Enabled == nil && req.ProxyURL == nil && req.MediaTransport == nil
}

func (s *Service) updateChannelPresentation(ctx context.Context, actor *model.User, id string, req ChannelRequest) (*PublicModelChannel, error) {
	if req.SortOrder != nil {
		if err := validateChannelSortOrder(*req.SortOrder); err != nil {
			return nil, err
		}
	}
	event := audit.NewEvent(actor.ID, audit.ActionChannelUpdate, audit.TargetModelChannel, id).
		WithSummary("更新系统渠道排序").
		WithReason(audit.ReasonSucceeded).
		WithCorrelation(correlation.IDsFrom(ctx).RequestID, correlation.IDsFrom(ctx).TraceID).
		WithMetadata(audit.Metadata{"presentationOnly": true})
	if req.SortOrder != nil {
		event = event.WithMetadata(audit.Metadata{"sortOrder": *req.SortOrder})
	}
	if err := s.repo.Transaction(func(repo *repository.Repository) error {
		if err := repo.UpdateSystemChannelPresentation(id, req.SortOrder, time.Now()); err != nil {
			return err
		}
		return audit.WithAudit(ctx, repo, event)
	}); err != nil {
		return nil, err
	}
	s.invalidateRouteCatalog()
	channel, err := s.repo.AdminSystemChannel(id)
	if err != nil {
		return nil, err
	}
	items, err := s.repo.ChannelModels(id, true)
	if err != nil {
		return nil, err
	}
	public := publicChannel(*channel, true, items)
	if err := s.decorateChannelMediaTransport(&public); err != nil {
		return nil, err
	}
	return &public, nil
}

type ChannelModelSortRequest struct {
	SortOrder *int `json:"sortOrder"`
}

func validateChannelSortOrder(value int) error {
	if value < 0 || value > 999999 {
		return BadAuthRequest("排序值必须是 0-999999 的整数，数值越小越靠前")
	}
	return nil
}

func (s *Service) UpdateAdminChannelModelSort(actor *model.User, channelID, modelID string, req ChannelModelSortRequest) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	if req.SortOrder == nil {
		return BadAuthRequest("请填写排序值")
	}
	if err := validateChannelSortOrder(*req.SortOrder); err != nil {
		return err
	}
	if _, err := s.repo.AdminSystemChannel(channelID); err != nil {
		return err
	}
	if err := s.repo.UpdateChannelModelSort(channelID, modelID, *req.SortOrder, time.Now()); err != nil {
		return err
	}
	s.invalidateRouteCatalog()
	return nil
}
