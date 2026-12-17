/**
 * 输入器候选 token 纯解析：光标前 `/`（顿号 `、` 等价）触发技能候选，`@` 触发引用候选。
 * 只做文本解析与过滤，不碰 React / DOM；插入区间由调用方结合 textarea 选区使用。
 */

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
