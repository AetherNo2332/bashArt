import { useEffect, useState } from 'react'
import { emptyLogQuery } from '../model/log-query'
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
  page: number
  /** 当前筛选条件下的真实总数（分页控件据此算总页数；未接通 / 失败为 0）。 */
  total: number
  /** 手动重拉父列表；写操作成功后调用。回退数据可缺省。 */
  reload?: () => void
}

export type AdminConfigDataController = AdminConfigData & { reload: () => void }

const INITIAL: AdminConfigData = {
  status: 'loading',
  rows: [],
  record: null,
  overview: null,
  page: 1,
  total: 0,
}

const DEFAULT_LOG_QUERY: AnalyticsLogQuery = emptyLogQuery()

type PortResult =
  | { kind: 'list'; page: AdminListPage<AdminRow> | null }
  | { kind: 'record'; row: AdminRow | null }
  | { kind: 'overview'; overview: AnalyticsOverview | null }

async function invokePort(
  config: AdminConfig,
  ports: AdminPorts,
  query: AnalyticsLogQuery,
): Promise<PortResult> {
  if (
    config.id === 'feedbacks' ||
    config.id === 'skills' ||
    config.id === 'skill-edit' ||
    config.id === 'skill-curation'
  ) {
    // 这四个页面挂载独立面板与 hook，自管读/写轴，避免外壳重复发起请求。
    return { kind: 'list', page: null }
  }
  switch (config.port) {
    case 'getAnalyticsOverview':
      return { kind: 'overview', overview: await ports.getAnalyticsOverview() }
    case 'getPolicySetting':
      return { kind: 'record', row: await ports.getPolicySetting(config.policyKey ?? config.id) }
    case 'getEmailConfig':
      return { kind: 'record', row: await ports.getEmailConfig() }
    case 'listAnalyticsLogs':
      return { kind: 'list', page: await ports.listAnalyticsLogs(query) }
    case 'getUserStorageOverview':
      // 用户存储面板按管理员输入的用户 ID 按需加载；不在这里用缺省目标自动调用。
      return { kind: 'list', page: null }
    case 'getPlatformStorageConfig':
      // 平台存储配置由专用面板（PlatformStoragePane）经自身 hook 加载；这里不重复取数。
      return { kind: 'list', page: null }
    case 'getStorageQuotaPolicy':
      // 存储配额策略由专用面板（StorageQuotaPolicyPane）经自身 hook 加载；这里不重复取数。
      return { kind: 'list', page: null }
    case 'getTaskPolicy':
      // 任务运行策略由专用面板（TaskPolicyPane）经自身 hook 加载；这里不重复取数。
      return { kind: 'list', page: null }
    case 'getIdentityPolicy':
      // 身份运行策略由专用面板（IdentityPolicyPane）经自身 hook 加载；这里不重复取数。
      return { kind: 'list', page: null }
    case 'getAssetsPolicy':
      // 资产运行策略由专用面板（AssetsPolicyPane）经自身 hook 加载；这里不重复取数。
      return { kind: 'list', page: null }
    case 'getModelDefaults':
      // 系统默认模型由专用面板（ModelDefaultsPane）经自身 hook 加载；这里不重复取数。
      return { kind: 'list', page: null }
    case 'getSystemPerformance':
      // 系统性能由专用面板（SystemPerformancePane）经自身 hook 加载；这里不重复取数。
      return { kind: 'list', page: null }
    case 'listFeedbacks':
      // 反馈收件箱由专用面板（FeedbackInboxPane）经自身 hook 分页加载；这里不重复取数。
      return { kind: 'list', page: null }
    case 'listPaymentProducts':
      // 商品目录由专用面板（PaymentProductsPane）经自身分页加载；这里不重复取数。
      return { kind: 'list', page: null }
    case 'listLoginLogs':
      // 登录日志只用分页 / 结果 / 时间等 audit 支持的筛选；默认 action 限定在适配器层。
      return {
        kind: 'list',
        page: await ports.listLoginLogs({
          page: query.page,
          pageSize: query.pageSize,
          result: query.status ?? undefined,
          actorUserId: query.user ?? undefined,
          from: query.from ?? undefined,
          to: query.to ?? undefined,
        }),
      }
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
  query: AnalyticsLogQuery = DEFAULT_LOG_QUERY,
): AdminConfigDataController {
  const [data, setData] = useState<AdminConfigData>(INITIAL)
  const [reloadKey, setReloadKey] = useState(0)

  useEffect(() => {
    let alive = true
    if (config === undefined) {
      setData({ status: 'unavailable', rows: [], record: null, overview: null, page: 1, total: 0 })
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
        setData({ status: 'unavailable', rows: [], record: null, overview: null, page: 1, total: 0 })
        return
      }
      if (result.kind === 'list') {
        setData({
          status: result.page === null ? 'unavailable' : 'ready',
          rows: result.page?.rows ?? [],
          record: null,
          overview: null,
          page: result.page?.page ?? 1,
          total: result.page?.total ?? 0,
        })
        return
      }
      if (result.kind === 'record') {
        setData({
          status: result.row === null ? 'unavailable' : 'ready',
          rows: [],
          record: result.row,
          overview: null,
          page: 1,
          total: 0,
        })
        return
      }
      setData({
        status: result.overview === null ? 'unavailable' : 'ready',
        rows: [],
        record: null,
        overview: result.overview,
        page: 1,
        total: 0,
      })
    })()

    return () => {
      alive = false
    }
  }, [
    config,
    ports,
    query.page,
    query.pageSize,
    query.status,
    query.model,
    query.user,
    query.channel,
    query.capability,
    query.keyword,
    query.from,
    query.to,
    reloadKey,
  ])

  return { ...data, reload: () => setReloadKey((k) => k + 1) }
}
