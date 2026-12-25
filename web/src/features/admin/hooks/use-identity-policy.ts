import { useCallback, useEffect, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useLeaveGuard } from '@/shared/hooks/use-leave-guard'
import type { AdminPorts } from '../model/ports'
import {
  evaluateIdentityPolicyForm,
  policyToForm,
  type IdentityPolicyFieldError,
  type IdentityPolicyForm,
} from '../model/identity-policy-form'
import type { AdminIdentityPolicyFieldKey, AdminIdentityPolicySnapshot } from '../model/types'
import { IDENTITY_POLICY_FIELDS } from '../model/identity-policy-fields'

/** 身份运行策略页 Notice 描述符；文案在渲染期经 t(messageKey) 求值，不落译文。 */
export interface IdentityPolicyNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  /** 分类化后端原因（可选），附在译文后展示。 */
  detail?: string
}

type LoadStatus = 'loading' | 'ready' | 'unavailable'

/** 空草稿：字段清单来自能力包元数据，初始值留空由用户显式填写（0 表示缺省）。 */
const EMPTY_FORM: IdentityPolicyForm = IDENTITY_POLICY_FIELDS.reduce((form, field) => {
  form[field.key] = ''
  return form
}, {} as IdentityPolicyForm)

export interface IdentityPolicyController {
  status: LoadStatus
  snapshot: AdminIdentityPolicySnapshot | null
  form: IdentityPolicyForm
  dirty: boolean
  errors: Record<string, IdentityPolicyFieldError>
  saving: boolean
  confirmingReset: boolean
  notice: IdentityPolicyNotice | null
  patch: (key: AdminIdentityPolicyFieldKey, value: string) => void
  save: () => void
  askReset: () => void
  cancelReset: () => void
  confirmReset: () => void
  reload: () => void
}

/**
 * 身份运行策略管理面 hook：
 *
 * - 读轴：ports.getIdentityPolicy() 拉策略与 revision；未接通 / 失败落 unavailable，不造假默认策略；
 * - 草稿：本地编辑投影，与基线比对出 dirty；离开保护由 useLeaveGuard 承担；
 * - 校验：提交前用 evaluateIdentityPolicyForm 按后端区间口径求值，非法草稿不发请求；
 * - 写轴：保存 / 恢复默认均按 expected_revision 做 CAS，冲突按分类 kind 落 Notice，成功后重读基线。
 */
export function useIdentityPolicy(ports: AdminPorts): IdentityPolicyController {
  const [status, setStatus] = useState<LoadStatus>('loading')
  const [snapshot, setSnapshot] = useState<AdminIdentityPolicySnapshot | null>(null)
  const [form, setForm] = useState<IdentityPolicyForm>(EMPTY_FORM)
  const [saving, setSaving] = useState(false)
  const [confirmingReset, setConfirmingReset] = useState(false)
  const [notice, setNotice] = useState<IdentityPolicyNotice | null>(null)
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
      let next: AdminIdentityPolicySnapshot | null
      try {
        next = await ports.getIdentityPolicy()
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

  const errors = evaluateIdentityPolicyForm(form).errors

  const patch = useCallback((key: AdminIdentityPolicyFieldKey, value: string) => {
    setForm((current) => ({ ...current, [key]: value }))
  }, [])

  const save = useCallback(() => {
    if (snapshot === null || saving) return
    const evaluation = evaluateIdentityPolicyForm(form)
    if (evaluation.policy === null) {
      setNotice({ tone: 'danger', messageKey: 'admin.identityPolicy.notice.invalid' })
      return
    }
    const policy = evaluation.policy
    setSaving(true)
    setNotice(null)
    void (async () => {
      let result
      try {
        result = await ports.saveIdentityPolicy(policy, snapshot.revision)
      } catch {
        if (!aliveRef.current) return
        setSaving(false)
        setNotice({ tone: 'danger', messageKey: 'admin.identityPolicy.notice.saveFailed' })
        return
      }
      if (!aliveRef.current) return
      setSaving(false)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.identityPolicy.notice.saveSuccess' })
        await load(true)
        return
      }
      setNotice({
        tone: result.kind === 'conflict' ? 'warning' : 'danger',
        messageKey:
          result.kind === 'conflict'
            ? 'admin.identityPolicy.notice.conflict'
            : 'admin.identityPolicy.notice.saveFailed',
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
        result = await ports.resetIdentityPolicy(snapshot.revision)
      } catch {
        if (!aliveRef.current) return
        setSaving(false)
        setNotice({ tone: 'danger', messageKey: 'admin.identityPolicy.notice.resetFailed' })
        return
      }
      if (!aliveRef.current) return
      setSaving(false)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.identityPolicy.notice.resetSuccess' })
        await load(true)
        return
      }
      setNotice({
        tone: result.kind === 'conflict' ? 'warning' : 'danger',
        messageKey:
          result.kind === 'conflict'
            ? 'admin.identityPolicy.notice.conflict'
            : 'admin.identityPolicy.notice.resetFailed',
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
    patch,
    save,
    askReset,
    cancelReset,
    confirmReset,
    reload,
  }
}
