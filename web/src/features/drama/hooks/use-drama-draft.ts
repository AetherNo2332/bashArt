import { useCallback, useEffect, useMemo, useState } from 'react'
import type {
  CreateProjectResult,
  DramaModelCatalogPort,
  DramaProjectCommandPort,
  DramaQuotePort,
  SaveDraftResult,
} from '../model/ports'
import type { DraftIssue } from '../model/rules'
import { canCreate, draftIssues, initialDraft, unavailableQuote } from '../model/rules'
import type { DramaDraft, DramaQuote, ModelOption } from '../model/types'

/**
 * 新建项目表单草稿：持有原文 / 分集 / 制作配置 / 审阅方式。
 * 校验与报价裁决走 model 纯函数；模型目录与报价经对应读轴读取，未接入时为未知占位
 * （B-03）。本 hook 不碰 IO：端口方法由装配层按轴注入。
 */
export interface DramaDraftApi {
  draft: DramaDraft
  issues: DraftIssue[]
  canCreate: boolean
  quote: DramaQuote
  models: ModelOption[]
  /** 模型目录轴是否接入；未接入时 models 为空、模型选择禁用。 */
  modelsAvailable: boolean
  /** 报价轴是否接入；未接入时报价为未知占位、canCreate 为 false。 */
  quoteAvailable: boolean
  /** 项目命令轴是否接入；未接入时提交 / 存草稿返回 unavailable。 */
  commandAvailable: boolean
  setDraft: (patch: Partial<DramaDraft>) => void
  setModel: (id: string | null) => void
  toggleChapter: (chapterId: string) => void
  submit: () => Promise<CreateProjectResult>
  saveDraft: () => Promise<SaveDraftResult>
}

export function useDramaDraft(
  modelCatalog?: DramaModelCatalogPort,
  quote?: DramaQuotePort,
  projectCommand?: DramaProjectCommandPort,
): DramaDraftApi {
  const [draft, setDraftState] = useState<DramaDraft>(() => initialDraft())
  const [quoteState, setQuote] = useState<DramaQuote>(unavailableQuote())
  const [models, setModels] = useState<ModelOption[]>([])

  useEffect(() => {
    if (!modelCatalog) {
      setModels([])
      return
    }
    modelCatalog
      .listModels()
      .then(setModels)
      .catch(() => undefined)
  }, [modelCatalog])

  useEffect(() => {
    if (!quote) {
      setQuote(unavailableQuote())
      return
    }
    const controller = new AbortController()
    quote
      .estimateQuote(draft)
      .then((result) => {
        if (!controller.signal.aborted) setQuote(result)
      })
      .catch(() => {
        if (!controller.signal.aborted) setQuote(unavailableQuote())
      })
    return () => controller.abort()
  }, [quote, draft])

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

  const submit = useCallback(async (): Promise<CreateProjectResult> => {
    if (!projectCommand) return { ok: false, reason: 'unavailable' }
    try {
      return await projectCommand.createProject(draft)
    } catch {
      return { ok: false, reason: 'unknown' }
    }
  }, [projectCommand, draft])

  const saveDraft = useCallback(async (): Promise<SaveDraftResult> => {
    if (!projectCommand) return { ok: false, reason: 'unavailable' }
    try {
      return await projectCommand.saveDraft(draft)
    } catch {
      return { ok: false, reason: 'unknown' }
    }
  }, [projectCommand, draft])

  const issues = useMemo(() => draftIssues(draft), [draft])
  const ready = useMemo(() => canCreate(draft, quoteState), [draft, quoteState])

  return {
    draft,
    issues,
    canCreate: ready,
    quote: quoteState,
    models,
    modelsAvailable: modelCatalog != null,
    quoteAvailable: quote != null,
    commandAvailable: projectCommand != null,
    setDraft,
    setModel,
    toggleChapter,
    submit,
    saveDraft,
  }
}
