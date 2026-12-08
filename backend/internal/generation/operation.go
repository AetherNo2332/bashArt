package generation

import "yingce/backend/internal/generation/imageop"

// DeriveImageOperation 按图片参考数量推导生图操作名；实现位于无依赖的
// imageop 子包，能力包通过本入口复用。
func DeriveImageOperation(imageCount int) string {
	return imageop.DeriveImageOperation(imageCount)
}
