package app

import (
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
)

type ChannelModelSortRequest = channeladmin.ChannelModelSortRequest

func (s *Service) UpdateAdminChannelModelSort(actor *model.User, channelID, modelID string, req ChannelModelSortRequest) error {
	return s.channelAdmin().UpdateAdminChannelModelSort(actor, channelID, modelID, req)
}
