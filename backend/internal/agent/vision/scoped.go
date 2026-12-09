package vision

import (
	"errors"
	"fmt"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/provider"
)

var ErrScopedUnavailable = errors.New("Agent scoped image runtime unavailable")

type ScopedResource struct {
	Status, MimeType string
	Size             int64
	Width, Height    int
}
type ScopedStore interface {
	ScopedResource(string, string) (ScopedResource, error)
}
type ImageLimits struct {
	MaxImages     int
	MaxImageBytes int64
}

// ResolveScopedImages owns all authorization/size checks. keys are extracted by
// the canonical DTO owner; a nil authorization set is only supplied for legacy
// unscoped contexts, while an empty set rejects every image.
func ResolveScopedImages(store ScopedStore, userID string, keys []string, authorized map[string]bool, limits ImageLimits) ([]generation.Media, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	if nilScopedPort(store) {
		return nil, ErrScopedUnavailable
	}
	if len(keys) > limits.MaxImages {
		return nil, kernel.BadAuthRequest(fmt.Sprintf("上下文包含 %d 张图片，当前模型最多支持 %d 张；原始图片不会被裁剪或移出，请选择支持更多图片的模型", len(keys), limits.MaxImages))
	}
	refs := make([]generation.Media, 0, len(keys))
	seen := map[string]bool{}
	for _, key := range keys {
		if seen[key] {
			continue
		}
		if !strings.HasPrefix(key, "resource:") {
			return nil, kernel.BadAuthRequest("看图记录不是账号资源引用，请重新发起本轮对话")
		}
		if authorized != nil && !authorized[key] {
			return nil, kernel.BadAuthRequest("当前业务未授权图片，请重新读取当前画布中绑定的图片")
		}
		resource, err := store.ScopedResource(userID, strings.TrimPrefix(key, "resource:"))
		if err != nil || resource.Status != "ready" || !provider.IsVisionImageMimeType(resource.MimeType) {
			return nil, kernel.BadAuthRequest("看图资源不可用、尚未就绪或不属于当前用户")
		}
		if err := provider.ValidateVisionImageSize(resource.Size, limits.MaxImageBytes); err != nil {
			return nil, err
		}
		refs = append(refs, generation.Media{StorageKey: key, MimeType: resource.MimeType, Bytes: resource.Size, Width: resource.Width, Height: resource.Height})
		seen[key] = true
	}
	return refs, nil
}
