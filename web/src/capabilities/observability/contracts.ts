/**
 * observability 能力包 wire 合同（只读性能快照）。
 *
 * 对齐口径：
 * - wire DTO（`ProcessRuntime` / `BuildSummary` / `DatabaseStats` / `RedisPoolStats` /
 *   `RedisStats` / `ObservabilitySnapshot` / `ProcessSnapshot`）由后端声明生成物提供，落点
 *   `./generated/contracts.ts`（`// Code generated` 标记，真源
 *   `backend/capability/observability/api/contract.go`）；本文件以 `*Wire` 别名转发，
 *   DTO 投影派生自 wire 别名，不再手写 wire 字段清单；
 * - 本文件保留前端窄投影（`ObservabilityStatusDTO`）与错误分类常量；
 * - 这里只声明形状，不含 IO、不含任何健康判定规则。
 */

// ---------------------------------------------------------------------------
// wire DTO（转发自生成物；字段名与后端 Go json tag 一致）
// ---------------------------------------------------------------------------

import type {
  ObservabilitySnapshot as SnapshotWire,
  ProcessSnapshot as ProcessSnapshotWire,
  ProcessRuntime as ProcessRuntimeWire,
  BuildSummary as BuildSummaryWire,
  DatabaseStats as DatabaseStatsWire,
  RedisPoolStats as RedisPoolStatsWire,
  RedisStats as RedisStatsWire,
} from './generated/contracts'

export type {
  SnapshotWire,
  ProcessSnapshotWire,
  ProcessRuntimeWire,
  BuildSummaryWire,
  DatabaseStatsWire,
  RedisPoolStatsWire,
  RedisStatsWire,
}

// ---------------------------------------------------------------------------
// DTO 投影（派生自 wire 别名；结构与生成物同形）
// ---------------------------------------------------------------------------

/** 进程运行时快照（`process` 轴；不依赖任何外部端口）。 */
export type ProcessRuntimeDTO = ProcessRuntimeWire

/** 装配摘要（构造期已知的静态事实，不由端口推导）。 */
export type BuildSummaryDTO = BuildSummaryWire

/** 进程子集快照（`GET /admin/system/performance/process`，永不 503）。 */
export type ProcessSnapshotDTO = ProcessSnapshotWire

/** 进程数据库连接池快照（计数自句柄打开起累计）。 */
export type DatabaseStatsDTO = DatabaseStatsWire

/** Redis 客户端连接池只读投影；未暴露池的适配器各项计数保持零值。 */
export type RedisPoolStatsDTO = RedisPoolStatsWire

/** Redis INFO 的只读投影；未上报的计数保持零值，命中率未上报时为 0。 */
export type RedisStatsDTO = RedisStatsWire

/** 快照聚合健康度：由后端读路径派生，前端不自行重算。 */
export type ObservabilityStatusDTO = 'healthy' | 'degraded'

/** 完整快照（`GET /admin/system/performance`）：进程子集 + 数据库 + Redis；`status` 收窄为前端联合。 */
export type PerformanceSnapshotDTO = Omit<SnapshotWire, 'status'> & {
  status: ObservabilityStatusDTO
}

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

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
