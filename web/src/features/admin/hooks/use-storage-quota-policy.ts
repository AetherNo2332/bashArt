import { useCallback, useEffect, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useLeaveGuard } from '@/shared/hooks/use-leave-guard'
import type { AdminPorts } from '../model/ports'
import {
  emptyOverrideDraft,
  emptyPlanDraft,
  evaluatePolicyForm,
  policyToForm,
  type StorageQuotaPolicyFieldError,
  type StorageQuotaPolicyForm,
} from '../model/storage-quota-policy-form'
import type { AdminStorageQuotaPolicySnapshot } from '../model/types'

/** 存储配额策略页 Notice 描述符；文案在渲染期经 t(messageKey) 求值，不落译文。 */
export interface StorageQuotaPolicyNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  /** 分类化后端原因（可选），附在译文后展示。 */
  detail?: string
}

type LoadStatus = 'loading' | 'ready' | 'unavailable'

export type StorageQuotaPolicyScalarKey =
  | 'defaultBaseGb'
  | 'gracePeriodDays'
  | 'dailyUploadGb'
  | 'maxUploadGb'
  | 'maxUserGb'

const EMPTY_FORM: StorageQuotaPolicyForm = {
  defaultBaseGb: '',
  gracePeriodDays: '',
  dailyUploadGb: '',
  maxUploadGb: '',
  maxUserGb: '',
  plans: [],
  overrides: [],
}

export interface StorageQuotaPolicyController {
  status: LoadStatus
  snapshot: AdminStorageQuotaPolicySnapshot | null
  form: StorageQuotaPolicyForm
  dirty: boolean
  errors: Record<string, StorageQuotaPolicyFieldError>
  saving: boolean
  confirmingReset: boolean
  notice: StorageQuotaPolicyNotice | null
  patchScalar: (key: StorageQuotaPolicyScalarKey, value: string) => void
  addPlan: () => void
  patchPlan: (index: number, key: 'planCode' | 'baseGb', value: string) => void
  removePlan: (index: number) => void
  addOverride: () => void
  patchOverride: (index: number, key: 'userId' | 'baseGb' | 'maxGb', value: string) => void
  removeOverride: (index: number) => void
  save: () => void
  askReset: () => void
  cancelReset: () => void
  confirmReset: () => void
  reload: () => void
}

/**
 * 存储配额策略管理面 hook：
 *
 * - 读轴：ports.getStorageQuotaPolicy() 拉策略与 revision；未接通 / 失败落 unavailable，不造假默认策略；
 * - 草稿：本地编辑投影，与基线比对出 dirty；离开保护由 useLeaveGuard 承担；
 * - 校验：提交前用 evaluatePolicyForm 按后端校验口径求值，非法草稿不发请求；
 * - 写轴：保存 / 恢复默认均按 expected_revision 做 CAS，冲突按分类 kind 落 Notice，成功后重读基线。
 */
export function useStorageQuotaPolicy(ports: AdminPorts): StorageQuotaPolicyController {
  const [status, setStatus] = useState<LoadStatus>('loading')
  const [snapshot, setSnapshot] = useState<AdminStorageQuotaPolicySnapshot | null>(null)
  const [form, setForm] = useState<StorageQuotaPolicyForm>(EMPTY_FORM)
  const [saving, setSaving] = useState(false)
  const [confirmingReset, setConfirmingReset] = useState(false)
  const [notice, setNotice] = useState<StorageQuotaPolicyNotice | null>(null)
  const aliveRef = useRef(true)

  useEffect(() => {
    // StrictMode 会挂载 → 清理 → 再挂载：每次挂载都要复位存活标记，
    // 否则首次清理置 false 后异步读轴结果全被丢弃，页面永久停在加载态。
    aliveRef.current = true
    return () => {
      aliveRef.current = false
    }
  }, [])

  const load = useCallback(
    async (keepNotice: boolean) => {
      if (!keepNotice) {
        setStatus('loading')
        setNotice(null)
      }
      let next: AdminStorageQuotaPolicySnapshot | null
      try {
        next = await ports.getStorageQuotaPolicy()
      } catch {
        if (!aliveRef.current) return
        setSnapshot(null)
        setStatus('unavailable')
        return
      }
      if (!aliveRef.current) return
      if (next === null) {
        setSnapshot(null)
        setStatus('unavailable')
        return
      }
      setSnapshot(next)
      setForm(policyToForm(next.policy))
      setStatus('ready')
    },
    [ports],
  )

  useEffect(() => {
    void load(false)
  }, [load])

  const dirty =
    snapshot !== null && JSON.stringify(form) !== JSON.stringify(policyToForm(snapshot.policy))
  useLeaveGuard(dirty)

  const errors = evaluatePolicyForm(form).errors

  const patchScalar = useCallback((key: StorageQuotaPolicyScalarKey, value: string) => {
    setForm((current) => ({ ...current, [key]: value }))
  }, [])

  const addPlan = useCallback(() => {
    setForm((current) => ({ ...current, plans: [...current.plans, emptyPlanDraft()] }))
  }, [])

  const patchPlan = useCallback((index: number, key: 'planCode' | 'baseGb', value: string) => {
    setForm((current) => ({
      ...current,
      plans: current.plans.map((plan, i) => (i === index ? { ...plan, [key]: value } : plan)),
    }))
  }, [])

  const removePlan = useCallback((index: number) => {
    setForm((current) => ({ ...current, plans: current.plans.filter((_, i) => i !== index) }))
  }, [])

  const addOverride = useCallback(() => {
    setForm((current) => ({ ...current, overrides: [...current.overrides, emptyOverrideDraft()] }))
  }, [])

  const patchOverride = useCallback(
    (index: number, key: 'userId' | 'baseGb' | 'maxGb', value: string) => {
      setForm((current) => ({
        ...current,
        overrides: current.overrides.map((override, i) =>
          i === index ? { ...override, [key]: value } : override,
        ),
      }))
    },
    [],
  )

  const removeOverride = useCallback((index: number) => {
    setForm((current) => ({
      ...current,
      overrides: current.overrides.filter((_, i) => i !== index),
    }))
  }, [])

  const save = useCallback(() => {
    if (snapshot === null || saving) return
    const evaluation = evaluatePolicyForm(form)
    if (evaluation.policy === null) {
      setNotice({ tone: 'danger', messageKey: 'admin.storageQuotaPolicy.notice.invalid' })
      return
    }
    const policy = evaluation.policy
    setSaving(true)
    setNotice(null)
    void (async () => {
      let result
      try {
        result = await ports.saveStorageQuotaPolicy(policy, snapshot.revision)
      } catch {
        if (!aliveRef.current) return
        setSaving(false)
        setNotice({ tone: 'danger', messageKey: 'admin.storageQuotaPolicy.notice.saveFailed' })
        return
      }
      if (!aliveRef.current) return
      setSaving(false)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.storageQuotaPolicy.notice.saveSuccess' })
        await load(true)
        return
      }
      setNotice({
        tone: result.kind === 'conflict' ? 'warning' : 'danger',
        messageKey:
          result.kind === 'conflict'
            ? 'admin.storageQuotaPolicy.notice.conflict'
            : 'admin.storageQuotaPolicy.notice.saveFailed',
        detail: result.message,
      })
    })()
  }, [form, load, ports, saving, snapshot])

  const askReset = useCallback(() => setConfirmingReset(true), [])
  const cancelReset = useCallback(() => setConfirmingReset(false), [])

  const confirmReset = useCallback(() => {
    if (snapshot === null || saving) return
    setConfirmingReset(false)
    setSaving(true)
    setNotice(null)
    void (async () => {
      let result
      try {
        result = await ports.resetStorageQuotaPolicy(snapshot.revision)
      } catch {
        if (!aliveRef.current) return
        setSaving(false)
        setNotice({ tone: 'danger', messageKey: 'admin.storageQuotaPolicy.notice.resetFailed' })
        return
      }
      if (!aliveRef.current) return
      setSaving(false)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.storageQuotaPolicy.notice.resetSuccess' })
        await load(true)
        return
      }
      setNotice({
        tone: result.kind === 'conflict' ? 'warning' : 'danger',
        messageKey:
          result.kind === 'conflict'
            ? 'admin.storageQuotaPolicy.notice.conflict'
            : 'admin.storageQuotaPolicy.notice.resetFailed',
        detail: result.message,
      })
    })()
  }, [load, ports, saving, snapshot])

  const reload = useCallback(() => {
    void load(false)
  }, [load])

  return {
    status,
    snapshot,
    form,
    dirty,
    errors,
    saving,
    confirmingReset,
    notice,
    patchScalar,
    addPlan,
    patchPlan,
    removePlan,
    addOverride,
    patchOverride,
    removeOverride,
    save,
    askReset,
    cancelReset,
    confirmReset,
    reload,
  }
}
