import { useCallback, useEffect, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useLeaveGuard } from '@/shared/hooks/use-leave-guard'
import type { AdminPorts } from '../model/ports'
import {
  draftFromView,
  evaluateSlotDraft,
  isSlotDirty,
  slotCapabilities,
  slotFor,
  type ModelDefaultFieldError,
} from '../model/model-defaults-form'
import type { AdminModelDefaultSlot, AdminModelDefaultsView } from '../model/types'

/** 系统默认模型页 Notice 描述符；文案在渲染期经 t(messageKey, params) 求值，不落译文。 */
export interface ModelDefaultsNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  params?: Record<string, string>
  /** 分类化后端原因（可选），附在译文后展示。 */
  detail?: string
}

type LoadStatus = 'loading' | 'ready' | 'unavailable'

export interface ModelDefaultsController {
  status: LoadStatus
  view: AdminModelDefaultsView | null
  slots: AdminModelDefaultSlot[]
  draft: Record<string, string>
  dirtyCapabilities: string[]
  dirty: boolean
  errors: Record<string, ModelDefaultFieldError>
  savingCapability: string | null
  notice: ModelDefaultsNotice | null
  patch: (capability: string, modelId: string) => void
  save: (capability: string) => void
  reload: () => void
}

/**
 * 系统默认模型管理面 hook：
 *
 * - 读轴：ports.getModelDefaults() 拉 system 已存默认 + 模型候选；未接通 / 失败落 unavailable，
 *   不把「读不到」当成「全部未设置」；
 * - 槽位：由 model 层从两者派生（不手写 capability 清单），草稿逐槽位与基线比对出 dirty；
 * - 校验：提交前用 evaluateSlotDraft 拒绝空值 / 越界候选，非法草稿不发请求；
 * - 写轴：逐槽位按该槽位 revision 做 CAS，冲突按分类 kind 落 Notice，成功后重读基线。
 */
export function useModelDefaults(ports: AdminPorts): ModelDefaultsController {
  const [status, setStatus] = useState<LoadStatus>('loading')
  const [view, setView] = useState<AdminModelDefaultsView | null>(null)
  const [draft, setDraft] = useState<Record<string, string>>({})
  const [savingCapability, setSavingCapability] = useState<string | null>(null)
  const [notice, setNotice] = useState<ModelDefaultsNotice | null>(null)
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
      let next: AdminModelDefaultsView | null
      try {
        next = await ports.getModelDefaults()
      } catch {
        if (!aliveRef.current) return
        setView(null)
        setStatus('unavailable')
        return
      }
      if (!aliveRef.current) return
      if (next === null) {
        setView(null)
        setStatus('unavailable')
        return
      }
      setView(next)
      setDraft(draftFromView(next))
      setStatus('ready')
    },
    [ports],
  )

  useEffect(() => {
    void load(false)
  }, [load])

  const slots = view === null ? [] : slotCapabilities(view).map((capability) => slotFor(view, capability))

  const dirtyCapabilities =
    view === null
      ? []
      : slots
          .filter((slot) => isSlotDirty(view, slot.capability, draft[slot.capability] ?? ''))
          .map((slot) => slot.capability)

  const dirty = dirtyCapabilities.length > 0
  useLeaveGuard(dirty)

  const errors: Record<string, ModelDefaultFieldError> = {}
  if (view !== null) {
    for (const capability of dirtyCapabilities) {
      const error = evaluateSlotDraft(view, capability, draft[capability] ?? '')
      if (error !== null) errors[capability] = error
    }
  }

  const patch = useCallback((capability: string, modelId: string) => {
    setDraft((current) => ({ ...current, [capability]: modelId }))
  }, [])

  const save = useCallback(
    (capability: string) => {
      if (view === null || savingCapability !== null) return
      const value = draft[capability] ?? ''
      const error = evaluateSlotDraft(view, capability, value)
      if (error !== null) {
        setNotice({ tone: 'danger', messageKey: 'admin.modelDefaults.notice.invalid' })
        return
      }
      const expectedRevision = slotFor(view, capability).revision
      setSavingCapability(capability)
      setNotice(null)
      void (async () => {
        let result
        try {
          result = await ports.saveModelDefault(capability, value, expectedRevision)
        } catch {
          if (!aliveRef.current) return
          setSavingCapability(null)
          setNotice({ tone: 'danger', messageKey: 'admin.modelDefaults.notice.saveFailed' })
          return
        }
        if (!aliveRef.current) return
        setSavingCapability(null)
        if (result.ok) {
          const option = view.options.find((item) => item.id === value)
          setNotice({
            tone: 'info',
            messageKey: 'admin.modelDefaults.notice.saveSuccess',
            params: {
              capability,
              model: option === undefined ? value : option.name || option.code || value,
            },
          })
          await load(true)
          return
        }
        setNotice({
          tone: result.kind === 'conflict' ? 'warning' : 'danger',
          messageKey:
            result.kind === 'conflict'
              ? 'admin.modelDefaults.notice.conflict'
              : 'admin.modelDefaults.notice.saveFailed',
          detail: result.message,
        })
      })()
    },
    [draft, load, ports, savingCapability, view],
  )

  const reload = useCallback(() => {
    void load(false)
  }, [load])

  return {
    status,
    view,
    slots,
    draft,
    dirtyCapabilities,
    dirty,
    errors,
    savingCapability,
    notice,
    patch,
    save,
    reload,
  }
}
