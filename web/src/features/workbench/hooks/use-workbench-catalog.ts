import { useCallback, useEffect, useState } from 'react'
import type { WorkbenchCatalogPort } from '../model/ports'
import type {
  WorkbenchCategory,
  WorkbenchKind,
  WorkbenchModelOption,
  WorkbenchPromptPreset,
  WorkbenchScene,
  WorkbenchSpecOption,
} from '../model/types'

/**
 * 工作台目录读模型：场景分类 / 场景卡片 / 模型 / 规格 / 提示词预设经端口读取，
 * 表单状态本地持有。目录轴未接入时各列表为空，页面仍完整渲染外壳与空态。
 *
 * 账号切换丢弃旧结果：以 `accountScope` 为依赖重拉；进行中的请求由
 * AbortController 取消，旧回调不写新账号状态。
 */
export interface WorkbenchCatalogApi {
  categories: WorkbenchCategory[]
  scenes: WorkbenchScene[]
  models: WorkbenchModelOption[]
  specs: WorkbenchSpecOption[]
  presets: WorkbenchPromptPreset[]
  loading: boolean
  error: string | null
  /** 目录轴是否接入（缺省端口 = 不可用）。 */
  available: boolean
  reload: () => void
}

export function useWorkbenchCatalog(
  ports: { catalog?: WorkbenchCatalogPort; accountScope?: string },
  kind: WorkbenchKind,
): WorkbenchCatalogApi {
  const catalog = ports.catalog
  const accountScope = ports.accountScope

  const [categories, setCategories] = useState<WorkbenchCategory[]>([])
  const [scenes, setScenes] = useState<WorkbenchScene[]>([])
  const [models, setModels] = useState<WorkbenchModelOption[]>([])
  const [specs, setSpecs] = useState<WorkbenchSpecOption[]>([])
  const [presets, setPresets] = useState<WorkbenchPromptPreset[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const reload = useCallback(() => {
    if (!catalog) {
      setError(null)
      return
    }
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    Promise.all([
      catalog.listCategories(controller.signal),
      catalog.listScenes(controller.signal),
      catalog.listModels(kind, controller.signal),
      catalog.listSpecs(kind, controller.signal),
      catalog.listPresets(kind, controller.signal),
    ])
      .then(([categoryList, sceneList, modelList, specList, presetList]) => {
        setCategories(categoryList)
        setScenes(sceneList)
        setModels(modelList)
        setSpecs(specList)
        setPresets(presetList)
      })
      .catch((reason: unknown) => {
        if (controller.signal.aborted) return
        setError(reason instanceof Error ? reason.message : null)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [catalog, kind, accountScope])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  return {
    categories,
    scenes,
    models,
    specs,
    presets,
    loading,
    error,
    available: catalog !== undefined,
    reload,
  }
}
