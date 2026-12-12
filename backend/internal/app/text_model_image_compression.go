// 发给文本模型的图片：按渠道模型声明的单张图片上限决定要不要压缩。
//
// Agent 看图把画布素材读成内联 data URL 交给文本模型时，原样转发就等于把画布成品
// 的字节尺寸（模型配置里常见 30 MB）当成发送预算：base64 再膨胀约三分之一，
// 请求体可达四十多 MB，上游常见反应是 413、超时，或者干脆把上下文挤爆。
// 解码、缩放和编码的规则本体在 internal/provider/text；这里保留 app 侧兼容名，
// 以及与创建接口 data URL 工具函数的组合。

package app

import (
	"encoding/base64"

	"yingce/backend/internal/provider/text"
)

const (
	// textModelImageCompressionMaxInput 是压缩时允许读进内存的原图硬顶。
	textModelImageCompressionMaxInput = text.ImageCompressionMaxInput
	// textModelImageMaxEdge 是发送前的最长边上限，测试用它断言压缩尺寸。
	textModelImageMaxEdge = text.ImageMaxEdge
)

// errTextModelImageLimitNeedsPixels 拦住"看图 + 对象存储 URL 交付"的组合策略：
// 签名 URL 会让上游自己取回原始字节，压缩随之失效，模型声明的单图上限也就失去了意义。
var errTextModelImageLimitNeedsPixels = text.ErrImageLimitNeedsPixels

// ErrTextModelImageOversized 是"连压缩都做不了"时的领域错误。
var ErrTextModelImageOversized = text.ErrImageOversized

// textModelImageOversizedMessage 是"连压缩都做不了"时的拒绝文案。
func textModelImageOversizedMessage() string {
	return text.ImageOversizedMessage()
}

// textModelImageRejectable 判断超出可读入内存上限的图片能否直接拒绝。
func textModelImageRejectable(limit int64) bool {
	return text.ImageRejectable(limit)
}

// textModelImage 是一张准备发给文本模型的图片（可能是压缩后的副本）。
type textModelImage = text.CompressedImage

// compressTextModelImageDataURL 按模型上限处理一份内联图片：没超过原样返回，超过才压缩。
// 非 image/ 或非 base64 的内联数据原样返回，交给调用方原有的校验。
func compressTextModelImageDataURL(value string, limit int64) string {
	if limit <= 0 {
		return value
	}
	mime, payload, ok := splitCreationDataURL(value)
	if !ok {
		return value
	}
	// base64 长度是字节数的 4/3，先按长度排除明显没超限的图，省掉一次解码。
	if int64(len(payload)/4*3) <= limit {
		return value
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || int64(len(data)) <= limit {
		return value
	}
	compressed := compressImageForTextModel(data, mime, limit)
	if !compressed.Compressed {
		return value
	}
	return dataURL(compressed.MIME, compressed.Data)
}

// compressImageForTextModel 返回可发给文本模型的图片副本。
// limit 是渠道模型声明的单张图片上限（字节）；0 或负数表示未声明上限，原样返回。
func compressImageForTextModel(data []byte, mimeType string, limit int64) textModelImage {
	return text.CompressImage(data, mimeType, limit)
}
