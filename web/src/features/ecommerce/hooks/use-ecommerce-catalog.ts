import { useCallback, useEffect, useState } from 'react'
import type { EcommercePorts } from '../model/ports'
import type {
  EcommerceClarityOption,
  EcommerceCreativeOption,
  EcommerceLanguageOption,
  EcommerceModelOption,
  EcommercePhraseOption,
  EcommercePlatformOption,
  EcommerceRatioOption,
  EcommerceRegionOption,
  EcommerceSceneOption,
} from '../model/types'

/**
 * 电商目录读模型：场景 / 平台 / 语言 / 地区 / 模型 / 比例 / 创意选项经端口读取，
 * 表单状态本地持有。后端未接入时各列表为空，页面仍完整渲染外壳与空态。
 *
 * 账号切换丢弃旧结果：以 `ports.accountScope` 为依赖重拉；进行中的请求由
 * AbortController 取消，旧回调不写新账号状态。
 */
export interface EcommerceCatalogApi {
  scenes: EcommerceSceneOption[]
  platforms: EcommercePlatformOption[]
  languages: EcommerceLanguageOption[]
  regions: EcommerceRegionOption[]
  models: EcommerceModelOption[]
  ratios: EcommerceRatioOption[]
  clarities: EcommerceClarityOption[]
  creativeOptions: EcommerceCreativeOption[]
  phrases: EcommercePhraseOption[]
  loading: boolean
  error: string | null
  reload: () => void
}

export function useEcommerceCatalog(ports: EcommercePorts): EcommerceCatalogApi {
  const [scenes, setScenes] = useState<EcommerceSceneOption[]>([])
  const [platforms, setPlatforms] = useState<EcommercePlatformOption[]>([])
  const [languages, setLanguages] = useState<EcommerceLanguageOption[]>([])
  const [regions, setRegions] = useState<EcommerceRegionOption[]>([])
  const [models, setModels] = useState<EcommerceModelOption[]>([])
  const [ratios, setRatios] = useState<EcommerceRatioOption[]>([])
  const [clarities, setClarities] = useState<EcommerceClarityOption[]>([])
  const [creativeOptions, setCreativeOptions] = useState<EcommerceCreativeOption[]>([])
  const [phrases, setPhrases] = useState<EcommercePhraseOption[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const reload = useCallback(() => {
    if (!ports.available) return
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    Promise.all([
      ports.catalog.listScenes(controller.signal),
      ports.catalog.listPlatforms(controller.signal),
      ports.catalog.listLanguages(controller.signal),
      ports.catalog.listRegions(controller.signal),
      ports.catalog.listModels(controller.signal),
      ports.catalog.listRatios(controller.signal),
      ports.catalog.listClarities(controller.signal),
      ports.catalog.listCreativeOptions(controller.signal),
      ports.catalog.listPhrases(controller.signal),
    ])
      .then(
        ([
          sceneList,
          platformList,
          languageList,
          regionList,
          modelList,
          ratioList,
          clarityList,
          creativeList,
          phraseList,
        ]) => {
          setScenes(sceneList)
          setPlatforms(platformList)
          setLanguages(languageList)
          setRegions(regionList)
          setModels(modelList)
          setRatios(ratioList)
          setClarities(clarityList)
          setCreativeOptions(creativeList)
          setPhrases(phraseList)
        },
      )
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

  return {
    scenes,
    platforms,
    languages,
    regions,
    models,
    ratios,
    clarities,
    creativeOptions,
    phrases,
    loading,
    error,
    reload,
  }
}
