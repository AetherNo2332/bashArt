package handler

import (
	"context"
	"errors"
	"yingce/backend/internal/assets/eagle"
)

type step16TestEagleRuntime struct{ client *eagle.Client }

func newStep16TestEagleRuntime() *step16TestEagleRuntime {
	return &step16TestEagleRuntime{client: eagle.NewClient(nil)}
}
func (s *step16TestEagleRuntime) EagleLibrary(rawBaseURL string) (*eagle.Library, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.Library(context.Background(), rawBaseURL)
}

func (s *step16TestEagleRuntime) EagleItems(rawBaseURL string, query eagle.ItemQuery) ([]eagle.Item, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.Items(context.Background(), rawBaseURL, query)
}

func (s *step16TestEagleRuntime) OpenEagleItemFile(rawBaseURL string, itemID string) (*eagle.File, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.OpenItemFile(context.Background(), rawBaseURL, itemID)
}

func (s *step16TestEagleRuntime) AddEagleItem(rawBaseURL string, request eagle.AddItemRequest) (*eagle.CreatedItem, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.AddItem(context.Background(), rawBaseURL, request)
}

func (s *step16TestEagleRuntime) CreateEagleFolder(rawBaseURL string, name string, parentID string) error {
	if s == nil || s.client == nil {
		return errors.New("Eagle runtime unavailable")
	}
	return s.client.CreateFolder(context.Background(), rawBaseURL, name, parentID)
}

func (s *step16TestEagleRuntime) OpenEagleItemThumbnail(rawBaseURL string, itemID string) (*eagle.File, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.OpenItemThumbnail(context.Background(), rawBaseURL, itemID)
}
