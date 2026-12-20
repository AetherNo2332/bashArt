import { useCallback, useEffect, useState } from 'react'
import type { CreationPorts } from '../model/ports'
import type {
  CreationMode,
  ModelOption,
  QuoteEstimate,
  ReferenceItem,
} from '../model/types'
import { CREATION_MODES, unavailableQuote } from '../model/session'

interface ComposerCatalog {
  modes: CreationMode[]
  models: Partial<Record<CreationMode, ModelOption[]>>
}

const EMPTY_CATALOG: ComposerCatalog = { modes: [], models: {} }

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
  /** 来自 CreationPorts.listModels(mode) 的真实候选；空数组时控件不显示。 */
  models: readonly ModelOption[]
  /** 至少有真实模型候选的模式；空数组时模式选择不显示。 */
  modes: readonly CreationMode[]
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
  const [catalog, setCatalog] = useState<ComposerCatalog>(EMPTY_CATALOG)

  const addReference = useCallback((reference: ReferenceItem) => {
    setReferences((prev) => [...prev, reference])
  }, [])

  const removeReference = useCallback((id: string) => {
    setReferences((prev) => prev.filter((item) => item.id !== id))
  }, [])

  // 模式与模型候选只从 capability 端口读取；端口未接通 / 失败时保持空候选，不内置假目录。
  useEffect(() => {
    let alive = true
    if (!ports.available) {
      setCatalog(EMPTY_CATALOG)
      return () => {
        alive = false
      }
    }
    void Promise.all(
      CREATION_MODES.map(async (candidate) => {
        try {
          return [candidate, await ports.listModels(candidate)] as const
        } catch {
          return [candidate, [] as ModelOption[]] as const
        }
      }),
    )
      .then((entries) => {
        if (!alive) return
        const models: Partial<Record<CreationMode, ModelOption[]>> = {}
        const modes: CreationMode[] = []
        for (const [candidate, list] of entries) {
          models[candidate] = list
          if (list.length > 0) modes.push(candidate)
        }
        setCatalog({ modes, models })
      })
      .catch(() => {
        if (alive) setCatalog(EMPTY_CATALOG)
      })
    return () => {
      alive = false
    }
  }, [ports])

  // 当前模式 / 模型被目录移除时回到真实候选；没有候选时不保留悬空 id。
  useEffect(() => {
    if (catalog.modes.length === 0) {
      if (modelId !== null) setModelId(null)
      return
    }
    if (!catalog.modes.includes(mode)) {
      setMode(catalog.modes[0]!)
      return
    }
    const list = catalog.models[mode] ?? []
    if (modelId === null || !list.some((item) => item.id === modelId)) {
      setModelId(list[0]?.id ?? null)
    }
  }, [catalog, mode, modelId])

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
    models: catalog.models[mode] ?? [],
    modes: catalog.modes,
    setMode,
    setModelId,
    addReference,
    removeReference,
    setCount,
    setRatio,
  }
}
