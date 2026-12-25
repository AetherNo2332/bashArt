import {
  AudioLines,
  Bot,
  Image as ImageIcon,
  MessageSquare,
  Sparkles,
  Video,
  type LucideIcon,
} from 'lucide-react'

/**
 * 模型图标 token 受限注册表（admin 域唯一一份策略表）。
 *
 * 后端 `icon` 列仍是字符串 token；前端只在这份白名单内解析成 lucide 图标，
 * 不做动态名查找、不引入第三方品牌图标库。白名单外的 token 在展示侧回退首字母。
 */
export const MODEL_ICON_TOKENS = [
  'sparkles',
  'image',
  'video',
  'audio-lines',
  'message-square',
  'bot',
] as const

export type ModelIconToken = (typeof MODEL_ICON_TOKENS)[number]

const ICONS: Record<ModelIconToken, LucideIcon> = {
  sparkles: Sparkles,
  image: ImageIcon,
  video: Video,
  'audio-lines': AudioLines,
  'message-square': MessageSquare,
  bot: Bot,
}

/** 校验 token 是否在白名单内；空串视为未设置（可选字段）。 */
export function isModelIconToken(token: string | undefined | null): token is ModelIconToken {
  return token !== '' && Object.prototype.hasOwnProperty.call(ICONS, token ?? '')
}

/** 解析白名单内 token 对应的 lucide 组件；白名单外 / 空值返回 null。 */
export function modelIconComponent(token: string | undefined | null): LucideIcon | null {
  if (!token) return null
  return isModelIconToken(token) ? ICONS[token] : null
}

/** 受限下拉选项（label 即 token 本身，不做猜测译名）。 */
export function modelIconOptions(): { value: string; label: string }[] {
  return MODEL_ICON_TOKENS.map((value) => ({ value, label: value }))
}
