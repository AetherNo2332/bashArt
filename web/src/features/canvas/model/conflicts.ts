import type { MessageKey } from '@/i18n'
import type { ConflictEntry } from './store'

/**
 * 冲突的三类明确动作（不允许吞成"保存成功"）。
 *
 * - `superseded`（你的写入已被后来者覆盖）：采用服务端版本 / 保留本地草稿重试 / 导出草稿；
 * - `blocked`（结构冲突：删除-编辑、scope 移动、指针 CAS）：重新读取 / 覆盖重试 / 导出草稿。
 * 两类都要求二次确认 + flight ref 防重复提交。
 */
export type ConflictActionId =
  | 'accept-server'
  | 'retry-draft'
  | 'export-draft'
  | 'reread'
  | 'force-retry'
  | 'dismiss'

export type ConflictKind = ConflictEntry['kind']

export const CONFLICT_ACTIONS: Record<ConflictKind, readonly ConflictActionId[]> = {
  superseded: ['accept-server', 'retry-draft', 'export-draft'],
  blocked: ['reread', 'force-retry', 'export-draft'],
}

export const CONFLICT_ACTION_LABELS: Record<ConflictActionId, MessageKey> = {
  'accept-server': 'canvas.conflict.actions.acceptServer',
  'retry-draft': 'canvas.conflict.actions.retryDraft',
  'export-draft': 'canvas.conflict.actions.exportDraft',
  reread: 'canvas.conflict.actions.reread',
  'force-retry': 'canvas.conflict.actions.forceRetry',
  dismiss: 'canvas.conflict.actions.dismiss',
}

export const REASON_LABELS: Record<string, MessageKey> = {
  invalid_command: 'canvas.error.invalid_command',
  operation_id_reused: 'canvas.error.operation_id_reused',
  revision_mismatch: 'canvas.error.revision_mismatch',
  conflict: 'canvas.error.conflict',
  entity_deleted: 'canvas.error.entity_deleted',
  unauthorized: 'canvas.error.unauthorized',
  not_supported: 'canvas.error.not_supported',
  capability_unavailable: 'canvas.error.capability_unavailable',
  unsupported_value: 'canvas.error.unsupported_value',
  unknown: 'canvas.error.unknown',
}

export interface ConflictView {
  id: string
  kind: ConflictKind
  nodeId: string
  path?: string
  messageKey: MessageKey
  params: Record<string, string | number>
  actions: readonly ConflictActionId[]
  requiresConfirm: boolean
}

export function reasonLabel(reason: string | undefined): MessageKey {
  if (reason && reason in REASON_LABELS) return REASON_LABELS[reason] as MessageKey
  return 'canvas.error.unknown'
}

export function describeConflict(entry: ConflictEntry): ConflictView {
  if (entry.kind === 'superseded') {
    return {
      id: entry.id,
      kind: entry.kind,
      nodeId: entry.nodeId,
      ...(entry.path === undefined ? {} : { path: entry.path }),
      messageKey: 'canvas.conflict.superseded',
      params: {},
      actions: CONFLICT_ACTIONS.superseded,
      requiresConfirm: true,
    }
  }
  return {
    id: entry.id,
    kind: entry.kind,
    nodeId: entry.nodeId,
    ...(entry.path === undefined ? {} : { path: entry.path }),
    messageKey: 'canvas.conflict.blocked.reason',
    params: { reason: entry.reason ?? 'unknown' },
    actions: CONFLICT_ACTIONS.blocked,
    requiresConfirm: true,
  }
}