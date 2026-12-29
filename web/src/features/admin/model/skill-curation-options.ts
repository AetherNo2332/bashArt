import type { AdminRow, AdminSkillDetail } from './types'

/** Page size used by the admin skill pickers (event-driven search, no timers). */
export const SKILL_SEARCH_PAGE_SIZE = 20

export interface SkillSearchOption {
  id: string
  name: string
  slug: string
  versionLabel: string
  status: string
  scope: string
}

export interface SkillVersionChoice {
  id: string
  label: string
  isCurrent: boolean
}

function rowText(value: unknown): string {
  if (typeof value === 'string') return value
  if (value === null || value === undefined) return ''
  return String(value)
}

/** Project a `listSkills` row into the fields the picker shows (never ID-only). */
export function skillSearchOptionFromRow(row: AdminRow): SkillSearchOption | null {
  const id = rowText(row.id).trim()
  if (!id) return null
  return {
    id,
    name: rowText(row.name).trim() || id,
    slug: rowText(row.slug).trim(),
    versionLabel: rowText(row.versionLabel).trim(),
    status: rowText(row.status).trim(),
    scope: rowText(row.kind).trim(),
  }
}

/**
 * Version choices for one skill detail: current first, then the rest in the
 * order the server returned. When `versions` is empty the current version is
 * synthesised from currentVersionId / versionLabel; with no version metadata
 * at all a single unpinned choice follows the runtime current version.
 */
export function skillVersionChoices(detail: AdminSkillDetail, value?: string): SkillVersionChoice[] {
  const currentId = rowText(detail.currentVersionId).trim()
  const versions = Array.isArray(detail.versions) ? detail.versions : []
  const ordered: SkillVersionChoice[] = []
  const seen = new Set<string>()

  const currentVersion = versions.find((version) => rowText(version.id).trim() === currentId)
  if (currentId && currentVersion) {
    ordered.push({
      id: currentId,
      label: rowText(currentVersion.versionLabel).trim() || currentId,
      isCurrent: true,
    })
    seen.add(currentId)
  }
  for (const version of versions) {
    const id = rowText(version.id).trim()
    if (!id || seen.has(id)) continue
    seen.add(id)
    ordered.push({
      id,
      label: rowText(version.versionLabel).trim() || id,
      isCurrent: id === currentId,
    })
  }
  if (currentId && !seen.has(currentId)) {
    ordered.unshift({
      id: currentId,
      label: rowText(detail.versionLabel).trim() || currentId,
      isCurrent: true,
    })
    seen.add(currentId)
  }
  const pinned = rowText(value).trim()
  if (pinned && !seen.has(pinned)) {
    ordered.unshift({ id: pinned, label: pinned, isCurrent: pinned === currentId })
    seen.add(pinned)
  }
  if (ordered.length === 0) {
    ordered.push({ id: '', label: rowText(detail.versionLabel).trim(), isCurrent: true })
  }
  return ordered
}

/** Default selection for a freshly loaded detail: current, else first version, else unpinned. */
export function initialVersionChoiceId(detail: AdminSkillDetail): string {
  const currentId = rowText(detail.currentVersionId).trim()
  if (currentId) return currentId
  const versions = Array.isArray(detail.versions) ? detail.versions : []
  for (const version of versions) {
    const id = rowText(version.id).trim()
    if (id) return id
  }
  return ''
}
