import { useCallback, useEffect, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { failureOf, formatFailure } from '../model/action'
import type { AdminPorts } from '../model/ports'
import type {
  AdminAgentSkillDefaultItem,
  AdminAgentSkillDefaultsSnapshot,
  AdminSkillCurationAssignment,
  AdminSkillCurationCategory,
  AdminSkillCurationRoot,
  AdminSkillDefaultScope,
} from '../model/types'

/**
 * 后台「技能分类与默认配置」双页签 hook：
 * - Tab 1（curation）：编辑广场策划树 roots / categories / assignments，CAS 保存；
 * - Tab 2（defaults）：按 scope（global / canvas / drama）编辑 AgentSkillDefaults，CAS 保存，
 *   保留后端返回的 dangling 告警与 token 估算。
 */

export interface CurationNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  detail?: string
}

export function useSkillCuration(ports: AdminPorts) {
  const [tab, setTab] = useState<'curation' | 'defaults'>('curation')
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
  const [newSkillId, setNewSkillId] = useState('')
  const [newVersionId, setNewVersionId] = useState('')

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
        }
      } catch {
        setDefaultsSnapshot(null)
        setDefaultsItems([])
        setDefaultsFailed(true)
      } finally {
        setDefaultsLoading(false)
      }
    },
    [ports],
  )

  useEffect(() => {
    void loadCuration()
  }, [loadCuration])

  useEffect(() => {
    if (tab === 'defaults') {
      void loadDefaults(scope)
    }
  }, [tab, scope, loadDefaults])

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

  const addDefaultItem = useCallback(() => {
    const trimmedSkillId = newSkillId.trim()
    if (!trimmedSkillId) return
    setDefaultsItems((prev) => {
      if (prev.some((item) => item.skillId === trimmedSkillId)) return prev
      return [
        ...prev,
        {
          scope,
          skillId: trimmedSkillId,
          versionId: newVersionId.trim(),
          sortOrder: prev.length,
          enabled: true,
          revision: defaultsRevision,
          updatedBy: '',
          updatedAt: '',
          skillName: '',
          skillStatus: '',
          fileCount: 0,
          totalBytes: 0,
          estimatedTokens: 0,
          dangling: false,
        },
      ]
    })
    setNewSkillId('')
    setNewVersionId('')
  }, [newSkillId, newVersionId, scope, defaultsRevision])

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
    newSkillId,
    setNewSkillId,
    newVersionId,
    setNewVersionId,
    loadDefaults,
    addDefaultItem,
    toggleDefaultItem,
    moveDefaultItem,
    removeDefaultItem,
    saveDefaults,
  }
}
