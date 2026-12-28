import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useLeaveGuard } from '@/shared/hooks/use-leave-guard'
import type { AdminPorts } from '../model/ports'
import {
  draftToWire,
  emptyBlockDraft,
  emptyReleaseDraft,
  emptyUpdatesDraft,
  evaluateUpdates,
  isUpdatesDirty,
  updatesFromRow,
  type AppearanceUpdatesDraft,
  type UpdateBlockError,
  type UpdateReleaseError,
  type AppearanceUpdatesErrors,
} from '../model/appearance-updates-form'
import { validateDraft } from '../model/validation'
import type { AdminRow, ConfigField } from '../model/types'

/** 外观设置页 Notice 描述符；文案在渲染期经 t(messageKey) 求值。 */
export interface AppearanceNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  detail?: string
}

export interface AppearanceSettingsController {
  /** 品牌标量草稿行（字段键 ↔ 值）。 */
  scalar: AdminRow
  updates: AppearanceUpdatesDraft
  revision: number | null
  dirty: boolean
  saving: boolean
  updatesErrors: AppearanceUpdatesErrors
  /** 品牌标量字段错误（field key → 错误码）。 */
  scalarErrors: Record<string, string>
  canSave: boolean
  notice: AppearanceNotice | null
  patchScalar: (key: string, value: AdminRow[string]) => void
  patchEnabled: (next: boolean) => void
  patchCurrentVersion: (value: string) => void
  addRelease: () => void
  removeRelease: (index: number) => void
  moveRelease: (index: number, direction: -1 | 1) => void
  patchRelease: (index: number, key: 'id' | 'version' | 'title' | 'date', value: string) => void
  addBlock: (releaseIndex: number) => void
  removeBlock: (releaseIndex: number, blockIndex: number) => void
  moveBlock: (releaseIndex: number, blockIndex: number, direction: -1 | 1) => void
  patchBlock: (
    releaseIndex: number,
    blockIndex: number,
    key: 'id' | 'type' | 'text' | 'mediaUrl' | 'caption' | 'layout',
    value: string,
  ) => void
  save: () => void
  discard: () => void
  reload: () => void
}

function scalarDefault(fields: readonly ConfigField[]): AdminRow {
  const draft: AdminRow = {}
  for (const field of fields) {
    draft[field.key] = field.kind === 'switch' ? false : field.kind === 'number' ? null : ''
  }
  return draft
}

function moveItem<T>(list: readonly T[], index: number, direction: -1 | 1): T[] {
  const nextIndex = index + direction
  if (index < 0 || nextIndex < 0 || index >= list.length || nextIndex >= list.length) return [...list]
  const next = [...list]
  const [item] = next.splice(index, 1)
  next.splice(nextIndex, 0, item!)
  return next
}

/**
 * 站点外观管理面 hook：品牌标量字段 + 版本更新公告子结构同页编辑、单键 CAS 保存。
 *
 * - 读轴记录由外壳按 `getPolicySetting` 取到后传入（`record`）；未到达 / 不可用时保持空态；
 * - 校验：品牌字段走 `validateDraft`，更新公告走 `evaluateUpdates`（后端口径）；
 * - 写轴：合并标量行与 `updates` 子结构对象，按行内 revision 做 `expected_revision` CAS；
 * - 响应拦截 / 外观都没有后端重置端点，「撤销修改」只在本地回到最近一次读到的基线。
 */
export function useAppearanceSettings(
  ports: AdminPorts,
  scope: string,
  fields: readonly ConfigField[],
  record: AdminRow | null,
  onReload: () => void,
): AppearanceSettingsController {
  const baselineScalar = useMemo<AdminRow>(() => {
    const defaults = scalarDefault(fields)
    if (record === null) return defaults
    const draft: AdminRow = {}
    for (const field of fields) {
      draft[field.key] = record[field.key] ?? defaults[field.key] ?? null
    }
    return draft
  }, [record, fields])
  const baselineUpdates = useMemo<AppearanceUpdatesDraft>(
    () => (record === null ? emptyUpdatesDraft() : updatesFromRow(record)),
    [record],
  )

  const [scalar, setScalar] = useState<AdminRow>(baselineScalar)
  const [updates, setUpdates] = useState<AppearanceUpdatesDraft>(baselineUpdates)
  const [saving, setSaving] = useState(false)
  const [notice, setNotice] = useState<AppearanceNotice | null>(null)
  const aliveRef = useRef(true)
  const reloadRef = useRef(onReload)

  useEffect(() => {
    reloadRef.current = onReload
  }, [onReload])

  useEffect(() => {
    aliveRef.current = true
    return () => {
      aliveRef.current = false
    }
  }, [])

  useEffect(() => {
    setScalar(baselineScalar)
    setUpdates(baselineUpdates)
  }, [baselineScalar, baselineUpdates])

  const updatesEvaluation = evaluateUpdates(updates)
  const updatesErrors = updatesEvaluation.errors
  const scalarErrors = validateDraft(fields, scalar)
  const scalarDirty = JSON.stringify(baselineScalar) !== JSON.stringify(scalar)
  const dirty = scalarDirty || isUpdatesDirty(baselineUpdates, updates)

  useLeaveGuard(dirty)

  const revision = record !== null && typeof record['revision'] === 'number' ? (record['revision'] as number) : null

  const patchScalar = useCallback((key: string, value: AdminRow[string]) => {
    setScalar((current) => ({ ...current, [key]: value }))
  }, [])

  const patchEnabled = useCallback((next: boolean) => {
    setUpdates((current) => ({ ...current, enabled: next }))
  }, [])

  const patchCurrentVersion = useCallback((value: string) => {
    setUpdates((current) => ({ ...current, currentVersion: value }))
  }, [])

  const addRelease = useCallback(() => {
    setUpdates((current) => ({ ...current, releases: [...current.releases, emptyReleaseDraft()] }))
  }, [])

  const removeRelease = useCallback((index: number) => {
    setUpdates((current) => ({
      ...current,
      releases: current.releases.filter((_, i) => i !== index),
    }))
  }, [])

  const moveRelease = useCallback((index: number, direction: -1 | 1) => {
    setUpdates((current) => ({ ...current, releases: moveItem(current.releases, index, direction) }))
  }, [])

  const patchRelease = useCallback(
    (index: number, key: 'id' | 'version' | 'title' | 'date', value: string) => {
      setUpdates((current) => ({
        ...current,
        releases: current.releases.map((release, i) => (i === index ? { ...release, [key]: value } : release)),
      }))
    },
    [],
  )

  const addBlock = useCallback((releaseIndex: number) => {
    setUpdates((current) => ({
      ...current,
      releases: current.releases.map((release, i) =>
        i === releaseIndex ? { ...release, blocks: [...release.blocks, emptyBlockDraft()] } : release,
      ),
    }))
  }, [])

  const removeBlock = useCallback((releaseIndex: number, blockIndex: number) => {
    setUpdates((current) => ({
      ...current,
      releases: current.releases.map((release, i) =>
        i === releaseIndex
          ? { ...release, blocks: release.blocks.filter((_, b) => b !== blockIndex) }
          : release,
      ),
    }))
  }, [])

  const moveBlock = useCallback((releaseIndex: number, blockIndex: number, direction: -1 | 1) => {
    setUpdates((current) => ({
      ...current,
      releases: current.releases.map((release, i) =>
        i === releaseIndex ? { ...release, blocks: moveItem(release.blocks, blockIndex, direction) } : release,
      ),
    }))
  }, [])

  const patchBlock = useCallback(
    (
      releaseIndex: number,
      blockIndex: number,
      key: 'id' | 'type' | 'text' | 'mediaUrl' | 'caption' | 'layout',
      value: string,
    ) => {
      setUpdates((current) => ({
        ...current,
        releases: current.releases.map((release, i) => {
          if (i !== releaseIndex) return release
          return {
            ...release,
            blocks: release.blocks.map((block, b) => (b === blockIndex ? { ...block, [key]: value } : block)),
          }
        }),
      }))
    },
    [],
  )

  const discard = useCallback(() => {
    setScalar(baselineScalar)
    setUpdates(baselineUpdates)
    setNotice(null)
  }, [baselineScalar, baselineUpdates])

  const reload = useCallback(() => {
    setNotice(null)
    reloadRef.current()
  }, [])

  const canSave = updatesEvaluation.row !== null && Object.keys(scalarErrors).length === 0 && !saving

  const save = useCallback(() => {
    if (updatesEvaluation.row === null || Object.keys(scalarErrors).length > 0 || saving) return
    const expectedRevision = typeof record?.['revision'] === 'number' ? (record['revision'] as number) : undefined
    const row: AdminRow = { ...scalar, ...updatesEvaluation.row }
    setSaving(true)
    setNotice(null)
    void (async () => {
      let result
      try {
        result = await ports.savePolicySetting(scope, row, expectedRevision)
      } catch {
        if (!aliveRef.current) return
        setSaving(false)
        setNotice({ tone: 'danger', messageKey: 'admin.appearance.notice.saveFailed' as MessageKey })
        return
      }
      if (!aliveRef.current) return
      setSaving(false)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.appearance.notice.saveSuccess' as MessageKey })
        reloadRef.current()
        return
      }
      setNotice({
        tone: result.kind === 'conflict' ? 'warning' : 'danger',
        messageKey:
          result.kind === 'conflict'
            ? ('admin.appearance.notice.conflict' as MessageKey)
            : ('admin.appearance.notice.saveFailed' as MessageKey),
        detail: result.message,
      })
    })()
  }, [updatesEvaluation.row, scalarErrors, saving, record, ports, scope, scalar])

  return {
    scalar,
    updates,
    revision,
    dirty,
    saving,
    updatesErrors,
    scalarErrors,
    canSave,
    notice,
    patchScalar,
    patchEnabled,
    patchCurrentVersion,
    addRelease,
    removeRelease,
    moveRelease,
    patchRelease,
    addBlock,
    removeBlock,
    moveBlock,
    patchBlock,
    save,
    discard,
    reload,
  }
}

export type { UpdateBlockError, UpdateReleaseError }
