import { useCallback, useEffect, useState } from 'react'
import type { AssetsPorts } from '../model/ports'
import type { ExternalAssetItem, ExternalAssetSource } from '../model/types'

/**
 * 外部素材源（Eagle 等第三方本地服务）：由 app 注入外部源端口，本域只消费。
 * 端口未接入时 `enabled=false`，页面渲染占位外壳与缺口文案。
 */
export interface ExternalSourceApi {
  sources: ExternalAssetSource[]
  items: ExternalAssetItem[]
  activeSourceId: string | null
  enabled: boolean
  selectSource: (id: string) => void
  reload: () => void
}

export function useExternalSource(ports: AssetsPorts): ExternalSourceApi {
  const [sources, setSources] = useState<ExternalAssetSource[]>([])
  const [items, setItems] = useState<ExternalAssetItem[]>([])
  const [activeSourceId, setActiveSourceId] = useState<string | null>(null)
  const port = ports.external

  const loadSources = useCallback(() => {
    if (port === null) return
    const controller = new AbortController()
    port
      .listSources(controller.signal)
      .then(setSources)
      .catch(() => setSources([]))
    return () => controller.abort()
  }, [port])

  useEffect(() => {
    const dispose = loadSources()
    return dispose ?? undefined
  }, [loadSources])

  useEffect(() => {
    if (port === null || activeSourceId === null) {
      setItems([])
      return
    }
    const controller = new AbortController()
    port
      .listItems(activeSourceId, controller.signal)
      .then(setItems)
      .catch(() => setItems([]))
    return () => controller.abort()
  }, [port, activeSourceId])

  const selectSource = useCallback((id: string) => setActiveSourceId(id), [])
  const reload = useCallback(() => loadSources(), [loadSources])

  return { sources, items, activeSourceId, enabled: port !== null, selectSource, reload }
}
