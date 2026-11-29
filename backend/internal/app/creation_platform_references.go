package app

import (
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/canvas/contract"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// loadOwnedReadyResource 校验资源存在、属于当前用户、已就绪且类型（若指定）一致。
func (s *Service) loadOwnedReadyResource(userID, resourceID, expectedKind string) (*model.Resource, error) {
	id := strings.TrimSpace(resourceID)
	if id == "" {
		return nil, cp.NewError(cp.CodeReferenceUnavailable, "参考素材缺少资源 ID")
	}
	resource, err := s.repo.ResourceForUser(userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, cp.NewError(cp.CodeReferenceUnavailable, "参考素材不存在或不属于当前账号")
	}
	if err != nil {
		return nil, err
	}
	if resource.Status != model.ResourceStatusReady {
		return nil, cp.NewError(cp.CodeReferenceUnavailable, "参考素材尚未就绪或类型不符")
	}
	if expectedKind != "" && resource.Kind != expectedKind {
		return nil, cp.NewError(cp.CodeReferenceUnavailable, "参考素材尚未就绪或类型不符")
	}
	return resource, nil
}

// materializePlatformReferences 把平台参考资源列表校验并物化为标准任务输入分组；
// 对视频首尾帧角色同步写入协议层识别的帧标识元数据。
func (s *Service) materializePlatformReferences(userID string, capability cp.Capability, references []cp.ReferenceResource, input map[string]any, metadata map[string]any) error {
	groups := map[string][]any{}
	for _, ref := range references {
		resource, err := s.loadOwnedReadyResource(userID, ref.ResourceID, ref.Kind)
		if err != nil {
			return err
		}
		media := map[string]any{
			"id":         resource.ID,
			"resourceId": resource.ID,
			"type":       resource.Kind,
			"mimeType":   resource.MimeType,
			"storageKey": "resource:" + resource.ID,
			"bytes":      resource.Size,
			"width":      resource.Width,
			"height":     resource.Height,
			"durationMs": resource.DurationMs,
		}
		role := strings.TrimSpace(ref.Role)
		if role != "" {
			media["role"] = role
		}
		if role == "mask" {
			input["mask"] = media
			continue
		}
		if capability == cp.CapabilityVideo && metadata != nil {
			if role == "first_frame" {
				metadata["videoStartFrameNodeId"] = resource.ID
			} else if role == "last_frame" {
				metadata["videoEndFrameNodeId"] = resource.ID
			}
		}
		key := cp.ReferenceGroupKey(ref.Kind)
		if key == "" {
			return cp.NewError(cp.CodeInvalidRequest, "参考素材类型无效")
		}
		groups[key] = append(groups[key], media)
	}
	for key, list := range groups {
		input[key] = list
	}
	return nil
}

// hydrateTaskMediaReferences 校验已有任务输入中的 resource: 引用归属、类型与就绪状态，并补齐服务端字节与时长。
func (s *Service) hydrateTaskMediaReferences(userID string, input map[string]any) error {
	for _, item := range []struct{ field, kind string }{
		{"referenceImages", "image"},
		{"referenceVideos", "video"},
		{"referenceAudios", "audio"},
	} {
		list, ok := input[item.field].([]any)
		if !ok {
			continue
		}
		for _, raw := range list {
			if err := s.hydrateTaskMediaEntry(userID, item.kind, raw); err != nil {
				return err
			}
		}
	}
	if maskRaw, ok := input["mask"]; ok && maskRaw != nil {
		if err := s.hydrateTaskMediaEntry(userID, "image", maskRaw); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) hydrateTaskMediaEntry(userID, expectedKind string, raw any) error {
	media, ok := raw.(map[string]any)
	if !ok {
		return BadAuthRequest("素材引用格式无效")
	}
	key := stringValue(media["storageKey"])
	if !strings.HasPrefix(key, "resource:") {
		return BadAuthRequest("请先将参考素材保存到当前账号资源库")
	}
	resource, err := s.repo.ResourceForUser(userID, strings.TrimPrefix(key, "resource:"))
	if err != nil {
		return creationError(err)
	}
	if resource.Status != model.ResourceStatusReady {
		return BadAuthRequest("参考素材尚未就绪")
	}
	if expectedKind != "" && resource.Kind != expectedKind {
		return BadAuthRequest("参考素材类型与输入槽位不符")
	}
	delete(media, "url")
	delete(media, "dataUrl")
	media["bytes"] = resource.Size
	media["durationMs"] = resource.DurationMs
	return nil
}

func normalizeReferenceRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "first-frame", "first_frame":
		return "first_frame"
	case "last-frame", "last_frame":
		return "last_frame"
	default:
		return strings.TrimSpace(role)
	}
}

func referenceResourceFromEntry(entry map[string]any, kind string) cp.ReferenceResource {
	id := firstNonEmpty(
		stringValue(entry["resourceId"]),
		stringValue(entry["id"]),
		strings.TrimPrefix(stringValue(entry["storageKey"]), "resource:"),
	)
	return cp.ReferenceResource{
		ResourceID: id,
		Kind:       kind,
		Role:       normalizeReferenceRole(stringValue(entry["role"])),
	}
}

// referencesFromTaskInput 把任务输入中的 referenceImages/Videos/Audios 投影为标准引用列表，供共享操作推导使用。
func referencesFromTaskInput(refs map[string]any) []cp.ReferenceResource {
	var out []cp.ReferenceResource
	for _, item := range []struct{ field, kind string }{
		{"referenceImages", "image"},
		{"referenceVideos", "video"},
		{"referenceAudios", "audio"},
	} {
		switch values := refs[item.field].(type) {
		case []any:
			for _, raw := range values {
				entry, _ := raw.(map[string]any)
				out = append(out, referenceResourceFromEntry(entry, item.kind))
			}
		case []map[string]any:
			for _, entry := range values {
				out = append(out, referenceResourceFromEntry(entry, item.kind))
			}
		}
	}
	if mask, ok := refs["mask"].(map[string]any); ok && mask != nil {
		ref := referenceResourceFromEntry(mask, "image")
		if ref.Role == "" {
			ref.Role = "mask"
		}
		out = append(out, ref)
	}
	return out
}

func applyResolvedBindingRoles(refs map[string]any, bindings []contract.ReferenceBinding) {
	if len(bindings) == 0 || refs == nil {
		return
	}
	rolesByNodeID := make(map[string]string, len(bindings))
	for _, binding := range bindings {
		if nodeID := strings.TrimSpace(binding.NodeID); nodeID != "" {
			if role := normalizeReferenceRole(binding.Role); role != "" {
				rolesByNodeID[nodeID] = role
			}
		}
	}
	for _, field := range []string{"referenceImages", "referenceVideos", "referenceAudios"} {
		list, ok := refs[field].([]any)
		if !ok {
			continue
		}
		for _, raw := range list {
			entry, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if stringValue(entry["role"]) != "" {
				continue
			}
			if role := rolesByNodeID[stringValue(entry["id"])]; role != "" {
				entry["role"] = role
			}
		}
	}
}

func applyStoryboardBindingMetadata(metadata, refs map[string]any, bindings []contract.ReferenceBinding) {
	for _, b := range bindings {
		if b.Role == "first-frame" {
			metadata["videoStartFrameNodeId"] = b.NodeID
		}
		if b.Role == "last-frame" {
			metadata["videoEndFrameNodeId"] = b.NodeID
		}
	}
	applyResolvedBindingRoles(refs, bindings)
}

func (s *Service) validateCreationTextReferences(channelID string, resolved map[string]any, task *model.Task, prepared *creationTaskPreparation) error {
	var typed canvasGenerationInput
	if err := json.Unmarshal([]byte(task.InputJSON), &typed); err != nil {
		return err
	}
	if len(typed.ReferenceImages) > 0 {
		var cm *model.ChannelModel
		if prepared != nil {
			cm = prepared.ChannelModel
		}
		if cm == nil {
			var err error
			cm, err = s.repo.ChannelModelByKey(channelID, stringValue(resolved["model"]))
			if err != nil {
				return err
			}
		}
		profile, err := DecodeModelCapabilityConfig(cm.CapabilityConfigJSON)
		if err != nil || profile == nil || profile.Text == nil || profile.Text.References.MaxImages < len(typed.ReferenceImages) {
			return BadAuthRequest("当前文本模型未配置足够的图片理解能力")
		}
	}
	return validateAgentResourcePlaceholders(typed)
}
