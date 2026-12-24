/**
 * 横幅标题分段编辑器的纯视图辅助（N4）。
 *
 * 结构化 `title_runs` 为空时，标题回落纯文本 `title`；读损坏 JSON 降级由适配器处理，
 * 本模块只提供草稿默认值、分段文本汇总与空态判定，不做白名单校验（见 announcement-validation）。
 */

import type { BannerRunDraft } from './announcement-validation'

/** 一条新分段的草稿默认值（样式空串 = 未设置，由后端白名单兜底）。 */
export function emptyBannerRun(): BannerRunDraft {
  return { text: '', font_size: 0, font_weight: '', font_family: '', color: '' }
}

/** 分段集合是否为空（无分段或全部文本为空）。 */
export function isBannerRunsEmpty(runs: readonly BannerRunDraft[]): boolean {
  return runs.every((run) => run.text.trim() === '')
}

/** 分段文本汇总：作为纯文本标题回落与字数统计来源。 */
export function bannerRunsText(runs: readonly BannerRunDraft[]): string {
  return runs.map((run) => run.text).join('')
}
