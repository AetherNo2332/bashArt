/**
 * 管理员「站点外观 · 版本更新公告」编辑器的纯求值（无 IO、不重写后端规则）。
 *
 * 口径对齐后端 `capability/policysettings/module.go` 的 `validateAppearanceUpdates`：
 * - 上限：releases ≤ 30、每 release blocks 1–50、id ≤ 80、version ≤ 40、title ≤ 100、
 *   caption ≤ 200、text ≤ 10000、media_url ≤ 500、text+caption 总量 ≤ 200000 字节；
 * - 闭词表：type ∈ text/image/video，layout ∈ full/half（空值按 full 回落）；
 * - 类型必填：text 块须有正文且不得带媒体地址；image/video 块须有媒体地址且不得带正文；
 * - 唯一性：release/block id 全局唯一、release version 唯一；
 * - enabled 一致性：enabled=true 须至少一条 release 且 current_version 命中某条 release；
 * - 排序：releases / blocks 数组顺序即展示顺序，不另建排序号字段。
 *
 * 行键 `updates` 由 `@/capabilities/policysettings` 的 `SITE_APPEARANCE_SHAPE` 持有
 * （形状 kind 为 `updates`，结构化对象原样穿透）；本文件只做草稿投影与校验，不直连 wire。
 */

import {
  APPEARANCE_UPDATE_BLOCK_TYPES,
  APPEARANCE_UPDATE_LAYOUTS,
  isAppearanceTextBlockType,
} from './appearance-vocab'
import type { AdminRow } from './types'

/** 版本发布条数上限（对齐后端 `maxAppearanceUpdatesReleases`）。 */
export const UPDATES_MAX_RELEASES = 30
/** 每发布块数上限（对齐后端 `maxAppearanceUpdateBlocks`）。 */
export const UPDATES_MAX_BLOCKS = 50
/** id 长度上限（对齐后端 `maxAppearanceUpdateIDLength`）。 */
export const UPDATES_MAX_ID_LENGTH = 80
/** version 长度上限（对齐后端 `maxAppearanceUpdateVersionLength`）。 */
export const UPDATES_MAX_VERSION_LENGTH = 40
/** title 长度上限（对齐后端 `maxAppearanceUpdateTitleLength`）。 */
export const UPDATES_MAX_TITLE_LENGTH = 100
/** caption 长度上限（对齐后端 `maxAppearanceUpdateCaptionLength`）。 */
export const UPDATES_MAX_CAPTION_LENGTH = 200
/** 正文长度上限（对齐后端 `maxAppearanceUpdateTextLength`）。 */
export const UPDATES_MAX_TEXT_LENGTH = 10000
/** 媒体地址长度上限（对齐后端 `maxAppearanceUpdateMediaLength`）。 */
export const UPDATES_MAX_MEDIA_LENGTH = 500
/** 正文 + 说明总量字节上限（对齐后端 `maxAppearanceUpdateTotalBytes`）。 */
export const UPDATES_MAX_TOTAL_BYTES = 200_000

/** 策略行键：版本更新公告子结构（与 `SITE_APPEARANCE_SHAPE` rowKey 一致）。 */
export const UPDATES_ROW_KEY = 'updates'

/** 一条版本更新块草稿。 */
export interface AppearanceUpdateBlockDraft {
  id: string
  type: string
  text: string
  mediaUrl: string
  caption: string
  layout: string
}

/** 一个版本发布草稿。 */
export interface AppearanceUpdateReleaseDraft {
  id: string
  version: string
  title: string
  date: string
  blocks: AppearanceUpdateBlockDraft[]
}

/** 面板草稿：开关 + 当前版本 + 有序发布。 */
export interface AppearanceUpdatesDraft {
  enabled: boolean
  currentVersion: string
  releases: AppearanceUpdateReleaseDraft[]
}

/** 块字段错误码；文案由渲染层按码取 i18n。 */
export type UpdateBlockError =
  | 'invalidId'
  | 'duplicateId'
  | 'requiredText'
  | 'requiredMedia'
  | 'textWithMedia'
  | 'mediaWithText'
  | 'badType'
  | 'badLayout'
  | 'tooLongText'
  | 'tooLongCaption'
  | 'tooLongMedia'

/** 发布级错误码（不含块级）。 */
export type UpdateReleaseError =
  | 'invalidId'
  | 'duplicateId'
  | 'invalidVersion'
  | 'duplicateVersion'
  | 'tooLongTitle'
  | 'invalidDate'
  | 'emptyBlocks'
  | 'tooManyBlocks'

export interface UpdateReleaseErrors {
  release?: UpdateReleaseError
  blocks: Record<number, UpdateBlockError>
}

export interface AppearanceUpdatesErrors {
  tooManyReleases: boolean
  tooLongCurrentVersion: boolean
  enabledNoRelease: boolean
  currentVersionMismatch: boolean
  totalBytesTooLong: boolean
  releases: Record<number, UpdateReleaseErrors>
}

export interface AppearanceUpdatesEvaluation {
  errors: AppearanceUpdatesErrors
  /** 合法时携带 `updates` 子结构对象；非法为 null，坏草稿不下发。 */
  row: AdminRow | null
}

const EMPTY_ERRORS: AppearanceUpdatesErrors = {
  tooManyReleases: false,
  tooLongCurrentVersion: false,
  enabledNoRelease: false,
  currentVersionMismatch: false,
  totalBytesTooLong: false,
  releases: {},
}

/** 新建空块草稿；默认文本块。 */
export function emptyBlockDraft(): AppearanceUpdateBlockDraft {
  return { id: '', type: 'text', text: '', mediaUrl: '', caption: '', layout: '' }
}

/** 新建空发布草稿。 */
export function emptyReleaseDraft(): AppearanceUpdateReleaseDraft {
  return { id: '', version: '', title: '', date: '', blocks: [emptyBlockDraft()] }
}

/** 新建空公告草稿。 */
export function emptyUpdatesDraft(): AppearanceUpdatesDraft {
  return { enabled: false, currentVersion: '', releases: [] }
}

function utf8Bytes(text: string): number {
  if (typeof TextEncoder === 'function') return new TextEncoder().encode(text).length
  return text.length
}

function asRecord(value: unknown): Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {}
}

function asString(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

function parseBlock(value: unknown): AppearanceUpdateBlockDraft {
  const record = asRecord(value)
  return {
    id: asString(record.id),
    type: asString(record.type),
    text: asString(record.text),
    mediaUrl: asString(record.media_url),
    caption: asString(record.caption),
    layout: asString(record.layout),
  }
}

function parseRelease(value: unknown): AppearanceUpdateReleaseDraft {
  const record = asRecord(value)
  const blocks = Array.isArray(record.blocks) ? record.blocks.map(parseBlock) : []
  return {
    id: asString(record.id),
    version: asString(record.version),
    title: asString(record.title),
    date: asString(record.date),
    blocks,
  }
}

/** 读轴行 → 面板草稿；缺行 / 畸形按「关闭 + 空发布」投影，控件不出现 undefined 态。 */
export function updatesFromRow(row: AdminRow): AppearanceUpdatesDraft {
  const record = asRecord(row[UPDATES_ROW_KEY])
  const releases = Array.isArray(record.releases) ? record.releases.map(parseRelease) : []
  return {
    enabled: record.enabled === true,
    currentVersion: asString(record.current_version),
    releases,
  }
}

/** 草稿与基线的顺序敏感比较（发布 / 块都是有序的，顺序变化即改动）。 */
export function isUpdatesDirty(baseline: AppearanceUpdatesDraft, form: AppearanceUpdatesDraft): boolean {
  if (baseline.enabled !== form.enabled) return true
  if (baseline.currentVersion !== form.currentVersion) return true
  if (baseline.releases.length !== form.releases.length) return true
  return form.releases.some((release, rIndex) => {
    const base = baseline.releases[rIndex]
    if (base === undefined) return true
    if (
      base.id !== release.id ||
      base.version !== release.version ||
      base.title !== release.title ||
      base.date !== release.date
    ) {
      return true
    }
    if (base.blocks.length !== release.blocks.length) return true
    return release.blocks.some((block, bIndex) => {
      const baseBlock = base.blocks[bIndex]
      return (
        baseBlock === undefined ||
        baseBlock.id !== block.id ||
        baseBlock.type !== block.type ||
        baseBlock.text !== block.text ||
        baseBlock.mediaUrl !== block.mediaUrl ||
        baseBlock.caption !== block.caption ||
        baseBlock.layout !== block.layout
      )
    })
  })
}

const DATE_RE = /^\d{4}-\d{2}-\d{2}$/

function isValidDate(date: string): boolean {
  const trimmed = date.trim()
  if (!DATE_RE.test(trimmed)) return false
  const parsed = new Date(`${trimmed}T00:00:00Z`)
  return !Number.isNaN(parsed.getTime())
}

/** 草稿 → wire 公告对象（空串字段下行，布尔原样透传；不替用户裁剪空白）。 */
export function draftToWire(draft: AppearanceUpdatesDraft): Record<string, unknown> {
  const releases = draft.releases.map((release) => ({
    id: release.id,
    version: release.version,
    title: release.title,
    date: release.date,
    blocks: release.blocks.map((block) => ({
      id: block.id,
      type: block.type,
      text: block.text,
      media_url: block.mediaUrl,
      caption: block.caption,
      layout: block.layout,
    })),
  }))
  const wire: Record<string, unknown> = { enabled: draft.enabled, releases }
  if (draft.currentVersion.trim() !== '') wire.current_version = draft.currentVersion
  return wire
}

/** 提交前求值：条数 / 唯一性 / 闭词表 / 类型必填 / 日期 / 长度与总量按后端口径校验。 */
export function evaluateUpdates(draft: AppearanceUpdatesDraft): AppearanceUpdatesEvaluation {
  const errors: AppearanceUpdatesErrors = { ...EMPTY_ERRORS, releases: {} }
  errors.tooManyReleases = draft.releases.length > UPDATES_MAX_RELEASES
  errors.tooLongCurrentVersion = draft.currentVersion.trim().length > UPDATES_MAX_VERSION_LENGTH

  const releaseIDs = new Set<string>()
  const versions = new Set<string>()
  const blockIDs = new Set<string>()
  let totalBytes = 0
  let currentVersionFound = false

  draft.releases.forEach((release, releaseIndex) => {
    const releaseErrors: UpdateReleaseErrors = { blocks: {} }
    const releaseId = release.id.trim()
    const version = release.version.trim()

    if (releaseId === '' || releaseId.length > UPDATES_MAX_ID_LENGTH) {
      releaseErrors.release = 'invalidId'
    } else if (releaseIDs.has(releaseId)) {
      releaseErrors.release = 'duplicateId'
    } else {
      releaseIDs.add(releaseId)
    }

    if (version === '' || version.length > UPDATES_MAX_VERSION_LENGTH) {
      releaseErrors.release = releaseErrors.release ?? 'invalidVersion'
    } else if (versions.has(version)) {
      releaseErrors.release = releaseErrors.release ?? 'duplicateVersion'
    } else {
      versions.add(version)
    }
    if (version === draft.currentVersion.trim()) currentVersionFound = true

    if (release.title.trim().length > UPDATES_MAX_TITLE_LENGTH) {
      releaseErrors.release = releaseErrors.release ?? 'tooLongTitle'
    }
    if (release.date.trim() !== '' && !isValidDate(release.date)) {
      releaseErrors.release = releaseErrors.release ?? 'invalidDate'
    }
    if (release.blocks.length === 0) {
      releaseErrors.release = releaseErrors.release ?? 'emptyBlocks'
    } else if (release.blocks.length > UPDATES_MAX_BLOCKS) {
      releaseErrors.release = releaseErrors.release ?? 'tooManyBlocks'
    }

    release.blocks.forEach((block, blockIndex) => {
      const blockId = block.id.trim()
      if (blockId === '' || blockId.length > UPDATES_MAX_ID_LENGTH) {
        releaseErrors.blocks[blockIndex] = 'invalidId'
      } else if (blockIDs.has(blockId)) {
        releaseErrors.blocks[blockIndex] = 'duplicateId'
      } else {
        blockIDs.add(blockId)
      }

      const type = block.type.trim()
      const text = block.text.trim()
      const mediaUrl = block.mediaUrl.trim()
      const layout = block.layout.trim()

      if (!APPEARANCE_UPDATE_BLOCK_TYPES.includes(type as never)) {
        releaseErrors.blocks[blockIndex] = 'badType'
      } else if (isAppearanceTextBlockType(type)) {
        if (text === '') releaseErrors.blocks[blockIndex] = 'requiredText'
        else if (mediaUrl !== '') releaseErrors.blocks[blockIndex] = 'textWithMedia'
      } else {
        if (mediaUrl === '') releaseErrors.blocks[blockIndex] = 'requiredMedia'
        else if (text !== '') releaseErrors.blocks[blockIndex] = 'mediaWithText'
      }

      if (releaseErrors.blocks[blockIndex] === undefined && layout !== '' && !APPEARANCE_UPDATE_LAYOUTS.includes(layout as never)) {
        releaseErrors.blocks[blockIndex] = 'badLayout'
      }
      if (block.text.length > UPDATES_MAX_TEXT_LENGTH) {
        releaseErrors.blocks[blockIndex] = releaseErrors.blocks[blockIndex] ?? 'tooLongText'
      }
      if (block.caption.length > UPDATES_MAX_CAPTION_LENGTH) {
        releaseErrors.blocks[blockIndex] = releaseErrors.blocks[blockIndex] ?? 'tooLongCaption'
      }
      if (block.mediaUrl.length > UPDATES_MAX_MEDIA_LENGTH) {
        releaseErrors.blocks[blockIndex] = releaseErrors.blocks[blockIndex] ?? 'tooLongMedia'
      }
      totalBytes += utf8Bytes(block.text) + utf8Bytes(block.caption)
    })

    if (releaseErrors.release !== undefined || Object.keys(releaseErrors.blocks).length > 0) {
      errors.releases[releaseIndex] = releaseErrors
    }
  })

  if (draft.enabled) {
    if (draft.releases.length === 0) errors.enabledNoRelease = true
    if (draft.currentVersion.trim() === '' || !currentVersionFound) errors.currentVersionMismatch = true
  }
  if (totalBytes > UPDATES_MAX_TOTAL_BYTES) errors.totalBytesTooLong = true

  const invalid =
    errors.tooManyReleases ||
    errors.tooLongCurrentVersion ||
    errors.enabledNoRelease ||
    errors.currentVersionMismatch ||
    errors.totalBytesTooLong ||
    Object.keys(errors.releases).length > 0

  if (invalid) return { errors, row: null }
  return { errors, row: { [UPDATES_ROW_KEY]: draftToWire(draft) } }
}
