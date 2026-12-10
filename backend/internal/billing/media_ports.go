package billing

import (
	"context"
	"errors"
	"reflect"
	"yingce/backend/internal/model"
	"yingce/backend/internal/transcode"
)

var ErrMediaEstimatorUnavailable = errors.New("media estimator unavailable")

type MediaResourceReader interface {
	ResourceForUser(string, string) (*model.Resource, error)
}
type MediaProbe interface {
	ProbeStoredResourceMedia(context.Context, *model.Resource) (transcode.ProbeResult, error)
}
type MediaEstimator struct {
	repo  MediaResourceReader
	probe MediaProbe
}

func NewMediaEstimator(store MediaResourceReader, probe MediaProbe) (*MediaEstimator, error) {
	if mediaEstimatorNil(store) || mediaEstimatorNil(probe) {
		return nil, ErrMediaEstimatorUnavailable
	}
	return &MediaEstimator{repo: store, probe: probe}, nil
}
func mediaEstimatorNil(value any) bool {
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
