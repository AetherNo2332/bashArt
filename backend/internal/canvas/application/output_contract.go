package application

import (
	"errors"
	"io"
	"reflect"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
)

var ErrUnavailable = errors.New("canvas application is not configured")

func missing(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return r.IsNil()
	}
	return false
}

type OutputResources interface {
	ResourceForUploadKey(string, *string) (*model.Resource, error)
	ReserveGeneratedResourceQuota(string, int64) (string, error)
	ReleaseUserUploadQuota(string, string, int64)
	CommitUserUploadQuota(string, int64)
	OpenResource(string, string) (*model.Resource, io.ReadCloser, error)
	StoreResourceObject(*model.Resource, string, io.Reader) (string, error)
	StoreResourceWithWriter(resource.WriteRequest, io.Reader, func(*model.Resource, string, io.Reader) (string, error)) (*model.Resource, bool, error)
}
type OutputProcessor struct{ resources OutputResources }

func NewOutputProcessor(resources OutputResources) (*OutputProcessor, error) {
	if missing(resources) {
		return nil, ErrUnavailable
	}
	return &OutputProcessor{resources}, nil
}
