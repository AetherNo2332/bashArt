import { useCallback, useEffect, useState } from 'react'
import type { EcommerceCatalogPort } from '../model/ports'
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
 * 电商目录读模型：场景 / 平台 / 语言 / 地区 / 模型 / 比例 / 清晰度 / 创意选项 / 短语
 * 经端口读取，表单状态本地持有。目录端口未接入时各列表为空，页面仍完整渲染外壳与空态。
 *
 * 账号切换丢弃旧结果：以 `accountScope` 为依赖重拉；进行中的请求由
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
  /** 目录轴未接入（端口缺省）：目录类分区渲染外壳 / 占位。 */
  unavailable: boolean
  reload: () => void
}

export function useEcommerceCatalog(
  catalog?: EcommerceCatalogPort,
  accountScope?: string,
): EcommerceCatalogApi {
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
    if (!catalog) {
      setScenes([])
      setPlatforms([])
      setLanguages([])
      setRegions([])
      setModels([])
      setRatios([])
      setClarities([])
      setCreativeOptions([])
      setPhrases([])
      setError(null)
      setLoading(false)
      return
    }
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    Promise.all([
      catalog.listScenes(controller.signal),
      catalog.listPlatforms(controller.signal),
      catalog.listLanguages(controller.signal),
      catalog.listRegions(controller.signal),
      catalog.listModels(controller.signal),
      catalog.listRatios(controller.signal),
      catalog.listClarities(controller.signal),
      catalog.listCreativeOptions(controller.signal),
      catalog.listPhrases(controller.signal),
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
  }, [catalog, accountScope])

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
    unavailable: catalog === undefined,
    reload,
  }
}
