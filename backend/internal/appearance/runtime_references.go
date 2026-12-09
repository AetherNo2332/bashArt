package appearance

type ResourceReference struct {
	Kind  string
	ID    string
	Title string
}
type ResourceReferenceGroup struct {
	ResourceID string
	References []ResourceReference
}

func appendUniqueReference(items []ResourceReference, item ResourceReference) []ResourceReference {
	for _, existing := range items {
		if existing.Kind == item.Kind && existing.ID == item.ID {
			return items
		}
	}
	return append(items, item)
}

func (s *Service) appearanceResourceReferences(resourceIDs []string) map[string][]ResourceReference {
	result := make(map[string][]ResourceReference)
	_, value, err := s.readAppearance()
	if err != nil {
		// Invalid appearance JSON must fail closed for deletion. The caller turns
		// this sentinel into a visible blocked reference instead of deleting files.
		for _, resourceID := range resourceIDs {
			result[resourceID] = []ResourceReference{{Kind: "外观", ID: appearanceSettingKey, Title: "外观配置无法读取"}}
		}
		return result
	}
	candidates := []struct {
		resourceID string
		title      string
	}{
		{resourceID: value.LogoResourceID, title: "浅色模式品牌 Logo"},
		{resourceID: value.DarkLogoResourceID, title: "深色模式品牌 Logo"},
		{resourceID: value.AuthVideoResourceID, title: "登录页品牌视频"},
		{resourceID: value.AuthVideoPosterResourceID, title: "登录页视频封面"},
		{resourceID: value.Canvas.Live2DResourceID, title: "画布 Agent Live2D 形象"},
		{resourceID: value.Canvas.AvatarBundleResourceID, title: "画布 Agent 动画包"},
	}
	for _, release := range value.Updates.Releases {
		for _, block := range release.Blocks {
			if block.ResourceID != "" {
				candidates = append(candidates, struct {
					resourceID string
					title      string
				}{block.ResourceID, "更新公告 " + release.Version})
			}
		}
	}
	wanted := make(map[string]struct{}, len(resourceIDs))
	for _, resourceID := range resourceIDs {
		wanted[resourceID] = struct{}{}
	}
	for _, candidate := range candidates {
		if candidate.resourceID == "" {
			continue
		}
		if _, exists := wanted[candidate.resourceID]; exists {
			result[candidate.resourceID] = appendUniqueReference(result[candidate.resourceID], ResourceReference{Kind: "外观", ID: appearanceSettingKey, Title: candidate.title})
		}
	}
	return result
}

func (s *Service) ResourceAppearanceReferences(ids []string) []string {
	refs := s.appearanceResourceReferences(ids)
	result := make([]string, 0, len(refs))
	for id := range refs {
		result = append(result, id)
	}
	return result
}

func (s *Service) ResourceReferenceGroups(ids []string) []ResourceReferenceGroup {
	refs := s.appearanceResourceReferences(ids)
	result := make([]ResourceReferenceGroup, 0, len(refs))
	for id, items := range refs {
		result = append(result, ResourceReferenceGroup{ResourceID: id, References: items})
	}
	return result
}
