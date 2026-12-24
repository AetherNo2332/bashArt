import { useCallback, useEffect, useRef, useState } from 'react'
import { useLeaveGuard } from '@/shared/hooks/use-leave-guard'
import type { AdminPorts } from '../model/ports'
import {
  evaluateBonusPolicyForm,
  snapshotToForm,
  type BonusPolicyFieldError,
  type BonusPolicyFieldKey,
  type BonusPolicyForm,
} from '../model/affiliate-policy-form'
import type { AdminAffiliateBonusPolicySnapshot } from '../model/types'

/**
 * 赠送策略页 Notice 描述符；`messageKey` 为 i18n 键字符串（文案在渲染期经 t() 求值，不落译文）。
 * 新文案键由共享消息源补丁登记；此处只承载语义码。
 */
export interface AffiliatePolicyNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: string
  /** 分类化后端原因（可选），附在译文后展示。 */
  detail?: string
}

type LoadStatus = 'loading' | 'ready' | 'unavailable'

const EMPTY_FORM: BonusPolicyForm = { signupBonus: '', checkinBonus: '' }

export interface AffiliatePolicyController {
  status: LoadStatus
  snapshot: AdminAffiliateBonusPolicySnapshot | null
  form: BonusPolicyForm
  dirty: boolean
  errors: Record<BonusPolicyFieldKey, BonusPolicyFieldError | undefined>
  saving: boolean
  confirmingReset: boolean
  notice: AffiliatePolicyNotice | null
  patchScalar: (key: BonusPolicyFieldKey, value: string) => void
  save: () => void
  askReset: () => void
  cancelReset: () => void
  confirmReset: () => void
  reload: () => void
}

/**
 * 注册赠送 / 签到赠送策略管理面 hook：
 *
 * - 读轴：ports.getAffiliateBonusPolicy() 拉策略与 revision；未接通 / 失败落 unavailable，不造假默认赠送额度；
 * - 草稿：本地编辑投影，与基线比对出 dirty；离开保护由 useLeaveGuard 承担；
 * - 校验：提交前用 evaluateBonusPolicyForm 按后端校验口径求值，非法草稿不发请求；
 * - 写轴：保存 / 恢复默认均按 expected_revision 做 CAS，冲突按分类 kind 落 Notice，成功后重读基线。
 *
 * 策略键不硬编码进本面：端口合同由 affiliate 能力包自持，本 hook 只消费策略文档 DTO。
 */
export function useAffiliatePolicy(ports: AdminPorts): AffiliatePolicyController {
  const [status, setStatus] = useState<LoadStatus>('loading')
  const [snapshot, setSnapshot] = useState<AdminAffiliateBonusPolicySnapshot | null>(null)
  const [form, setForm] = useState<BonusPolicyForm>(EMPTY_FORM)
  const [saving, setSaving] = useState(false)
  const [confirmingReset, setConfirmingReset] = useState(false)
  const [notice, setNotice] = useState<AffiliatePolicyNotice | null>(null)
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
      let next: AdminAffiliateBonusPolicySnapshot | null
      try {
        next = await ports.getAffiliateBonusPolicy()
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
      setForm(snapshotToForm(next))
      setStatus('ready')
    },
    [ports],
  )

  useEffect(() => {
    void load(false)
  }, [load])

  const dirty =
    snapshot !== null && JSON.stringify(form) !== JSON.stringify(snapshotToForm(snapshot))
  useLeaveGuard(dirty)

  const errors = evaluateBonusPolicyForm(form).errors

  const patchScalar = useCallback((key: BonusPolicyFieldKey, value: string) => {
    setForm((current) => ({ ...current, [key]: value }))
  }, [])

  const save = useCallback(() => {
    if (snapshot === null || saving) return
    const evaluation = evaluateBonusPolicyForm(form)
    if (evaluation.policy === null) {
      setNotice({ tone: 'danger', messageKey: 'admin.affiliatePolicy.notice.invalid' })
      return
    }
    const policy = evaluation.policy
    setSaving(true)
    setNotice(null)
    void (async () => {
      let result
      try {
        result = await ports.saveAffiliateBonusPolicy(policy, snapshot.revision)
      } catch {
        if (!aliveRef.current) return
        setSaving(false)
        setNotice({ tone: 'danger', messageKey: 'admin.affiliatePolicy.notice.saveFailed' })
        return
      }
      if (!aliveRef.current) return
      setSaving(false)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.affiliatePolicy.notice.saveSuccess' })
        await load(true)
        return
      }
      setNotice({
        tone: result.kind === 'conflict' ? 'warning' : 'danger',
        messageKey:
          result.kind === 'conflict'
            ? 'admin.affiliatePolicy.notice.conflict'
            : 'admin.affiliatePolicy.notice.saveFailed',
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
        result = await ports.resetAffiliateBonusPolicy(snapshot.revision)
      } catch {
        if (!aliveRef.current) return
        setSaving(false)
        setNotice({ tone: 'danger', messageKey: 'admin.affiliatePolicy.notice.resetFailed' })
        return
      }
      if (!aliveRef.current) return
      setSaving(false)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.affiliatePolicy.notice.resetSuccess' })
        await load(true)
        return
      }
      setNotice({
        tone: result.kind === 'conflict' ? 'warning' : 'danger',
        messageKey:
          result.kind === 'conflict'
            ? 'admin.affiliatePolicy.notice.conflict'
            : 'admin.affiliatePolicy.notice.resetFailed',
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
    save,
    askReset,
    cancelReset,
    confirmReset,
    reload,
  }
}
