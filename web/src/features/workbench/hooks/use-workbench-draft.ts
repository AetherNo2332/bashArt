import { useCallback, useEffect, useMemo, useState } from 'react'
import type { WorkbenchQuotePort } from '../model/ports'
import type { DraftIssue } from '../model/rules'
import {
  canSubmit,
  clampCount,
  draftIssues,
  emptySlots,
  mentionToken,
  unavailableQuote,
} from '../model/rules'
import type {
  WorkbenchDraft,
  WorkbenchKind,
  WorkbenchQuote,
  WorkbenchSlotKind,
  WorkbenchSlotRef,
} from '../model/types'

/**
 * 工作台表单草稿：持有场景 / 提示词 / 槽位 / 模型 / 规格 / 数量 / 开关。
 * 校验与报价裁决走 model 纯函数；报价经端口读取，未接入时为未知占位（B-03）。
 * 本 hook 不碰 IO：端口方法由装配层注入。
 */
export interface WorkbenchDraftApi {
  draft: WorkbenchDraft
  issues: DraftIssue[]
  canSubmit: boolean
  quote: WorkbenchQuote
  setScene: (id: string | null) => void
  setPrompt: (text: string) => void
  setModel: (id: string | null) => void
  setSpec: (id: string | null) => void
  setCount: (value: number) => void
  toggleAudio: () => void
  toggleWatermark: () => void
  replaceSlotRefs: (slotKind: WorkbenchSlotKind, refs: WorkbenchSlotRef[]) => void
  insertMention: (ref: WorkbenchSlotRef) => void
}

function initialDraft(kind: WorkbenchKind): WorkbenchDraft {
  return {
    kind,
    sceneId: null,
    prompt: '',
    slots: emptySlots(kind),
    modelId: null,
    specId: null,
    count: 1,
    audio: false,
    watermark: false,
  }
}

export function useWorkbenchDraft(
  ports: { quote?: WorkbenchQuotePort; accountScope?: string },
  kind: WorkbenchKind,
): WorkbenchDraftApi {
  const quotePort = ports.quote
  const accountScope = ports.accountScope
  const [draft, setDraft] = useState<WorkbenchDraft>(() => initialDraft(kind))
  const [quote, setQuote] = useState<WorkbenchQuote>(unavailableQuote())

  useEffect(() => {
    if (!quotePort) {
      setQuote(unavailableQuote())
      return
    }
    const controller = new AbortController()
    quotePort
      .quote(draft, controller.signal)
      .then((result) => {
        if (!controller.signal.aborted) setQuote(result)
      })
      .catch(() => {
        if (!controller.signal.aborted) setQuote(unavailableQuote())
      })
    return () => controller.abort()
  }, [quotePort, accountScope, draft])

  const setScene = useCallback((id: string | null) => {
    setDraft((prev) => ({ ...prev, sceneId: id }))
  }, [])

  const setPrompt = useCallback((text: string) => {
    setDraft((prev) => ({ ...prev, prompt: text }))
  }, [])

  const setModel = useCallback((id: string | null) => {
    setDraft((prev) => ({ ...prev, modelId: id }))
  }, [])

  const setSpec = useCallback((id: string | null) => {
    setDraft((prev) => ({ ...prev, specId: id }))
  }, [])

  const setCount = useCallback(
    (value: number) => {
      setDraft((prev) => ({ ...prev, count: clampCount(prev.kind, value) }))
    },
    [],
  )

  const toggleAudio = useCallback(() => {
    setDraft((prev) => ({ ...prev, audio: !prev.audio }))
  }, [])

  const toggleWatermark = useCallback(() => {
    setDraft((prev) => ({ ...prev, watermark: !prev.watermark }))
  }, [])

  const replaceSlotRefs = useCallback((slotKind: WorkbenchSlotKind, refs: WorkbenchSlotRef[]) => {
    setDraft((prev) => ({
      ...prev,
      slots: prev.slots.map((slot) => (slot.kind === slotKind ? { ...slot, refs } : slot)),
    }))
  }, [])

  const insertMention = useCallback((ref: WorkbenchSlotRef) => {
    setDraft((prev) => {
      const token = mentionToken(ref)
      const prefix = prev.prompt.trim() === '' ? '' : `${prev.prompt.trim()} `
      return { ...prev, prompt: `${prefix}${token} ` }
    })
  }, [])

  const issues = useMemo(() => draftIssues(draft), [draft])
  const submitReady = useMemo(() => canSubmit(draft, quote), [draft, quote])

  return {
    draft,
    issues,
    canSubmit: submitReady,
    quote,
    setScene,
    setPrompt,
    setModel,
    setSpec,
    setCount,
    toggleAudio,
    toggleWatermark,
    replaceSlotRefs,
    insertMention,
  }
}
