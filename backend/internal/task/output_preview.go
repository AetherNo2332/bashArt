package task

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"mime"
	"strings"

	"yingce/backend/internal/assets"
)

var previewGroups = [...]struct{ key, kind string }{
	{"images", "image"}, {"image", "image"}, {"video", "video"},
}

// TaskMediaOutput selects a generated image by its immutable output ID. The
// caller must load the task through an owner-scoped query first.
func TaskMediaOutput(raw, outputID string) *assets.MediaDescriptor {
	for _, descriptor := range directMediaOutputs(raw) {
		if descriptor.ResourceID == outputID {
			return descriptor
		}
	}
	return nil
}

func TaskMediaOutputIDs(raw string) []string {
	var ids []string
	for _, descriptor := range directMediaOutputs(raw) {
		ids = append(ids, descriptor.ResourceID)
	}
	return ids
}

func directMediaOutputs(raw string) []*assets.MediaDescriptor {
	var result struct {
		Images []struct {
			Descriptor *assets.MediaDescriptor `json:"mediaDescriptor"`
		} `json:"images"`
	}
	if json.Unmarshal([]byte(raw), &result) != nil {
		return nil
	}
	var outputs []*assets.MediaDescriptor
	for _, image := range result.Images {
		d := image.Descriptor
		if d != nil && d.Origin == assets.MediaOriginDirect && d.ResourceID != "" && d.Sealed != nil {
			outputs = append(outputs, d)
		}
	}
	return outputs
}

// MediaPreview gives legacy admin analytics a resource route for stored media.
func MediaPreview(raw string, taskType string) (string, string) {
	media, kind := taskPreview(raw, taskType)
	if media.descriptor == nil || media.descriptor.Origin != assets.MediaOriginStore || media.descriptor.ResourceID == "" {
		return "", ""
	}
	return assets.FileURL(media.descriptor.ResourceID), kind
}

func summaryMedia(raw string, taskType string) (*assets.MediaDescriptor, string, *assets.MediaDescriptor) {
	media, kind := taskPreview(raw, taskType)
	poster := media.poster
	if poster == nil && kind == "image" {
		poster = media.descriptor
	}
	return media.descriptor, kind, poster
}

type previewSelection struct {
	descriptor *assets.MediaDescriptor
	poster     *assets.MediaDescriptor
}

func taskPreview(raw string, taskType string) (previewSelection, string) {
	var payload any
	if json.Unmarshal([]byte(raw), &payload) != nil {
		return previewSelection{}, ""
	}
	return findMediaPreview(payload, OutputMediaType(taskType))
}

func findMediaPreview(value any, hint string) (previewSelection, string) {
	switch item := value.(type) {
	case string:
		if id := previewResourceFileID(item); id != "" {
			return previewSelection{descriptor: &assets.MediaDescriptor{Origin: assets.MediaOriginStore, ResourceID: id}}, hint
		}
	case []any:
		var poster *assets.MediaDescriptor
		for _, child := range item {
			media, kind := findMediaPreview(child, hint)
			if media.descriptor != nil {
				return media, kind
			}
			if poster == nil {
				poster = media.poster
			}
		}
		return previewSelection{poster: poster}, ""
	case map[string]any:
		return previewFromObject(item, hint)
	}
	return previewSelection{}, ""
}

func previewFromObject(item map[string]any, hint string) (previewSelection, string) {
	if descriptor := typedPreviewDescriptor(item["mediaDescriptor"]); descriptor != nil {
		return previewSelection{descriptor: descriptor, poster: previewPoster(item)}, descriptorKind(descriptor, hint)
	}
	var poster *assets.MediaDescriptor
	for _, group := range previewGroups {
		media, kind := findMediaPreview(item[group.key], group.kind)
		if media.descriptor != nil {
			if media.poster == nil {
				media.poster = previewPoster(item)
			}
			return media, kind
		}
		if poster == nil {
			poster = media.poster
		}
	}
	if descriptor := legacyPreviewDescriptor(item); descriptor != nil {
		return previewSelection{descriptor: descriptor, poster: previewPoster(item)}, descriptorKind(descriptor, hint)
	}
	if ownPoster := previewPoster(item); ownPoster != nil {
		poster = ownPoster
	}
	return previewSelection{poster: poster}, ""
}

func previewPoster(item map[string]any) *assets.MediaDescriptor {
	for _, key := range []string{"posterUrl", "posterURL", "thumbnailUrl", "thumbnailURL", "coverUrl", "coverURL", "poster", "thumbnail", "cover"} {
		value, ok := item[key]
		if !ok {
			continue
		}
		// A poster value uses the same media shape, without a poster of its own.
		switch poster := value.(type) {
		case string:
			if id := previewResourceFileID(poster); id != "" {
				return &assets.MediaDescriptor{Origin: assets.MediaOriginStore, ResourceID: id}
			}
		case map[string]any:
			descriptor := typedPreviewDescriptor(poster["mediaDescriptor"])
			if descriptor == nil {
				descriptor = legacyPreviewDescriptor(poster)
			}
			if descriptor != nil && descriptorKind(descriptor, "image") == "image" {
				return descriptor
			}
		}
	}
	return nil
}

func typedPreviewDescriptor(value any) *assets.MediaDescriptor {
	item, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	raw, err := json.Marshal(item)
	if err != nil {
		return nil
	}
	var descriptor assets.MediaDescriptor
	if json.Unmarshal(raw, &descriptor) != nil {
		return nil
	}
	switch descriptor.Origin {
	case assets.MediaOriginDirect, assets.MediaOriginStore:
		if descriptor.Sealed != nil && !validPreviewDelivery(*descriptor.Sealed) {
			descriptor.Sealed = nil
		}
	case assets.MediaOriginCleaned:
		descriptor.Sealed = nil
	default:
		return nil
	}
	descriptor.ResourceID = assets.ValidID(descriptor.ResourceID)
	descriptor.MimeType = previewMimeType(descriptor.MimeType)
	// Check the digest's wire syntax before forwarding it as metadata.
	if len(descriptor.SHA256) != 64 {
		descriptor.SHA256 = ""
	} else if _, err := hex.DecodeString(descriptor.SHA256); err != nil {
		descriptor.SHA256 = ""
	}
	return &descriptor
}

func validPreviewDelivery(sealed assets.SealedMediaDelivery) bool {
	if strings.ContainsAny(sealed.IV, "\r\n") || strings.ContainsAny(sealed.Ciphertext, "\r\n") {
		return false
	}
	encoding := base64.RawURLEncoding.Strict()
	iv, ivErr := encoding.DecodeString(sealed.IV)
	ciphertext, ciphertextErr := encoding.DecodeString(sealed.Ciphertext)
	return ivErr == nil && len(iv) == 12 && ciphertextErr == nil && len(ciphertext) > 16
}

func previewMimeType(value string) string {
	mediaType, _, err := mime.ParseMediaType(value)
	if err != nil || !strings.Contains(mediaType, "/") {
		return ""
	}
	return mediaType
}

func descriptorKind(descriptor *assets.MediaDescriptor, hint string) string {
	switch {
	case strings.HasPrefix(descriptor.MimeType, "image/"):
		return "image"
	case strings.HasPrefix(descriptor.MimeType, "video/"):
		return "video"
	default:
		return hint
	}
}

func legacyPreviewDescriptor(item map[string]any) *assets.MediaDescriptor {
	id := legacyPreviewResourceID(item)
	if id == "" {
		return nil
	}
	return &assets.MediaDescriptor{Origin: assets.MediaOriginStore, ResourceID: id, MimeType: previewMimeType(stringValue(item["mimeType"]))}
}

func legacyPreviewResourceID(item map[string]any) string {
	if id := assets.ValidID(stringValue(item["resourceId"])); id != "" {
		return id
	}
	for _, key := range []string{"dataUrl", "url", "resultUrl", "outputUrl"} {
		if id := previewResourceFileID(stringValue(item[key])); id != "" {
			return id
		}
	}
	return ""
}

func previewResourceFileID(value string) string {
	// IDFromFileURL also finds resource IDs inside absolute URLs and other routes.
	id := assets.ValidID(assets.IDFromFileURL(value))
	if id != "" && value == assets.FileURL(id) {
		return id
	}
	return ""
}
