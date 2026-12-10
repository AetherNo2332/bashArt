package canvas

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type realtimeMetadataStub struct {
	err error
}

func (s realtimeMetadataStub) UserCanvasProjectMetadata(string, string) (*model.CanvasProject, error) {
	return &model.CanvasProject{ID: "canvas"}, s.err
}

func TestRealtimeAPIAuthorizesBeforeOpeningPresence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cause  error
		status int
	}{
		{"foreign canvas", gorm.ErrRecordNotFound, 404},
		{"missing hub", nil, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := NewRealtimeAPI(realtimeMetadataStub{err: tc.cause}, nil)
			session, peers, err := api.OpenCanvasRealtime(context.Background(), "owner", "canvas")
			var appErr *kernel.AppError
			if session != nil || peers != nil || !errors.As(err, &appErr) || appErr.Status != tc.status {
				t.Fatalf("session=%v peers=%v error=%v", session, peers, err)
			}
		})
	}
	cause := errors.New("metadata unavailable")
	api := NewRealtimeAPI(realtimeMetadataStub{err: cause}, nil)
	if _, _, err := api.OpenCanvasRealtime(context.Background(), "owner", "canvas"); !errors.Is(err, cause) {
		t.Fatalf("metadata failure lost: %v", err)
	}
}
