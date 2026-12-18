import type {
  AssetJobStatus,
  AssetKind,
  AssetSummary,
  EpisodeDraft,
  ShortplayDraft,
  ShortplaySettings,
} from './types'
import { ASPECT_RATIO_VALUES, MAX_SCRIPT_CHARS, MODEL_SLOT_IDS } from './types'

/** 单集字数：去掉所有空白字符后的字符数（中文按字计）。 */
export function scriptLength(text: string): number {
  return text.replace(/\s+/g, '').length
}

/** 单集剩余可写字数（不低于 0）。 */
export function scriptRemaining(text: string): number {
  return Math.max(0, MAX_SCRIPT_CHARS - scriptLength(text))
}

/** 是否超出单集字数上限。 */
export function isScriptOverLimit(text: string): boolean {
  return scriptLength(text) > MAX_SCRIPT_CHARS
}

/** 单集表单未满足的条件（机器码，文案归 messages）。 */
export type EpisodeIssue = 'scriptEmpty' | 'scriptTooLong'

export function episodeIssues(episode: EpisodeDraft): EpisodeIssue[] {
  const issues: EpisodeIssue[] = []
  if (episode.scriptText.trim() === '') issues.push('scriptEmpty')
  if (isScriptOverLimit(episode.scriptText)) issues.push('scriptTooLong')
  return issues
}

/** 新建草稿未满足的提交条件（机器码，文案归 messages）。 */
export type DraftIssue = 'nameEmpty' | 'allEpisodesEmpty' | 'episodeTooLong'

export function draftIssues(draft: ShortplayDraft): DraftIssue[] {
  const issues: DraftIssue[] = []
  if (draft.name.trim() === '') issues.push('nameEmpty')
  const hasAnyScript = draft.episodes.some((ep) => ep.scriptText.trim() !== '')
  if (!hasAnyScript) issues.push('allEpisodesEmpty')
  if (draft.episodes.some((ep) => isScriptOverLimit(ep.scriptText))) {
    issues.push('episodeTooLong')
  }
  return issues
}

/** 提交门禁：作品名非空、至少一集填入原文、无集超字数上限。 */
export function canSubmit(draft: ShortplayDraft): boolean {
  return draftIssues(draft).length === 0
}

/** 空集草稿（id 由调用方生成，model 保持纯函数）。 */
export function emptyEpisode(id: string): EpisodeDraft {
  return { id, title: '', scriptText: '' }
}

/** 初始新建草稿：默认画幅 9:16，单集空原文。 */
export function createDraft(): ShortplayDraft {
  return {
    name: '',
    aspectRatio: '9:16',
    styleId: null,
    languageId: null,
    episodes: [emptyEpisode('episode-1')],
  }
}

export function appendEpisode(draft: ShortplayDraft, episode: EpisodeDraft): ShortplayDraft {
  return { ...draft, episodes: [...draft.episodes, episode] }
}

/** 删除集；只剩一集时禁止删除（返回原草稿）。 */
export function removeEpisode(draft: ShortplayDraft, id: string): ShortplayDraft {
  if (draft.episodes.length <= 1) return draft
  return { ...draft, episodes: draft.episodes.filter((ep) => ep.id !== id) }
}

export function patchEpisode(
  draft: ShortplayDraft,
  id: string,
  patch: Partial<Pick<EpisodeDraft, 'title' | 'scriptText'>>,
): ShortplayDraft {
  return {
    ...draft,
    episodes: draft.episodes.map((ep) => (ep.id === id ? { ...ep, ...patch } : ep)),
  }
}

export function setDraftName(draft: ShortplayDraft, name: string): ShortplayDraft {
  return { ...draft, name }
}

export function selectAspect(draft: ShortplayDraft, ratio: ShortplayDraft['aspectRatio']): ShortplayDraft {
  return { ...draft, aspectRatio: ratio }
}

export function selectStyle(draft: ShortplayDraft, styleId: string | null): ShortplayDraft {
  return { ...draft, styleId }
}

export function selectLanguage(draft: ShortplayDraft, languageId: string | null): ShortplayDraft {
  return { ...draft, languageId }
}

/** 画幅值是否在五档之内（目录归一校验）。 */
export function isAspectRatio(value: string): value is ShortplayDraft['aspectRatio'] {
  return (ASPECT_RATIO_VALUES as readonly string[]).includes(value)
}

/** 默认设置：画幅 9:16，7 个空模型槽。 */
export function defaultSettings(): ShortplaySettings {
  return {
    aspectRatio: '9:16',
    styleId: null,
    languageId: null,
    referenceSchemeId: null,
    modelSlots: MODEL_SLOT_IDS.map((slotId) => ({
      slotId,
      modelId: null,
      modelLabel: null,
    })),
  }
}

/** 设置归一：补齐 7 槽；未提供的槽位回退默认空槽。 */
export function normalizeSettings(raw: Partial<ShortplaySettings>): ShortplaySettings {
  const base = defaultSettings()
  const slots = base.modelSlots.map((slot) => {
    const found = raw.modelSlots?.find((s) => s.slotId === slot.slotId)
    return found ?? slot
  })
  return { ...base, ...raw, modelSlots: slots }
}

/** 两个设置是否一致（用于 dirty 判定；槽位按 slotId / modelId / modelLabel 比较）。 */
export function settingsEqual(a: ShortplaySettings, b: ShortplaySettings): boolean {
  if (
    a.aspectRatio !== b.aspectRatio ||
    a.styleId !== b.styleId ||
    a.languageId !== b.languageId ||
    a.referenceSchemeId !== b.referenceSchemeId
  ) {
    return false
  }
  if (a.modelSlots.length !== b.modelSlots.length) return false
  return a.modelSlots.every((slot, index) => {
    const other = b.modelSlots[index]
    return (
      other !== undefined &&
      slot.slotId === other.slotId &&
      slot.modelId === other.modelId &&
      slot.modelLabel === other.modelLabel
    )
  })
}

/** 资产分组顺序：角色 / 道具 / 场景。 */
export const ASSET_KIND_ORDER: readonly AssetKind[] = ['character', 'prop', 'scene']

/** 按分组归并资产（保持组内顺序）。 */
export function groupAssets(assets: readonly AssetSummary[]): Record<AssetKind, AssetSummary[]> {
  const groups: Record<AssetKind, AssetSummary[]> = { character: [], prop: [], scene: [] }
  for (const asset of assets) groups[asset.kind].push(asset)
  return groups
}

/** 状态 → 展示色调（与 Tag tone 对齐；neutral 走 default）。 */
export type AssetTone = 'default' | 'success' | 'warning' | 'danger' | 'info'

export function jobStatusTone(status: AssetJobStatus): AssetTone {
  switch (status) {
    case 'queued':
      return 'info'
    case 'running':
      return 'warning'
    case 'succeeded':
      return 'success'
    case 'cancelled':
      return 'default'
    case 'failed':
      return 'danger'
  }
}

