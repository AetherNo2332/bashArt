import { useCallback, useEffect, useState } from 'react'
import type { CreationPorts } from '../model/ports'
import type {
  CreationMode,
  QuoteEstimate,
  ReferenceItem,
} from '../model/types'
import { unavailableQuote } from '../model/session'

/**
 * 底部 composer 状态：模式 / 模型 / 参考槽位 / 生成设置 + 报价预估占位。
 * 纯本地态持有；取数（模型目录、报价）经端口注入，未接入时回退空态与不可用估算。
 */
export interface ComposerState {
  mode: CreationMode
  modelId: string | null
  references: ReferenceItem[]
  count: number
  ratio: string | null
  quote: QuoteEstimate
  setMode: (mode: CreationMode) => void
  setModelId: (id: string | null) => void
  addReference: (reference: ReferenceItem) => void
  removeReference: (id: string) => void
  setCount: (count: number) => void
  setRatio: (ratio: string | null) => void
}

export function useComposer(ports: CreationPorts): ComposerState {
  const [mode, setMode] = useState<CreationMode>('image')
  const [modelId, setModelId] = useState<string | null>(null)
  const [references, setReferences] = useState<ReferenceItem[]>([])
  const [count, setCount] = useState(1)
  const [ratio, setRatio] = useState<string | null>(null)
  const [quote, setQuote] = useState<QuoteEstimate>(unavailableQuote())

  const addReference = useCallback((reference: ReferenceItem) => {
    setReferences((prev) => [...prev, reference])
  }, [])

  const removeReference = useCallback((id: string) => {
    setReferences((prev) => prev.filter((item) => item.id !== id))
  }, [])

  // 报价预估：端口未接入或失败时回到不可用占位，不展示假积分。
  useEffect(() => {
    let alive = true
    void ports
      .estimateQuote({ mode, prompt: '', modelId, references, count, ratio })
      .then((estimate) => {
        if (alive) setQuote(estimate)
      })
      .catch(() => {
        if (alive) setQuote(unavailableQuote())
      })
    return () => {
      alive = false
    }
  }, [ports, mode, modelId, references, count, ratio])

  return {
    mode,
    modelId,
    references,
    count,
    ratio,
    quote,
    setMode,
    setModelId,
    addReference,
    removeReference,
    setCount,
    setRatio,
  }
}
