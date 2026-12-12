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

// LateMediaProbe resolves the resource owner on every probe. Composition
// installs the resource service after the estimator, so capturing it at
// construction would fail closed forever.
type LateMediaProbe struct{ resolve func() MediaProbe }

func NewLateMediaProbe(resolve func() MediaProbe) LateMediaProbe {
	return LateMediaProbe{resolve: resolve}
}

var _ MediaProbe = LateMediaProbe{}

func (p LateMediaProbe) ProbeStoredResourceMedia(ctx context.Context, row *model.Resource) (transcode.ProbeResult, error) {
	if p.resolve == nil {
		return transcode.ProbeResult{}, ErrMediaEstimatorUnavailable
	}
	probe := p.resolve()
	if mediaEstimatorNil(probe) {
		return transcode.ProbeResult{}, ErrMediaEstimatorUnavailable
	}
	return probe.ProbeStoredResourceMedia(ctx, row)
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
