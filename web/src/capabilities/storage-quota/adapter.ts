/**
 * storage-quota 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/storage-quota/*` 端点，做 wire DTO ↔ 端口类型、错误分类翻译；
 * - 不在包内重写后端业务规则：不判权限、不算额度、不造资源 URL 签名、不做幂等键、
 *   不复制宽限 / 只读判定规则；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 *
 * wire 口径：`status` / `overview` / 发放回执为裸体 DTO；`grants` 包一层 `{grants}`；
 * 时间零值序列化为 `null`（见 `contracts.ts`）。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  IssueGrantRequest,
  StorageQuotaError,
  StorageQuotaErrorCode,
  StorageQuotaGrant,
  StorageQuotaGrantWire,
  StorageQuotaOverview,
  StorageQuotaOverviewWire,
  StorageQuotaStatus,
  StorageQuotaStatusWire,
} from './contracts'
import {
  STORAGE_QUOTA_POLICY_FIELDS,
  type StorageQuotaPolicy,
  type StorageQuotaPolicyEnvelopeWire,
  type StorageQuotaPolicyOverride,
  type StorageQuotaPolicyOverrideWire,
  type StorageQuotaPolicyPlan,
  type StorageQuotaPolicyPlanWire,
  type StorageQuotaPolicySnapshot,
  type StorageQuotaPolicyWire,
} from './policy'
import type {
  StorageQuotaAdminReadPort,
  StorageQuotaAdminWritePort,
  StorageQuotaPolicyAdminPort,
  StorageQuotaUserReadPort,
} from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface StorageQuotaAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器聚合全部能力轴端口；app 可按需取其中任一轴注入。 */
export interface StorageQuotaAdapter
  extends StorageQuotaUserReadPort,
    StorageQuotaAdminReadPort,
    StorageQuotaAdminWritePort,
    StorageQuotaPolicyAdminPort {}

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): StorageQuotaError {
  let kind: StorageQuotaErrorCode
  switch (code) {
    case 'storagequota.invalid_input':
    case 'storagequota.invalid_policy':
    case 'storagequota.json':
    case 'storagequota.reason_required':
    case 'storagequota.body':
      kind = 'invalid'
      break
    case 'storagequota.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'storagequota.forbidden':
      kind = 'forbidden'
      break
    case 'storagequota.not_found':
      kind = 'not_found'
      break
    case 'storagequota.grant_reference_key_taken':
    case 'storagequota.revision_conflict':
      kind = 'conflict'
      break
    case 'storagequota.quota_exceeded':
    case 'storagequota.daily_budget_exceeded':
    case 'storagequota.over_limit':
      kind = 'over_limit'
      break
    case 'storagequota.unavailable':
      kind = 'unavailable'
      break
    case 'storagequota.method':
      kind = 'method'
      break
    default:
      switch (status) {
        case 400:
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
        case 402:
        case 507:
          kind = 'over_limit'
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

/** 已分类错误的类型守卫：适配器内 classify 抛出的错误原样保留。 */
function isStorageQuotaError(err: unknown): err is StorageQuotaError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as StorageQuotaError).kind === 'string' &&
    typeof (err as StorageQuotaError).status === 'number' &&
    typeof (err as StorageQuotaError).code === 'string'
  )
}

/** 把底层错误归一为分类化 StorageQuotaError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): StorageQuotaError {
  if (isStorageQuotaError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

/** 账本行 wire → 前端投影；`null` 时间原样保留。 */
function grantFromWire(wire: StorageQuotaGrantWire): StorageQuotaGrant {
  return {
    id: wire.id,
    userId: wire.user_id,
    source: wire.source,
    paymentOrderId: wire.payment_order_id,
    productId: wire.product_id,
    productName: wire.product_name,
    bytes: wire.bytes,
    durationDays: wire.duration_days,
    startsAt: wire.starts_at,
    expiresAt: wire.expires_at,
    revokedAt: wire.revoked_at,
    revokedBy: wire.revoked_by,
    revokeReason: wire.revoke_reason,
    referenceKey: wire.reference_key,
    note: wire.note,
    createdBy: wire.created_by,
    createdAt: wire.created_at,
  }
}

/** 配额读模型 wire → 前端投影。 */
function statusFromWire(wire: StorageQuotaStatusWire): StorageQuotaStatus {
  return {
    userId: wire.user_id,
    usedBytes: wire.used_bytes,
    reservedBytes: wire.reserved_bytes,
    effectiveBytes: wire.effective_bytes,
    baseBytes: wire.base_bytes,
    dailyUsedBytes: wire.daily_used_bytes,
    dailyBudgetBytes: wire.daily_budget_bytes,
    overLimitSince: wire.over_limit_since,
    overLimit: wire.over_limit,
    graceExpired: wire.grace_expired,
    readOnly: wire.read_only,
  }
}

/** 管理概览 wire → 前端投影；账本行逐行映射，空集合保持空数组。配额状态字段由后端读路径派生，前端不重算。 */
function overviewFromWire(wire: StorageQuotaOverviewWire): StorageQuotaOverview {
  return {
    userId: wire.user_id,
    usedBytes: wire.used_bytes,
    reservedBytes: wire.reserved_bytes,
    effectiveBytes: wire.effective_bytes,
    baseBytes: wire.base_bytes,
    overLimit: wire.over_limit,
    overLimitSince: wire.over_limit_since,
    graceExpired: wire.grace_expired,
    readOnly: wire.read_only,
    purchasedBytes: wire.purchased_bytes,
    nextExpiresAt: wire.next_expires_at,
    grants: (wire.grants ?? []).map(grantFromWire),
  }
}

/** 计划档位 wire → 前端投影。 */
function policyPlanFromWire(wire: StorageQuotaPolicyPlanWire): StorageQuotaPolicyPlan {
  return { planCode: wire.plan_code, baseBytes: wire.base_bytes }
}

/** 单用户覆盖 wire → 前端投影；未下发的可选容量字段归一为 null。 */
function policyOverrideFromWire(wire: StorageQuotaPolicyOverrideWire): StorageQuotaPolicyOverride {
  return {
    userId: wire.user_id,
    baseBytes: typeof wire.base_bytes === 'number' ? wire.base_bytes : null,
    maxBytes: typeof wire.max_bytes === 'number' ? wire.max_bytes : null,
  }
}

/** 策略文档 wire → 前端投影；标量叶子清单来自 `STORAGE_QUOTA_POLICY_FIELDS`（不另写一份映射）。 */
function policyFromWire(wire: StorageQuotaPolicyWire): StorageQuotaPolicy {
  const policy = {} as StorageQuotaPolicy
  for (const field of STORAGE_QUOTA_POLICY_FIELDS) policy[field.key] = wire[field.wireKey]
  policy.plans = (wire.plans ?? []).map(policyPlanFromWire)
  policy.overrides = (wire.overrides ?? []).map(policyOverrideFromWire)
  return policy
}

/** 策略信封 wire（`{ policy, revision }`）→ 快照投影。 */
function policySnapshotFromWire(wire: StorageQuotaPolicyEnvelopeWire): StorageQuotaPolicySnapshot {
  return { policy: policyFromWire(wire.policy), revision: wire.revision }
}

/** 策略文档投影 → wire snake_case 体；标量叶子清单来自 `STORAGE_QUOTA_POLICY_FIELDS`。
 * 覆盖集合元素的缺省容量字段不下发（对应后端 omitempty）。 */
function policyToWire(policy: StorageQuotaPolicy): StorageQuotaPolicyWire {
  const wire = {} as StorageQuotaPolicyWire
  for (const field of STORAGE_QUOTA_POLICY_FIELDS) wire[field.wireKey] = policy[field.key]
  wire.plans = policy.plans.map((plan) => ({ plan_code: plan.planCode, base_bytes: plan.baseBytes }))
  wire.overrides = policy.overrides.map((override) => {
    const entry: StorageQuotaPolicyOverrideWire = { user_id: override.userId }
    if (override.baseBytes !== null) entry.base_bytes = override.baseBytes
    if (override.maxBytes !== null) entry.max_bytes = override.maxBytes
    return entry
  })
  return wire
}

/** 发放请求 → wire snake_case 体；空可选字段不下发，备注按.trim 归一。 */
function issueBody(req: IssueGrantRequest): Record<string, unknown> {
  const body: Record<string, unknown> = {
    bytes: req.bytes,
    duration_days: req.durationDays,
    note: req.note.trim(),
  }
  if (req.source) body.source = req.source
  if (req.paymentOrderId) body.payment_order_id = req.paymentOrderId
  if (req.productId) body.product_id = req.productId
  if (req.productName) body.product_name = req.productName
  if (req.referenceKey) body.reference_key = req.referenceKey.trim()
  return body
}

export function createStorageQuotaAdapter(deps: StorageQuotaAdapterDeps): StorageQuotaAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  async function getJson<T>(path: string, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(joinUrl(baseUrl, path), { method: 'GET', credentials: 'include', signal }, fetchImpl)
  }

  async function postJson<T>(path: string, body: unknown, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify(body),
        signal,
      },
      fetchImpl,
    )
  }

  async function putJson<T>(path: string, body: unknown, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify(body),
        signal,
      },
      fetchImpl,
    )
  }

  return {
    async status(signal) {
      try {
        const wire = await getJson<StorageQuotaStatusWire>('/storage-quota/status', signal)
        return statusFromWire(wire)
      } catch (err) {
        throw normalize(err)
      }
    },

    async listMyGrants(signal) {
      try {
        const body = await getJson<{ grants: StorageQuotaGrantWire[] }>('/storage-quota/grants', signal)
        return (body.grants ?? []).map(grantFromWire)
      } catch (err) {
        throw normalize(err)
      }
    },

    async overview(userId, signal) {
      try {
        const wire = await getJson<StorageQuotaOverviewWire>(
          `/storage-quota/admin/users/${encodeURIComponent(userId)}/storage`,
          signal,
        )
        return overviewFromWire(wire)
      } catch (err) {
        throw normalize(err)
      }
    },

    async issueGrant(userId, req, signal) {
      try {
        const wire = await postJson<StorageQuotaGrantWire>(
          `/storage-quota/admin/users/${encodeURIComponent(userId)}/storage-grants`,
          issueBody(req),
          signal,
        )
        return grantFromWire(wire)
      } catch (err) {
        throw normalize(err)
      }
    },

    async revokeGrant(userId, grantId, reason, signal) {
      try {
        await postJson<{ revoked: boolean }>(
          `/storage-quota/admin/users/${encodeURIComponent(userId)}/storage-grants/${encodeURIComponent(grantId)}/revoke`,
          { reason: reason.trim() },
          signal,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async getPolicy(signal) {
      try {
        const wire = await getJson<StorageQuotaPolicyEnvelopeWire>('/storage-quota/admin/policy', signal)
        return policySnapshotFromWire(wire)
      } catch (err) {
        throw normalize(err)
      }
    },

    async savePolicy(draft, expectedRevision, signal) {
      try {
        const wire = await putJson<StorageQuotaPolicyEnvelopeWire>(
          '/storage-quota/admin/policy',
          { policy: policyToWire(draft), expected_revision: expectedRevision },
          signal,
        )
        return policySnapshotFromWire(wire)
      } catch (err) {
        throw normalize(err)
      }
    },

    async resetPolicy(expectedRevision, signal) {
      try {
        const wire = await postJson<StorageQuotaPolicyEnvelopeWire>(
          '/storage-quota/admin/policy/reset',
          { expected_revision: expectedRevision },
          signal,
        )
        return policySnapshotFromWire(wire)
      } catch (err) {
        throw normalize(err)
      }
    },
  }
}
