import { useCallback, useEffect, useMemo, useState } from 'react'
import type { EcommerceQuotePort } from '../model/ports'
import type { DraftIssue } from '../model/rules'
import {
  canSubmit,
  clampCount,
  draftIssues,
  emptyReferences,
  unavailableQuote,
} from '../model/rules'
import type {
  EcommerceCreativeGroup,
  EcommerceDraft,
  EcommerceQuote,
  EcommerceReferenceMethod,
  EcommerceReferenceRef,
  EcommerceReferenceRole,
  EcommerceUrlParams,
} from '../model/types'

/**
 * 电商表单草稿：持有场景 / 参考素材 / 商品名 / 需求 / 投放市场 / 模型规格 / 创意项。
 * 校验与报价裁决走 model 纯函数；报价经端口读取，未接入时为未知占位（B-03）。
 * 本 hook 不碰 IO：端口方法由装配层注入。
 */
export interface EcommerceDraftApi {
  draft: EcommerceDraft
  issues: DraftIssue[]
  canSubmit: boolean
  quote: EcommerceQuote
  setScene: (id: string | null) => void
  setReferenceMethod: (method: EcommerceReferenceMethod) => void
  replaceReferences: (role: EcommerceReferenceRole, refs: EcommerceReferenceRef[]) => void
  setProductName: (name: string) => void
  togglePhrase: (phrase: string) => void
  setPrompt: (text: string) => void
  togglePlatform: (id: string) => void
  setLanguage: (id: string | null) => void
  toggleRegion: (id: string) => void
  setModel: (id: string | null) => void
  setRatio: (id: string | null) => void
  setClarity: (id: string | null) => void
  setCount: (value: number) => void
  toggleModelPhotos: () => void
  setCreative: (group: EcommerceCreativeGroup, value: string | null) => void
  resetDraft: () => void
}

function initialDraft(initialParams?: EcommerceUrlParams): EcommerceDraft {
  return {
    sceneId: null,
    references: emptyReferences(),
    referenceMethod: 'product',
    productName: '',
    phrases: [],
    prompt: '',
    platformIds: [],
    languageId: null,
    regionIds: [],
    modelId: initialParams?.imageModel ?? null,
    ratioId: null,
    clarityId: null,
    count: 1,
    modelPhotos: false,
    creative: {
      tone: null,
      fontStyle: null,
      colorRhythm: null,
      infoDensity: null,
      layout: null,
    },
  }
}

export function useEcommerceDraft(
  quotePort?: EcommerceQuotePort,
  initialParams?: EcommerceUrlParams,
  accountScope?: string,
): EcommerceDraftApi {
  const [draft, setDraft] = useState<EcommerceDraft>(() => initialDraft(initialParams))
  const [quote, setQuote] = useState<EcommerceQuote>(unavailableQuote())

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
  }, [quotePort, draft, accountScope])

  const setScene = useCallback((id: string | null) => {
    setDraft((prev) => ({ ...prev, sceneId: id }))
  }, [])

  const setReferenceMethod = useCallback((method: EcommerceReferenceMethod) => {
    setDraft((prev) => ({ ...prev, referenceMethod: method }))
  }, [])

  const replaceReferences = useCallback(
    (role: EcommerceReferenceRole, refs: EcommerceReferenceRef[]) => {
      setDraft((prev) => ({
        ...prev,
        references: prev.references.map((item) => (item.role === role ? { ...item, refs } : item)),
      }))
    },
    [],
  )

  const setProductName = useCallback((name: string) => {
    setDraft((prev) => ({ ...prev, productName: name }))
  }, [])

  const togglePhrase = useCallback((phrase: string) => {
    setDraft((prev) => ({
      ...prev,
      phrases: prev.phrases.includes(phrase)
        ? prev.phrases.filter((item) => item !== phrase)
        : [...prev.phrases, phrase],
    }))
  }, [])

  const setPrompt = useCallback((text: string) => {
    setDraft((prev) => ({ ...prev, prompt: text }))
  }, [])

  const togglePlatform = useCallback((id: string) => {
    setDraft((prev) => ({
      ...prev,
      platformIds: prev.platformIds.includes(id)
        ? prev.platformIds.filter((item) => item !== id)
        : [...prev.platformIds, id],
    }))
  }, [])

  const setLanguage = useCallback((id: string | null) => {
    setDraft((prev) => ({ ...prev, languageId: id }))
  }, [])

  const toggleRegion = useCallback((id: string) => {
    setDraft((prev) => ({
      ...prev,
      regionIds: prev.regionIds.includes(id)
        ? prev.regionIds.filter((item) => item !== id)
        : [...prev.regionIds, id],
    }))
  }, [])

  const setModel = useCallback((id: string | null) => {
    setDraft((prev) => ({ ...prev, modelId: id }))
  }, [])

  const setRatio = useCallback((id: string | null) => {
    setDraft((prev) => ({ ...prev, ratioId: id }))
  }, [])

  const setClarity = useCallback((id: string | null) => {
    setDraft((prev) => ({ ...prev, clarityId: id }))
  }, [])

  const setCount = useCallback((value: number) => {
    setDraft((prev) => ({ ...prev, count: clampCount(value) }))
  }, [])

  const toggleModelPhotos = useCallback(() => {
    setDraft((prev) => ({ ...prev, modelPhotos: !prev.modelPhotos }))
  }, [])

  const setCreative = useCallback((group: EcommerceCreativeGroup, value: string | null) => {
    setDraft((prev) => ({ ...prev, creative: { ...prev.creative, [group]: value } }))
  }, [])

  const resetDraft = useCallback(() => {
    setDraft(initialDraft())
  }, [])

  const issues = useMemo(() => draftIssues(draft), [draft])
  const submitReady = useMemo(() => canSubmit(draft, quote), [draft, quote])

  return {
    draft,
    issues,
    canSubmit: submitReady,
    quote,
    setScene,
    setReferenceMethod,
    replaceReferences,
    setProductName,
    togglePhrase,
    setPrompt,
    togglePlatform,
    setLanguage,
    toggleRegion,
    setModel,
    setRatio,
    setClarity,
    setCount,
    toggleModelPhotos,
    setCreative,
    resetDraft,
  }
}
