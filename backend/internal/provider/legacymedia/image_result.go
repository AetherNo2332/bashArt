package legacymedia

import (
	"context"
	"errors"
	"mime"
	"slices"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

func (r *Runtime) ImageDataURLs(ctx context.Context, config generation.Config, payload generation.ImageResponse) (map[string]interface{}, error) {
	images := make([]protocol.MediaReference, 0, min(len(payload.Data), 32))
	for _, item := range payload.Data {
		if b64 := strings.TrimSpace(generation.StringField(item, "b64_json")); b64 != "" {
			images = append(images, protocol.MediaReference{DataURL: "data:image/png;base64," + b64})
		} else if value := strings.TrimSpace(generation.StringField(item, "url")); value != "" {
			images = append(images, ImageURLReference(value))
		}
	}
	return r.FinishImageResult(ctx, config, images)
}

func ImageURLReference(value string) protocol.MediaReference {
	if strings.HasPrefix(value, "data:image/") {
		return protocol.MediaReference{DataURL: value}
	}
	return protocol.MediaReference{URL: value}
}

func (r *Runtime) FinishLegacyImageResult(ctx context.Context, config generation.Config, references []protocol.MediaReference, download func(context.Context, generation.Config, string, int64) ([]byte, string, error)) (map[string]interface{}, error) {
	// Worker URL batches enter the encrypted checkpoint before any download.
	if slices.ContainsFunc(references, func(ref protocol.MediaReference) bool { return ref.URL != "" }) {
		if result, handled, err := r.RecoverProtocolMedia(ctx, config, "image", references); handled {
			return result, err
		}
	}
	if len(references) == 0 || len(references) > 32 {
		return nil, errors.New("接口返回的图片数量无效")
	}
	images := make([]map[string]string, 0, len(references))
	remaining := r.MaxResponseBytes
	for _, ref := range references {
		if ref.URL == "" {
			mimeType, data, err := generation.DecodeDataURL(ref.DataURL)
			mimeType, _, mimeErr := mime.ParseMediaType(mimeType)
			if err != nil || mimeErr != nil || !strings.HasPrefix(mimeType, "image/") || len(data) == 0 {
				return nil, errors.New("上游返回的内嵌图片无效")
			}
			images = append(images, map[string]string{"dataUrl": generation.DataURL(mimeType, data)})
		} else {
			data, mimeType, err := download(ctx, config, ref.URL, remaining)
			if err != nil {
				return nil, err
			}
			remaining -= int64(len(data))
			images = append(images, map[string]string{"dataUrl": generation.DataURL(mimeType, data), "mimeType": mimeType})
		}
	}
	return map[string]interface{}{"mode": "image", "images": images}, nil
}
