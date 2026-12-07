package app

import (
	"context"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
)

type SystemChannelExport = channeladmin.SystemChannelExport
type SystemChannelImportResult = channeladmin.SystemChannelImportResult

func (s *Service) ExportSystemChannels(actor *model.User, ids []string) (*SystemChannelExport, error) {
	return s.channelAdmin().ExportSystemChannels(actor, ids)
}

func (s *Service) ImportSystemChannels(ctx context.Context, actor *model.User, payload SystemChannelExport) (*SystemChannelImportResult, error) {
	return s.channelAdmin().ImportSystemChannels(ctx, actor, payload)
}

func MarshalSystemChannelExport(value *SystemChannelExport) ([]byte, error) {
	return channeladmin.MarshalSystemChannelExport(value)
}
