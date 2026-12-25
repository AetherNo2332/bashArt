import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useLeaveGuard } from '@/shared/hooks/use-leave-guard'
import type { AdminPorts } from '../model/ports'
import {
  INTERCEPTION_MAX_RULES,
  emptyRuleDraft,
  evaluateForm,
  formFromRow,
  isFormDirty,
  previewInterception,
  type InterceptionFormErrors,
  type InterceptionPreview,
  type InterceptionRuleDraft,
  type ResponseInterceptionForm,
} from '../model/response-interception-form'
import type { AdminRow } from '../model/types'

/** 响应拦截页 Notice 描述符；文案在渲染期经 t(messageKey) 求值，不落译文。 */
export interface ResponseInterceptionNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  /** 分类化后端原因（可选），附在译文后展示。 */
  detail?: string
}

const NO_ERRORS: InterceptionFormErrors = { tooManyRules: false, rules: {} }

export interface ResponseInterceptionController {
  /** 草稿；读轴未到达前为 null（页面据此渲染空态）。 */
  form: ResponseInterceptionForm | null
  revision: number | null
  dirty: boolean
  canSave: boolean
  canAddRule: boolean
  errors: InterceptionFormErrors
  sample: string
  preview: InterceptionPreview
  saving: boolean
  notice: ResponseInterceptionNotice | null
  patchEnabled: (next: boolean) => void
  addRule: () => void
  patchRule: (index: number, key: keyof InterceptionRuleDraft, value: string) => void
  removeRule: (index: number) => void
  patchSample: (text: string) => void
  save: () => void
  discard: () => void
  reload: () => void
}

/**
 * 模型响应拦截管理面 hook：
 *
 * - 读轴：策略行由外壳按注册表的 `getPolicySetting` 取到后传入（`record`），
 *   未到达 / 不可用时 `form` 为 null，页面保持空态，不把「读不到」当成「没有规则」；
 * - 草稿：规则行数组与基线逐行比对出 dirty（顺序敏感，规则是有序的）；
 * - 校验：提交前用 evaluateForm 按后端口径求值，非法草稿不发请求；
 * - 写轴：按行内 revision 做 `expected_revision` CAS，冲突按分类 kind 落 Notice，成功后重读基线。
 * 响应拦截没有后端重置端点，故「撤销修改」只在本地回到最近一次读到的基线。
 */
export function useResponseInterception(
  ports: AdminPorts,
  scope: string,
  record: AdminRow | null,
  onReload: () => void,
): ResponseInterceptionController {
  const baseline = useMemo(() => (record === null ? null : formFromRow(record)), [record])
  const [form, setForm] = useState<ResponseInterceptionForm | null>(null)
  const [sample, setSample] = useState('')
  const [saving, setSaving] = useState(false)
  const [notice, setNotice] = useState<ResponseInterceptionNotice | null>(null)
  const aliveRef = useRef(true)
  const reloadRef = useRef(onReload)

  useEffect(() => {
    reloadRef.current = onReload
  }, [onReload])

  useEffect(() => {
    // StrictMode 会挂载 → 清理 → 再挂载：每次挂载都要复位存活标记，
    // 否则首次清理置 false 后异步写轴结果全被丢弃。
    aliveRef.current = true
    return () => {
      aliveRef.current = false
    }
  }, [])

  // 基线变了（首次读到 / 保存后重读）才回填草稿；重读期间 record 暂时为 null 时保留当前草稿，
  // 避免保存成功后页面闪回空态或把已保存的改动当成脏草稿。
  useEffect(() => {
    if (baseline !== null) setForm(baseline)
  }, [baseline])

  const dirty = baseline !== null && form !== null && isFormDirty(baseline, form)
  useLeaveGuard(dirty)

  const errors = form === null ? NO_ERRORS : evaluateForm(form).errors
  const preview = previewInterception(form ?? { enabled: false, rules: [] }, sample)
  const revision = record !== null && typeof record['revision'] === 'number' ? (record['revision'] as number) : null

  const patchEnabled = useCallback((next: boolean) => {
    setForm((current) => (current === null ? current : { ...current, enabled: next }))
  }, [])

  const addRule = useCallback(() => {
    setForm((current) =>
      current === null || current.rules.length >= INTERCEPTION_MAX_RULES
        ? current
        : { ...current, rules: [...current.rules, emptyRuleDraft()] },
    )
  }, [])

  const patchRule = useCallback(
    (index: number, key: keyof InterceptionRuleDraft, value: string) => {
      setForm((current) =>
        current === null
          ? current
          : {
              ...current,
              rules: current.rules.map((rule, i) => (i === index ? { ...rule, [key]: value } : rule)),
            },
      )
    },
    [],
  )

  const removeRule = useCallback((index: number) => {
    setForm((current) =>
      current === null ? current : { ...current, rules: current.rules.filter((_, i) => i !== index) },
    )
  }, [])

  const patchSample = useCallback((text: string) => setSample(text), [])

  const discard = useCallback(() => {
    if (baseline === null) return
    setForm(baseline)
    setNotice(null)
  }, [baseline])

  const reload = useCallback(() => {
    setNotice(null)
    reloadRef.current()
  }, [])

  const save = useCallback(() => {
    if (form === null || record === null || saving) return
    const evaluation = evaluateForm(form)
    if (evaluation.row === null) {
      setNotice({ tone: 'danger', messageKey: 'admin.responseInterception.notice.invalid' })
      return
    }
    const row = evaluation.row
    const expectedRevision =
      typeof record['revision'] === 'number' ? (record['revision'] as number) : undefined
    setSaving(true)
    setNotice(null)
    void (async () => {
      let result
      try {
        result = await ports.savePolicySetting(scope, row, expectedRevision)
      } catch {
        if (!aliveRef.current) return
        setSaving(false)
        setNotice({ tone: 'danger', messageKey: 'admin.responseInterception.notice.saveFailed' })
        return
      }
      if (!aliveRef.current) return
      setSaving(false)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.responseInterception.notice.saveSuccess' })
        reloadRef.current()
        return
      }
      setNotice({
        tone: result.kind === 'conflict' ? 'warning' : 'danger',
        messageKey:
          result.kind === 'conflict'
            ? 'admin.responseInterception.notice.conflict'
            : 'admin.responseInterception.notice.saveFailed',
        detail: result.message,
      })
    })()
  }, [form, ports, record, saving, scope])

  return {
    form,
    revision,
    dirty,
    canSave: form !== null && record !== null && !saving,
    canAddRule: form !== null && form.rules.length < INTERCEPTION_MAX_RULES,
    errors,
    sample,
    preview,
    saving,
    notice,
    patchEnabled,
    addRule,
    patchRule,
    removeRule,
    patchSample,
    save,
    discard,
    reload,
  }
}
