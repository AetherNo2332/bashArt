/**
 * 公告 / 横幅编辑面的纯校验与白名单（N2 / N4）。
 *
 * 词表与长度上限是后端 `capability/announcements/api/contract.go` 的前端镜像；
 * 后端是唯一真源，本文件只做提交前本地预检与失败分类，不重写后端规则，
 * 不拼译文（错误码交渲染层取 i18n）。
 */

// ---------------------------------------------------------------------------
// 词表与上限（镜像后端 api 常量；跨端三件套真源见 declaration-ledger.md）
// ---------------------------------------------------------------------------

/** 公告分级词表（后端 `LevelInfo/Success/Warning/Critical`）。 */
export const ANNOUNCEMENT_LEVELS = ['info', 'success', 'warning', 'critical'] as const

/** 公告生命周期词表（后端 `StatusActive/Closed`）。 */
export const ANNOUNCEMENT_STATUSES = ['active', 'closed'] as const

/** 横幅通知类型词表（后端 `NoticeNotice/Activity/Update/Warning`）。 */
export const BANNER_NOTICE_TYPES = ['notice', 'activity', 'update', 'warning'] as const

/** 横幅生命周期词表（后端 `BannerActive/Inactive`）。 */
export const BANNER_STATUSES = ['active', 'inactive'] as const

/** 公告标题上限（runes，后端 `MaxTitleRunes`）。 */
export const ANNOUNCEMENT_TITLE_MAX_RUNES = 120
/** 公告正文上限（runes，后端 `MaxContentRunes`）。 */
export const ANNOUNCEMENT_CONTENT_MAX_RUNES = 4000
/** 配图资源标识上限（runes，后端 `MaxImageIDRunes`）。 */
export const ANNOUNCEMENT_IMAGE_ID_MAX_RUNES = 64

/** 横幅单条标题分段字号下限（后端 `BannerFontSizeMin`）。 */
export const BANNER_FONT_SIZE_MIN = 10
/** 横幅单条标题分段字号上限（后端 `BannerFontSizeMax`）。 */
export const BANNER_FONT_SIZE_MAX = 20
/** 横幅标题分段条数上限（后端 `MaxBannerTitleRuns`）。 */
export const BANNER_TITLE_RUNES_MAX = 60
/** 横幅链接上限（runes，后端 `MaxBannerLinkRunes`）。 */
export const BANNER_LINK_MAX_RUNES = 500

/** 横幅字重词表（后端 `BannerWeight*`）。 */
export const BANNER_WEIGHTS = ['400', '500', '600', '700'] as const
/** 横幅字体词表（后端 `BannerFamily*`）。 */
export const BANNER_FAMILIES = ['sans', 'serif', 'mono'] as const

/** 按 Unicode 码点计 rune 数（对齐 Go `utf8.RuneCountInString`；代理对按一个码点计）。 */
export function runeCount(text: string): number {
  return [...text].length
}

/** 公告草稿字段错误码。 */
export type AnnouncementFieldError = 'empty' | 'too_long' | 'invalid_level'

/** 横幅标题分段错误码。 */
export type BannerRunError =
  | 'too_many_runs'
  | 'invalid_weight'
  | 'invalid_family'
  | 'invalid_color'
  | 'invalid_font_size'
  | 'title_too_long'

/** 横幅链接错误码。 */
export type BannerLinkError = 'too_long' | 'invalid_scheme'

/** 一条待校验的横幅标题分段（与前端草稿同形；样式字段空串表示未设置）。 */
export interface BannerRunDraft {
  text: string
  font_size?: number
  font_weight?: string
  font_family?: string
  color?: string
}

// ---------------------------------------------------------------------------
// 公告草稿校验
// ---------------------------------------------------------------------------

/** 公告编辑草稿。 */
export interface AnnouncementDraft {
  title: string
  content: string
  imageResourceId: string
  level: string
}

/** 公告草稿校验结果：字段 key → 错误码；空对象表示通过。 */
export type AnnouncementDraftErrors = Partial<
  Record<'title' | 'content' | 'imageResourceId' | 'level', AnnouncementFieldError>
>

/**
 * 校验公告草稿：标题 / 正文 / 配图 ID 长度上限，分级词表 fail-closed。
 * 正文允许为空（后端空正文不拒绝）；标题必填。
 */
export function validateAnnouncementDraft(draft: AnnouncementDraft): AnnouncementDraftErrors {
  const errors: AnnouncementDraftErrors = {}

  if (draft.title.trim() === '') {
    errors.title = 'empty'
  } else if (runeCount(draft.title) > ANNOUNCEMENT_TITLE_MAX_RUNES) {
    errors.title = 'too_long'
  }

  if (runeCount(draft.content) > ANNOUNCEMENT_CONTENT_MAX_RUNES) {
    errors.content = 'too_long'
  }

  if (runeCount(draft.imageResourceId) > ANNOUNCEMENT_IMAGE_ID_MAX_RUNES) {
    errors.imageResourceId = 'too_long'
  }

  if (!(ANNOUNCEMENT_LEVELS as readonly string[]).includes(draft.level)) {
    errors.level = 'invalid_level'
  }

  return errors
}

// ---------------------------------------------------------------------------
// 横幅链接校验
// ---------------------------------------------------------------------------

/**
 * 校验横幅链接：允许空串、站内绝对路径 `/...`、http(s) URL；其余 scheme 拒绝。
 * 形状校验不拨号；私有 / 凭证形态与后端 `outbound.CheckURL` 口径一致由后端兜底。
 */
export function validateBannerLink(link: string): BannerLinkError | null {
  const trimmed = link.trim()
  if (trimmed === '') return null

  if (runeCount(trimmed) > BANNER_LINK_MAX_RUNES) return 'too_long'

  if (trimmed.startsWith('/')) {
    // 站内路径：拒绝协议冒号形态（如 `/\evil.com`），保留普通绝对路径。
    if (/^\/[\/\\]/.test(trimmed)) return 'invalid_scheme'
    return null
  }

  let parsed: URL
  try {
    parsed = new URL(trimmed)
  } catch {
    return 'invalid_scheme'
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return 'invalid_scheme'
  return null
}

// ---------------------------------------------------------------------------
// 横幅标题分段校验
// ---------------------------------------------------------------------------

const HEX_COLOR = /^#[0-9a-fA-F]{3}([0-9a-fA-F]{3})?$/

/** 颜色是否落在 `#RGB` / `#RRGGBB` 白名单内。 */
export function isValidBannerColor(color: string): boolean {
  return HEX_COLOR.test(color)
}

/** 字重是否落在白名单内。 */
export function isValidBannerWeight(weight: string): boolean {
  return (BANNER_WEIGHTS as readonly string[]).includes(weight)
}

/** 字体是否落在白名单内。 */
export function isValidBannerFamily(family: string): boolean {
  return (BANNER_FAMILIES as readonly string[]).includes(family)
}

/**
 * 校验横幅标题分段：条数、单条字号 / 字重 / 字体 / 颜色白名单，以及分段合计标题长度。
 * 返回首条命中的错误码；全部通过返回 null。
 */
export function validateBannerRuns(runs: readonly BannerRunDraft[]): BannerRunError | null {
  if (runs.length > BANNER_TITLE_RUNES_MAX) return 'too_many_runs'

  let total = 0
  for (const run of runs) {
    if (run.font_weight && !isValidBannerWeight(run.font_weight)) return 'invalid_weight'
    if (run.font_family && !isValidBannerFamily(run.font_family)) return 'invalid_family'
    if (run.color && !isValidBannerColor(run.color)) return 'invalid_color'
    const size = run.font_size ?? 0
    if (size !== 0 && (size < BANNER_FONT_SIZE_MIN || size > BANNER_FONT_SIZE_MAX)) {
      return 'invalid_font_size'
    }
    total += runeCount(run.text)
  }

  if (total > ANNOUNCEMENT_TITLE_MAX_RUNES) return 'title_too_long'
  return null
}
