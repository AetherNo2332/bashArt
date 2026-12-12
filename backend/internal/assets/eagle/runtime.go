package eagle

import (
	"context"
	"errors"
)

// Runtime binds one Eagle client to the plugin handler port. Composition used
// to own this adapter inside cmd/server/bootstrap; it keeps the nil guard so a
// half-installed plugin reports an error instead of panicking.
type Runtime struct{ client *Client }

// NewRuntime returns a runtime over the default loopback Eagle client.
func NewRuntime() *Runtime {
	return &Runtime{client: NewClient(nil)}
}

func (s *Runtime) EagleLibrary(rawBaseURL string) (*Library, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.Library(context.Background(), rawBaseURL)
}

func (s *Runtime) EagleItems(rawBaseURL string, query ItemQuery) ([]Item, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.Items(context.Background(), rawBaseURL, query)
}

func (s *Runtime) OpenEagleItemFile(rawBaseURL string, itemID string) (*File, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.OpenItemFile(context.Background(), rawBaseURL, itemID)
}

func (s *Runtime) AddEagleItem(rawBaseURL string, request AddItemRequest) (*CreatedItem, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.AddItem(context.Background(), rawBaseURL, request)
}

func (s *Runtime) CreateEagleFolder(rawBaseURL string, name string, parentID string) error {
	if s == nil || s.client == nil {
		return errors.New("Eagle runtime unavailable")
	}
	return s.client.CreateFolder(context.Background(), rawBaseURL, name, parentID)
}

func (s *Runtime) OpenEagleItemThumbnail(rawBaseURL string, itemID string) (*File, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("Eagle runtime unavailable")
	}
	return s.client.OpenItemThumbnail(context.Background(), rawBaseURL, itemID)
}
