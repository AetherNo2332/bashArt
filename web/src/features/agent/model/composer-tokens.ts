/**
 * 输入器候选 token 纯解析：光标前 `/`（顿号 `、` 等价）触发技能候选，`@` 触发引用候选。
 * 只做文本解析、过滤与技能集合投影，不碰 React / DOM；插入区间由调用方结合 textarea 选区使用。
 */

import { effectiveSkillIds } from '@/lib/skill-prompt-budget'
import type { SkillSummary } from './types'

export type ComposerTokenKind = 'skill' | 'mention'

export interface ComposerToken {
  kind: ComposerTokenKind
  /** 触发词后的查询片段。 */
  query: string
  /** 触发前缀（`/` / `@`）在草稿中的下标，替换时从这里开始。 */
  rangeStart: number
  rangeEnd: number
}

const SKILL_TOKEN_RE = /(^|\s)[/、]([^\s/、]*)$/
const MENTION_TOKEN_RE = /(^|\s)@([^\s@]*)$/

export function parseComposerToken(draft: string): ComposerToken | null {
  const skill = SKILL_TOKEN_RE.exec(draft)
  if (skill) {
    return {
      kind: 'skill',
      query: skill[2] ?? '',
      rangeStart: (skill.index ?? 0) + (skill[1] ?? '').length,
      rangeEnd: draft.length,
    }
  }
  const mention = MENTION_TOKEN_RE.exec(draft)
  if (mention) {
    return {
      kind: 'mention',
      query: mention[2] ?? '',
      rangeStart: (mention.index ?? 0) + (mention[1] ?? '').length,
      rangeEnd: draft.length,
    }
  }
  return null
}

export interface ComposerTokenCandidate {
  id: string
  label: string
  kind: ComposerTokenKind
  description?: string
}

interface CandidateSourceItem {
  id: string
  label: string
  description?: string
}

/** 按名称 / 描述大小写不透明包含过滤；查询为空时原样返回。 */
export function filterComposerCandidates<T extends CandidateSourceItem>(
  query: string,
  items: readonly T[],
): T[] {
  const q = query.trim().toLowerCase()
  if (!q) return [...items]
  return items.filter(
    (item) =>
      item.label.toLowerCase().includes(q) ||
      (item.description ?? '').toLowerCase().includes(q),
  )
}

/** 用选定项替换 token 区间，并在尾部补一个空格。 */
export function insertToken(draft: string, token: ComposerToken, replacement: string): string {
  return `${draft.slice(0, token.rangeStart)}${replacement} `
}

/**
 * 仅移除 token 区间（不补空格、不改其余文本），用于 `/` 选中技能后清除触发词；
 * `rangeStart` / `rangeEnd` 之外的内容（前导空格、行中前后文）原样保留。
 */
export function removeComposerToken(draft: string, token: ComposerToken): string {
  const start = Math.min(Math.max(token.rangeStart, 0), draft.length)
  const end = Math.min(Math.max(token.rangeEnd, start), draft.length)
  return `${draft.slice(0, start)}${draft.slice(end)}`
}

export interface ComposerSkillChip {
  id: string
  label: string
  /** 默认 / 锁定技能：自动生效、不可移除，也不进入 `/` 候选。 */
  locked: boolean
}

/** 默认 / 锁定技能：服务端标 `default` 或 `locked`。 */
export function isLockedSkill(skill: Pick<SkillSummary, 'locked' | 'source'>): boolean {
  return skill.locked || skill.source === 'default'
}

/** `/` 技能候选来源：排除默认 / 锁定技能与已选中的用户技能，避免重复选中。 */
export function selectableSkillCandidates(
  skills: readonly SkillSummary[],
  selectedSkillIds: readonly string[] = [],
): SkillSummary[] {
  const selected = new Set(selectedSkillIds.map((id) => id.trim()).filter((id) => id !== ''))
  return skills.filter((skill) => {
    const id = skill.id.trim()
    return id !== '' && !selected.has(id) && !isLockedSkill(skill)
  })
}

/**
 * 输入器 chip 的有效技能集合：默认锁定技能在前 + 用户已选技能，按 id 去重。
 * 已选但目录里暂未加载到的 id 仍保留并在 chip 中以 id 兜底展示（可移除）。
 */
export function effectiveSkillChips(
  skills: readonly SkillSummary[],
  selectedSkillIds: readonly string[] = [],
): ComposerSkillChip[] {
  const byId = new Map<string, SkillSummary>()
  for (const skill of skills) {
    const id = skill.id.trim()
    if (id === '' || byId.has(id)) continue
    byId.set(id, skill)
  }
  const defaults: SkillSummary[] = []
  for (const skill of byId.values()) {
    if (isLockedSkill(skill)) defaults.push(skill)
  }
  const selected = selectedSkillIds.map((id) => id.trim()).filter((id) => id !== '')
  const ids = effectiveSkillIds(
    defaults.map((skill) => ({ id: skill.id.trim() })),
    selected,
  )
  return ids.map((id) => {
    const skill = byId.get(id)
    return {
      id,
      label: (skill?.label ?? '').trim() || id,
      locked: skill !== undefined && isLockedSkill(skill),
    }
  })
}
