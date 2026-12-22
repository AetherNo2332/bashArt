import { DRAMA_LIMITS as limits } from '@/contracts/drama-limits'
import type { DramaDraft, DramaQuote } from './types'

/**
 * 草稿不变量：新建项目表单草稿的可提交性。
 *
 * 拥有的不变量：一份草稿能不能提交——原文分集口径 + 表单校验 + 初始值 + 报价不可用占位。
 * 计价能力未接入前只留 `known=false` 占位，金额口径不归本模块。
 */

/** 原文按 `---` 分隔符切分（原文 → 章节候选，分集口径）。 */
export function splitSource(text: string) {
  return text.split(/^---[ \t]*\r?$/m).map((part) => part.trim())
}

/** 表单草稿未满足的提交条件（机器码，文案归 messages）。 */
export type DraftIssue = 'invalidSplit' | 'invalidTitle' | 'titleEmpty' | 'sourceEmpty'

export function draftIssues(draft: DramaDraft): DraftIssue[] {
  const issues: DraftIssue[] = []
  if (draft.title.trim() === '') issues.push('titleEmpty')
  if (draft.sourceText.trim() === '') issues.push('sourceEmpty')
  if ([...draft.title.trim()].length > limits.maxNameChars) issues.push('invalidTitle')
  const parts = splitSource(draft.sourceText)
  if (
    !Number.isInteger(draft.chaptersPerEpisode) ||
    draft.chaptersPerEpisode < limits.minChapters ||
    draft.chaptersPerEpisode > limits.maxEpisodeChapters ||
    parts.length > limits.maxChapters ||
    parts.some((part) => !part || [...part].length > limits.maxEpisodeChars) ||
    [...draft.sourceText].length > limits.maxBookChars
  )
    issues.push('invalidSplit')
  return issues
}

/** 可创建：按表单约束校验。报价由独立能力提供。 */
export function canCreate(draft: DramaDraft, quote: DramaQuote): boolean {
  void quote
  return draftIssues(draft).length === 0
}

/** 初始草稿：默认按章分集、9:16、样片审阅；模型 / 预算留空待目录接入。 */
export function initialDraft(): DramaDraft {
  return {
    title: '',
    sourceFormat: 'novel',
    sourceText: '',
    splitMode: 'byChapter',
    chaptersPerEpisode: 1,
    selectedChapterIds: [],
    ratio: '9:16',
    episodeDuration: 60,
    dialogueLanguage: 'zh-CN',
    rhythm: 'sequential',
    continuity: 'lastFrame',
    modelId: null,
    budgetCap: null,
    reviewMode: 'sample',
  }
}

/** 报价暂不可用占位（B-03）。 */
export function unavailableQuote(): DramaQuote {
  return { known: false, episodeCount: null, creditsMin: null, creditsMax: null }
}
