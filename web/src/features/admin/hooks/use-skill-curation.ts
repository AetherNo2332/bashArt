import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { failureOf, formatFailure } from '../model/action'
import type { AdminPorts } from '../model/ports'
import {
  buildDefaultsBudget,
  type DefaultsBudgetView,
  type SkillDetailMap,
  type SkillDetailSnapshot,
} from '../model/skill-curation-budget'
import type {
  AdminAgentSkillDefaultItem,
  AdminAgentSkillDefaultsSnapshot,
  AdminSkillCurationAssignment,
  AdminSkillCurationCategory,
  AdminSkillCurationRoot,
  AdminSkillDefaultScope,
  AdminSkillDetail,
} from '../model/types'

/**
 * 后台「技能分类与默认配置」双页签 hook：
 * - Tab 1（curation）：编辑广场策划树 roots / categories / assignments，CAS 保存；
 * - Tab 2（defaults）：按 scope（global / platform / canvas / drama）编辑 AgentSkillDefaults，CAS 保存，
 *   按当前草稿启用项投影指令预算，并按 skillId 读取当前版本详情用于入口正文与字符合计。
 */

export interface CurationNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  detail?: string
}

export function useSkillCuration(
  ports: AdminPorts,
  initialTab: 'curation' | 'defaults' = 'curation',
) {
  const [tab, setTab] = useState<'curation' | 'defaults'>(initialTab)
  useEffect(() => {
    setTab(initialTab)
  }, [initialTab])
  const [notice, setNotice] = useState<CurationNotice | null>(null)

  // ── Tab 1: Curation ──────────────────────────────────────────────────────
  const [curationRevision, setCurationRevision] = useState(0)
  const [roots, setRoots] = useState<AdminSkillCurationRoot[]>([])
  const [categories, setCategories] = useState<AdminSkillCurationCategory[]>([])
  const [assignments, setAssignments] = useState<AdminSkillCurationAssignment[]>([])
  const [curationLoading, setCurationLoading] = useState(false)
  const [curationFailed, setCurationFailed] = useState(false)
  const [savingCuration, setSavingCuration] = useState(false)

  // ── Tab 2: Agent Skill Defaults ──────────────────────────────────────────
  const [scope, setScope] = useState<AdminSkillDefaultScope>('global')
  const [defaultsSnapshot, setDefaultsSnapshot] =
    useState<AdminAgentSkillDefaultsSnapshot | null>(null)
  const [defaultsItems, setDefaultsItems] = useState<AdminAgentSkillDefaultItem[]>([])
  const [defaultsRevision, setDefaultsRevision] = useState(0)
  const [defaultsLoading, setDefaultsLoading] = useState(false)
  const [defaultsFailed, setDefaultsFailed] = useState(false)
  const [savingDefaults, setSavingDefaults] = useState(false)

  // ── Default-skill detail snapshots (current-version body, versions) ──────
  const [skillDetails, setSkillDetails] = useState<SkillDetailMap>({})
  const skillDetailsRef = useRef<SkillDetailMap>({})
  const detailInflightRef = useRef(new Map<string, Promise<AdminSkillDetail | null>>())

  const rememberSkillDetail = useCallback((id: string, snapshot: SkillDetailSnapshot) => {
    const next = { ...skillDetailsRef.current, [id]: snapshot }
    skillDetailsRef.current = next
    setSkillDetails(next)
  }, [])

  /**
   * Load `getAdminSkill(id)` at most once per skill unless forced. Failures
   * (throw or null) become `missing` so the UI can mark the body incomplete
   * without inventing char counts or preview text.
   */
  const loadSkillDetail = useCallback(
    (skillId: string, options?: { force?: boolean }): Promise<AdminSkillDetail | null> => {
      const id = skillId.trim()
      if (!id) return Promise.resolve(null)
      const known = skillDetailsRef.current[id]
      if (!options?.force) {
        if (known?.status === 'ready') return Promise.resolve(known.detail)
        if (known?.status === 'missing') return Promise.resolve(null)
      }
      const inflight = detailInflightRef.current.get(id)
      if (inflight) return inflight
      rememberSkillDetail(id, {
        status: 'loading',
        detail: known?.status === 'ready' ? known.detail : null,
      })
      const request = Promise.resolve()
        .then(() => ports.getAdminSkill(id))
        .then((detail) => {
          if (detail) {
            rememberSkillDetail(id, { status: 'ready', detail })
            return detail
          }
          rememberSkillDetail(id, { status: 'missing', detail: null })
          return null
        })
        .catch(() => {
          rememberSkillDetail(id, { status: 'missing', detail: null })
          return null
        })
        .finally(() => {
          detailInflightRef.current.delete(id)
        })
      detailInflightRef.current.set(id, request)
      return request
    },
    [ports, rememberSkillDetail],
  )

  const loadCuration = useCallback(async () => {
    setCurationLoading(true)
    setCurationFailed(false)
    try {
      const snap = await ports.getAdminCuration()
      if (snap === null) {
        setCurationFailed(true)
      } else {
        setCurationRevision(snap.revision)
        setRoots(snap.roots.map((r) => ({ ...r })))
        setCategories(snap.categories.map((c) => ({ ...c })))
        setAssignments(snap.assignments.map((a) => ({ ...a })))
      }
    } catch {
      setCurationFailed(true)
    } finally {
      setCurationLoading(false)
    }
  }, [ports])

  const loadDefaults = useCallback(
    async (targetScope: AdminSkillDefaultScope) => {
      setDefaultsLoading(true)
      setDefaultsFailed(false)
      try {
        const snap = await ports.getAgentSkillDefaults(targetScope)
        if (snap === null) {
          setDefaultsSnapshot(null)
          setDefaultsItems([])
          setDefaultsFailed(true)
        } else {
          setDefaultsSnapshot(snap)
          setDefaultsRevision(snap.revision)
          setDefaultsItems(
            [...snap.items]
              .sort((a, b) => a.sortOrder - b.sortOrder)
              .map((item) => ({ ...item })),
          )
          // A reload/scope switch refreshes current-version details so the
          // budget never relies on a stale body after the catalog changed.
          for (const item of snap.items) {
            if (item.dangling || !item.skillId.trim()) continue
            void loadSkillDetail(item.skillId, { force: true })
          }
        }
      } catch {
        setDefaultsSnapshot(null)
        setDefaultsItems([])
        setDefaultsFailed(true)
      } finally {
        setDefaultsLoading(false)
      }
    },
    [ports, loadSkillDetail],
  )

  useEffect(() => {
    void loadCuration()
  }, [loadCuration])

  useEffect(() => {
    if (tab === 'defaults') {
      void loadDefaults(scope)
    }
  }, [tab, scope, loadDefaults])

  // Fetch detail snapshots for loaded/existing draft items (current-version
  // body for budget; already-cached selections are not requested again).
  useEffect(() => {
    if (tab !== 'defaults') return
    for (const item of defaultsItems) {
      if (item.dangling || !item.skillId.trim()) continue
      void loadSkillDetail(item.skillId)
    }
  }, [tab, defaultsItems, loadSkillDetail])

  const retrySkillDetails = useCallback(() => {
    for (const item of defaultsItems) {
      if (item.dangling || !item.skillId.trim()) continue
      // Explicit retry re-reads every non-dangling draft item so incomplete
      // bodies (missing, no entry file, no version info) can recover.
      void loadSkillDetail(item.skillId, { force: true })
    }
  }, [defaultsItems, loadSkillDetail])

  const defaultsBudget = useMemo<DefaultsBudgetView>(
    () => buildDefaultsBudget(defaultsItems, skillDetails),
    [defaultsItems, skillDetails],
  )

  const saveCuration = useCallback(async () => {
    if (savingCuration) return
    setSavingCuration(true)
    setNotice(null)
    try {
      const result = await ports.updateAdminCuration({
        expectedRevision: curationRevision,
        roots: roots.map((r) => ({
          id: r.id.trim(),
          rootTag: r.rootTag.trim(),
          label: r.label.trim(),
          icon: r.icon.trim(),
          sortOrder: r.sortOrder,
          enabled: r.enabled,
        })),
        categories: categories.map((c) => ({
          id: c.id.trim(),
          rootTag: c.rootTag.trim(),
          name: c.name.trim(),
          sortOrder: c.sortOrder,
          enabled: c.enabled,
        })),
        assignments: assignments.map((a) => ({
          skillId: a.skillId.trim(),
          rootTag: a.rootTag.trim(),
          categoryId: a.categoryId.trim(),
        })),
      })
      if (result.ok) {
        const snap = result.snapshot
        setCurationRevision(snap.revision)
        setRoots(snap.roots.map((r) => ({ ...r })))
        setCategories(snap.categories.map((c) => ({ ...c })))
        setAssignments(snap.assignments.map((a) => ({ ...a })))
        setNotice({ tone: 'info', messageKey: 'admin.skillCuration.notice.saved' })
      } else if (result.kind === 'conflict') {
        setNotice({
          tone: 'warning',
          messageKey: 'admin.skillCuration.notice.conflict',
          detail: result.message || undefined,
        })
      } else {
        setNotice({
          tone: 'danger',
          messageKey: 'admin.skillCuration.notice.saveFailed',
          detail: formatFailure(result),
        })
      }
    } catch (err) {
      setNotice({
        tone: 'danger',
        messageKey: 'admin.skillCuration.notice.saveFailed',
        detail: formatFailure(failureOf(err)),
      })
    } finally {
      setSavingCuration(false)
    }
  }, [savingCuration, ports, curationRevision, roots, categories, assignments])

  const addDefaultItem = useCallback(
    (skillId: string, versionId: string) => {
      const trimmedSkillId = skillId.trim()
      if (!trimmedSkillId) return
      const snapshot = skillDetailsRef.current[trimmedSkillId]
      const detail = snapshot?.status === 'ready' ? snapshot.detail : null
      const currentId = detail ? detail.currentVersionId.trim() : ''
      const pinned = versionId.trim()
      const matchesCurrent = detail !== null && currentId !== '' && (pinned === '' || pinned === currentId)
      setDefaultsItems((prev) => {
        if (prev.some((item) => item.skillId === trimmedSkillId)) return prev
        return [
          ...prev,
          {
            scope,
            skillId: trimmedSkillId,
            versionId: pinned,
            sortOrder: prev.length,
            enabled: true,
            revision: defaultsRevision,
            updatedBy: '',
            updatedAt: '',
            skillName: detail ? detail.name : '',
            skillStatus: detail ? detail.status : '',
            fileCount: detail && matchesCurrent ? detail.fileCount : 0,
            totalBytes: detail && matchesCurrent ? detail.totalBytes : 0,
            estimatedTokens: 0,
            dangling: false,
          },
        ]
      })
    },
    [scope, defaultsRevision],
  )

  /** Re-pin a draft row's version (e.g. switch a historical pin to current). */
  const setDefaultItemVersion = useCallback((skillId: string, versionId: string) => {
    setDefaultsItems((prev) =>
      prev.map((item) => {
        if (item.skillId !== skillId || item.versionId === versionId) return item
        const snapshot = skillDetailsRef.current[skillId]
        const detail = snapshot?.status === 'ready' ? snapshot.detail : null
        const currentId = detail ? detail.currentVersionId.trim() : ''
        const wasCurrent =
          item.versionId === '' || (currentId !== '' && item.versionId === currentId)
        const isCurrent = versionId === '' || (currentId !== '' && versionId === currentId)
        if (wasCurrent && isCurrent && currentId !== '') {
          // Both pins resolve to the same current version; keep server estimates.
          return { ...item, versionId }
        }
        return {
          ...item,
          versionId,
          // Server token/byte estimates belonged to the previous pin.
          estimatedTokens: 0,
          fileCount: 0,
          totalBytes: 0,
        }
      }),
    )
  }, [])

  const toggleDefaultItem = useCallback((skillId: string, enabled: boolean) => {
    setDefaultsItems((prev) =>
      prev.map((item) => (item.skillId === skillId ? { ...item, enabled } : item)),
    )
  }, [])

  const moveDefaultItem = useCallback((index: number, delta: -1 | 1) => {
    setDefaultsItems((prev) => {
      const target = index + delta
      if (target < 0 || target >= prev.length) return prev
      const next = [...prev]
      const [moved] = next.splice(index, 1)
      if (!moved) return prev
      next.splice(target, 0, moved)
      return next.map((item, idx) => ({ ...item, sortOrder: idx }))
    })
  }, [])

  const removeDefaultItem = useCallback((skillId: string) => {
    setDefaultsItems((prev) =>
      prev.filter((item) => item.skillId !== skillId).map((item, idx) => ({ ...item, sortOrder: idx })),
    )
  }, [])

  const saveDefaults = useCallback(async () => {
    if (savingDefaults) return
    setSavingDefaults(true)
    setNotice(null)
    try {
      const result = await ports.updateAgentSkillDefaults({
        scope,
        expectedRevision: defaultsRevision,
        items: defaultsItems.map((item, idx) => ({
          skillId: item.skillId.trim(),
          ...(item.versionId.trim() ? { versionId: item.versionId.trim() } : {}),
          sortOrder: idx,
          enabled: item.enabled,
        })),
      })
      if (result.ok) {
        const snap = result.snapshot
        setDefaultsSnapshot(snap)
        setDefaultsRevision(snap.revision)
        setDefaultsItems(
          [...snap.items]
            .sort((a, b) => a.sortOrder - b.sortOrder)
            .map((item) => ({ ...item })),
        )
        setNotice({ tone: 'info', messageKey: 'admin.skillCuration.defaults.notice.saved' })
      } else if (result.kind === 'conflict') {
        setNotice({
          tone: 'warning',
          messageKey: 'admin.skillCuration.notice.conflict',
          detail: result.message || undefined,
        })
      } else {
        setNotice({
          tone: 'danger',
          messageKey: 'admin.skillCuration.defaults.notice.saveFailed',
          detail: formatFailure(result),
        })
      }
    } catch (err) {
      setNotice({
        tone: 'danger',
        messageKey: 'admin.skillCuration.defaults.notice.saveFailed',
        detail: formatFailure(failureOf(err)),
      })
    } finally {
      setSavingDefaults(false)
    }
  }, [savingDefaults, ports, scope, defaultsRevision, defaultsItems])

  return {
    tab,
    setTab,
    notice,
    setNotice,
    // curation
    curationRevision,
    roots,
    setRoots,
    categories,
    setCategories,
    assignments,
    setAssignments,
    curationLoading,
    curationFailed,
    savingCuration,
    loadCuration,
    saveCuration,
    // defaults
    scope,
    setScope,
    defaultsSnapshot,
    defaultsItems,
    defaultsRevision,
    defaultsLoading,
    defaultsFailed,
    savingDefaults,
    loadDefaults,
    addDefaultItem,
    setDefaultItemVersion,
    toggleDefaultItem,
    moveDefaultItem,
    removeDefaultItem,
    saveDefaults,
    // default-skill details + prompt budget
    skillDetails,
    loadSkillDetail,
    retrySkillDetails,
    defaultsBudget,
  }
}
