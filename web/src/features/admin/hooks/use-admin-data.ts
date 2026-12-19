import { useCallback, useEffect, useState } from 'react'
import type { AdminPorts } from '../model/ports'
import type {
  AdminConfig,
  AdminDataStatus,
  AdminListPage,
  AdminRow,
  AnalyticsLogQuery,
  AnalyticsOverview,
} from '../model/types'

/**
 * 配置对象数据投影：按注册表声明的端口方法经 `AdminPorts` 拉取数据。
 * 各来源独立兜底，单项缺失不拖垮整页；端口未接入时整体保持空态外壳。
 * 不直接 fetch / 持久化，不造假成功回执。
 */

export interface AdminConfigData {
  status: AdminDataStatus
  rows: AdminRow[]
  record: AdminRow | null
  overview: AnalyticsOverview | null
}

export interface AdminConfigDataController {
  data: AdminConfigData
  reload: () => void
}

const INITIAL: AdminConfigData = {
  status: 'loading',
  rows: [],
  record: null,
  overview: null,
}

type PortResult =
  | { kind: 'list'; page: AdminListPage<AdminRow> | null }
  | { kind: 'record'; row: AdminRow | null }
  | { kind: 'overview'; overview: AnalyticsOverview | null }

async function invokePort(
  config: AdminConfig,
  ports: AdminPorts,
  query: AnalyticsLogQuery,
): Promise<PortResult> {
  switch (config.port) {
    case 'getAnalyticsOverview':
      return { kind: 'overview', overview: await ports.getAnalyticsOverview() }
    case 'getEcommerceAgentConfig':
      return { kind: 'record', row: await ports.getEcommerceAgentConfig() }
    case 'getPolicySetting':
      return { kind: 'record', row: await ports.getPolicySetting(config.policyKey ?? config.id) }
    case 'listAnalyticsLogs':
      return { kind: 'list', page: await ports.listAnalyticsLogs(query) }
    default: {
      const method = ports[config.port as keyof AdminPorts] as
        | (() => Promise<AdminListPage<AdminRow> | null>)
        | undefined
      if (method === undefined) return { kind: 'list', page: null }
      return { kind: 'list', page: await method() }
    }
  }
}

export function useAdminConfigData(
  config: AdminConfig | undefined,
  ports: AdminPorts,
  query: AnalyticsLogQuery = { page: 1, status: null, model: null, user: null },
): AdminConfigDataController {
  const [data, setData] = useState<AdminConfigData>(INITIAL)
  const [reloadTick, setReloadTick] = useState(0)

  useEffect(() => {
    let alive = true
    if (config === undefined) {
      setData({ status: 'unavailable', rows: [], record: null, overview: null })
      return () => {
        alive = false
      }
    }
    setData(INITIAL)

    void (async () => {
      let result: PortResult | null
      try {
        result = await invokePort(config, ports, query)
      } catch {
        result = null
      }
      if (!alive) return

      if (result === null) {
        setData({ status: 'unavailable', rows: [], record: null, overview: null })
        return
      }
      if (result.kind === 'list') {
        setData({
          status: result.page === null ? 'unavailable' : 'ready',
          rows: result.page?.rows ?? [],
          record: null,
          overview: null,
        })
        return
      }
      if (result.kind === 'record') {
        setData({
          status: result.row === null ? 'unavailable' : 'ready',
          rows: [],
          record: result.row,
          overview: null,
        })
        return
      }
      setData({
        status: result.overview === null ? 'unavailable' : 'ready',
        rows: [],
        record: null,
        overview: result.overview,
      })
    })()

    return () => {
      alive = false
    }
  }, [config, ports, query.page, query.status, query.model, query.user, reloadTick])

  const reload = useCallback(() => {
    setReloadTick((tick) => tick + 1)
  }, [])

  return { data, reload }
}
