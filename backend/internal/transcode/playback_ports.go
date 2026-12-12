package transcode

import (
	"errors"
	"reflect"
	"yingce/backend/internal/model"
)

var ErrPlaybackRuntimeUnavailable = errors.New("playback runtime unavailable")

type PlaybackStore interface {
	ResourceForUser(string, string) (*model.Resource, error)
	SaveResource(*model.Resource) error
	ClaimPlaybackTranscode(string) (bool, error)
	ResetStuckPlaybackTranscodes() error
	PlaybackPendingVideos(int) ([]model.Resource, error)
	PlaybackNoneVideos(int) ([]model.Resource, error)
}
type PlaybackService struct {
	repo    PlaybackStore
	dataDir string
}

func NewPlayback(store PlaybackStore, dataDir string) (*PlaybackService, error) {
	if playbackNil(store) {
		return nil, ErrPlaybackRuntimeUnavailable
	}
	return &PlaybackService{repo: store, dataDir: dataDir}, nil
}
func playbackNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}
func (s *PlaybackService) available() bool { return s != nil && !playbackNil(s.repo) }
