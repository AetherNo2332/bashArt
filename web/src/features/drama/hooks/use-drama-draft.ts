import { useCallback, useEffect, useMemo, useState } from 'react'
import type { DramaPorts } from '../model/ports'
import type { DraftIssue } from '../model/rules'
import { canCreate, draftIssues, initialDraft, unavailableQuote } from '../model/rules'
import type { DramaDraft, DramaQuote, ModelOption } from '../model/types'

/**
 * 新建项目表单草稿：持有原文 / 分集 / 制作配置 / 审阅方式。
 * 校验与报价裁决走 model 纯函数；报价与模型目录经端口读取，未接入时为未知占位
 * （B-03）。本 hook 不碰 IO：端口方法由装配层注入。
 */
export interface DramaDraftApi {
  draft: DramaDraft
  issues: DraftIssue[]
  canCreate: boolean
  quote: DramaQuote
  models: ModelOption[]
  setDraft: (patch: Partial<DramaDraft>) => void
  setModel: (id: string | null) => void
  toggleChapter: (chapterId: string) => void
  submit: () => Promise<{ projectId: string } | null>
  saveDraft: () => Promise<boolean>
  unavailable: boolean
}

export function useDramaDraft(ports: DramaPorts): DramaDraftApi {
  const [draft, setDraftState] = useState<DramaDraft>(() => initialDraft())
  const [quote, setQuote] = useState<DramaQuote>(unavailableQuote())
  const [models, setModels] = useState<ModelOption[]>([])

  useEffect(() => {
    if (!ports.available) {
      setModels([])
      return
    }
    ports
      .listModels()
      .then(setModels)
      .catch(() => undefined)
  }, [ports])

  useEffect(() => {
    if (!ports.available) {
      setQuote(unavailableQuote())
      return
    }
    const controller = new AbortController()
    ports
      .estimateQuote(draft)
      .then((result) => {
        if (!controller.signal.aborted) setQuote(result)
      })
      .catch(() => {
        if (!controller.signal.aborted) setQuote(unavailableQuote())
      })
    return () => controller.abort()
  }, [ports, draft])

  const setDraft = useCallback((patch: Partial<DramaDraft>) => {
    setDraftState((prev) => ({ ...prev, ...patch }))
  }, [])

  const setModel = useCallback((id: string | null) => {
    setDraftState((prev) => ({ ...prev, modelId: id }))
  }, [])

  const toggleChapter = useCallback((chapterId: string) => {
    setDraftState((prev) => {
      const selected = prev.selectedChapterIds.includes(chapterId)
      return {
        ...prev,
        selectedChapterIds: selected
          ? prev.selectedChapterIds.filter((id) => id !== chapterId)
          : [...prev.selectedChapterIds, chapterId],
      }
    })
  }, [])

  const submit = useCallback(async (): Promise<{ projectId: string } | null> => {
    if (!ports.available) return null
    return ports.createProject(draft)
  }, [ports, draft])

  const saveDraft = useCallback(async (): Promise<boolean> => {
    if (!ports.available) return false
    return ports.saveDraft(draft)
  }, [ports, draft])

  const issues = useMemo(() => draftIssues(draft), [draft])
  const ready = useMemo(() => canCreate(draft, quote), [draft, quote])

  return {
    draft,
    issues,
    canCreate: ready,
    quote,
    models,
    setDraft,
    setModel,
    toggleChapter,
    submit,
    saveDraft,
    unavailable: !ports.available,
  }
}
