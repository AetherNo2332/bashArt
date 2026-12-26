/**
 * 技能指令预算的纯投影：供 Agent 弹窗与后台默认技能策划共同使用。
 *
 * 字符数按运行时 JS 字符串长度口径（UTF-16 code units）统计；token 估算沿用
 * skills 能力包的字节口径（UTF-8 字节数 / 4，向上取整），仅作界面提示，
 * 不是计费 token，也不替代运行期按 16,000 字符上限的最终裁剪。
 */

/** Mirror of the Agent runtime's default formatted-skills prompt limit. */
export const SKILL_PROMPT_CHAR_LIMIT = 16_000

export interface SkillPromptBudgetInput {
  id: string
  name?: string
  version?: string
  instructions?: string
  /** Server-provided token estimate; used when present so UI matches the catalog. */
  estimatedTokens?: number
}

export interface SkillPromptBudgetEntry {
  id: string
  name: string
  version?: string
  instructions: string
  chars: number
  tokens: number
  missingInstructions: boolean
}

export interface SkillPromptBudget {
  entries: SkillPromptBudgetEntry[]
  totalChars: number
  totalTokens: number
  limitChars: number
  exceeded: boolean
  overBy: number
  missingInstructions: number
  preview: string
  previewTruncated: boolean
}

/** UTF-8 byte length without relying on a browser/Node-only text encoder. */
export function utf8ByteLength(value: string): number {
  let bytes = 0
  for (let index = 0; index < value.length; index++) {
    const code = value.charCodeAt(index)
    if (code <= 0x7f) {
      bytes += 1
    } else if (code <= 0x7ff) {
      bytes += 2
    } else if (code >= 0xd800 && code <= 0xdbff && index + 1 < value.length) {
      const low = value.charCodeAt(index + 1)
      if (low >= 0xdc00 && low <= 0xdfff) {
        bytes += 4
        index += 1
      } else {
        bytes += 3
      }
    } else {
      bytes += 3
    }
  }
  return bytes
}

/** Match the skills capability's deterministic byte-based token approximation. */
export function estimateSkillTokens(instructions: string): number {
  const bytes = utf8ByteLength(instructions)
  return bytes <= 0 ? 0 : Math.ceil(bytes / 4)
}

function nonNegativeInteger(value: unknown): number | null {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? value : null
}

function previewBlock(entry: SkillPromptBudgetEntry): string {
  const version = entry.version ? ` (v${entry.version.replace(/^v/i, '')})` : ''
  return `## ${entry.name}${version} [${entry.id}]\n${entry.instructions.trim()}`
}

/**
 * Build the per-skill and combined estimate for an already resolved effective
 * skill list (callers pass the deduplicated `defaults ∪ selected` set).
 */
export function buildSkillPromptBudget(
  inputs: readonly SkillPromptBudgetInput[],
  limitChars: number = SKILL_PROMPT_CHAR_LIMIT,
): SkillPromptBudget {
  const limit = Number.isSafeInteger(limitChars) && limitChars >= 0 ? limitChars : SKILL_PROMPT_CHAR_LIMIT
  const seen = new Set<string>()
  const entries: SkillPromptBudgetEntry[] = []

  for (const input of inputs) {
    const id = typeof input.id === 'string' ? input.id.trim() : ''
    if (!id || seen.has(id)) continue
    seen.add(id)
    const name = typeof input.name === 'string' && input.name.trim() !== '' ? input.name.trim() : id
    const known = typeof input.instructions === 'string'
    const instructions = known ? input.instructions! : ''
    const providedTokens = nonNegativeInteger(input.estimatedTokens)
    entries.push({
      id,
      name,
      ...(input.version ? { version: input.version } : {}),
      instructions,
      chars: instructions.length,
      tokens: providedTokens ?? estimateSkillTokens(instructions),
      missingInstructions: !known,
    })
  }

  const totalChars = entries.reduce((sum, entry) => sum + entry.chars, 0)
  const totalTokens = entries.reduce((sum, entry) => sum + entry.tokens, 0)
  const composed = entries
    .filter((entry) => !entry.missingInstructions && entry.instructions.trim() !== '')
    .map(previewBlock)
    .join('\n\n')
  const previewTruncated = composed.length > limit
  const preview = previewTruncated ? composed.slice(0, limit) : composed

  return {
    entries,
    totalChars,
    totalTokens,
    limitChars: limit,
    exceeded: totalChars > limit,
    overBy: Math.max(0, totalChars - limit),
    missingInstructions: entries.filter((entry) => entry.missingInstructions).length,
    preview,
    previewTruncated,
  }
}

/** Effective `defaults ∪ selected` ids in defaults-first order, deduplicated. */
export function effectiveSkillIds(
  defaults: readonly { id: string }[],
  selected: readonly string[],
): string[] {
  const out: string[] = []
  const seen = new Set<string>()
  for (const raw of [...defaults.map((item) => item.id), ...selected]) {
    const id = typeof raw === 'string' ? raw.trim() : ''
    if (!id || seen.has(id)) continue
    seen.add(id)
    out.push(id)
  }
  return out
}
