package application

import (
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

var ErrUnavailable = errors.New("asset library unavailable")
var ErrNotFound = errors.New("asset library entry not found")

type Facet struct {
	Key   string
	Count int64
}
type Store interface {
	UserAssetsPage(string, int, int, assets.UserAssetPageFilter) ([]model.Asset, int64, error)
	UserAssetFacets(string, string) ([]Facet, []Facet, []Facet, error)
	AssetFolders(string) ([]model.AssetFolder, error)
	AssetFolderForUser(string, string) (*model.AssetFolder, error)
	AssetFolderNameExists(string, string, string) (bool, error)
	NextAssetFolderPosition(string) (int, error)
	CreateAssetFolder(*model.AssetFolder) error
	UpdateAssetFolder(*model.AssetFolder) error
	DeleteAssetFolder(string, string) error
	MoveUserAssetsToFolder(string, []string, string) error
}
type Projection interface {
	ListPayload(model.Asset) json.RawMessage
	CharacterPayload(string, model.Asset, json.RawMessage) json.RawMessage
}
type Service struct {
	store      Store
	projection Projection
	locker     sync.Locker
}

func nilPort(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return r.IsNil()
	}
	return false
}
func New(store Store, projection Projection, locker sync.Locker) (*Service, error) {
	if nilPort(store) || nilPort(projection) || nilPort(locker) {
		return nil, ErrUnavailable
	}
	return &Service{store: store, projection: projection, locker: locker}, nil
}
func (s *Service) ready() error {
	if s == nil || nilPort(s.store) || nilPort(s.projection) || nilPort(s.locker) {
		return ErrUnavailable
	}
	return nil
}
