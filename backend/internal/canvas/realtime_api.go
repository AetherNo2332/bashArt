package canvas

import (
	"context"
	"errors"
	"net/http"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type CanvasMetadataReader interface {
	UserCanvasProjectMetadata(userID, canvasID string) (*model.CanvasProject, error)
}

// RealtimeAPI verifies ownership before opening a presence subscription.
type RealtimeAPI struct {
	reader CanvasMetadataReader
	hub    *RealtimeHub
}

func NewRealtimeAPI(reader CanvasMetadataReader, hub *RealtimeHub) *RealtimeAPI {
	return &RealtimeAPI{reader: reader, hub: hub}
}

func (s *RealtimeAPI) UserCanvasProjectMetadata(userID, canvasID string) (*model.CanvasProject, error) {
	return s.reader.UserCanvasProjectMetadata(userID, canvasID)
}

func (s *RealtimeAPI) OpenCanvasRealtime(ctx context.Context, userID, canvasID string) (*RealtimeSession, []CanvasPresence, error) {
	if _, err := s.reader.UserCanvasProjectMetadata(userID, canvasID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, kernel.NotFound("画布不存在或无权访问")
		}
		return nil, nil, err
	}
	if s.hub == nil {
		return nil, nil, kernel.NewAppError(http.StatusServiceUnavailable, "画布实时服务尚未就绪")
	}
	session, peers, err := s.hub.Open(ctx, userID, canvasID)
	if err != nil {
		return nil, nil, kernel.NewAppError(http.StatusServiceUnavailable, "画布实时连接暂不可用，请稍后重试")
	}
	return session, peers, nil
}
