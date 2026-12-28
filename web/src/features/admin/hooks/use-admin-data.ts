import { useEffect, useState } from 'react'
import { emptyLogQuery } from '../model/log-query'
import type { AdminPorts } from '../model/ports'
import type { AdminStorageResourceQuery } from '../model/axes/asset-resource'
import type { AdminAnnouncementQuery, AdminBannerQuery } from '../model/axes/announcement'
import type {
  AdminConfig,
  AdminDataStatus,
  AdminEmailLogQuery,
  AdminListPage,
  AdminLoginLogQuery,
  AdminPaymentOrderQuery,
  AdminPaymentProductQuery,
  AdminPaymentReconciliationQuery,
  AdminRow,
  AdminUserQuery,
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
  total: number
  /** 当前每页条数（分页控件据此算总页数；缺省 20）。 */
  pageSize?: number
  /** 当前筛选条件（域草稿键 → 值；空值不下发由适配层裁决）。 */
  filters?: Record<string, string>
  /** 能力包回传的统计快照（如邮件日志 last_24h 计数）。 */
  stats?: Record<string, number>
  reload?: () => void
  setPage?: (page: number) => void
  setPageSize?: (size: number) => void
  setFilter?: (key: string, value: string) => void
}

export type AdminConfigDataController = AdminConfigData & { reload: () => void }

const INITIAL: AdminConfigData = {
  status: 'loading',
  rows: [],
  record: null,
  overview: null,
  page: 1,
  total: 0,
  pageSize: 20,
  filters: {},
}

const DEFAULT_LOG_QUERY: AnalyticsLogQuery = emptyLogQuery()

type PortResult =
  | { kind: 'list'; page: AdminListPage<AdminRow> | null }
  | { kind: 'record'; row: AdminRow | null }
  | { kind: 'overview'; overview: AnalyticsOverview | null }

type NullablePage = AdminListPage<AdminRow> | null

/**
 * 列表读轴调用：把分页 / 筛选条件透传到接受查询对象的端口方法。
 * 端口既有签名保持不变；查询对象按各轴形状做类型安全适配（空值不下发由适配层裁决）。
 * 不接受查询参数的列表端口走零参回退，签名不扩展。
 */
async function invokeList(
  ports: AdminPorts,
  port: string,
  page: number,
  pageSize: number,
  filters: Record<string, string>,
): Promise<NullablePage> {
  switch (port) {
    case 'listUsers':
      return ports.listUsers({ page, pageSize, ...filters } as AdminUserQuery)
    case 'listLoginLogs':
      return ports.listLoginLogs({ page, pageSize, ...filters } as AdminLoginLogQuery)
    case 'listEmailLogs':
      return ports.listEmailLogs({ page, pageSize, ...filters } as AdminEmailLogQuery)
    case 'listPayments':
      return ports.listPayments({ page, pageSize, ...filters } as AdminPaymentOrderQuery)
    case 'listPaymentReconciliations':
      return ports.listPaymentReconciliations({ page, pageSize, ...filters } as AdminPaymentReconciliationQuery)
    case 'listStorageResources':
      return ports.listStorageResources({ page, pageSize, ...filters } as AdminStorageResourceQuery)
    case 'listPaymentProducts':
      return ports.listPaymentProducts({ page, pageSize, ...filters } as AdminPaymentProductQuery)
    case 'listAnnouncements':
      return ports.listAnnouncements({ page, pageSize, ...filters } as AdminAnnouncementQuery)
    case 'listBannerAnnouncements':
      return ports.listBannerAnnouncements({ page, pageSize, ...filters } as AdminBannerQuery)
    default: {
      const method = ports[port as keyof AdminPorts] as
        | (() => Promise<NullablePage>)
        | undefined
      if (method === undefined) return null
      return method()
    }
  }
}

async function invokePort(
  config: AdminConfig,
  ports: AdminPorts,
  query: AnalyticsLogQuery,
  page: number,
  pageSize: number,
  filters: Record<string, string>,
): Promise<PortResult> {
  switch (config.port) {
    case 'getPolicySetting':
      if (config.kind === 'settings-center') {
        // 设置中心外壳不统一取数：15 项设置各由工作区内的独立面板按需加载。
        return { kind: 'record', row: null }
      }
      return { kind: 'record', row: await ports.getPolicySetting(config.policyKey ?? config.id) }
    case 'getAnalyticsOverview':
      return { kind: 'overview', overview: await ports.getAnalyticsOverview() }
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
    default:
      return { kind: 'list', page: await invokeList(ports, config.port, page, pageSize, filters) }
  }
}

const unavailable = (): AdminConfigData => ({
  status: 'unavailable',
  rows: [],
  record: null,
  overview: null,
  page: 1,
  total: 0,
  pageSize: INITIAL.pageSize,
  filters: {},
})

export function useAdminConfigData(
  config: AdminConfig | undefined,
  ports: AdminPorts,
  query: AnalyticsLogQuery = DEFAULT_LOG_QUERY,
): AdminConfigDataController {
  const [data, setData] = useState<AdminConfigData>(INITIAL)
  const [reloadKey, setReloadKey] = useState(0)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(config?.defaultPageSize ?? 20)
  const [filters, setFilters] = useState<Record<string, string>>({})

  // 切换配置对象时重置分页 / 筛选；声明的默认条数作为初始值。
  // 挂载时若已是默认值则保留原状态引用，避免重建对象身份触发取数 effect 二次请求。
  useEffect(() => {
    setPage(1)
    setPageSize(config?.defaultPageSize ?? 20)
    setFilters((current) => (Object.keys(current).length === 0 ? current : {}))
  }, [config?.id])

  useEffect(() => {
    let alive = true
    if (config === undefined) {
      setData(unavailable())
      return () => {
        alive = false
      }
    }
    setData(INITIAL)

    void (async () => {
      let result: PortResult | null
      try {
        result = await invokePort(config, ports, query, page, pageSize, filters)
      } catch {
        result = null
      }
      if (!alive) return

      if (result === null) {
        setData(unavailable())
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
          pageSize,
          filters,
          stats: result.page?.stats,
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
          pageSize,
          filters,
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
        pageSize,
        filters,
      })
    })()

    return () => {
      alive = false
    }
  }, [
    config,
    ports,
    query,
    page,
    pageSize,
    filters,
    reloadKey,
  ])

  return {
    ...data,
    pageSize,
    filters,
    reload: () => setReloadKey((k) => k + 1),
    setPage,
    setPageSize,
    setFilter: (key, value) =>
      setFilters((current) => {
        const next = { ...current }
        if (value === '') delete next[key]
        else next[key] = value
        return next
      }),
  }
}
