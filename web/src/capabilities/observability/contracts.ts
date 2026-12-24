/**
 * observability 能力包 wire 合同（只读性能快照）。
 *
 * 字段名对齐后端 Go json tag（`backend/capability/observability/api/contract.go`）；
 * 这里只声明形状，不含 IO、不含任何健康判定规则。
 */

/** 进程运行时快照（`process` 轴；不依赖任何外部端口）。 */
export interface ProcessRuntimeDTO {
  uptime_seconds: number
  go_version: string
  os: string
  arch: string
  num_cpu: number
  gomaxprocs: number
  goroutines: number
  heap_alloc_bytes: number
  heap_sys_bytes: number
  heap_objects: number
  sys_bytes: number
  gc_count: number
  /** 本进程尚未完成 GC 时后端省略该字段。 */
  last_gc_at?: string
}

/** 装配摘要（构造期已知的静态事实，不由端口推导）。 */
export interface BuildSummaryDTO {
  version: string
  revision: string
  /** 镜像构建时刻（RFC 3339）；空串表示未知，不是零值时间。 */
  build_time: string
  database_driver: string
  /** 本进程实际启用的子系统，按装配顺序；未启用时后端省略该字段。 */
  subsystems?: string[]
}

/** 进程子集快照（`GET /admin/system/performance/process`，永不 503）。 */
export interface ProcessSnapshotDTO {
  collected_at: string
  process: ProcessRuntimeDTO
  build: BuildSummaryDTO
}

/** 进程数据库连接池快照（计数自句柄打开起累计）。 */
export interface DatabaseStatsDTO {
  /** 探测 ping 成功才为 true；ping 失败是错误而非零连接池。 */
  connected: boolean
  ping_latency_ms: number
  max_open_connections: number
  open_connections: number
  in_use: number
  idle: number
  wait_count: number
  wait_duration_ms: number
  max_idle_closed: number
  max_lifetime_closed: number
}

/** Redis 客户端连接池只读投影；未暴露池的适配器各项计数保持零值。 */
export interface RedisPoolStatsDTO {
  hits: number
  misses: number
  timeouts: number
  total: number
  idle: number
  stale: number
  pending: number
}

/** Redis INFO 的只读投影；未上报的计数保持零值，命中率未上报时为 0。 */
export interface RedisStatsDTO {
  /** 部署级事实：本进程是否装配了 Redis 探测端口，与服务端是否应答无关。 */
  configured: boolean
  /** 探测读取服务端成功才为 true。 */
  connected: boolean
  /** 已配置逻辑库的键数（DBSize）；适配器未暴露该读取时为 0。 */
  keys: number
  /** 客户端连接池投影。 */
  pool: RedisPoolStatsDTO
  version: string
  uptime_seconds: number
  used_memory_bytes: number
  peak_memory_bytes: number
  /** 服务端未设内存上限时为 0。 */
  max_memory_bytes: number
  max_memory_policy: string
  connected_clients: number
  blocked_clients: number
  ops_per_second: number
  keyspace_hits: number
  keyspace_misses: number
  /** keyspace_hits / (hits + misses) 的百分比，两位小数。 */
  hit_rate_percent: number
  expired_keys: number
  evicted_keys: number
}

/** 快照聚合健康度：由后端读路径派生，前端不自行重算。 */
export type ObservabilityStatusDTO = 'healthy' | 'degraded'

/** 完整快照（`GET /admin/system/performance`）：进程子集 + 数据库 + Redis。 */
export interface PerformanceSnapshotDTO extends ProcessSnapshotDTO {
  /** 聚合健康度（healthy / degraded），后端派生的纯投影。 */
  status: ObservabilityStatusDTO
  database: DatabaseStatsDTO
  redis: RedisStatsDTO
}

export type ObservabilityErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'route'
  | 'method'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface ObservabilityError {
  kind: ObservabilityErrorCode
  status: number
  /** 后端原始 wire code；网络失败时为空串。 */
  code: string
  message: string
}
