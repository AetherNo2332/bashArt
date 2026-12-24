/**
 * observability 只读快照的纯投影视图（A10）。
 *
 * 健康度由后端读路径派生（`healthy` / `degraded`），前端不重算；本模块只做
 * 徽标语气、连接事实与 Redis 运行时字段的结构化取数，不含 IO / 缓存 / 轮询。
 */

import type {
  DatabaseStatsDTO,
  PerformanceSnapshotDTO,
  RedisPoolStatsDTO,
  RedisStatsDTO,
} from '@/capabilities/observability'

/** 快照聚合健康度视图。 */
export interface ObservabilityStatusView {
  /** 后端派生状态；缺省快照归 `unknown`（不臆造 healthy）。 */
  status: 'healthy' | 'degraded' | 'unknown'
  healthy: boolean
  /** 徽标语气：healthy 成功、degraded 警告、unknown 中性。 */
  tone: 'success' | 'warning' | 'neutral'
}

/** 快照聚合健康度 → 徽标视图。 */
export function viewObservabilityStatus(
  snapshot: PerformanceSnapshotDTO | null,
): ObservabilityStatusView {
  if (snapshot === null) return { status: 'unknown', healthy: false, tone: 'neutral' }
  if (snapshot.status === 'healthy') return { status: 'healthy', healthy: true, tone: 'success' }
  if (snapshot.status === 'degraded') return { status: 'degraded', healthy: false, tone: 'warning' }
  return { status: 'unknown', healthy: false, tone: 'neutral' }
}

/** 数据库连接事实：ping 成功才为 true（后端失败是错误而非零连接池）。 */
export function databaseConnected(db: DatabaseStatsDTO | undefined): boolean {
  return db?.connected ?? false
}

/** Redis 运行时视图：部署装配事实、服务端连通事实、键数与连接池投影。 */
export interface RedisRuntimeView {
  configured: boolean
  connected: boolean
  keys: number
  pool: RedisPoolStatsDTO
}

/** Redis INFO 投影 → 运行时视图；未暴露池/键数的适配器各项保持零值。 */
export function viewRedis(redis: RedisStatsDTO | undefined): RedisRuntimeView {
  const pool: RedisPoolStatsDTO = redis?.pool ?? {
    hits: 0,
    misses: 0,
    timeouts: 0,
    total: 0,
    idle: 0,
    stale: 0,
    pending: 0,
  }
  return {
    configured: redis?.configured ?? false,
    connected: redis?.connected ?? false,
    keys: redis?.keys ?? 0,
    pool,
  }
}
