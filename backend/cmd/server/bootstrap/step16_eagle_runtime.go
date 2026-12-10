package bootstrap

import (
	"context"
	"errors"
	"yingce/backend/internal/assets/eagle"
)

type eagleRuntime struct{ client *eagle.Client }

func newStep16EagleRuntime() *eagleRuntime {
	return &eagleRuntime{client: eagle.NewClient(nil)}
}
func (s *eagleRuntime) EagleLibrary(rawBaseURL string) (*eagle.Library, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.Library(context.Background(), rawBaseURL)
}

func (s *eagleRuntime) EagleItems(rawBaseURL string, query eagle.ItemQuery) ([]eagle.Item, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.Items(context.Background(), rawBaseURL, query)
}

func (s *eagleRuntime) OpenEagleItemFile(rawBaseURL string, itemID string) (*eagle.File, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.OpenItemFile(context.Background(), rawBaseURL, itemID)
}

func (s *eagleRuntime) AddEagleItem(rawBaseURL string, request eagle.AddItemRequest) (*eagle.CreatedItem, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.AddItem(context.Background(), rawBaseURL, request)
}

func (s *eagleRuntime) CreateEagleFolder(rawBaseURL string, name string, parentID string) error {
	if s == nil || s.client == nil {
		return errors.New("Eagle runtime unavailable")
	}
	return s.client.CreateFolder(context.Background(), rawBaseURL, name, parentID)
}

func (s *eagleRuntime) OpenEagleItemThumbnail(rawBaseURL string, itemID string) (*eagle.File, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.OpenItemThumbnail(context.Background(), rawBaseURL, itemID)
}
