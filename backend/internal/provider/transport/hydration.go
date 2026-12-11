package transport

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/text"
)

type MediaStore interface {
	ResourceForUser(string, string) (*model.Resource, error)
}
type MediaSource interface {
	OpenResource(string, string) (*model.Resource, io.ReadCloser, error)
	ProviderResourceURL(*model.Resource, time.Time) (string, error)
	ResourceUploadLimitMB() (int64, error)
}
type MediaHydrator struct {
	Store  MediaStore
	Source MediaSource
}

// HydrateGenerationMedia adapts the hydrator to the generation media port.
func (s *MediaHydrator) HydrateGenerationMedia(userID string, input *generation.Input, preferURL bool) error {
	return s.Hydrate(userID, input, generation.MediaHydrationPolicy{PreferURL: preferURL})
}

func (s *MediaHydrator) Hydrate(userID string, input *generation.Input, policy generation.MediaHydrationPolicy) error {
	if s.Ready() != nil || input == nil {
		return generation.ErrExecutionUnavailable
	}
	groups := [][]generation.Media{input.ReferenceImages, input.ReferenceVideos, input.ReferenceAudios}
	for groupIndex, group := range groups {
		mediaPolicy := policy
		// 识图规划与 Agent 看图都发送归属校验后的实际像素，避免供应商无法读取签名 URL。
		// 视频、音频及其他普通生成任务保留原来的协议策略。
		inlineVision := input.Mode == "text" && ((input.AgentRequests != nil && input.AgentRequests.Canonical != nil) || metadataString(input.Metadata, "edit") == "layer-planning")
		if groupIndex == 0 && inlineVision {
			mediaPolicy = generation.MediaHydrationPolicy{ImageOnly: true}
			if input.Config.CapabilityConfig != nil && input.Config.CapabilityConfig.Text != nil {
				limits := input.Config.CapabilityConfig.Text.References
				if len(group) > limits.MaxImages {
					return errors.New("参考图片数量超过当前模型限制")
				}
				mediaPolicy.MaxBytes = limits.MaxImageBytes
			}
		}
		// Agent vision uses its own inline-pixel contract; ordinary generation follows admin policy.
		if !inlineVision && len(group) > 0 {
			transport := input.Config.MediaTransport()
			mode := []string{transport.Image, transport.Video, transport.Audio}[groupIndex]
			var err error
			mediaPolicy, err = referenceMediaPolicy(mediaPolicy, mode, input.Mask != nil && groupIndex == 0)
			if err != nil {
				return err
			}
		}
		for index := range group {
			if err := s.HydrateMedia(userID, &group[index], mediaPolicy); err != nil {
				return err
			}
		}
	}
	if input.Mask != nil {
		return s.HydrateMedia(userID, input.Mask, policy)
	}
	return nil
}

func (s *MediaHydrator) HydrateMedia(userID string, media *generation.Media, policy generation.MediaHydrationPolicy) error {
	if s.Ready() != nil || media == nil {
		return generation.ErrExecutionUnavailable
	}
	if !strings.HasPrefix(media.StorageKey, "resource:") {
		return hydrateExternalProviderMedia(media, policy)
	}
	resourceID := strings.TrimPrefix(media.StorageKey, "resource:")
	resource, err := s.Store.ResourceForUser(userID, resourceID)
	if err != nil {
		return fmt.Errorf("读取任务参考资源失败：%w", err)
	}
	if err := validateProviderMediaResource(resource, policy); err != nil {
		return err
	}
	useObjectURL := policy.RequireURL || (policy.PreferURL && resourceUsesObjectStorage(resource))
	if useObjectURL {
		signedURL, err := s.Source.ProviderResourceURL(resource, time.Time{})
		if err != nil {
			return fmt.Errorf("生成参考素材地址失败：%w", err)
		}
		media.URL = signedURL
		media.DataURL = ""
		media.MimeType = kernel.FirstNonEmpty(media.MimeType, resource.MimeType)
		media.Bytes = resource.Size
		media.Width = resource.Width
		media.Height = resource.Height
		media.DurationMs = resource.DurationMs
		return nil
	}
	// Agent 看图以归属校验后的资源文件为准，不能让附带的内嵌内容替换真实图片。
	if retainProviderInlineMedia(*media, policy) {
		return nil
	}
	resource, body, err := s.Source.OpenResource(userID, resourceID)
	if err != nil {
		return fmt.Errorf("读取任务参考资源失败：%w", err)
	}
	defer body.Close()
	uploadMB, err := s.Source.ResourceUploadLimitMB()
	if err != nil {
		return err
	}
	resourceLimit := providerMediaReadLimit(uploadMB, policy)
	data, err := io.ReadAll(io.LimitReader(body, resourceLimit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > resourceLimit {
		return fmt.Errorf("任务参考资源超过读取上限 %d 字节", resourceLimit)
	}
	if policy.ImageOnly && len(data) == 0 {
		return errors.New("看图资源内容为空")
	}
	mimeType := normalizedMediaMimeType(kernel.FirstNonEmpty(media.MimeType, resource.MimeType), data)
	width, height := resource.Width, resource.Height
	data, mimeType, width, height, err = prepareInlinePixels(data, mimeType, width, height, policy)
	if err != nil {
		return err
	}
	media.DataURL = generation.DataURL(mimeType, data)
	if policy.ImageOnly || policy.ForceBase64 {
		media.URL = ""
	}
	media.MimeType = mimeType
	media.Bytes = int64(len(data))
	media.Width = width
	media.Height = height
	media.DurationMs = resource.DurationMs
	return nil
}

func retainProviderInlineMedia(media generation.Media, policy generation.MediaHydrationPolicy) bool {
	return !policy.ImageOnly && !policy.ForceBase64 && strings.HasPrefix(strings.TrimSpace(media.DataURL), "data:")
}

func resourceUsesObjectStorage(resource *model.Resource) bool {
	if resource == nil {
		return false
	}
	return provider.ResourceUsesObjectStorage(resource.Provider)
}

func normalizedMediaMimeType(declared string, data []byte) string {
	return provider.NormalizedMediaMimeType(declared, data)
}

func hydrateExternalProviderMedia(media *generation.Media, policy generation.MediaHydrationPolicy) error {
	if policy.ExplicitTransport == "url" {
		value := strings.TrimSpace(media.URL)
		if value == "" || strings.HasPrefix(value, "data:") {
			return errors.New("URL 模式需要已上传素材或公网地址，请先把素材上传到画布")
		}
		if _, err := outbound.ValidateOutboundURLForAPI(value); err != nil {
			return err
		}
		media.URL = value
		media.DataURL = ""
		return nil
	}
	if policy.ForceBase64 {
		if !strings.HasPrefix(strings.TrimSpace(media.DataURL), "data:") {
			return errors.New("Base64 模式需要已上传素材或内嵌数据，请先把外部链接素材上传到画布")
		}
		media.URL = ""
		return nil
	}
	if policy.RequireURL && strings.HasPrefix(strings.TrimSpace(media.DataURL), "data:") {
		return errors.New("当前 JSON 视频协议的参考素材不能使用内嵌数据，请先上传到对象存储或提供公网素材地址")
	}
	return nil
}

func providerMediaReadLimit(uploadMB int64, policy generation.MediaHydrationPolicy) int64 {
	resourceLimit := kernel.Megabytes(uploadMB)
	if !policy.ImageOnly && policy.MaxBytes > 0 {
		resourceLimit = min(resourceLimit, policy.MaxBytes)
	}
	if policy.ImageOnly {
		// 看图的模型上限在压缩之后才核：读取口径只受解码内存硬顶约束，
		// 否则超过模型上限的原图会在读完之前就被截断，压缩根本没机会执行。
		resourceLimit = min(resourceLimit, text.ImageCompressionMaxInput)
	}
	return resourceLimit
}

func validateProviderMediaResource(resource *model.Resource, policy generation.MediaHydrationPolicy) error {
	if resource.Status != "ready" {
		return errors.New("任务参考资源尚未上传完成")
	}
	if policy.ImageOnly && !strings.HasPrefix(strings.ToLower(resource.MimeType), "image/") {
		return errors.New("看图资源不是图片")
	}
	if policy.ImageOnly {
		// 模型声明的单张图片上限不再是准入理由：超限图会在下面被压回上限以内；
		// 只有"上限本身就把硬顶当目标"的模型才在读取前拒绝（见 text.ImageRejectable）。
		if text.ImageRejectable(policy.MaxBytes) && resource.Size > text.ImageCompressionMaxInput {
			return errors.New(text.ImageOversizedMessage())
		}
	} else if policy.MaxBytes > 0 && resource.Size > policy.MaxBytes {
		return errors.New("参考图片文件超过当前模型大小限制")
	}
	// 看图必然内联真实像素，不走签名 URL：URL 交付会让上游自己取回原始字节，
	// 压缩与缓存全部失效，模型声明的单图上限也随之形同虚设。
	// 正常调用方（hydrateGenerationMedia）已经用 ImageOnly 覆盖了 PreferURL，
	// 这条守卫是给直接传组合策略的调用方兜底，并把"必须读字节"变成显式契约。
	if policy.ImageOnly && policy.PreferURL && resourceUsesObjectStorage(resource) {
		return text.ErrImageLimitNeedsPixels
	}
	return nil
}

func referenceMediaPolicy(policy generation.MediaHydrationPolicy, mode string, hasMask bool) (generation.MediaHydrationPolicy, error) {
	updated, err := generation.ReferenceMediaPolicy(generation.MediaHydrationPolicy{
		ForceBase64:       policy.ForceBase64,
		ExplicitTransport: policy.ExplicitTransport,
		RequireURL:        policy.RequireURL,
		PreferURL:         policy.PreferURL,
		ImageOnly:         policy.ImageOnly,
		MaxBytes:          policy.MaxBytes,
	}, mode, hasMask)
	return generation.MediaHydrationPolicy{
		ForceBase64:       updated.ForceBase64,
		ExplicitTransport: updated.ExplicitTransport,
		RequireURL:        updated.RequireURL,
		PreferURL:         updated.PreferURL,
		ImageOnly:         updated.ImageOnly,
		MaxBytes:          updated.MaxBytes,
	}, err
}

func metadataString(values map[string]any, key string) string {
	return strings.TrimSpace(generation.StringField(values, key))
}

func prepareInlinePixels(data []byte, mimeType string, width, height int, policy generation.MediaHydrationPolicy) ([]byte, string, int, int, error) {
	if policy.ImageOnly {
		// 按渠道模型声明的单张图片上限决定：没超就不压缩，超了才压回上限以内。
		compressed := text.CompressImage(data, mimeType, policy.MaxBytes)
		if compressed.Compressed {
			data, mimeType = compressed.Data, compressed.MIME
			width, height = compressed.Width, compressed.Height
		}
		// 压缩够不到模型上限（认不出的编码、或上限小到无法达到）时仍按原有口径拒绝。
		if policy.MaxBytes > 0 && int64(len(data)) > policy.MaxBytes {
			return nil, "", 0, 0, errors.New("参考图片文件超过当前模型大小限制")
		}
	}

	return data, mimeType, width, height, nil
}
