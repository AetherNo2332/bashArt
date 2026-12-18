import { useCallback, useEffect, useState } from 'react'
import type { ShortplayPorts } from '../model/ports'
import type {
  LanguageOption,
  ModelSlotOption,
  ReferenceSchemeOption,
  StyleOption,
} from '../model/types'

/**
 * 目录词表读模型：风格 / 语言 / 参考方案 / 模型槽位经端口读取。
 * 目录归后端（B-03 模型目录 / B-06 业务域合同），本域只消费；未接入时各列表为空。
 */
export interface ShortplayVocabApi {
  styles: StyleOption[]
  languages: LanguageOption[]
  schemes: ReferenceSchemeOption[]
  modelSlots: ModelSlotOption[]
  loading: boolean
  error: string | null
  reload: () => void
}

export function useShortplayVocab(ports: ShortplayPorts): ShortplayVocabApi {
  const [styles, setStyles] = useState<StyleOption[]>([])
  const [languages, setLanguages] = useState<LanguageOption[]>([])
  const [schemes, setSchemes] = useState<ReferenceSchemeOption[]>([])
  const [modelSlots, setModelSlots] = useState<ModelSlotOption[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const reload = useCallback(() => {
    if (!ports.available) return
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    Promise.all([
      ports.vocab.listStyles(controller.signal),
      ports.vocab.listLanguages(controller.signal),
      ports.vocab.listReferenceSchemes(controller.signal),
      ports.vocab.listModelSlots(controller.signal),
    ])
      .then(([styleList, languageList, schemeList, slotList]) => {
        setStyles(styleList)
        setLanguages(languageList)
        setSchemes(schemeList)
        setModelSlots(slotList)
      })
      .catch((reason: unknown) => {
        if (controller.signal.aborted) return
        setError(reason instanceof Error ? reason.message : null)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [ports])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  return { styles, languages, schemes, modelSlots, loading, error, reload }
}
