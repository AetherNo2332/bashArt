import type { AgentRunStatus } from './types'

/**
 * 运行状态纯映射：wire（Node/Go Run 与 worker status 事件）→ 域 `AgentRunStatus`。
 * 未知值返回 null（调用方保留上一个已知状态，不猜）。
 */

const STATUS_ALIASES: Readonly<Record<string, AgentRunStatus>> = {
  idle: 'idle',
  queued: 'queued',
  pending: 'queued',
  running: 'running',
  in_progress: 'running',
  started: 'running',
  waiting_model: 'waiting_model',
  waiting_tool: 'waiting_tool',
  waiting_resource: 'waiting_resource',
  waiting_approval: 'waiting_approval',
  awaiting_approval: 'waiting_approval',
  // Session SSE 的 active_run 投影：等待审批时服务端仍视该 run 为活跃。
  pending_approval: 'waiting_approval',
  compacting: 'compacting',
  compressing: 'compacting',
  succeeded: 'completed',
  success: 'completed',
  completed: 'completed',
  done: 'completed',
  failed: 'failed',
  error: 'failed',
  canceled: 'cancelled',
  cancelled: 'cancelled',
  stopped: 'cancelled',
  rejected: 'rejected',
}

export function normalizeRunStatus(raw: string | null | undefined): AgentRunStatus | null {
  if (typeof raw !== 'string') return null
  const key = raw.trim().toLowerCase()
  if (key === '') return null
  return STATUS_ALIASES[key] ?? null
}

const ACTIVE_STATUSES: ReadonlySet<AgentRunStatus> = new Set<AgentRunStatus>([
  'queued',
  'running',
  'waiting_model',
  'waiting_tool',
  'waiting_resource',
  'waiting_approval',
  'compacting',
])

export function isActiveRunStatus(status: AgentRunStatus | null | undefined): boolean {
  return status !== null && status !== undefined && ACTIVE_STATUSES.has(status)
}

export function isTerminalRunStatus(status: AgentRunStatus | null | undefined): boolean {
  return (
    status === 'completed' ||
    status === 'failed' ||
    status === 'cancelled' ||
    status === 'rejected'
  )
}
