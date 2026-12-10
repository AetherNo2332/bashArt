package mediaflow

import (
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
)

func (s *Runtime) cloudAgentMediaModelDefaults(userID string, a Args) (map[string]any, error) {
	if a.Mode != "image" && a.Mode != "video" {
		return nil, nil
	}
	if a.LogicalModelID != "" {
		models, err := s.logicalModels(userID, false)
		if err != nil {
			return nil, err
		}
		for _, item := range models {
			if item.ID != a.LogicalModelID {
				continue
			}
			if !item.Available || analytics.NormalizeCapability(item.Capability) != a.Mode {
				return nil, kernel.BadAuthRequest("所选媒体模型当前不可用或能力不匹配")
			}
			return item.DefaultOptions, nil
		}
		return nil, kernel.BadAuthRequest("所选前台模型不存在或已下架")
	}
	catalog, err := s.catalog(userID, false)
	if err != nil {
		return nil, err
	}
	for _, channel := range catalog.Channels {
		if channel.ID != a.ChannelID {
			continue
		}
		for _, item := range channel.Models {
			if item.ModelKey != a.ChannelModelKey {
				continue
			}
			if !item.Available || analytics.NormalizeCapability(item.Capability) != a.Mode {
				return nil, kernel.BadAuthRequest("所选渠道媒体模型当前不可用或能力不匹配")
			}
			return item.DefaultOptions, nil
		}
		return nil, kernel.BadAuthRequest("所选渠道模型不存在或已下架")
	}
	return nil, kernel.BadAuthRequest("所选模型渠道不可用")
}

func applyCloudAgentMediaCatalogDefaults(a *Args, defaults map[string]any) error {
	if a == nil {
		return nil
	}
	current := generation.MediaDefaults{
		Mode:               a.Mode,
		Size:               a.Size,
		Quality:            a.Quality,
		DurationSeconds:    a.Duration,
		VideoGenerateAudio: a.VideoGenerateAudio,
	}
	filled, err := generation.ApplyMediaCatalogDefaults(current, defaults)
	if err != nil {
		return err
	}
	a.Size, a.Quality = filled.Size, filled.Quality
	if a.Mode == "video" {
		a.Duration = filled.DurationSeconds
		a.VideoGenerateAudio = filled.VideoGenerateAudio
	}
	return nil
}

func (s *Runtime) applyCloudAgentMediaDefaults(userID string, a *Args) error {
	defaults, err := s.cloudAgentMediaModelDefaults(userID, *a)
	if err != nil {
		return err
	}
	return applyCloudAgentMediaCatalogDefaults(a, defaults)
}
