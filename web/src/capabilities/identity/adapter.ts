/**
 * identity 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/identity/*` 端点与管理面 `/identity/admin/*`（含 identity.policy 策略面），
 *   做 wire DTO ↔ 端口类型、错误分类翻译；
 * - 不在包内重写后端业务规则：不判权限、不算额度、不造资源 URL 签名、不做幂等键；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 *
 * 适配器只做翻译：后端缺合同 / 端点时在 `contracts.ts` 缺口注释与最终报告列明，
 * 不前端自造不存在的端点或假成功。公开登录配置 `GET /identity/settings` 已接通
 * （FE713-03）：wire 在此翻译为 `PublicAuthSettings` DTO，非法登录方式按白名单过滤。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AdminUserCreateRequest,
  AdminUserDetailWire,
  AdminUserPageWire,
  AdminUserQuery,
  AdminUserUpdateRequest,
  AvatarPreset,
  BulkDisableResultWire,
  ChangeEmailRequest,
  ChangePasswordRequest,
  IdentityActivityMetricsWire,
  IdentityAuthURL,
  IdentityChallenge,
  IdentityError,
  IdentityErrorCode,
  IdentityProfile,
  IdentitySession,
  LoginMethod,
  LoginMode,
  LoginRequest,
  LoginWithCodeRequest,
  OAuthBeginRequest,
  OAuthCompleteRequest,
  OidcProvider,
  PublicAuthSettings,
  PublicAuthSettingsWire,
  RegisterRequest,
  RequestCodeRequest,
  ResetPasswordRequest,
  VerifyEmailRequest,
} from './contracts'
import {
  IDENTITY_POLICY_FIELDS,
  type IdentityPolicy,
  type IdentityPolicyEnvelopeWire,
  type IdentityPolicySnapshot,
  type IdentityPolicyWire,
} from './policy'
import type {
  AccountSessionPort,
  AdminDirectoryPort,
  CredentialPort,
  IdentityActivityAdminPort,
  IdentityPolicyAdminPort,
  OAuthPort,
  ProfilePort,
  PublicSettingsPort,
} from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface IdentityAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器聚合各轴端口；app 可按需取其中任一轴注入。 */
export interface IdentityAdapter
  extends AccountSessionPort,
    CredentialPort,
    ProfilePort,
    OAuthPort,
    PublicSettingsPort,
    AdminDirectoryPort,
    IdentityPolicyAdminPort,
    IdentityActivityAdminPort {}

/** 登录方式白名单：后端下发非法值一律过滤，空集兜底 password。 */
const LOGIN_METHOD_WHITELIST: readonly string[] = ['password', 'sms', 'email', 'dual']

function isLoginMethod(value: unknown): value is LoginMethod {
  return typeof value === 'string' && LOGIN_METHOD_WHITELIST.includes(value)
}

/** 登录入口形态白名单：仅 `modal` / `page`；缺失或非法值回落默认 `modal`。 */
const LOGIN_MODE_WHITELIST: readonly string[] = ['modal', 'page']

function isLoginMode(value: unknown): value is LoginMode {
  return typeof value === 'string' && LOGIN_MODE_WHITELIST.includes(value)
}

/** wire → 能力包 DTO：snake_case 逐字段翻译；列表做白名单过滤与缺省兜底。 */
function translatePublicSettings(wire: PublicAuthSettingsWire): PublicAuthSettings {
  const methods = (Array.isArray(wire.login_methods) ? wire.login_methods : []).filter(isLoginMethod)
  const loginMethods: LoginMethod[] = methods.length > 0 ? methods : ['password']
  const loginMode: LoginMode = isLoginMode(wire.login_mode) ? wire.login_mode : 'modal'
  const oidcProviders: OidcProvider[] = (Array.isArray(wire.oidc_providers) ? wire.oidc_providers : []).map(
    (provider) => ({ id: provider.id, label: provider.label }),
  )
  return {
    available: wire.available,
    firstUser: wire.first_user,
    allowRegister: wire.allow_register,
    requireEmailOnRegister: wire.require_email_on_register,
    requireVerificationOnRegister: wire.require_verification_on_register,
    emailRecoveryEnabled: wire.email_recovery_enabled,
    loginMethods,
    loginMode,
    agreementTitle: wire.agreement_title,
    agreementContent: wire.agreement_content,
    oidcProviders,
    linuxDoEnabled: wire.linux_do_enabled,
  }
}

/** 策略文档 wire → 能力包投影；字段清单来自 `IDENTITY_POLICY_FIELDS`（不另写一份映射）。 */
function policyFromWire(wire: IdentityPolicyWire): IdentityPolicy {
  const policy = {} as IdentityPolicy
  for (const field of IDENTITY_POLICY_FIELDS) policy[field.key] = wire[field.wireKey]
  return policy
}

/** 策略文档投影 → wire snake_case 体；`0` 原样下发，缺省填充由后端负责。 */
function policyToWire(policy: IdentityPolicy): IdentityPolicyWire {
  const wire = {} as IdentityPolicyWire
  for (const field of IDENTITY_POLICY_FIELDS) wire[field.wireKey] = policy[field.key]
  return wire
}

/** 策略信封 wire（`{ policy, revision }`）→ 快照投影。 */
function policySnapshotFromWire(wire: IdentityPolicyEnvelopeWire): IdentityPolicySnapshot {
  return { policy: policyFromWire(wire.policy), revision: wire.revision }
}

/** 读取失败响应体的 `{code,message}`；非 JSON 时退化为空 code。 */
function readErrorBody(status: number, text: string): { code: string; message: string } {
  if (text.length === 0) return { code: '', message: `HTTP ${status}` }
  try {
    const body = JSON.parse(text) as { code?: unknown; message?: unknown }
    return {
      code: typeof body.code === 'string' ? body.code : '',
      message: typeof body.message === 'string' ? body.message : `HTTP ${status}`,
    }
  } catch {
    return { code: '', message: `HTTP ${status}` }
  }
}

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): IdentityError {
  let kind: IdentityErrorCode
  switch (code) {
    case 'identity.invalid':
      kind = 'invalid'
      break
    case 'identity.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'identity.denied':
      kind = 'denied'
      break
    case 'identity.conflict':
      kind = 'conflict'
      break
    case 'identity.rate_limited':
      kind = 'rate_limited'
      break
    case 'identity.unavailable':
      kind = 'unavailable'
      break
    case 'identity.avatar_missing':
      kind = 'avatar_missing'
      break
    case 'identity.route':
      kind = 'route'
      break
    case 'identity.method':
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
          kind = 'denied'
          break
        case 404:
          kind = 'route'
          break
        case 405:
          kind = 'method'
          break
        case 409:
          kind = 'conflict'
          break
        case 429:
          kind = 'rate_limited'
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
function isIdentityError(err: unknown): err is IdentityError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as IdentityError).kind === 'string' &&
    typeof (err as IdentityError).status === 'number' &&
    typeof (err as IdentityError).code === 'string'
  )
}

/** 把底层错误归一为分类化 IdentityError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): IdentityError {
  if (isIdentityError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

export function createIdentityAdapter(deps: IdentityAdapterDeps): IdentityAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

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

  async function getJson<T>(path: string, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      { method: 'GET', credentials: 'include', signal },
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

  /** 204 / 无正文 POST：统一检查状态，不解析响应体。 */
  async function postNoContent(path: string, body: unknown, signal?: AbortSignal): Promise<void> {
    const response = await fetchImpl(joinUrl(baseUrl, path), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      credentials: 'include',
      body: JSON.stringify(body),
      signal,
    })
    if (!response.ok) {
      const text = await response.text()
      const { code, message } = readErrorBody(response.status, text)
      throw classify(code, response.status, message)
    }
  }

  /** 204 / 无正文写请求（PATCH / POST）：统一检查状态，不解析响应体。 */
  async function writeNoContent(
    method: 'PATCH' | 'POST',
    path: string,
    body: unknown,
    signal?: AbortSignal,
  ): Promise<void> {
    const response = await fetchImpl(joinUrl(baseUrl, path), {
      method,
      headers: { 'Content-Type': 'application/json' },
      credentials: 'include',
      body: JSON.stringify(body),
      signal,
    })
    if (!response.ok) {
      const text = await response.text()
      const { code, message } = readErrorBody(response.status, text)
      throw classify(code, response.status, message)
    }
  }

  /** 管理目录筛选 → query 字符串；空字段不下发。 */
  function adminUsersQuery(query?: AdminUserQuery): string {
    if (!query) return ''
    const params = new URLSearchParams()
    if (query.search) params.set('search', query.search)
    if (query.role) params.set('role', query.role)
    if (query.status) params.set('status', query.status)
    if (query.group) params.set('group', query.group)
    if (typeof query.promoter === 'boolean') params.set('promoter', String(query.promoter))
    if (typeof query.page === 'number') params.set('page', String(query.page))
    if (typeof query.pageSize === 'number') params.set('page_size', String(query.pageSize))
    const raw = params.toString()
    return raw === '' ? '' : `?${raw}`
  }

  /** 活跃指标窗口天数 → query 字符串；省略 / 0 走后端默认，不下发参数。 */
  function activityQuery(days?: number): string {
    if (typeof days !== 'number' || !Number.isFinite(days) || days <= 0) return ''
    return `?days=${Math.trunc(days)}`
  }

  const adapter: IdentityAdapter = {
    register: (req, signal) => postJson<IdentitySession>('/identity/register', req, signal),
    login: (req, signal) => postJson<IdentitySession>('/identity/login', req, signal),
    async logout(signal) {
      const response = await fetchImpl(joinUrl(baseUrl, '/identity/logout'), {
        method: 'POST',
        credentials: 'include',
        signal,
      })
      if (!response.ok) {
        const text = await response.text()
        const { code, message } = readErrorBody(response.status, text)
        throw classify(code, response.status, message)
      }
    },
    loginWithCode: (req, signal) => postJson<IdentitySession>('/identity/codes/login', req, signal),
    requestCode: (req, signal) => postJson<IdentityChallenge>('/identity/codes', req, signal),
    changePassword: (req, signal) => postJson<IdentitySession>('/identity/password', req, signal),
    changeEmail: (req, signal) => postNoContent('/identity/email', req, signal),
    verifyEmail: (req, signal) => postNoContent('/identity/email/verify', req, signal),
    resetPassword: (req, signal) => postNoContent('/identity/reset', req, signal),
    getProfile: (signal) => getJson<IdentityProfile>('/identity/profile', signal),
    getAvatar(signal) {
      return readBinary('/identity/avatar', signal)
    },
    async updateAvatar(body, signal) {
      const response = await fetchImpl(joinUrl(baseUrl, '/identity/avatar'), {
        method: 'POST',
        headers: { 'Content-Type': 'image/png' },
        credentials: 'include',
        body: body as BodyInit,
        signal,
      })
      if (!response.ok) {
        const text = await response.text()
        const { code, message } = readErrorBody(response.status, text)
        throw classify(code, response.status, message)
      }
      const text = await response.text()
      // 成功响应体为 `{"avatar_version": <number>}`；这里按 wire 解析版本号。
      let avatarVersion = 0
      try {
        const body = JSON.parse(text) as { avatar_version?: unknown }
        avatarVersion = typeof body.avatar_version === 'number' ? body.avatar_version : 0
      } catch {
        avatarVersion = 0
      }
      return { avatar_version: avatarVersion }
    },
    selectAvatarPreset: (preset, signal) =>
      postJson<IdentityProfile>('/identity/avatar/preset', { preset }, signal),
    resetAvatar: (signal) => postJson<IdentityProfile>('/identity/avatar/default', {}, signal),
    begin: (req, signal) => postJson<IdentityAuthURL>('/identity/oauth/begin', req, signal),
    complete: (req, signal) => postJson<IdentitySession>('/identity/oauth/complete', req, signal),
    async getPublicSettings(signal) {
      const wire = await getJson<PublicAuthSettingsWire>('/identity/settings', signal)
      return translatePublicSettings(wire)
    },

    listUsers: (query, signal) =>
      getJson<AdminUserPageWire>(`/admin/users${adminUsersQuery(query)}`, signal),
    getUserDetail: (userId, signal) => getJson<AdminUserDetailWire>(`/admin/users/${encodeURIComponent(userId)}`, signal),
    createUser: (req, signal) => postJson<AdminUserDetailWire>('/admin/users', req, signal),
    updateUser: (userId, req, signal) =>
      writeNoContent('PATCH', `/admin/users/${encodeURIComponent(userId)}`, req, signal),
    disableUser: (userId, signal) =>
      writeNoContent('POST', `/admin/users/${encodeURIComponent(userId)}/disable`, {}, signal),
    bulkDisableUsers: (userIds, signal) =>
      postJson<BulkDisableResultWire>('/admin/users/bulk-disable', { user_ids: userIds }, signal),

    async getPolicy(signal) {
      const wire = await getJson<IdentityPolicyEnvelopeWire>('/identity/admin/policy', signal)
      return policySnapshotFromWire(wire)
    },
    async savePolicy(draft, expectedRevision, signal) {
      const wire = await putJson<IdentityPolicyEnvelopeWire>(
        '/identity/admin/policy',
        { policy: policyToWire(draft), expected_revision: expectedRevision },
        signal,
      )
      return policySnapshotFromWire(wire)
    },
    async resetPolicy(expectedRevision, signal) {
      const wire = await postJson<IdentityPolicyEnvelopeWire>(
        '/identity/admin/policy/reset',
        { expected_revision: expectedRevision },
        signal,
      )
      return policySnapshotFromWire(wire)
    },

    getActivityMetrics: (days, signal) =>
      getJson<IdentityActivityMetricsWire>(`/identity/admin/activity${activityQuery(days)}`, signal),
  }

  async function readBinary(path: string, signal?: AbortSignal): Promise<ArrayBuffer> {
    const response = await fetchImpl(joinUrl(baseUrl, path), {
      method: 'GET',
      credentials: 'include',
      signal,
    })
    if (!response.ok) {
      const text = await response.text()
      const { code, message } = readErrorBody(response.status, text)
      throw classify(code, response.status, message)
    }
    return response.arrayBuffer()
  }

  // 归一化网络 / abort / 分类错误：包装各方法以保留原始失败语义。
  return wrap(adapter)
}

function wrap(adapter: IdentityAdapter): IdentityAdapter {
  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })
  return {
    register: (req, signal) => run(() => adapter.register(req, signal)),
    login: (req, signal) => run(() => adapter.login(req, signal)),
    logout: (signal) => run(() => adapter.logout(signal)),
    loginWithCode: (req, signal) => run(() => adapter.loginWithCode(req, signal)),
    requestCode: (req, signal) => run(() => adapter.requestCode(req, signal)),
    changePassword: (req, signal) => run(() => adapter.changePassword(req, signal)),
    changeEmail: (req, signal) => run(() => adapter.changeEmail(req, signal)),
    verifyEmail: (req, signal) => run(() => adapter.verifyEmail(req, signal)),
    resetPassword: (req, signal) => run(() => adapter.resetPassword(req, signal)),
    getProfile: (signal) => run(() => adapter.getProfile(signal)),
    getAvatar: (signal) => run(() => adapter.getAvatar(signal)),
    updateAvatar: (body, signal) => run(() => adapter.updateAvatar(body, signal)),
    selectAvatarPreset: (preset, signal) => run(() => adapter.selectAvatarPreset(preset, signal)),
    resetAvatar: (signal) => run(() => adapter.resetAvatar(signal)),
    begin: (req, signal) => run(() => adapter.begin(req, signal)),
    complete: (req, signal) => run(() => adapter.complete(req, signal)),
    getPublicSettings: (signal) => run(() => adapter.getPublicSettings(signal)),
    listUsers: (query, signal) => run(() => adapter.listUsers(query, signal)),
    getUserDetail: (userId, signal) => run(() => adapter.getUserDetail(userId, signal)),
    createUser: (req, signal) => run(() => adapter.createUser(req, signal)),
    updateUser: (userId, req, signal) => run(() => adapter.updateUser(userId, req, signal)),
    disableUser: (userId, signal) => run(() => adapter.disableUser(userId, signal)),
    bulkDisableUsers: (userIds, signal) => run(() => adapter.bulkDisableUsers(userIds, signal)),
    getPolicy: (signal) => run(() => adapter.getPolicy(signal)),
    savePolicy: (draft, expectedRevision, signal) =>
      run(() => adapter.savePolicy(draft, expectedRevision, signal)),
    resetPolicy: (expectedRevision, signal) =>
      run(() => adapter.resetPolicy(expectedRevision, signal)),
    getActivityMetrics: (days, signal) =>
      run(() => adapter.getActivityMetrics(days, signal)),
  }
}
