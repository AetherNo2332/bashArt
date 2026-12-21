/**
 * 比例图标（老 `image-size-ratio-icon`）的纯尺寸换算：把声明里的 `a:b` 枚举值
 * 画成等比矩形——最长边钉在 `max`，短边按比例缩放（对齐老 ImageSizePicker 的 24px 图标盒）。
 *
 * 不读任何预置像素表：像素尺寸归模型能力目录，当前声明只有比例串，这里只做比例本身的几何换算。
 */

/** 比例图标最长边（px）。 */
const RATIO_ICON_MAX = 24

export interface RatioIconBox {
  width: number
  height: number
}

/**
 * `a:b` 或 `宽x高` → 图标宽高（protocol capabilities 的比例取值两种形状都有，如
 * `16:9` 与 Sora 的 `1280x720`）；非法 / 非正比例返回 null（调用方只画文案，不编造图标）。
 */
export function ratioIconBox(ratio: string, max: number = RATIO_ICON_MAX): RatioIconBox | null {
  const match =
    /^\s*(\d+(?:\.\d+)?)\s*:\s*(\d+(?:\.\d+)?)\s*$/.exec(ratio) ??
    /^\s*(\d+(?:\.\d+)?)\s*[xX×]\s*(\d+(?:\.\d+)?)\s*$/.exec(ratio)
  if (!match) return null
  const width = Number(match[1])
  const height = Number(match[2])
  if (!(width > 0) || !(height > 0)) return null
  const scale = (value: number) => Math.round(max * value * 100) / 100
  return {
    width: scale(Math.min(1, width / height)),
    height: scale(Math.min(1, height / width)),
  }
}