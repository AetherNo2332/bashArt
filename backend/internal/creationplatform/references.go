package creationplatform

import (
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/model"
)

// ErrReferenceNotFound 表示参考资源不存在或不属于调用者；适配器把仓储的未找到错误归一到这里。
var ErrReferenceNotFound = errors.New("参考资源不存在")

// ReferenceStore 读取参考资源；实现必须按用户过滤，不存在时返回 ErrReferenceNotFound。
type ReferenceStore interface {
	ResourceForUser(userID, resourceID string) (*model.Resource, error)
}

// ReferenceService 校验并物化平台参考资源。资源归属、就绪状态与协议分组只在这里判定，
// 组合根只提供仓储端口。
type ReferenceService struct {
	store ReferenceStore
}

func NewReferenceService(store ReferenceStore) *ReferenceService {
	return &ReferenceService{store: store}
}

// LoadOwnedReadyResource 校验资源存在、属于当前用户、已就绪且类型（若指定）一致。
func (s *ReferenceService) LoadOwnedReadyResource(userID, resourceID, expectedKind string) (*model.Resource, error) {
	id := strings.TrimSpace(resourceID)
	if id == "" {
		return nil, NewError(CodeReferenceUnavailable, "参考素材缺少资源 ID")
	}
	resource, err := s.store.ResourceForUser(userID, id)
	if err != nil {
		if isReferenceNotFound(err) {
			return nil, NewError(CodeReferenceUnavailable, "参考素材不存在或不属于当前账号")
		}
		return nil, err
	}
	if resource.Status != model.ResourceStatusReady {
		return nil, NewError(CodeReferenceUnavailable, "参考素材尚未就绪或类型不符")
	}
	if expectedKind != "" && resource.Kind != expectedKind {
		return nil, NewError(CodeReferenceUnavailable, "参考素材尚未就绪或类型不符")
	}
	return resource, nil
}

// MaterializeReferences 把平台参考资源列表校验并物化为标准任务输入分组；
// 对视频首尾帧角色同步写入协议层识别的帧标识元数据。
func (s *ReferenceService) MaterializeReferences(userID string, capability Capability, references []ReferenceResource, input map[string]any, metadata map[string]any) error {
	groups := map[string][]any{}
	for _, ref := range references {
		resource, err := s.LoadOwnedReadyResource(userID, ref.ResourceID, ref.Kind)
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
		if capability == CapabilityVideo && metadata != nil {
			if role == "first_frame" {
				metadata["videoStartFrameNodeId"] = resource.ID
			} else if role == "last_frame" {
				metadata["videoEndFrameNodeId"] = resource.ID
			}
		}
		key := ReferenceGroupKey(ref.Kind)
		if key == "" {
			return NewError(CodeInvalidRequest, "参考素材类型无效")
		}
		groups[key] = append(groups[key], media)
	}
	for key, list := range groups {
		input[key] = list
	}
	return nil
}

// HydrateTaskMediaReferences 校验已有任务输入中的 resource: 引用归属、类型与就绪状态，并补齐服务端字节与时长。
func (s *ReferenceService) HydrateTaskMediaReferences(userID string, input map[string]any) error {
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

func (s *ReferenceService) hydrateTaskMediaEntry(userID, expectedKind string, raw any) error {
	media, ok := raw.(map[string]any)
	if !ok {
		return NewError(CodeInvalidRequest, "素材引用格式无效")
	}
	key := textValue(media["storageKey"])
	if !strings.HasPrefix(key, "resource:") {
		return NewError(CodeInvalidRequest, "请先将参考素材保存到当前账号资源库")
	}
	resource, err := s.store.ResourceForUser(userID, strings.TrimPrefix(key, "resource:"))
	if err != nil {
		return err
	}
	if resource.Status != model.ResourceStatusReady {
		return NewError(CodeInvalidRequest, "参考素材尚未就绪")
	}
	if expectedKind != "" && resource.Kind != expectedKind {
		return NewError(CodeInvalidRequest, "参考素材类型与输入槽位不符")
	}
	delete(media, "url")
	delete(media, "dataUrl")
	media["bytes"] = resource.Size
	media["durationMs"] = resource.DurationMs
	return nil
}

// NormalizeReferenceRole 把首尾帧角色的常见写法收敛为协议角色。
func NormalizeReferenceRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "first-frame", "first_frame":
		return "first_frame"
	case "last-frame", "last_frame":
		return "last_frame"
	default:
		return strings.TrimSpace(role)
	}
}

// ReferenceResourceFromEntry 把任务输入中的一条媒体引用投影为合同引用。
func ReferenceResourceFromEntry(entry map[string]any, kind string) ReferenceResource {
	id := firstRefValue(
		textValue(entry["resourceId"]),
		textValue(entry["id"]),
		strings.TrimPrefix(textValue(entry["storageKey"]), "resource:"),
	)
	return ReferenceResource{
		ResourceID: id,
		Kind:       kind,
		Role:       NormalizeReferenceRole(textValue(entry["role"])),
	}
}

// ReferencesFromTaskInput 把任务输入中的 referenceImages/Videos/Audios 投影为标准引用列表，供共享操作推导使用。
func ReferencesFromTaskInput(refs map[string]any) []ReferenceResource {
	var out []ReferenceResource
	for _, item := range []struct{ field, kind string }{
		{"referenceImages", "image"},
		{"referenceVideos", "video"},
		{"referenceAudios", "audio"},
	} {
		switch values := refs[item.field].(type) {
		case []any:
			for _, raw := range values {
				entry, _ := raw.(map[string]any)
				out = append(out, ReferenceResourceFromEntry(entry, item.kind))
			}
		case []map[string]any:
			for _, entry := range values {
				out = append(out, ReferenceResourceFromEntry(entry, item.kind))
			}
		}
	}
	if mask, ok := refs["mask"].(map[string]any); ok && mask != nil {
		ref := ReferenceResourceFromEntry(mask, "image")
		if ref.Role == "" {
			ref.Role = "mask"
		}
		out = append(out, ref)
	}
	return out
}

// ApplyResolvedBindingRoles 把已解析的故事板绑定角色写回尚无角色的引用。
func ApplyResolvedBindingRoles(refs map[string]any, bindings []contract.ReferenceBinding) {
	if len(bindings) == 0 || refs == nil {
		return
	}
	rolesByNodeID := make(map[string]string, len(bindings))
	for _, binding := range bindings {
		if nodeID := strings.TrimSpace(binding.NodeID); nodeID != "" {
			if role := NormalizeReferenceRole(binding.Role); role != "" {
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
			if textValue(entry["role"]) != "" {
				continue
			}
			if role := rolesByNodeID[textValue(entry["id"])]; role != "" {
				entry["role"] = role
			}
		}
	}
}

// ApplyStoryboardBindingMetadata 写入首尾帧元数据并同步引用角色。
func ApplyStoryboardBindingMetadata(metadata, refs map[string]any, bindings []contract.ReferenceBinding) {
	for _, b := range bindings {
		if b.Role == "first-frame" {
			metadata["videoStartFrameNodeId"] = b.NodeID
		}
		if b.Role == "last-frame" {
			metadata["videoEndFrameNodeId"] = b.NodeID
		}
	}
	ApplyResolvedBindingRoles(refs, bindings)
}

func textValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

func isReferenceNotFound(err error) bool {
	return errors.Is(err, ErrReferenceNotFound)
}

func firstRefValue(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
