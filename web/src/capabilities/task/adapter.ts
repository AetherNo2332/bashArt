/**
 * task 能力包 HTTP 适配器（对齐 `capability/task/surface/http`）。
 *
 * 负责：
 * - 调 `/tasks`、`/tasks/{id}`、`/tasks/{id}/logs`、`/tasks/{id}/provider-query`、
 *   `/tasks/{id}/cancel`、`/tasks/{id}/retry`；
 * - 调管理员策略面 `/admin/policy`、`/admin/policy/reset`（GET / PUT / POST + CAS）；
 * - 序列化查询串 / 可选取消原因，透传 AbortSignal 与 Cookie（credentials: include）；
 * - 把 HTTP 失败按 `{code,message}` 分类成 `TaskError`（kind + status + 原始 code）。
 *
 * 不负责：所有者判定、状态机、重试上限、计费证据、策略默认值与区间归一
 * （`0` 表示缺省由后端填充）；这些规则全在后端能力包。
 * 重试路由只返回 `RetryAuthorization`（授权结果），适配器不把它改写成“已重跑”回执。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AdminTaskQueryDTO,
  TaskCancelRequestDTO,
  TaskError,
  TaskErrorCode,
  TaskHandleDTO,
  TaskLogPageDTO,
  TaskLogQueryDTO,
  TaskListPageDTO,
  TaskListQueryDTO,
  TaskProviderQueryDTO,
  TaskRescueResultDTO,
  TaskRetryAuthorizationDTO,
  TaskSnapshotDTO,
} from './contracts'
import {
  TASK_POLICY_FIELDS,
  type TaskPolicy,
  type TaskPolicyEnvelopeWire,
  type TaskPolicySnapshot,
  type TaskPolicyWire,
} from './policy'
import type {
  RescueMediaPort,
  TaskAdminReadPort,
  TaskCancelPort,
  TaskListReadPort,
  TaskLogsReadPort,
  TaskPolicyAdminPort,
  TaskProviderQueryPort,
  TaskRetryGatePort,
  TaskSnapshotReadPort,
} from './ports'

export interface TaskAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export interface TaskAdapter
  extends TaskListReadPort,
    TaskAdminReadPort,
    TaskSnapshotReadPort,
    TaskLogsReadPort,
    TaskProviderQueryPort,
    TaskCancelPort,
    TaskRetryGatePort,
    RescueMediaPort,
    TaskPolicyAdminPort {}

function isTaskError(value: unknown): value is TaskError {
  return (
    typeof value === 'object' &&
    value !== null &&
    typeof (value as TaskError).kind === 'string' &&
    typeof (value as TaskError).status === 'number' &&
    typeof (value as TaskError).code === 'string'
  )
}

/** wire code + HTTP status → 分类 kind；未识别归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): TaskError {
  let kind: TaskErrorCode
  switch (code) {
    case 'task.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'task.forbidden':
      kind = 'forbidden'
      break
    case 'task.not_found':
    case 'task.route':
      kind = 'not_found'
      break
    case 'task.conflict':
    case 'task.fingerprint_mismatch':
    case 'task.charge_limit_exceeded':
    case 'task.retry_cap_unavailable':
    case 'task.media_recovery_refunded':
    case 'task.recovery_state_conflict':
    case 'task.recovery_idempotency_conflict':
    case 'task.revision_conflict':
      kind = 'conflict'
      break
    case 'task.insufficient_credits':
      kind = 'forbidden'
      break
    case 'task.recovery_unavailable':
    case 'task.billing_unavailable':
    case 'task.unavailable':
      kind = 'unavailable'
      break
    case 'task.invalid':
    case 'task.invalid_policy':
    case 'task.page':
    case 'task.page_size':
    case 'task.body':
    case 'task.body_too_large':
      kind = 'invalid'
      break
    case 'task.method':
      kind = 'method'
      break
    case 'task.internal':
      kind = 'unknown'
      break
    default:
      switch (status) {
        case 400:
        case 413:
        case 422:
          kind = 'invalid'
          break
        case 401:
          kind = 'unauthenticated'
          break
        case 403:
          kind = 'forbidden'
          break
        case 404:
          kind = 'not_found'
          break
        case 405:
          kind = 'method'
          break
        case 409:
          kind = 'conflict'
          break
        case 503:
          kind = 'unavailable'
          break
        default:
          kind = 'unknown'
      }
  }
  return { kind, status, code, message }
}

function normalize(err: unknown): TaskError {
  if (isTaskError(err)) return err
  if (err instanceof HttpError) return classify(err.code ?? '', err.status, err.message)
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  return {
    kind: 'network',
    status: 0,
    code: '',
    message: err instanceof Error ? err.message : String(err),
  }
}

function invalid(message: string): TaskError {
  return { kind: 'invalid', status: 0, code: 'task.invalid', message }
}

/** 策略文档 wire → 能力包投影；字段清单来自 `TASK_POLICY_FIELDS`（不另写一份映射）。 */
function policyFromWire(wire: TaskPolicyWire): TaskPolicy {
  const policy = {} as TaskPolicy
  for (const field of TASK_POLICY_FIELDS) policy[field.key] = wire[field.wireKey]
  return policy
}

/** 策略文档投影 → wire snake_case 体；`0` 原样下发，缺省填充由后端负责。 */
function policyToWire(policy: TaskPolicy): TaskPolicyWire {
  const wire = {} as TaskPolicyWire
  for (const field of TASK_POLICY_FIELDS) wire[field.wireKey] = policy[field.key]
  return wire
}

/** 策略信封 wire（`{ policy, revision }`）→ 快照投影。 */
function policySnapshotFromWire(wire: TaskPolicyEnvelopeWire): TaskPolicySnapshot {
  return { policy: policyFromWire(wire.policy), revision: wire.revision }
}

function listQueryString(query: TaskListQueryDTO): string {
  const qs = new URLSearchParams()
  const appendText = (key: string, value: string | undefined): void => {
    if (value !== undefined && value !== '') qs.set(key, value)
  }
  appendText('status', query.status)
  appendText('canvas_id', query.canvas_id)
  appendText('target_kind', query.target_kind)
  appendText('target_id', query.target_id)
  appendText('consumer_kind', query.consumer_kind)
  appendText('type', query.type)
  appendText('capability', query.capability)
  appendText('logical_model_id', query.logical_model_id)
  appendText('model', query.model)
  appendText('keyword', query.keyword)
  if (query.page !== undefined) qs.set('page', String(query.page))
  if (query.page_size !== undefined) qs.set('page_size', String(query.page_size))
  const suffix = qs.toString()
  return suffix === '' ? '' : `?${suffix}`
}

/** 管理端任务的附加查询串：只序列化本轴声明的 status / page / page_size，空值省略。 */
function adminTaskQueryString(query: AdminTaskQueryDTO): string {
  const qs = new URLSearchParams()
  if (query.status !== undefined && query.status !== '') qs.set('status', query.status)
  if (query.page !== undefined) qs.set('page', String(query.page))
  if (query.page_size !== undefined) qs.set('page_size', String(query.page_size))
  const suffix = qs.toString()
  return suffix === '' ? '' : `&${suffix}`
}

function logQueryString(query: TaskLogQueryDTO): string {
  const qs = new URLSearchParams()
  if (query.page !== undefined) qs.set('page', String(query.page))
  if (query.page_size !== undefined) qs.set('page_size', String(query.page_size))
  const suffix = qs.toString()
  return suffix === '' ? '' : `?${suffix}`
}

export function createTaskAdapter(deps: TaskAdapterDeps): TaskAdapter {
  const baseUrl = deps.baseUrl ?? ''
  const fetchImpl = deps.fetchImpl

  // async 包裹确保 taskPath / invalid 的同步抛出也归一化为 rejected TaskError。
  const run = async <T>(fn: () => Promise<T>): Promise<T> => {
    try {
      return await fn()
    } catch (err) {
      throw normalize(err)
    }
  }

  const send = <T>(
    method: 'GET' | 'POST' | 'PUT',
    path: string,
    body: unknown,
    signal?: AbortSignal,
  ): Promise<T> =>
    run(() =>
      requestJson<T>(
        joinUrl(baseUrl, path),
        {
          method,
          credentials: 'include',
          ...(body === undefined
            ? {}
            : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
          signal,
        },
        fetchImpl,
      ),
    )

  const taskPath = (taskId: string, suffix = ''): string => {
    if (taskId.trim() === '') throw invalid('task id is required')
    return `/tasks/${encodeURIComponent(taskId)}${suffix}`
  }

  return {
    listTasks(query, signal) {
      return send<TaskListPageDTO>('GET', `/tasks${listQueryString(query)}`, undefined, signal)
    },
    adminUserTasks(userId, query, signal) {
      return run(() => {
        if (userId.trim() === '') throw invalid('user id is required')
        return send<TaskListPageDTO>(
          'GET',
          `/admin/tasks?user_id=${encodeURIComponent(userId)}${adminTaskQueryString(query ?? {})}`,
          undefined,
          signal,
        )
      })
    },
    snapshot(taskId, signal) {
      return run(() => send<TaskSnapshotDTO>('GET', taskPath(taskId), undefined, signal))
    },
    logs(taskId, query, signal) {
      return run(() =>
        send<TaskLogPageDTO>('GET', taskPath(taskId, `/logs${logQueryString(query ?? {})}`), undefined, signal),
      )
    },
    queryProvider(taskId, signal) {
      // 只读本地快照事实：GET 无 body，不触发任何上游请求。
      return run(() => send<TaskProviderQueryDTO>('GET', taskPath(taskId, '/provider-query'), undefined, signal))
    },
    cancel(taskId, req: TaskCancelRequestDTO | undefined, signal) {
      return run(() => {
        // body 可选：仅当调用方明确给出非空 reason 才发送 `{"reason": ...}`。
        const body = req?.reason !== undefined && req.reason !== '' ? { reason: req.reason } : undefined
        return send<TaskHandleDTO>('POST', taskPath(taskId, '/cancel'), body, signal)
      })
    },
    retry(taskId, signal) {
      // 重试门禁无 body：上限从任务耐久授权额推导，调用方不能通过请求抬高上限。
      return run(() => send<TaskRetryAuthorizationDTO>('POST', taskPath(taskId, '/retry'), undefined, signal))
    },
    rescueMedia(taskId, signal) {
      // 主人端重存无 body：资格闸门、打捞源与尝试计数全部来自任务耐久事实。
      return run(() =>
        send<TaskRescueResultDTO>('POST', taskPath(taskId, '/recover-media'), undefined, signal),
      )
    },
    getPolicy(signal) {
      return run(() =>
        send<TaskPolicyEnvelopeWire>('GET', '/admin/policy', undefined, signal).then(policySnapshotFromWire),
      )
    },
    savePolicy(draft, expectedRevision, signal) {
      return run(() =>
        send<TaskPolicyEnvelopeWire>(
          'PUT',
          '/admin/policy',
          { policy: policyToWire(draft), expected_revision: expectedRevision },
          signal,
        ).then(policySnapshotFromWire),
      )
    },
    resetPolicy(expectedRevision, signal) {
      return run(() =>
        send<TaskPolicyEnvelopeWire>(
          'POST',
          '/admin/policy/reset',
          { expected_revision: expectedRevision },
          signal,
        ).then(policySnapshotFromWire),
      )
    },
  }
}
