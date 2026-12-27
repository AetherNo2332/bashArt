import type {
  AgentApprovalViewDTO,
  AgentEventDTO,
  AgentManagementPort,
  AgentPublicModelDTO,
  AgentPublicModelsPort,
  AgentQueuedMessageDTO,
  AgentQueueDTO,
  AgentRunDTO,
  AgentScopeRefDTO,
  AgentSessionContextDTO,
  AgentSessionDTO,
  AgentSessionEventDTO,
  AgentSessionMessageDTO,
  AgentSessionMessageToolCallDTO,
  AgentSessionTraceDTO,
  AgentSessionUsageBreakdownDTO,
  AgentSessionUsageBucketDTO,
} from '@/capabilities/agent'
import type { SkillsCatalogPort, SkillsLibraryPort } from '@/capabilities/skills'
import {
  createUnavailableAgentPorts,
  isTerminalRunStatus,
  mapToolResultStatus,
  normalizeRunStatus,
  parseAgentMediaTaskResult,
  type AgentApprovalSnapshot,
  type AgentContextUsage,
  type AgentEvent,
  type AgentMessage,
  type AgentMediaTaskPort,
  type AgentPorts,
  type AgentQueueEditResult,
  type AgentQueueEntry,
  type AgentQueueView,
  type AgentReceipt,
  type AgentRunDetail,
  type AgentRunRequest,
  type AgentRunStatus,
  type AgentRunSummary,
  type AgentScope,
  type AgentSessionDeleteResult,
  type AgentSessionSnapshot,
  type AgentSessionSummary,
  type AgentTraceRow,
  type AgentTraceStats,
  type AgentTransport,
  type AgentUsageBreakdown,
  type AgentUsageBucket,
  type ApprovalDecision,
  type ModelOption,
  type QueueEntryStatus,
  type SendMode,
  type SkillSummary,
  type ToolCallEntry,
} from '@/features/agent'

/**
 * agent 能力包 → agent 域端口。
 *
 * 已接通真实后端轴：
 * - 会话列表 / 打开快照 / 重命名 / 归档 / 删除；待审批快照回读；
 * - 会话消息正文（用户消息 + 由公开 run 事件重建的助手回合）、上下文用量与运行级轨迹；
 * - 发送（同一次提交复用幂等键，成功后轮换；透传 model_id）；
 * - run 级 SSE 订阅：snapshot / text_delta / tool_call / tool_result / status /
 *   terminal 映射为域事件，afterSeq 透传 `?after=`，abort 由 AbortSignal 传递；
 * - 真实取消 `POST /agent/runs/{rid}/cancel`、runs 列表与 run 详情；
 * - 待发队列：读取 / CAS 暂停恢复插队 / 编辑 / 撤回（Node `/agent/sessions/{sid}/queue` 合同）；
 * - 模型目录：公共 `GET /api/models`（经能力包 `AgentPublicModelsPort`），按文本能力筛选。
 * - 技能目录 `listSkills`：经 `SkillsCatalogPort.resolveSkills`（`GET /api/skills/resolved?scope=…`）
 *   投影为域 SkillSummary，并经可选 `getCuration` / `listCategories` 将分类 ID 解析为展示名
 *   （无法解析的 UUID 一律置空，不向 UI 泄漏原始 UUID）；透传正文 `instructions` 与
 *   `bytes` / `estimatedTokens` 预算数据；
 *   未注入技能端口时沿用 fallback 的空实现。
 *
 * 诚实保留缺口（不伪造数据）：
 * - 服务端能力声明（capabilities）：浏览器当前没有 profile/capabilities 读端点；
 * - 进行中 run 的部分助手正文不进入初始快照：面板挂载后会从 seq 0 重放该 run 的
 *   SSE 事件按原实时路径重建，避免同一段文字被追加两次。
 */

export interface AgentCapabilityPortsOptions {
  /** 当前登录账号 scope；变化时 Host 会关闭面板并清会话态。 */
  accountScope: string
  fallback?: AgentPorts
  /** 可选技能目录端口（`GET /api/skills/resolved?scope=…`）；可同时提供分类查询把 ID 解析为展示名。 */
  skills?: Pick<SkillsCatalogPort, 'resolveSkills'> &
    Partial<Pick<SkillsCatalogPort, 'getCuration'>> &
    Partial<Pick<SkillsLibraryPort, 'listCategories'>>
  mediaTasks?: AgentMediaTaskPort
  /** 提交幂等键生成器；测试可注入稳定实现。 */
  newId?: () => string
  now?: () => number
}

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

function resolveSkillCategoryLabel(raw: string | undefined, labels: ReadonlyMap<string, string>): string {
  const trimmed = (raw ?? '').trim()
  if (trimmed === '') return ''
  const matched = labels.get(trimmed)
  if (matched) return matched
  // 未能解析为可读名的 UUID 不泄漏到 UI 分类胶囊或徽标。
  if (UUID_PATTERN.test(trimmed)) return ''
  return trimmed
}

const EMPTY_CONTEXT = {
  measured: false,
  used: 0,
  budget: 0,
  remaining: 0,
  cacheHitRatio: null,
  breakdown: [],
} as const

function emptySnapshot(
  sessionId: string,
  approval: AgentApprovalSnapshot | null = null,
  run?: AgentRunSummary,
): AgentSessionSnapshot {
  return {
    sessionId,
    messages: [],
    approval,
    context: EMPTY_CONTEXT,
    // 浏览器当前没有 profile/capabilities 读端点：不冒充已声明的服务端能力。
    capabilities: { available: false, permissionModes: [], skills: [], writeTools: [] },
    trace: { stats: { requests: 0, totalUsed: 0, cacheHitRatio: null }, rows: [] },
    ...(run ? { run } : {}),
  }
}

function toTimestamp(value: string | undefined): number {
  if (!value) return 0
  const parsed = Date.parse(value)
  return Number.isFinite(parsed) ? parsed : 0
}

function toRunStatus(status: string): AgentRunStatus {
  // 后端 Run 状态闭集为 queued/running/succeeded/failed/canceled；
  // 未知值按 running 保守处理（不冒充完成）。
  return normalizeRunStatus(status) ?? 'running'
}

function wireScope(scope: AgentScope): AgentScopeRefDTO {
  return { type: scope.kind, id: scope.id }
}

/**
 * 运行时 scope → skills 能力包默认技能 scope 词表。
 *
 * skills 能力包只拥有 global / canvas / drama / platform；分集会话（drama_episode）
 * 与作品会话共用 drama 默认技能，与 Go profile 的既有 scope 映射一致。
 * platform 绝不映射为 global；canvas / drama 原样透传。
 */
function skillsScopeFor(scope: AgentScope): string {
  return scope.kind === 'drama_episode' ? 'drama' : scope.kind
}

function toSessionSummary(session: AgentSessionDTO): AgentSessionSummary {
  return {
    sessionId: session.id,
    title: session.title,
    // 后端当前没有置顶字段；不在前端编造持久化置顶状态。
    pinned: false,
    updatedAt: toTimestamp(session.updated_at),
    // 预览需要消息读端点，当前合同没有该端点。
    preview: '',
    ...(session.created_at ? { createdAt: toTimestamp(session.created_at) } : {}),
  }
}

function parseGenerationApprovalSummary(raw: string | undefined, expectedKind: 'image' | 'video'): AgentApprovalSnapshot['generation'] {
  if (!raw) return undefined
  try {
    const value: unknown = JSON.parse(raw)
    if (typeof value !== 'object' || value === null) return undefined
    const row = value as Record<string, unknown>
    if (
      row.kind !== expectedKind ||
      typeof row.model !== 'string' || !row.model.trim() ||
      typeof row.prompt !== 'string' || !row.prompt.trim() ||
      typeof row.resolution !== 'string' || !row.resolution.trim() ||
      typeof row.amount_microcredits !== 'number' ||
      !Number.isSafeInteger(row.amount_microcredits) ||
      row.amount_microcredits <= 0
    ) return undefined
    if (expectedKind === 'video') {
      if (typeof row.duration_seconds !== 'number' || !Number.isSafeInteger(row.duration_seconds) || row.duration_seconds <= 0) return undefined
    } else if (row.duration_seconds !== undefined) return undefined
    return {
      kind: expectedKind,
      model: row.model,
      prompt: row.prompt,
      resolution: row.resolution,
      amountMicrocredits: row.amount_microcredits,
      ...(typeof row.duration_seconds === 'number' ? { durationSeconds: row.duration_seconds } : {}),
    }
  } catch {
    return undefined
  }
}

function toApprovalSnapshot(approval: AgentApprovalViewDTO): AgentApprovalSnapshot {
  const generationRequired = approval.tool_name === 'workbench.image.generate' || approval.tool_name === 'workbench.video.generate'
  const generation = generationRequired
    ? parseGenerationApprovalSummary(approval.summary, approval.tool_name === 'workbench.image.generate' ? 'image' : 'video')
    : undefined
  return {
    approvalId: approval.id,
    title: approval.tool_name,
    objects: [
      {
        opId: approval.call_id,
        label: generation ? `${generation.kind} generation` : approval.summary || approval.tool_name,
        decision: 'pending',
      },
    ],
    reason: approval.summary ?? '',
    decided: false,
    ...(generation ? { generation } : {}),
    ...(generationRequired ? { generationRequired: true } : {}),
  }
}

function toRunSummary(run: AgentRunDTO): AgentRunSummary {
  return {
    runId: run.id,
    sessionId: run.session_id,
    ...(run.message_id ? { messageId: run.message_id } : {}),
    status: toRunStatus(run.status),
    latestSeq: run.latest_seq,
    ...(run.error
      ? {
          error: {
            runId: run.id,
            message: run.error.message,
            diagnostic: run.error.code,
            severity: 'error' as const,
          },
        }
      : {}),
    ...(run.approval ? { approval: toApprovalSnapshot(run.approval) } : {}),
    ...(run.created_at ? { createdAt: toTimestamp(run.created_at) } : {}),
    ...(run.started_at ? { startedAt: toTimestamp(run.started_at) } : {}),
    ...(run.completed_at ? { completedAt: toTimestamp(run.completed_at) } : {}),
  }
}

const MESSAGE_PAGE_LIMIT = 200
/** Upper bound for following transcript pages when opening one session (200 * 50 rows). */
const MAX_MESSAGE_PAGES = 50

function emptyTrace(): { stats: AgentTraceStats; rows: AgentTraceRow[] } {
  return { stats: { requests: 0, totalUsed: 0, cacheHitRatio: null }, rows: [] }
}

/**
 * Persisted context projection -> domain usage.
 * Unmeasured rows keep the honest empty shape; the server never sends a
 * "measured" zero unless a real reading exists.
 */
function toContextUsage(dto: AgentSessionContextDTO): AgentContextUsage {
  if (!dto.measured) return { ...EMPTY_CONTEXT, breakdown: [] }
  return {
    measured: true,
    used: dto.used,
    budget: dto.budget,
    remaining: dto.remaining,
    cacheHitRatio: dto.cache_hit_ratio,
    breakdown: [],
    ...(dto.source !== undefined ? { source: dto.source } : {}),
  }
}

function mapToolCalls(dtos: readonly AgentSessionMessageToolCallDTO[] | undefined): ToolCallEntry[] {
  if (!dtos || dtos.length === 0) return []
  return dtos.map((call) => {
    const toolName = call.name || 'tool'
    const hasResult = call.result_status !== undefined
    const status = hasResult ? mapToolResultStatus(call.result_status) : 'running'
    const callText = (call.call_text ?? '').trim()
    const resultText = (call.result_text ?? '').trim()
    const mediaTask = status === 'done' ? parseAgentMediaTaskResult(resultText, toolName) : undefined
    const callSummary = callText !== '' ? callText : toolName
    const summary = hasResult && callSummary === toolName ? resultText || toolName : callSummary
    return {
      id: call.id,
      toolName,
      status,
      summary,
      ...(mediaTask ? { taskId: mediaTask.taskId, mediaTask } : {}),
      ...(status === 'failed' || status === 'rejected' ? { error: resultText || toolName } : {}),
    } satisfies ToolCallEntry
  })
}

/**
 * Stored message DTO -> domain messages. Assistant rows follow the same shape
 * as the live run-event reducer: one `run:<runId>` turn, and a separate error
 * card `run:<runId>:error` when the run recorded an error.
 */
function toAgentMessages(dto: AgentSessionMessageDTO): AgentMessage[] {
  const createdAt = toTimestamp(dto.created_at)
  if (dto.kind === 'user') {
    return [
      {
        id: dto.id,
        kind: 'user',
        author: 'user',
        text: dto.text,
        reasoning: [],
        toolCalls: [],
        attachments: [],
        createdAt,
      },
    ]
  }
  const out: AgentMessage[] = []
  const toolCalls = mapToolCalls(dto.tool_calls)
  const runStatus = dto.run_status !== undefined ? toRunStatus(dto.run_status) : undefined
  if (dto.text.trim() !== '' || toolCalls.length > 0 || dto.compaction !== undefined) {
    const startedAt = dto.started_at ? toTimestamp(dto.started_at) : 0
    const completedAt = dto.completed_at ? toTimestamp(dto.completed_at) : 0
    out.push({
      id: dto.id || `run:${dto.run_id ?? ''}`,
      kind: 'assistant',
      author: 'agent',
      text: dto.text,
      reasoning: [],
      toolCalls,
      attachments: [],
      createdAt,
      ...(startedAt > 0 ? { startedAt } : {}),
      ...(completedAt > 0 ? { completedAt } : {}),
      streaming: false,
      ...(runStatus !== undefined ? { status: runStatus } : {}),
      ...(dto.compaction !== undefined
        ? { compaction: { status: dto.compaction.status, automatic: true, text: '' } }
        : {}),
    })
  }
  if (dto.error) {
    const messageText = dto.error.message.trim() || dto.error.code
    if (messageText !== '') {
      const runId = dto.run_id ?? ''
      out.push({
        id: `${dto.id || `run:${runId}`}:error`,
        kind: 'error',
        author: 'system',
        text: messageText,
        reasoning: [],
        toolCalls: [],
        attachments: [],
        createdAt,
        ...(runStatus !== undefined ? { status: runStatus } : {}),
        error: {
          ...(runId !== '' ? { runId } : {}),
          message: messageText,
          diagnostic: dto.error.code,
          severity: 'error',
        },
      })
    }
  }
  return out
}

function toUsageBucket(dto: AgentSessionUsageBucketDTO): AgentUsageBucket {
  return {
    steps: dto.steps,
    inputTokens: dto.input_tokens,
    outputTokens: dto.output_tokens,
    ...(dto.cached_tokens !== undefined ? { cached: dto.cached_tokens } : {}),
    ...(dto.cache_write_tokens !== undefined ? { cacheWriteTokens: dto.cache_write_tokens } : {}),
    cacheCountableInputTokens: dto.cache_countable_input_tokens,
  }
}

function toUsageBreakdown(dto: AgentSessionUsageBreakdownDTO): AgentUsageBreakdown {
  return { chat: toUsageBucket(dto.chat), compaction: toUsageBucket(dto.compaction) }
}

function toSessionTrace(dto: AgentSessionTraceDTO): { stats: AgentTraceStats; rows: AgentTraceRow[] } {
  const rows: AgentTraceRow[] = dto.rows.map((row) => ({
    id: row.id,
    modelId: row.model_id,
    used: row.used,
    ...(row.cached_tokens !== undefined ? { cached: row.cached_tokens } : {}),
    ...(row.output_tokens !== undefined ? { outputTokens: row.output_tokens } : {}),
    ...(row.cache_write_tokens !== undefined ? { cacheWriteTokens: row.cache_write_tokens } : {}),
    at: toTimestamp(row.at),
    phase: row.phase,
    cacheHitRatio: row.cache_hit_ratio,
    ...(row.usage_breakdown !== undefined ? { usageBreakdown: toUsageBreakdown(row.usage_breakdown) } : {}),
    inputTokens: row.input_tokens,
    runId: row.run_id,
  }))
  const stats: AgentTraceStats = {
    requests: dto.stats.requests,
    totalUsed: dto.stats.total_used,
    cacheHitRatio: dto.stats.cache_hit_ratio,
    ...(dto.stats.recent_input_tokens !== undefined
      ? { recentInputTokens: dto.stats.recent_input_tokens }
      : {}),
    ...(dto.stats.recent_cache_hit_ratio !== undefined
      ? { recentCacheHitRatio: dto.stats.recent_cache_hit_ratio }
      : {}),
    ...(dto.stats.usage_breakdown !== undefined
      ? { usageBreakdown: toUsageBreakdown(dto.stats.usage_breakdown) }
      : {}),
  }
  return { stats, rows }
}

/**
 * Load the full stored transcript page by page. Partial assistant turns of
 * non-terminal runs are deliberately left out: after mount the existing live
 * path replays that run's SSE events from seq 0 and rebuilds the same turn.
 * Also extracts the model/reasoning selection from the newest user message
 * that recorded either field so switching sessions restores it.
 */
async function loadSessionMessages(
  management: AgentManagementPort,
  sessionId: string,
  signal?: AbortSignal,
): Promise<{ messages: AgentMessage[]; modelId?: string; reasoningLevel?: string }> {
  const messages: AgentMessage[] = []
  let lastModelId: string | undefined
  let lastReasoningLevel: string | undefined
  let cursor: string | undefined
  for (let pageIndex = 0; pageIndex < MAX_MESSAGE_PAGES; pageIndex += 1) {
    const page = await management.sessionMessages(
      sessionId,
      { limit: MESSAGE_PAGE_LIMIT, ...(cursor !== undefined ? { cursor } : {}) },
      signal,
    )
    for (const dto of page.messages) {
      if (dto.kind === 'user') {
        const modelId = typeof dto.model_id === 'string' ? dto.model_id.trim() : ''
        const reasoningLevel =
          typeof dto.reasoning_level === 'string' ? dto.reasoning_level.trim() : ''
        if (modelId !== '' || reasoningLevel !== '') {
          lastModelId = modelId !== '' ? modelId : undefined
          lastReasoningLevel = reasoningLevel !== '' ? reasoningLevel : undefined
        }
      }
      if (dto.kind === 'assistant') {
        const status = dto.run_status !== undefined ? toRunStatus(dto.run_status) : 'running'
        if (!isTerminalRunStatus(status)) continue
      }
      messages.push(...toAgentMessages(dto))
    }
    if (!page.next_cursor || page.next_cursor === cursor) break
    cursor = page.next_cursor
  }
  return {
    messages,
    ...(lastModelId !== undefined ? { modelId: lastModelId } : {}),
    ...(lastReasoningLevel !== undefined ? { reasoningLevel: lastReasoningLevel } : {}),
  }
}

function pendingApproval(approvals: readonly AgentApprovalViewDTO[]): AgentApprovalSnapshot | null {
  const pending = approvals.find((item) => item.status === 'pending')
  return pending ? toApprovalSnapshot(pending) : null
}

function selectionId(ref: AgentRunRequest['refs'][number]): string {
  return `${ref.kind}:${ref.refId}`
}

function userMessage(
  receipt: { message_id: string; session_id: string },
  request: AgentRunRequest,
  now: () => number,
): AgentMessage {
  return {
    id: receipt.message_id,
    kind: 'user',
    author: 'user',
    text: request.prompt,
    reasoning: [],
    toolCalls: [],
    attachments: [],
    createdAt: now(),
  }
}

function toQueueEntry(dto: AgentQueuedMessageDTO): AgentQueueEntry {
  const mode: SendMode = dto.mode === 'interject' ? 'interject' : 'queue'
  let status: QueueEntryStatus = 'pending'
  if (dto.status === 'claimed') status = 'sending'
  else if (dto.status === 'failed') status = 'failed'
  return {
    id: dto.id,
    text: dto.text,
    mode,
    status,
    ...(dto.status === 'claimed' ? { dispatching: true } : {}),
  }
}

/**
 * Node `GET /agent/sessions/{sid}/queue` 的 `items` 是全部未撤回消息（含 `completed`），
 * 而域内托盘只展示待发 / 派发中的条目：只映射 `queued` / `claimed` / `failed`，
 * 不把已完成消息伪装成“待发”。
 */
function toQueueView(dto: AgentQueueDTO): AgentQueueView {
  const items = dto.items
    .filter((item) => item.status === 'queued' || item.status === 'claimed' || item.status === 'failed')
    .map(toQueueEntry)
  return {
    paused: dto.paused,
    revision: dto.revision,
    items,
    ...(dto.active_run_id ? { activeRunId: dto.active_run_id } : {}),
    ...(dto.active_run_message_id ? { activeRunMessageId: dto.active_run_message_id } : {}),
  }
}

/**
 * Session SSE 帧 → 域事件。`queue` 复用 `/queue` 的 DTO 投影（过滤已完成消息），
 * `active_run` 走 `toRunSummary`（`pending_approval` → `waiting_approval`），null 原样透传。
 * 域事件类型与 `AgentTransport['subscribeSessionEvents']` 的产出结构一致（该类型未从
 * feature 门面再导出，故用显式结构标注）。
 */
function toSessionEvent(dto: AgentSessionEventDTO): {
  kind: 'snapshot' | 'state'
  sessionId: string
  revision: number
  at: number
  queue: AgentQueueView
  activeRun: AgentRunSummary | null
} {
  return {
    kind: dto.kind,
    sessionId: dto.session_id,
    revision: dto.revision,
    at: toTimestamp(dto.at),
    queue: toQueueView(dto.queue),
    activeRun: dto.active_run ? toRunSummary(dto.active_run) : null,
  }
}

/**
 * 公共模型目录 → 域 ModelOption。
 * - 只取 enabled 且 capability=text 的逻辑模型；模型 id 用 `code`（Node profile 按 code 选模型）；
 * - 公共列表不含 revision 能力规格；不在这里推导工具 / 视觉能力，仅保留文本对话基线；
 * - 同一 code 多行去重（与后端 profile 的 allowed 列表一致）。
 */
export function toAgentPublicModelOptions(dtos: readonly AgentPublicModelDTO[]): ModelOption[] {
  const seen = new Set<string>()
  const options: ModelOption[] = []
  for (const dto of dtos) {
    if (!dto || dto.enabled !== true) continue
    if (typeof dto.capability !== 'string' || dto.capability.trim().toLowerCase() !== 'text') continue
    const code = typeof dto.code === 'string' ? dto.code.trim() : ''
    if (code === '' || seen.has(code)) continue
    seen.add(code)
    const reasoning = dto.reasoning
    options.push({
      id: code,
      label: (typeof dto.name === 'string' && dto.name.trim() !== '' ? dto.name.trim() : code),
      // toolCalling / vision 在公共模型目录里没有可信数据源：不声明，不伪造 false。
      requirements: { text: true },
      ...(reasoning
        ? {
            reasoning: {
              supported: reasoning.supported === true,
              levels: Array.isArray(reasoning.levels) ? [...reasoning.levels] : [],
              ...(typeof reasoning.default === 'string' && reasoning.default !== '' ? { default: reasoning.default } : {}),
            },
          }
        : {}),
    })
  }
  return options
}

/** 仅把服务端真正下发的 run 事件翻译成域事件；snapshot 缺 run 时不造假快照。 */
function toAgentEvents(dto: AgentEventDTO): AgentEvent[] {
  const at = toTimestamp(dto.at)
  const runId = dto.run_id
  const events: AgentEvent[] = []
  if (dto.approval) {
    events.push({
      seq: dto.seq,
      kind: 'approval',
      runId,
      at,
      approval: toApprovalSnapshot(dto.approval),
    })
  }
  switch (dto.kind) {
    case 'snapshot': {
      if (dto.run) events.push({ seq: dto.seq, kind: 'snapshot', runId, at, run: toRunSummary(dto.run) })
      return events
    }
    case 'text_delta': {
      events.push({ seq: dto.seq, kind: 'text_delta', runId, at, text: dto.text ?? '' })
      return events
    }
    case 'tool_call': {
      events.push({
        seq: dto.seq,
        kind: 'tool_call',
        runId,
        at,
        ...(dto.call_id !== undefined ? { callId: dto.call_id } : {}),
        ...(dto.name !== undefined ? { name: dto.name } : {}),
        ...(dto.status !== undefined ? { status: dto.status } : {}),
        ...(dto.text !== undefined ? { text: dto.text } : {}),
      })
      return events
    }
    case 'tool_result': {
      events.push({
        seq: dto.seq,
        kind: 'tool_result',
        runId,
        at,
        ...(dto.call_id !== undefined ? { callId: dto.call_id } : {}),
        ...(dto.name !== undefined ? { name: dto.name } : {}),
        ...(dto.status !== undefined ? { status: dto.status } : {}),
        ...(dto.text !== undefined ? { text: dto.text } : {}),
      })
      return events
    }
    case 'terminal': {
      events.push({
        seq: dto.seq,
        kind: 'terminal',
        runId,
        at,
        ...(dto.status !== undefined ? { status: dto.status } : {}),
        ...(dto.text !== undefined ? { text: dto.text } : {}),
        ...(dto.run ? { run: toRunSummary(dto.run) } : {}),
      })
      return events
    }
    case 'status': {
      events.push({
        seq: dto.seq,
        kind: 'status',
        runId,
        at,
        ...(dto.status !== undefined ? { status: dto.status } : {}),
        ...(dto.text !== undefined ? { text: dto.text } : {}),
        ...(dto.run ? { run: toRunSummary(dto.run) } : {}),
      })
      return events
    }
    default: {
      // 公共 SSE 目前只发上述 kind；若未来新增未知 kind，按 status 原样透传状态字符串，
      // 不凭 kind 猜文本 / 终态。
      events.push({
        seq: dto.seq,
        kind: 'status',
        runId,
        at,
        ...(dto.status !== undefined ? { status: dto.status } : {}),
        ...(dto.text !== undefined ? { text: dto.text } : {}),
        ...(dto.run ? { run: toRunSummary(dto.run) } : {}),
      })
      return events
    }
  }
}

function parseCursor(cursor: string | null): number | null {
  if (cursor === null) return null
  const raw = cursor.trim()
  if (raw === '') return null
  if (!/^\d+$/.test(raw)) {
    throw { kind: 'invalid', status: 400, code: 'invalid_cursor', message: 'invalid event cursor' }
  }
  const value = Number(raw)
  if (!Number.isSafeInteger(value)) {
    throw { kind: 'invalid', status: 400, code: 'invalid_cursor', message: 'invalid event cursor' }
  }
  return value
}

function isAbortLike(error: unknown): boolean {
  return (
    (typeof error === 'object' && error !== null && (error as { kind?: unknown }).kind === 'aborted') ||
    (error instanceof Error && error.name === 'AbortError')
  )
}

export function createAgentCapabilityPorts(
  management: AgentManagementPort & Partial<AgentPublicModelsPort>,
  options: AgentCapabilityPortsOptions,
): AgentPorts {
  const fallback = options.fallback ?? createUnavailableAgentPorts()
  const fallbackTransport = fallback.transport
  const now = options.now ?? (() => Date.now())
  const newId =
    options.newId ??
    (() => {
      const cryptoApi = globalThis.crypto
      return typeof cryptoApi?.randomUUID === 'function'
        ? cryptoApi.randomUUID()
        : `agent-${now()}-${Math.random().toString(36).slice(2)}`
    })

  // 同一逻辑提交（会话 + scope + 文本 + selections + 模型 + 队列模式）在成功前复用同一幂等键；
  // 成功回执后删除映射，下一次相同文本是新的提交，拿新键（避免重放旧回执）。
  const pendingSendKeys = new Map<string, string>()

  const loadSessionSnapshot = async (
    sessionId: string,
    signal?: AbortSignal,
  ): Promise<AgentSessionSnapshot> => {
    let approval: AgentApprovalSnapshot | null = null
    let run: AgentRunSummary | undefined
    let lastRunSkillIds: string[] | undefined
    try {
      const history = await management.sessionHistory(sessionId, { limit: 1 }, signal)
      const latest = history.runs[0]
      if (latest) {
        lastRunSkillIds = Array.isArray(latest.skill_ids) ? [...latest.skill_ids] : []
        run = toRunSummary(latest)
        try {
          const detail = await management.getRun(latest.id, signal)
          if (Array.isArray(detail.run.skill_ids)) lastRunSkillIds = [...detail.run.skill_ids]
          run = toRunSummary(detail.run)
          approval = pendingApproval(detail.approvals)
        } catch (error) {
          if (signal?.aborted) throw error
          // run 详情 / 审批读失败：保留 history 给到的 run 摘要，不伪造“待审批”。
        }
      }
    } catch (error) {
      if (signal?.aborted) throw error
      // 审批 / 历史读轴不可用时保持空快照，不伪造“待审批”或会话内容。
    }

    // 三个只读投影各自独立降级：任一读轴失败不拖空其他真实数据。
    let messages: AgentMessage[] = []
    let lastModelId: string | undefined
    let lastReasoningLevel: string | undefined
    try {
      const loaded = await loadSessionMessages(management, sessionId, signal)
      messages = loaded.messages
      lastModelId = loaded.modelId
      lastReasoningLevel = loaded.reasoningLevel
    } catch (error) {
      if (signal?.aborted) throw error
    }
    let context: AgentContextUsage = { ...EMPTY_CONTEXT, breakdown: [] }
    try {
      context = toContextUsage(await management.getSessionContext(sessionId, signal))
    } catch (error) {
      if (signal?.aborted) throw error
    }
    let trace = emptyTrace()
    try {
      trace = toSessionTrace(await management.getSessionTrace(sessionId, signal))
    } catch (error) {
      if (signal?.aborted) throw error
    }

    // 只有仍在进行中的 run 才需要面板挂载后继续订阅 SSE；终态 run 不自动订阅。
    return {
      sessionId,
      messages,
      approval,
      context,
      // 浏览器当前没有 profile/capabilities 读端点：不冒充已声明的服务端能力。
      capabilities: { available: false, permissionModes: [], skills: [], writeTools: [] },
      trace,
      ...(run && !isTerminalRunStatus(run.status) ? { run } : {}),
      ...(lastModelId !== undefined ? { modelId: lastModelId } : {}),
      ...(lastReasoningLevel !== undefined ? { reasoningLevel: lastReasoningLevel } : {}),
      ...(lastRunSkillIds !== undefined ? { skillIds: lastRunSkillIds } : {}),
    }
  }

  const openSession: AgentTransport['openSession'] = async (declaration, signal) => {
    const page = await management.listSessions(
      {
        scope_type: declaration.scope.kind,
        scope_id: declaration.scope.id,
        limit: 10,
      },
      signal,
    )
    const session = page.sessions.find((item) => item.status !== 'archived') ?? page.sessions[0]
    if (!session) return emptySnapshot('')
    return loadSessionSnapshot(session.id, signal)
  }

  const loadSession: NonNullable<AgentTransport['loadSession']> = async (sessionId, signal) => {
    // 主读轴校验会话存在与访问权限：404/403 直接抛错，不伪造空会话。
    await management.getSession(sessionId, signal)
    return loadSessionSnapshot(sessionId, signal)
  }

  const getContext: NonNullable<AgentTransport['getContext']> = async (sessionId, signal) =>
    toContextUsage(await management.getSessionContext(sessionId, signal))

  const getTrace: NonNullable<AgentTransport['getTrace']> = async (sessionId, signal) =>
    toSessionTrace(await management.getSessionTrace(sessionId, signal))

  const sendMessage: AgentTransport['sendMessage'] = async (
    sessionId: string,
    request: AgentRunRequest,
    signal?: AbortSignal,
  ): Promise<AgentReceipt> => {
    const scope = wireScope(request.scope)
    const selections = request.refs
      .filter((ref) => ref.kind !== 'skill')
      .map((ref) => ({
        id: selectionId(ref),
        kind: ref.kind,
        ref: ref.refId,
      }))
    const skillIds = request.refs.filter((ref) => ref.kind === 'skill').map((ref) => ref.refId)
    const queueMode = request.mode
    const modelId = request.modelId?.trim() ?? ''
    const reasoningLevel = request.reasoningLevel?.trim() ?? ''
    const fingerprint = JSON.stringify([
      sessionId,
      scope.type,
      scope.id,
      request.prompt,
      selections.map((selection) => [selection.id, selection.kind, selection.ref]),
      modelId,
      reasoningLevel,
      skillIds,
      queueMode,
    ])
    const idempotencyKey =
      request.idempotencyKey?.trim() || pendingSendKeys.get(fingerprint) || newId()
    pendingSendKeys.set(fingerprint, idempotencyKey)

    // 失败（含取消 / 断线）时不删除 pending key：同一 draft / 提交重试复用同键；
    // 不同内容指纹不同拿新键。只有拿到成功回执后才轮换。
    const result = await management.sendMessage(
      {
        ...(sessionId !== '' ? { session_id: sessionId } : {}),
        scope,
        idempotency_key: idempotencyKey,
        text: request.prompt,
        selections,
        ...(modelId !== '' ? { model_id: modelId } : {}),
        ...(reasoningLevel !== '' ? { reasoning_level: reasoningLevel } : {}),
        skill_ids: skillIds,
        queue_mode: queueMode,
      },
      signal,
    )
    pendingSendKeys.delete(fingerprint)

    return {
      sessionId: result.session_id,
      messageId: result.message_id,
      messages: [userMessage(result, request, now)],
      conflicts: [],
      ...(result.run_id ? { runId: result.run_id } : {}),
      ...(result.replayed ? { replayed: true } : {}),
    }
  }

  const decideApproval: AgentTransport['decideApproval'] = async (
    _sessionId: string,
    approvalId: string,
    decision: ApprovalDecision,
    _reason: string,
  ): Promise<void> => {
    if (decision === 'defer') return
    const wire = decision === 'allow' ? 'approve' : 'deny'
    await management.decideApproval(approvalId, wire, `agent-ui:${approvalId}:${wire}`)
  }

  const listSessions: AgentTransport['listSessions'] = async (scope, signal) => {
    const page = await management.listSessions(
      { scope_type: scope.kind, scope_id: scope.id, limit: 100 },
      signal,
    )
    // 后端列表接口默认含 archived 会话；侧栏只展示未归档的活跃会话，避免归档后刷新回弹。
    return page.sessions.filter((item) => item.status !== 'archived').map(toSessionSummary)
  }

  const listModels: AgentTransport['listModels'] = async (scope, signal) => {
    if (typeof management.listModels !== 'function') {
      return fallbackTransport.listModels(scope, signal)
    }
    const models = await management.listModels(signal)
    return toAgentPublicModelOptions(models)
  }

  const subscribeEvents: AgentTransport['subscribeEvents'] = (
    sessionId,
    cursor,
    signal,
    subscriptionOptions,
  ) => {
    const runIdOption = subscriptionOptions?.runId
    const afterSeqOption = subscriptionOptions?.afterSeq
    return (async function* (): AsyncIterable<AgentEvent> {
      try {
        if (signal.aborted) return
        const afterSeq =
          afterSeqOption !== undefined ? afterSeqOption : parseCursor(cursor)
        let runId = runIdOption?.trim() ?? ''
        if (runId === '') {
          // 保持旧会话级调用形状：只解析会话最新活跃 run（或最新 run），不造 run id。
          const runs = await management.listRuns(sessionId, signal)
          if (signal.aborted) return
          const active = runs.find((item) => !isTerminalRunStatus(toRunStatus(item.status)))
          const chosen = active ?? runs[0]
          if (!chosen) return
          runId = chosen.id
        }
        for await (const dto of management.streamRunEvents(runId, afterSeq, signal)) {
          if (signal.aborted) return
          for (const event of toAgentEvents(dto)) yield event
        }
      } catch (error) {
        if (signal.aborted || isAbortLike(error)) return
        throw error
      }
    })()
  }

  const subscribeSessionEvents: NonNullable<AgentTransport['subscribeSessionEvents']> = (
    sessionId,
    signal,
  ) => {
    const subscribe = management.subscribeSessionEvents
    if (typeof subscribe !== 'function') return (async function* () {})()
    return (async function* () {
      try {
        for await (const dto of subscribe.call(management, sessionId, null, signal)) {
          if (signal.aborted) return
          yield toSessionEvent(dto)
        }
      } catch (error) {
        if (signal.aborted || isAbortLike(error)) return
        throw error
      }
    })()
  }

  const listRuns: NonNullable<AgentTransport['listRuns']> = async (sessionId, signal) => {
    const runs = await management.listRuns(sessionId, signal)
    return runs.map(toRunSummary)
  }

  const getRun: NonNullable<AgentTransport['getRun']> = async (runId, signal) => {
    const detail = await management.getRun(runId, signal)
    return {
      run: toRunSummary(detail.run),
      approval: pendingApproval(detail.approvals),
    } satisfies AgentRunDetail
  }

  const cancelRun: NonNullable<AgentTransport['cancelRun']> = async (runId, reason, signal) => {
    const result = await management.cancelRun(runId, reason, signal)
    return { runId: result.run_id, status: toRunStatus(result.status) }
  }

  const getQueue: NonNullable<AgentTransport['getQueue']> = async (sessionId, signal) => {
    const queue = await management.getQueue(sessionId, signal)
    return toQueueView(queue)
  }

  const updateQueue: NonNullable<AgentTransport['updateQueue']> = async (sessionId, update, signal) => {
    const queue = await management.updateQueue(
      sessionId,
      {
        expected_revision: update.expectedRevision,
        ...(update.paused !== undefined ? { paused: update.paused } : {}),
        ...(update.promoteMessageId !== undefined ? { promote_message_id: update.promoteMessageId } : {}),
      },
      signal,
    )
    return toQueueView(queue)
  }

  const editQueuedMessage: NonNullable<AgentTransport['editQueuedMessage']> = async (
    sessionId,
    messageId,
    text,
    expectedRevision,
    signal,
  ) => {
    const message = await management.editQueuedMessage(
      sessionId,
      messageId,
      { expected_revision: expectedRevision, text },
      signal,
    )
    return { entry: toQueueEntry(message), revision: message.revision } satisfies AgentQueueEditResult
  }

  const removeQueuedMessage: NonNullable<AgentTransport['removeQueuedMessage']> = (
    sessionId,
    messageId,
    expectedRevision,
    signal,
  ) =>
    management
      .deleteQueuedMessage(sessionId, messageId, expectedRevision, signal)
      .then(toQueueView)

  const renameSession: NonNullable<AgentTransport['renameSession']> = async (sessionId, title, signal) => {
    const session = await management.renameSession(sessionId, title, signal)
    return toSessionSummary(session)
  }

  const archiveSession: NonNullable<AgentTransport['archiveSession']> = async (sessionId, signal) => {
    const session = await management.archiveSession(sessionId, signal)
    return toSessionSummary(session)
  }

  const deleteSession: NonNullable<AgentTransport['deleteSession']> = async (sessionId, signal) => {
    const result = await management.deleteSession(sessionId, signal)
    return {
      sessionId: result.session_id,
      deleted: result.deleted,
      cleanupPending: result.cleanup_pending,
    } satisfies AgentSessionDeleteResult
  }

  const transport: AgentTransport = {
    // 不能对象展开 fallbackTransport：它带 unavailable 标记 symbol，展开会把
    // 真实端口误标成不可用。只有后端确实没有端点的轴逐个转发 fallback 的空实现。
    openSession,
    loadSession,
    getContext,
    getTrace,
    sendMessage,
    subscribeEvents,
    decideApproval,
    listModels,
    listSkills: async (scope, signal) => {
      if (options.skills === undefined) return fallbackTransport.listSkills(scope, signal)
      const [snapshot, curation, categories] = await Promise.all([
        options.skills.resolveSkills(skillsScopeFor(scope), signal),
        options.skills.getCuration ? options.skills.getCuration(signal).catch(() => null) : Promise.resolve(null),
        options.skills.listCategories ? options.skills.listCategories(signal).catch(() => null) : Promise.resolve(null),
      ])
      const categoryLabels = new Map<string, string>()
      for (const cat of curation?.categories ?? []) {
        const name = cat.name.trim()
        if (cat.id && name) categoryLabels.set(cat.id, name)
      }
      for (const cat of categories ?? []) {
        const name = cat.name.trim()
        if (cat.id && name) categoryLabels.set(cat.id, name)
      }
      return snapshot.items.map(
        (item): SkillSummary => ({
          id: item.skillId,
          label: item.name,
          description: item.summary,
          category: resolveSkillCategoryLabel(item.categoryId, categoryLabels),
          locked: item.source === 'default',
          version: item.versionLabel,
          source: item.source === 'default' ? 'default' : 'installed',
          ...(typeof item.instructions === 'string' ? { instructions: item.instructions } : {}),
          ...(typeof item.bytes === 'number' ? { bytes: item.bytes } : {}),
          ...(typeof item.estimatedTokens === 'number' ? { estimatedTokens: item.estimatedTokens } : {}),
        }),
      )
    },
    listSessions,
    listRuns,
    getRun,
    cancelRun,
    getQueue,
    // 能力层真实 implement 时才暴露会话级 SSE 主源；旧 fake / 缺端点时保持诚实降级。
    ...(typeof management.subscribeSessionEvents === 'function' ? { subscribeSessionEvents } : {}),
    updateQueue,
    editQueuedMessage,
    removeQueuedMessage,
    renameSession,
    archiveSession,
    deleteSession,
  }

  return {
    transport,
    accountScope: options.accountScope,
    ...(options.mediaTasks ? { mediaTasks: options.mediaTasks } : {}),
  }
}
