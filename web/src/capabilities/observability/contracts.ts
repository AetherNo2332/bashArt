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

/** Redis INFO 的只读投影；未上报的计数保持零值，命中率未上报时为 0。 */
export interface RedisStatsDTO {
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

/** 完整快照（`GET /admin/system/performance`）：进程子集 + 数据库 + Redis。 */
export interface PerformanceSnapshotDTO extends ProcessSnapshotDTO {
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
