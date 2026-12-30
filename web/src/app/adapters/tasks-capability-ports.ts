import type {
  TaskAdapter,
  TaskError,
  TaskLogEntryDTO,
  TaskLogPageDTO,
  TaskListItemDTO,
  TaskListPageDTO,
  TaskListQueryDTO,
  TaskProviderQueryDTO,
  TaskRescueResultDTO,
  TaskSnapshotDTO,
  TaskWireStatus,
} from '@/capabilities/task'
import type { AssetsAdapter, AssetsResolvedURL } from '@/capabilities/assets'
import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import {
  TASK_LOG_PAGE_SIZE,
  TASK_PAGE_SIZE,
  TaskPortError,
  createUnavailableTasksPorts,
  emptySyncState,
  wiredTaskAxes,
  type CanvasOption,
  type ModelOption,
  type TaskActionHint,
  type TaskAssetResolveMode,
  type TaskBilling,
  type TaskCancelResult,
  type TaskFailureKind,
  type TaskFilters,
  type TaskItem,
  type TaskKind,
  type TaskLogEntry,
  type TaskLogLevel,
  type TaskLogPage,
  type TaskListPage,
  type TaskMedia,
  type TaskRescueResource,
  type TaskRescueResult,
  type TaskResolvedAssetURL,
  type TaskRetryGateResult,
  type TaskStatus,
  type TasksPorts,
} from '@/features/tasks'

/**
 * task 能力包 + 公共目录接口 → tasks 域端口翻译（装配层）。
 *
 * 真实接通的轴：
 * - `catalog.list` ← `GET /api/tasks`（owner-scoped 分页 + 精确筛选 + 关键词服务端检索）；
 * - `catalog.get` ← `GET /api/tasks/{id}`（统一快照）；
 * - `catalog.logs` ← `GET /api/tasks/{id}/logs?page=&page_size=`（owner-scoped，最新在前；
 *   按请求页读取，前端在详情内追加翻页）；
 * - `actions.queryProvider` ← `GET /api/tasks/{id}/provider-query`（**只读本地任务快照**里的
 *   provider_request_id / provider_cancel_status / 取消请求等事实，不向上游发请求、不改状态）；
 * - `actions.cancel` ← `POST /api/tasks/{id}/cancel`（可选 `{reason}`；回执区分已取消 / 已请求取消）；
 * - `actions.retry` ← `POST /api/tasks/{id}/retry`（**只调用重试授权门禁**，返回最高可扣授权额，
 *   不返回重排队任务、不刷新为“已重跑”；UI 只展示授权结果与“门禁不改状态”说明）；
 * - `actions.recoverMedia` ← `POST /api/tasks/{id}/recover-media`（主人端重存已出片但落库失败的
 *   产物；资格闸门、打捞源与尝试计数由后端裁决；回执只含 recovered / replayed + 产物资源）；
 * - `access.resolve` ← assets 访问轴 `resolve`（按资源 ID 签出预览 / 播放 / 下载读地址，按需调用）；
 * - `meta.listModels` ← 公共 `GET /api/models`（不是 admin-only `/admin/logical-models`）；
 * - `meta.listCanvases` ← `GET /api/canvases`（Cookie 会话下的 owner-scoped 画布目录）。
 *
 * 状态映射：域 `cancelled` ↔ wire `canceled`（列表筛选入参、列表项、快照、取消回执、重试门禁）。
 * 诚实降级：
 * - `filters.status = 'active'` 后端不支持单值：分别以 `queued` / `running` 精确查询并合并当页；
 * - `catalog.logs` 按请求页读取（最多 200 条/页）；详情内“加载更多”追加下一页；
 * - `exportDiagnostics` / `sync` 无端点：沿用 fallback 的诚实拒绝 / 空态（availability 对应轴
 *   false，UI 禁用并说明）；`available` 仅为真实接入的任务目录轴置 true，不会把缺口动作伪装成成功。
 * - 未注入 assets 访问能力时 `access.resolve` 走 fallback 诚实拒绝，不伪造直链。
 * - 无 `accountScope`（未登录 / profile 未就绪）：直接返回不可用端口，不发任何请求。
 */

export type TaskCapability = Pick<
  TaskAdapter,
  'listTasks' | 'snapshot' | 'logs' | 'queryProvider' | 'cancel' | 'retry' | 'rescueMedia'
>

/** assets 访问轴：按资源 ID 签出产物读地址（预览 / 播放 / 下载）。 */
export type TaskAssetResolveCapability = Pick<AssetsAdapter, 'resolve'>

export interface TasksCapabilityPortsOptions {
  /** 当前 profile 的真实 user_id；空串表示未登录，返回诚实 unavailable 且不发请求。 */
  accountScope: string
  /** 与 capability runtime 相同的 baseUrl（默认 VITE_API_BASE=/api）。 */
  baseUrl?: string
  fetchImpl: FetchLike
  fallback?: TasksPorts
  /** 产物资源 URL 签出能力；未注入时 access 轴诚实拒绝。 */
  assets?: TaskAssetResolveCapability
}

/** `/api/models` 公共目录行的最小 wire 形状（对齐 backend logicalmodel.LogicalModel）。 */
interface PublicModelWire {
  id?: string
  code?: string
  name?: string
}

/** `/api/canvases` 最小 wire 形状（对齐 backend modules/canvas CanvasSummary）。 */
interface CanvasListWire {
  items?: Array<{ id?: string; title?: string }>
}

const WIRE_TYPE_BY_KIND: Partial<Record<TaskKind, string>> = {
  image: 'canvas_image',
  video: 'canvas_video',
  text: 'canvas_text',
  audio: 'canvas_audio',
  agent: 'agent_run',
  agent_model_step: 'agent_model_step',
}

const KIND_BY_WIRE_TYPE: Readonly<Record<string, TaskKind>> = {
  canvas_image: 'image',
  canvas_video: 'video',
  canvas_text: 'text',
  canvas_audio: 'audio',
  agent_run: 'agent',
  agent_model_step: 'agent_model_step',
}

const KIND_BY_CAPABILITY: Readonly<Record<string, TaskKind>> = {
  image: 'image',
  video: 'video',
  text: 'text',
  audio: 'audio',
  'agent.run': 'agent',
  'agent.model_step': 'agent_model_step',
}

const STATUS_TO_DOMAIN: Readonly<Record<string, TaskStatus>> = {
  queued: 'queued',
  running: 'running',
  succeeded: 'succeeded',
  failed: 'failed',
  // 后端 wire 单 l；域统一双 l（入参与返回双向映射）。
  canceled: 'cancelled',
  cancelled: 'cancelled',
}

function isTaskError(value: unknown): value is TaskError {
  return (
    typeof value === 'object' &&
    value !== null &&
    typeof (value as TaskError).kind === 'string' &&
    typeof (value as TaskError).status === 'number' &&
    typeof (value as TaskError).code === 'string' &&
    typeof (value as TaskError).message === 'string'
  )
}

function classifyMetaError(err: HttpError): TaskPortError {
  let kind: TaskFailureKind
  switch (err.status) {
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
  return new TaskPortError({ kind, status: err.status, code: err.code ?? '', message: err.message })
}

/** 能力包 TaskError / 目录 HTTP 失败 → 域 TaskPortError（保留分类、状态与原始 code）。 */
function toPortError(err: unknown): TaskPortError {
  if (err instanceof TaskPortError) return err
  if (isTaskError(err)) {
    return new TaskPortError({
      kind: err.kind,
      status: err.status,
      code: err.code,
      message: err.message,
    })
  }
  if (err instanceof HttpError) return classifyMetaError(err)
  if (err instanceof Error && err.name === 'AbortError') {
    return new TaskPortError({ kind: 'aborted', status: 0, code: '', message: err.message })
  }
  return new TaskPortError({
    kind: 'network',
    status: 0,
    code: '',
    message: err instanceof Error ? err.message : String(err),
  })
}

async function callPort<T>(fn: () => Promise<T>): Promise<T> {
  try {
    return await fn()
  } catch (err) {
    throw toPortError(err)
  }
}

function textOrEmpty(value: string | null | undefined): string {
  return typeof value === 'string' ? value.trim() : ''
}

function trimmedOrNull(value: string | null | undefined): string | null {
  const text = textOrEmpty(value)
  return text === '' ? null : text
}

function numberOr0(value: number | null | undefined): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : 0
}

function parseTime(value: string | null | undefined): number {
  if (typeof value !== 'string' || value === '') return 0
  const parsed = Date.parse(value)
  // Go 零值 time (0001-01-01) 不当作真实时间。
  return Number.isFinite(parsed) && parsed > 0 ? parsed : 0
}

function optionalTime(value: string | null | undefined): number | null {
  const parsed = parseTime(value)
  return parsed > 0 ? parsed : null
}

/** 微积分 → 积分（1 积分 = 1,000,000 微积分）；未授权 / 非正数视为无金额。 */
function creditsOrNull(microcredits: number | null | undefined): number | null {
  if (typeof microcredits !== 'number' || !Number.isFinite(microcredits) || microcredits <= 0) {
    return null
  }
  return microcredits / 1_000_000
}

function toDomainStatus(raw: unknown): TaskStatus {
  const key = typeof raw === 'string' ? raw.trim().toLowerCase() : ''
  const mapped = STATUS_TO_DOMAIN[key]
  if (mapped) return mapped
  throw new TaskPortError({
    kind: 'invalid',
    status: 0,
    code: 'task.invalid',
    message: `unexpected task status: ${String(raw)}`,
  })
}

function taskKindOf(type: string | undefined, capability: string | undefined): TaskKind {
  const wireType = textOrEmpty(type).toLowerCase()
  if (wireType !== '') {
    const byType = KIND_BY_WIRE_TYPE[wireType]
    if (byType) return byType
  }
  const wireCapability = textOrEmpty(capability).toLowerCase()
  if (wireCapability !== '') {
    const byCapability = KIND_BY_CAPABILITY[wireCapability]
    if (byCapability) return byCapability
  }
  return 'other'
}

function clampProgress(value: number | null | undefined): number | null {
  if (typeof value !== 'number' || !Number.isFinite(value)) return null
  return Math.min(100, Math.max(0, Math.round(value)))
}

function resourceKind(kind: string | undefined): TaskKind {
  const normalized = textOrEmpty(kind).toLowerCase()
  if (
    normalized === 'image' ||
    normalized === 'video' ||
    normalized === 'text' ||
    normalized === 'audio'
  ) {
    return normalized
  }
  return 'other'
}

function mapResources(resources: unknown): TaskMedia[] {
  if (!Array.isArray(resources)) return []
  const out: TaskMedia[] = []
  for (const raw of resources) {
    if (typeof raw !== 'object' || raw === null) continue
    const resource = raw as { id?: unknown; kind?: unknown; role?: unknown; name?: unknown }
    if (typeof resource.id !== 'string' || resource.id.trim() === '') continue
    out.push({
      mediaId: resource.id,
      kind: resourceKind(typeof resource.kind === 'string' ? resource.kind : undefined),
      // 任务快照只给资源身份；资源 URL 需由 assets 访问轴签发，这里留空不伪造。
      url: '',
      thumbUrl: '',
      width: null,
      height: null,
      durationMillis: null,
      label: typeof resource.name === 'string' && resource.name.trim() !== '' ? resource.name.trim() : resource.id,
      role: trimmedOrNull(typeof resource.role === 'string' ? resource.role : undefined),
    })
  }
  return out
}

function mapBilling(raw: unknown): TaskBilling | null {
  if (typeof raw !== 'object' || raw === null) return null
  const billing = raw as Partial<TaskSnapshotDTO['billing']>
  return {
    orderId: textOrEmpty(billing.order_id),
    status: textOrEmpty(billing.status),
    amountMicrocredits: numberOr0(billing.amount),
    chargedMicrocredits: numberOr0(billing.charged),
    refundedMicrocredits: numberOr0(billing.refunded),
    amountCredits: creditsOrNull(billing.amount),
    chargedCredits: creditsOrNull(billing.charged),
    refundedCredits: creditsOrNull(billing.refunded),
  }
}

function mapActions(raw: unknown): TaskActionHint[] {
  if (!Array.isArray(raw)) return []
  const out: TaskActionHint[] = []
  for (const item of raw) {
    if (typeof item !== 'object' || item === null) continue
    const action = item as { name?: unknown; enabled?: unknown; reason?: unknown }
    const name = textOrEmpty(typeof action.name === 'string' ? action.name : undefined)
    if (name === '') continue
    out.push({
      name,
      enabled: action.enabled === true,
      reason: trimmedOrNull(typeof action.reason === 'string' ? action.reason : undefined),
    })
  }
  return out
}

function rawResultOf(result: unknown): string {
  if (typeof result === 'string') return result
  if (result === undefined || result === null) return ''
  try {
    const serialized = JSON.stringify(result, null, 2)
    return typeof serialized === 'string' ? serialized : ''
  } catch {
    return ''
  }
}

/** 派生展示标题：wire 无 title；按 operation / business_ref / type / id 依次回退真实字段。 */
function displayTitle(fields: {
  id: string
  operation?: string
  business_ref?: string
  type?: string
}): string {
  return (
    textOrEmpty(fields.operation) ||
    textOrEmpty(fields.business_ref) ||
    textOrEmpty(fields.type) ||
    fields.id
  )
}

function mapListItem(raw: TaskListItemDTO): TaskItem {
  if (typeof raw !== 'object' || raw === null || typeof raw.id !== 'string') {
    throw new TaskPortError({
      kind: 'invalid',
      status: 0,
      code: 'task.invalid',
      message: 'task list item is missing its id',
    })
  }
  const id = raw.id
  const status = toDomainStatus(raw.status)
  const type = textOrEmpty(raw.type)
  const capability = textOrEmpty(raw.capability)
  const targetKind = textOrEmpty(raw.target_kind)
  const targetId = textOrEmpty(raw.target_id)
  const modelKey = textOrEmpty(raw.model)
  const modelId = textOrEmpty(raw.logical_model_id)
  const isCanvas = targetKind === 'canvas'
  const createdAt = parseTime(raw.created_at)
  const updatedAt = parseTime(raw.updated_at) || createdAt
  return {
    id,
    title: displayTitle(raw),
    status,
    kind: taskKindOf(type, capability),
    type,
    capability,
    operation: trimmedOrNull(raw.operation),
    consumerKind: textOrEmpty(raw.consumer_kind),
    targetKind,
    targetId,
    businessRef: trimmedOrNull(raw.business_ref),
    modelId,
    modelKey,
    // 目录名称在 hook 用 /api/models 解析；这里先保留真实冻结键，不编造显示名。
    modelName: modelKey,
    canvasId: isCanvas ? targetId : '',
    canvasName: isCanvas ? targetId : '',
    stage: trimmedOrNull(raw.stage),
    progress: clampProgress(raw.progress),
    attempts: numberOr0(raw.attempts),
    error: trimmedOrNull(raw.error),
    credits: creditsOrNull(raw.authorized_microcredits),
    billing: null,
    cancelRequested: raw.cancel_requested === true,
    cancelReason: null,
    providerRequestId: null,
    providerCancelStatus: trimmedOrNull(raw.provider_cancel_status),
    unbilled: false,
    // 后端列表项 / 快照均不含提示词正文：留空，页面说明不可用。
    prompt: '',
    media: mapResources(raw.resources),
    logs: [],
    rawResult: '',
    sync: emptySyncState(),
    actions: [],
    createdAt,
    updatedAt,
    completedAt: optionalTime(raw.completed_at),
  }
}

function mapSnapshot(raw: TaskSnapshotDTO): TaskItem {
  if (
    typeof raw !== 'object' ||
    raw === null ||
    typeof raw.id !== 'string' ||
    typeof raw.execution !== 'object' ||
    raw.execution === null
  ) {
    throw new TaskPortError({
      kind: 'invalid',
      status: 0,
      code: 'task.invalid',
      message: 'task snapshot is missing required fields',
    })
  }
  const execution = raw.execution
  const status = toDomainStatus(execution.status)
  const type = textOrEmpty(raw.type)
  const targetKind = textOrEmpty(raw.target_kind)
  const targetId = textOrEmpty(raw.target_id)
  const isCanvas = targetKind === 'canvas'
  const billing = mapBilling(raw.billing)
  const createdAt = parseTime(raw.created_at)
  const updatedAt = parseTime(raw.updated_at) || createdAt
  return {
    id: raw.id,
    title: displayTitle({ id: raw.id, type: raw.type, business_ref: raw.business_ref }),
    status,
    kind: taskKindOf(type, undefined),
    type,
    // 快照合同不含 capability / operation / model：留空，由 mergeTaskDetail 保留列表身份。
    capability: '',
    operation: null,
    consumerKind: textOrEmpty(raw.consumer_kind),
    targetKind,
    targetId,
    businessRef: trimmedOrNull(raw.business_ref),
    modelId: '',
    modelKey: '',
    modelName: '',
    canvasId: isCanvas ? targetId : '',
    canvasName: isCanvas ? targetId : '',
    stage: trimmedOrNull(execution.stage),
    progress: clampProgress(execution.progress),
    attempts: numberOr0(execution.attempts),
    error: trimmedOrNull(execution.error),
    credits: creditsOrNull(billing?.amountMicrocredits) ?? creditsOrNull(billing?.chargedMicrocredits),
    billing,
    cancelRequested: execution.cancel_requested === true,
    cancelReason: trimmedOrNull(execution.cancel_reason),
    providerRequestId: trimmedOrNull(execution.provider_request_id),
    providerCancelStatus: trimmedOrNull(execution.provider_cancel_status),
    unbilled: execution.unbilled === true,
    prompt: '',
    media: mapResources(raw.resources),
    logs: [],
    rawResult: rawResultOf(raw.result),
    sync: emptySyncState(),
    actions: mapActions(raw.actions),
    createdAt,
    updatedAt,
    completedAt: optionalTime(raw.completed_at),
  }
}

function mapCancelResult(handle: {
  task_id?: string
  status: TaskWireStatus
  replayed?: boolean
  cancel_requested?: boolean
  provider_cancel_status?: string
}): TaskCancelResult {
  return {
    taskId: textOrEmpty(handle.task_id),
    status: toDomainStatus(handle.status),
    replayed: handle.replayed === true,
    cancelRequested: handle.cancel_requested === true,
    providerCancelStatus: trimmedOrNull(handle.provider_cancel_status),
  }
}

function mapRetryGateResult(authorization: {
  task_id: string
  order_id: string
  status: TaskWireStatus
  max_charge_microcredits: number
}): TaskRetryGateResult {
  const maxChargeMicrocredits = numberOr0(authorization.max_charge_microcredits)
  return {
    taskId: textOrEmpty(authorization.task_id),
    orderId: textOrEmpty(authorization.order_id),
    status: toDomainStatus(authorization.status),
    maxChargeMicrocredits,
    maxChargeCredits: maxChargeMicrocredits / 1_000_000,
  }
}

function mapRescueResource(resource: TaskRescueResultDTO['resource']): TaskRescueResource | null {
  if (!resource) return null
  return {
    id: textOrEmpty(resource.id),
    kind: resourceKind(resource.kind),
    role: trimmedOrNull(resource.role),
    name: textOrEmpty(resource.name),
  }
}

function mapRescueResult(dto: TaskRescueResultDTO): TaskRescueResult {
  return {
    taskId: textOrEmpty(dto.task_id),
    status: dto.status === 'replayed' ? 'replayed' : 'recovered',
    replayed: dto.replayed === true,
    resource: mapRescueResource(dto.resource),
  }
}

/** 签名有效期 → epoch；非法 / 空串 fail-safe 归 null（不回落 0 / 负 epoch）。 */
function parseExpiresAt(expiresAt: AssetsResolvedURL['expires_at']): number | null {
  if (expiresAt === null || expiresAt === '') return null
  const epoch = Date.parse(expiresAt)
  return Number.isNaN(epoch) ? null : epoch
}

function mapResolvedURL(dto: AssetsResolvedURL): TaskResolvedAssetURL {
  return { url: textOrEmpty(dto.url), expiresAt: parseExpiresAt(dto.expires_at) }
}

/** 后端日志级别词汇 → 域三级；未知值归 info，不伪造级别。 */
function mapLogLevel(raw: unknown): TaskLogLevel {
  const value = textOrEmpty(typeof raw === 'string' ? raw : undefined).toLowerCase()
  switch (value) {
    case 'warn':
    case 'warning':
      return 'warn'
    case 'error':
    case 'fatal':
      return 'error'
    default:
      return 'info'
  }
}

/**
 * 日志页 → 域日志页。后端已按最新在前排序；空 message 或畸形条目跳过，
 * 载荷 / id 等额外字段不属于域读模型（详情只展示时间 / 级别 / 消息）。
 * `hasNext` 以已加载条数与服务端 total 比较得出；缺省字段按空页诚实降级。
 */
function mapTaskLogs(page: TaskLogPageDTO | null | undefined): TaskLogPage {
  const rows: TaskLogEntryDTO[] = Array.isArray(page?.items) ? page.items : []
  const items: TaskLogEntry[] = []
  for (const row of rows) {
    if (typeof row !== 'object' || row === null) continue
    const message = typeof row.message === 'string' ? row.message.trim() : ''
    if (message === '') continue
    items.push({
      at: parseTime(row.created_at),
      level: mapLogLevel(row.level),
      message,
    })
  }
  const total = typeof page?.total === 'number' && Number.isFinite(page.total) ? page.total : items.length
  const pageNo = typeof page?.page === 'number' && Number.isFinite(page.page) ? page.page : 1
  const pageSize =
    typeof page?.page_size === 'number' && Number.isFinite(page.page_size)
      ? page.page_size
      : TASK_LOG_PAGE_SIZE
  return { items, total, page: pageNo, pageSize, hasNext: items.length < total }
}

/**
 * 只读上游事实 → 展示用键值表。只保留服务端真实返回的非空字段与有效时间；
 * Go 零值时间（0001-01-01）与空串不进入展示，不补造任何字段。
 */
function mapProviderQueryFacts(raw: TaskProviderQueryDTO): Record<string, string> {
  const facts: Record<string, string> = {}
  const put = (key: string, value: string | undefined): void => {
    const text = textOrEmpty(value)
    if (text !== '') facts[key] = text
  }
  const putTime = (key: string, value: string | undefined): void => {
    if (optionalTime(value) !== null) put(key, value)
  }
  put('task_id', raw.task_id)
  put('source', raw.source)
  put('status', raw.status)
  put('stage', raw.stage)
  if (typeof raw.attempts === 'number' && Number.isFinite(raw.attempts)) {
    facts.attempts = String(raw.attempts)
  }
  put('provider_request_id', raw.provider_request_id)
  put('provider_cancel_status', raw.provider_cancel_status)
  if (raw.cancel_requested === true) facts.cancel_requested = 'true'
  putTime('cancel_requested_at', raw.cancel_requested_at)
  put('cancel_reason', raw.cancel_reason)
  put('error', raw.error)
  putTime('updated_at', raw.updated_at)
  putTime('completed_at', raw.completed_at)
  return facts
}

function pageHasNext(dto: TaskListPageDTO, page: number, pageSize: number): boolean {
  const currentPage = typeof dto.page === 'number' && dto.page > 0 ? dto.page : page
  const currentSize = typeof dto.page_size === 'number' && dto.page_size > 0 ? dto.page_size : pageSize
  return currentPage * currentSize < numberOr0(dto.total)
}

function metaFailure(err: unknown): TaskPortError {
  if (err instanceof HttpError) return classifyMetaError(err)
  if (err instanceof Error && err.name === 'AbortError') {
    return new TaskPortError({ kind: 'aborted', status: 0, code: '', message: err.message })
  }
  return new TaskPortError({
    kind: 'network',
    status: 0,
    code: '',
    message: err instanceof Error ? err.message : String(err),
  })
}

function listQueryFor(
  filters: TaskFilters,
  page: number,
  pageSize: number,
): TaskListQueryDTO {
  const query: TaskListQueryDTO = { page, page_size: pageSize }
  if (filters.canvasId !== null && filters.canvasId !== '') query.canvas_id = filters.canvasId
  if (filters.modelId !== null && filters.modelId !== '') {
    query.logical_model_id = filters.modelId
  }
  if (filters.kind !== null) {
    const wireType = WIRE_TYPE_BY_KIND[filters.kind]
    if (wireType === undefined) {
      throw new TaskPortError({
        kind: 'invalid',
        status: 0,
        code: 'task.invalid',
        message: `task kind cannot be filtered by the backend: ${filters.kind}`,
      })
    }
    query.type = wireType
  }
  switch (filters.status) {
    case 'all':
      break
    case 'succeeded':
      query.status = 'succeeded'
      break
    case 'failed':
      query.status = 'failed'
      break
    case 'cancelled':
      // 域 cancelled 入参 → 后端 wire canceled。
      query.status = 'canceled'
      break
    case 'active':
      // `active` 不是合法 wire 单值：由调用方分别查 queued / running 后合并。
      break
  }
  // keyword 服务端检索：trim 后为空则不传参数，避免空串参与过滤。
  const keyword = textOrEmpty(filters.keyword)
  if (keyword !== '') query.keyword = keyword
  return query
}

export function createTasksCapabilityPorts(
  task: TaskCapability,
  options: TasksCapabilityPortsOptions,
): TasksPorts {
  const accountScope = options.accountScope.trim()
  if (accountScope === '') {
    // 未登录 / profile 未就绪：不解析目录、不发任何请求；页面显示登录提示。
    return {
      ...createUnavailableTasksPorts(''),
      unavailable: 'unauthenticated',
    }
  }

  const baseUrl = options.baseUrl ?? ''
  const fetchImpl = options.fetchImpl
  const fallback = options.fallback ?? createUnavailableTasksPorts(accountScope)
  const assets = options.assets

  const fetchMeta = async <T>(path: string, signal?: AbortSignal): Promise<T> => {
    try {
      return requestJson<T>(
        joinUrl(baseUrl, path),
        { method: 'GET', credentials: 'include', signal },
        fetchImpl,
      )
    } catch (err) {
      throw metaFailure(err)
    }
  }

  const list = (
    filters: TaskFilters,
    pageRequest: { page: number; pageSize: number },
    signal?: AbortSignal,
  ): Promise<TaskListPage> =>
    callPort(async () => {
      const requestedPage =
        Number.isFinite(pageRequest.page) && pageRequest.page >= 1
          ? Math.floor(pageRequest.page)
          : 1
      const requestedSize =
        Number.isFinite(pageRequest.pageSize) && pageRequest.pageSize >= 1
          ? Math.min(100, Math.floor(pageRequest.pageSize))
          : TASK_PAGE_SIZE
      const baseQuery = listQueryFor(filters, requestedPage, requestedSize)

      if (filters.status === 'active') {
        // 后端只接受单一精确 status：并行取 queued / running 当页后合并，total 为两者之和。
        const [queued, running] = await Promise.all([
          task.listTasks({ ...baseQuery, status: 'queued' }, signal),
          task.listTasks({ ...baseQuery, status: 'running' }, signal),
        ])
        const queuedItems = Array.isArray(queued.items) ? queued.items : []
        const runningItems = Array.isArray(running.items) ? running.items : []
        const items = [...queuedItems, ...runningItems].map(mapListItem)
        // 与后端列表一致的稳定顺序：created_at DESC, id DESC。
        items.sort(
          (a, b) =>
            b.createdAt - a.createdAt ||
            (a.id < b.id ? 1 : a.id > b.id ? -1 : 0),
        )
        return {
          items,
          total: numberOr0(queued.total) + numberOr0(running.total),
          page: requestedPage,
          pageSize: requestedSize,
          hasNext:
            pageHasNext(queued, requestedPage, requestedSize) ||
            pageHasNext(running, requestedPage, requestedSize),
        }
      }

      const result = await task.listTasks(baseQuery, signal)
      const rawItems = Array.isArray(result.items) ? result.items : []
      const currentPage =
        typeof result.page === 'number' && result.page > 0 ? result.page : requestedPage
      const currentSize =
        typeof result.page_size === 'number' && result.page_size > 0
          ? result.page_size
          : requestedSize
      return {
        items: rawItems.map(mapListItem),
        total: numberOr0(result.total),
        page: currentPage,
        pageSize: currentSize,
        hasNext: pageHasNext(result, currentPage, currentSize),
      }
    })

  const listModels = (signal?: AbortSignal): Promise<ModelOption[]> =>
    callPort(async () => {
      const wire = await fetchMeta<PublicModelWire[] | null>('/models', signal)
      const rows = Array.isArray(wire) ? wire : []
      const seen = new Set<string>()
      const options_: ModelOption[] = []
      for (const row of rows) {
        if (typeof row !== 'object' || row === null || typeof row.id !== 'string') continue
        const id = row.id.trim()
        if (id === '' || seen.has(id)) continue
        seen.add(id)
        options_.push({
          id,
          name: textOrEmpty(row.name) || textOrEmpty(row.code) || id,
        })
      }
      return options_
    })

  const listCanvases = (signal?: AbortSignal): Promise<CanvasOption[]> =>
    callPort(async () => {
      const wire = await fetchMeta<CanvasListWire | null>('/canvases', signal)
      const rows = Array.isArray(wire?.items) ? wire.items : []
      const seen = new Set<string>()
      const options_: CanvasOption[] = []
      for (const row of rows) {
        if (typeof row !== 'object' || row === null || typeof row.id !== 'string') continue
        const id = row.id.trim()
        if (id === '' || seen.has(id)) continue
        seen.add(id)
        options_.push({ id, name: textOrEmpty(row.title) || id })
      }
      return options_
    })

  return {
    ...fallback,
    available: true,
    unavailable: null,
    accountScope,
    availability: {
      ...wiredTaskAxes(),
      assetsAccess: typeof assets?.resolve === 'function',
    },
    catalog: {
      list,
      get: (taskId, signal) =>
        callPort(async () => mapSnapshot(await task.snapshot(taskId, signal))),
      logs: (taskId, request, signal) =>
        callPort(async () =>
          mapTaskLogs(
            await task.logs(
              taskId,
              { page: request?.page ?? 1, page_size: request?.pageSize ?? TASK_LOG_PAGE_SIZE },
              signal,
            ),
          ),
        ),
    },
    actions: {
      retry: (taskId, signal) =>
        callPort(async () => mapRetryGateResult(await task.retry(taskId, signal))),
      cancel: (taskId, req, signal) =>
        callPort(async () => mapCancelResult(await task.cancel(taskId, req, signal))),
      recoverMedia: (taskId, signal) =>
        callPort(async () => mapRescueResult(await task.rescueMedia(taskId, signal))),
      queryProvider: (taskId, signal) =>
        callPort(async () => mapProviderQueryFacts(await task.queryProvider(taskId, signal))),
      exportDiagnostics: (taskId, signal) => fallback.actions.exportDiagnostics(taskId, signal),
    },
    access: {
      resolve: (resourceId: string, mode: TaskAssetResolveMode, signal?: AbortSignal) => {
        if (typeof assets?.resolve !== 'function') {
          return fallback.access.resolve(resourceId, mode, signal)
        }
        return callPort(async () =>
          mapResolvedURL(await assets.resolve(resourceId, mode, signal)),
        )
      },
    },
    // 同步轴后端不存在：沿用 fallback 的不可用空态 / 拒绝。
    sync: fallback.sync,
    meta: { listModels, listCanvases },
  }
}
