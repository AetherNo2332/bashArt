package assembly

import (
	"context"
	"errors"

	channeladminapi "bashart/backend/capability/channeladmin/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
)

// logicalModelChannelAccess adapts channeladmin's read-only channel-model
// projection to logicalmodel's own ChannelDirectory port. Scope eligibility is
// decided by channeladmin; this adapter only translates the DTO and error
// class, so logicalmodel never reads a channeladmin table or scope rule.
type logicalModelChannelAccess struct {
	source channeladminapi.AccessReader
}

// NewLogicalModelChannelAccess returns the read-only adapter from
// channeladmin's AccessReader to logicalmodel's ChannelDirectory port.
func NewLogicalModelChannelAccess(source channeladminapi.AccessReader) logicalmodelapi.ChannelDirectory {
	return logicalModelChannelAccess{source: source}
}

func (a logicalModelChannelAccess) ChannelAccess(ctx context.Context, channelModelID string) (logicalmodelapi.ChannelAccess, error) {
	if a.source == nil {
		return logicalmodelapi.ChannelAccess{}, errclassInternal("assembly.logicalmodel.channels", "channel access reader is not wired")
	}
	access, err := a.source.ChannelModelAccess(ctx, channelModelID)
	if err != nil {
		if errors.Is(err, channeladminapi.ErrNotFound) {
			return logicalmodelapi.ChannelAccess{}, logicalmodelapi.ErrNotFound
		}
		return logicalmodelapi.ChannelAccess{}, err
	}
	return logicalmodelapi.ChannelAccess{
		ChannelID: access.ChannelID, ChannelEnabled: access.ChannelEnabled, ChannelModelEnabled: access.ChannelModelEnabled,
		CapabilityConfigJSON: access.CapabilityConfigJSON,
	}, nil
}
