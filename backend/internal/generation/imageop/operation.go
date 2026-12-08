// Package imageop holds the pure image operation-name derivation shared by the
// generation root and business-domain consumers. It stays dependency-free so
// creationplatform can use it without importing the generation root, which
// already reaches creationplatform through platform/apierr.
package imageop

// DeriveImageOperation 按图片参考数量推导生图操作名；纯函数，供生图协议与
// 计费逻辑共用，避免能力包反向依赖 business_domain。
func DeriveImageOperation(imageCount int) string {
	if imageCount > 0 {
		return "image_to_image"
	}
	return "text_to_image"
}
