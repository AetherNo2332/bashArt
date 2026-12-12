package app

import (
	"context"
	"net/url"

	"yingce/backend/internal/assets/eagle"
)

const eagleDefaultBaseURL = eagle.DefaultBaseURL

type EagleFolder = eagle.Folder
type EagleLibrary = eagle.Library
type EagleItem = eagle.Item
type EagleItemQuery = eagle.ItemQuery
type EagleAddItemRequest = eagle.AddItemRequest
type EagleCreatedItem = eagle.CreatedItem
type EagleFile = eagle.File

// defaultEagleClient 只连接本机 Eagle；HTTP 与文件系统由适配器包注入。
var defaultEagleClient = eagle.NewClient(nil)

func (s *Service) EagleLibrary(rawBaseURL string) (*EagleLibrary, error) {
	return defaultEagleClient.Library(context.Background(), rawBaseURL)
}

func (s *Service) EagleItems(rawBaseURL string, query EagleItemQuery) ([]EagleItem, error) {
	return defaultEagleClient.Items(context.Background(), rawBaseURL, query)
}

func (s *Service) OpenEagleItemFile(rawBaseURL string, itemID string) (*EagleFile, error) {
	return defaultEagleClient.OpenItemFile(context.Background(), rawBaseURL, itemID)
}

func (s *Service) AddEagleItem(rawBaseURL string, request EagleAddItemRequest) (*EagleCreatedItem, error) {
	return defaultEagleClient.AddItem(context.Background(), rawBaseURL, request)
}

func (s *Service) CreateEagleFolder(rawBaseURL string, name string, parentID string) error {
	return defaultEagleClient.CreateFolder(context.Background(), rawBaseURL, name, parentID)
}

func validateEagleBaseURL(raw string) (*url.URL, error) {
	return eagle.ValidateBaseURL(raw)
}

func isEagleMediaDataURL(value string) bool {
	return eagle.IsMediaDataURL(value)
}

func normalizeEagleItemCollections(item *EagleItem) {
	eagle.NormalizeItemCollections(item)
}
