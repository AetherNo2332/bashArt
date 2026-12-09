package text

import (
	"encoding/base64"
	"strings"

	"yingce/backend/internal/generation"
)

// CompressImageDataURL preserves non-image, malformed, and already-small input.
// Only the sending copy is compressed; callers retain the original asset.
func CompressImageDataURL(value string, limit int64) string {
	if limit <= 0 || !strings.HasPrefix(value, "data:") {
		return value
	}
	parts := strings.SplitN(strings.TrimPrefix(value, "data:"), ";base64,", 2)
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "image/") {
		return value
	}
	if int64(len(parts[1])/4*3) <= limit {
		return value
	}
	data, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil || int64(len(data)) <= limit {
		return value
	}
	compressed := CompressImage(data, parts[0], limit)
	if !compressed.Compressed {
		return value
	}
	return generation.DataURL(compressed.MIME, compressed.Data)
}
