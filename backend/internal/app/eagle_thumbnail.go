package app

import "context"

func (s *Service) OpenEagleItemThumbnail(rawBaseURL string, itemID string) (*EagleFile, error) {
	return defaultEagleClient.OpenItemThumbnail(context.Background(), rawBaseURL, itemID)
}
