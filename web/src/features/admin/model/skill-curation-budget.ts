import {
  buildSkillPromptBudget,
  type SkillPromptBudget,
  type SkillPromptBudgetInput,
} from '@/lib/skill-prompt-budget'
import type { AdminAgentSkillDefaultItem, AdminSkillDetail, AdminSkillFile } from './types'

/**
 * Pure projection from default-skill drafts + loaded detail snapshots to the
 * shared prompt budget. Char counts only use the real entry-file body; token
 * estimates stay the shared helper's approximation (server estimate preferred).
 * A body is usable only when the draft pins the current version (or no version)
 * and the detail exposes a current version; historical or missing details never
 * reuse the current-version body.
 */

export type SkillDetailPhase = 'loading' | 'ready' | 'missing'

export interface SkillDetailSnapshot {
  status: SkillDetailPhase
  detail: AdminSkillDetail | null
}

export type SkillDetailMap = Record<string, SkillDetailSnapshot | undefined>

export type DefaultsBodyReason =
  | 'ready'
  | 'loading'
  | 'missing-detail'
  | 'historical-version'
  | 'no-version-info'
  | 'no-entry-file'
  | 'dangling'

export interface DefaultsItemBudgetView {
  skillId: string
  name: string
  enabled: boolean
  /** UTF-16 length of the entry-file body; null when the body is unknown. */
  chars: number | null
  tokens: number
  serverTokens: number
  reason: DefaultsBodyReason
  entryPath: string
  versionLabel: string
}

export interface DefaultsBudgetView {
  enabled: SkillPromptBudget
  items: Record<string, DefaultsItemBudgetView>
  enabledCount: number
}

interface ResolvedItemBody {
  name: string
  versionLabel: string
  reason: DefaultsBodyReason
  body?: string
  entryPath?: string
}

function text(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

function toInteger(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) && value > 0 ? Math.floor(value) : 0
}

/**
 * Mirror backend `PickEntryFile`: case-insensitive SKILL.md, else the first
 * Markdown file (.md / .markdown), else the first file.
 */
export function pickSkillEntryFile(files: readonly AdminSkillFile[] | undefined): AdminSkillFile | null {
  if (!Array.isArray(files) || files.length === 0) return null
  let firstMarkdown: AdminSkillFile | null = null
  for (const file of files) {
    const path = text(file.path)
    const base = path.replace(/\\/g, '/').split('/').pop()?.toLowerCase() ?? ''
    if (base === 'skill.md') return file
    if (firstMarkdown === null) {
      const lower = path.toLowerCase()
      if (lower.endsWith('.md') || lower.endsWith('.markdown')) firstMarkdown = file
    }
  }
  return firstMarkdown ?? files[0] ?? null
}

function versionLabelFor(item: AdminAgentSkillDefaultItem, detail: AdminSkillDetail | null): string {
  const pinned = text(item.versionId).trim()
  const currentId = detail ? text(detail.currentVersionId).trim() : ''
  const targetId = pinned || currentId
  if (detail && targetId) {
    const versions = Array.isArray(detail.versions) ? detail.versions : []
    const match = versions.find((version) => text(version.id).trim() === targetId)
    const matchLabel = match ? text(match.versionLabel).trim() : ''
    if (matchLabel) return matchLabel
    if (!pinned || pinned === currentId) {
      const summaryLabel = text(detail.versionLabel).trim()
      if (summaryLabel) return summaryLabel
    }
    return pinned
  }
  return pinned
}

function resolveItemBody(
  item: AdminAgentSkillDefaultItem,
  snapshot: SkillDetailSnapshot | undefined,
): ResolvedItemBody {
  const detail = snapshot && snapshot.status === 'ready' ? snapshot.detail : null
  const name =
    text(item.skillName).trim() || (detail ? text(detail.name).trim() : '') || text(item.skillId).trim()
  const versionLabel = versionLabelFor(item, detail)

  if (item.dangling === true) return { name, versionLabel, reason: 'dangling' }
  if (!snapshot || snapshot.status === 'loading') return { name, versionLabel, reason: 'loading' }
  if (snapshot.status !== 'ready' || detail === null) {
    return { name, versionLabel, reason: 'missing-detail' }
  }
  const currentId = text(detail.currentVersionId).trim()
  if (!currentId) return { name, versionLabel, reason: 'no-version-info' }
  const pinned = text(item.versionId).trim()
  if (pinned && pinned !== currentId) {
    return { name, versionLabel, reason: 'historical-version' }
  }
  const entry = pickSkillEntryFile(detail.files)
  if (!entry || typeof entry.content !== 'string') {
    return { name, versionLabel, reason: 'no-entry-file' }
  }
  return {
    name,
    versionLabel,
    reason: 'ready',
    body: entry.content,
    entryPath: text(entry.path),
  }
}

/**
 * Build both the enabled-only budget (warning + preview) and per-item views
 * (chars/tokens/reason for the draft table). Every arithmetic/limit/preview
 * rule comes from the shared `buildSkillPromptBudget`.
 */
export function buildDefaultsBudget(
  items: readonly AdminAgentSkillDefaultItem[],
  details: SkillDetailMap,
): DefaultsBudgetView {
  const resolvedById = new Map<string, { item: AdminAgentSkillDefaultItem; resolved: ResolvedItemBody }>()
  const allInputs: SkillPromptBudgetInput[] = []
  const enabledInputs: SkillPromptBudgetInput[] = []

  for (const item of items) {
    const id = text(item.skillId).trim()
    if (!id || resolvedById.has(id)) continue
    const resolved = resolveItemBody(item, details[item.skillId])
    resolvedById.set(id, { item, resolved })
    const serverTokens = toInteger(item.estimatedTokens)
    const input: SkillPromptBudgetInput = {
      id,
      name: resolved.name,
      ...(resolved.versionLabel ? { version: resolved.versionLabel } : {}),
      ...(resolved.reason === 'ready' && resolved.body !== undefined
        ? { instructions: resolved.body }
        : {}),
      ...(serverTokens > 0 ? { estimatedTokens: serverTokens } : {}),
    }
    allInputs.push(input)
    if (item.enabled) enabledInputs.push(input)
  }

  const allBudget = buildSkillPromptBudget(allInputs)
  const enabledBudget = buildSkillPromptBudget(enabledInputs)
  const viewItems: Record<string, DefaultsItemBudgetView> = {}

  for (const entry of allBudget.entries) {
    const pair = resolvedById.get(entry.id)
    if (!pair) continue
    viewItems[entry.id] = {
      skillId: entry.id,
      name: pair.resolved.name,
      enabled: pair.item.enabled === true,
      chars: entry.missingInstructions ? null : entry.chars,
      tokens: entry.tokens,
      serverTokens: toInteger(pair.item.estimatedTokens),
      reason: pair.resolved.reason,
      entryPath: pair.resolved.entryPath ?? '',
      versionLabel: pair.resolved.versionLabel,
    }
  }

  return {
    enabled: enabledBudget,
    items: viewItems,
    enabledCount: enabledInputs.length,
  }
}
