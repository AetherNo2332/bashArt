import { isTerminalRunStatus, normalizeRunStatus } from './run-status'
import type {
  AgentMediaTaskRef,
  AgentApprovalSnapshot,
  AgentEvent,
  AgentMessage,
  AgentRunStatus,
  AgentToolResultEvent,
  CompactionState,
  MessageError,
  ToolCallEntry,
  ToolCallStatus,
} from './types'

/** 解析 generation 工具返回的 JSON 文本；非媒体或无效结果保留普通工具呈现。 */
export function parseAgentMediaTaskResult(raw: string | undefined, toolName: string | undefined): AgentMediaTaskRef | undefined {
  if (toolName !== 'workbench.image.generate' && toolName !== 'workbench.video.generate') return undefined
  if (!raw) return undefined
  let value: unknown
  try {
    value = JSON.parse(raw)
  } catch {
    return undefined
  }
  if (typeof value !== 'object' || value === null) return undefined
  const record = value as Record<string, unknown>
  const taskId = typeof record.task_id === 'string' ? record.task_id.trim() : ''
  const kind = record.kind
  const status = record.status
  const expectedKind = toolName === 'workbench.image.generate' ? 'image' : 'video'
  if (!taskId || kind !== expectedKind) return undefined
  if (status !== 'queued' && status !== 'running' && status !== 'succeeded' && status !== 'failed' && status !== 'cancelled') return undefined
  return { taskId, kind: expectedKind, status }
}

/**
 * run-level SSE 事件 → 消息流纯归约：只消费真实事件，不造回复。
 *
 * - 同一 run 的助手消息 id 固定为 `run:<runId>`，重放 / 重连不会产生第二条；
 * - 文本 delta 原样追加；工具事件之后的新文本用空行分隔，避免多个模型步骤粘连；
 * - 工具状态按真实 `tool_result.status` 映射；未收到 terminal 前始终保持 streaming；
 * - terminal 才结束 streaming；失败且 run 带 error 时追加独立错误卡消息；
 * - 只处理已声明事件 kind，未知输入原样返回。
 */

export function runAssistantMessageId(runId: string): string {
  return `run:${runId}`
}

const TOOL_RESULT_STATUS: Readonly<Record<string, ToolCallStatus>> = {
  ok: 'done',
  success: 'done',
  succeeded: 'done',
  done: 'done',
  completed: 'done',
  error: 'failed',
  failed: 'failed',
  failure: 'failed',
  denied: 'rejected',
  rejected: 'rejected',
  pending_approval: 'pending',
  pending: 'pending',
  approval: 'pending',
  noop: 'noop',
  skipped: 'noop',
}

export function mapToolResultStatus(raw: string | undefined): ToolCallStatus {
  if (typeof raw !== 'string') return 'done'
  return TOOL_RESULT_STATUS[raw.trim().toLowerCase()] ?? 'done'
}

export interface RunEventContext {
  /** 上一事件是否为工具 / 状态事件：下一次文本增量前补一个空行分隔。 */
  afterTool?: boolean
  /** 当前已知运行状态（用于 status / terminal 事件缺省时保持）。 */
  runStatus?: AgentRunStatus | null
  now: number
}

export interface RunEventResult {
  messages: AgentMessage[]
  afterTool: boolean
  terminal: boolean
  runStatus: AgentRunStatus | null
  approval: AgentApprovalSnapshot | null | undefined
  /** 收到 waiting_approval / pending_approval：调用方应回读一次 getRun 拉审批快照。 */
  needsApprovalRefresh: boolean
}

/**
 * 原始事件级判重账本（每个 run 一份）。
 *
 * - SSE 的 snapshot 帧沿用恢复游标 seq（= afterSeq），不是存储事件序号，因此 snapshot
 *   永远不按序号丢弃，只刷新当前 run 状态；
 * - app 适配器会把同一帧拆成 approval + status/snapshot/terminal 等多个同 seq 域事件，
 *   所以只按 seq 去重会误伤同帧的其它事件；判重身份取 (seq, kind)；
 * - 文本永不做去重：模型有意重复的正文、工具后重复的片段都必须原样追加。
 */
export interface RunEventLedger {
  runId: string | null
  /** 已消费的最大存储事件序号（快照沿用该值，不参与推进）。 */
  seq: number
  seen: Set<string>
}

export function createRunEventLedger(runId: string | null = null): RunEventLedger {
  return { runId, seq: 0, seen: new Set() }
}

function ledgerKey(seq: number, kind: AgentEvent['kind']): string {
  return `${Number.isFinite(seq) ? seq : 0}:${kind}`
}

/** 把账本切到指定 run（不同 run 不共享已消费集合）。 */
export function resetRunEventLedger(ledger: RunEventLedger, runId: string): void {
  if (ledger.runId === runId) return
  ledger.runId = runId
  ledger.seq = 0
  ledger.seen.clear()
}

/** 该事件是否已经消费过；snapshot 作为连接态刷新永远不判重。 */
export function isRunEventConsumed(
  ledger: RunEventLedger,
  runId: string,
  event: AgentEvent,
): boolean {
  if (ledger.runId !== runId) return false
  if (event.kind === 'snapshot') return false
  return ledger.seen.has(ledgerKey(event.seq, event.kind))
}

/** 记录已消费事件并推进恢复游标（重复事件不应调用）。 */
export function markRunEventConsumed(
  ledger: RunEventLedger,
  runId: string,
  event: AgentEvent,
): void {
  resetRunEventLedger(ledger, runId)
  const seq = Number.isFinite(event.seq) ? event.seq : 0
  if (event.kind !== 'snapshot') ledger.seen.add(ledgerKey(seq, event.kind))
  if (seq > ledger.seq) ledger.seq = seq
}

export function createAssistantMessage(
  runId: string,
  now: number,
  status?: AgentRunStatus,
  startedAt?: number,
): AgentMessage {
  const effectiveStart = typeof startedAt === 'number' && Number.isFinite(startedAt) && startedAt > 0 ? startedAt : now
  return {
    id: runAssistantMessageId(runId),
    kind: 'assistant',
    author: 'agent',
    text: '',
    reasoning: [],
    toolCalls: [],
    attachments: [],
    createdAt: now,
    ...(typeof effectiveStart === 'number' && Number.isFinite(effectiveStart) && effectiveStart > 0
      ? { startedAt: effectiveStart }
      : {}),
    streaming: true,
    ...(status ? { status } : {}),
  }
}

function ensureAssistant(
  messages: readonly AgentMessage[],
  runId: string,
  now: number,
  status?: AgentRunStatus,
): { messages: AgentMessage[]; index: number } {
  const id = runAssistantMessageId(runId)
  const index = messages.findIndex((message) => message.id === id)
  if (index >= 0) return { messages: messages as AgentMessage[], index }
  const next = [...messages, createAssistantMessage(runId, now, status)]
  return { messages: next, index: next.length - 1 }
}

function patchAssistant(
  messages: readonly AgentMessage[],
  runId: string,
  now: number,
  patch: (message: AgentMessage) => AgentMessage,
  status?: AgentRunStatus,
): AgentMessage[] {
  const ensured = ensureAssistant(messages, runId, now, status)
  const current = ensured.messages[ensured.index]!
  const next = patch(current)
  const out = [...ensured.messages]
  out[ensured.index] = next
  return out
}

function upsertTool(
  tools: readonly ToolCallEntry[],
  match: (tool: ToolCallEntry) => boolean,
  create: () => ToolCallEntry,
  update: (tool: ToolCallEntry) => ToolCallEntry,
): ToolCallEntry[] {
  const index = tools.findIndex(match)
  if (index < 0) return [...tools, create()]
  const out = [...tools]
  out[index] = update(out[index]!)
  return out
}

function toolFromCall(seq: number, callId: string | undefined, name: string | undefined, text: string | undefined): ToolCallEntry {
  const id = callId && callId.trim() !== '' ? callId : `tool:${seq}`
  const toolName = name && name.trim() !== '' ? name : 'tool'
  return {
    id,
    toolName,
    status: 'running',
    summary: text && text.trim() !== '' ? text : toolName,
  }
}

function applyToolResult(messages: readonly AgentMessage[], event: AgentToolResultEvent, now: number, status?: AgentRunStatus): AgentMessage[] {
  const resultStatus = mapToolResultStatus(event.status)
  const mediaTask = resultStatus === 'done' ? parseAgentMediaTaskResult(event.text, event.name?.trim() ?? '') : undefined
  return patchAssistant(
    messages,
    event.runId,
    now,
    (message) => {
      const callId = event.callId?.trim() ?? ''
      const name = event.name?.trim() ?? ''
      const matched = (tool: ToolCallEntry) =>
        callId !== ''
          ? tool.id === callId
          : name !== '' && tool.toolName === name
      const tools = upsertTool(
        message.toolCalls,
        matched,
        () => ({
          id: callId !== '' ? callId : name !== '' ? name : `tool:${event.seq}`,
          toolName: name !== '' ? name : 'tool',
          status: resultStatus,
          summary: event.text && event.text.trim() !== '' ? event.text : name || 'tool',
          ...(mediaTask ? { taskId: mediaTask.taskId, mediaTask } : {}),
          ...(resultStatus === 'failed' || resultStatus === 'rejected'
            ? { error: event.text && event.text.trim() !== '' ? event.text : name || 'tool' }
            : {}),
        }),
        (tool) => ({
          ...tool,
          status: resultStatus,
          summary: tool.summary && tool.summary !== tool.toolName ? tool.summary : event.text?.trim() || tool.toolName,
          ...(mediaTask ? { taskId: mediaTask.taskId, mediaTask } : {}),
          ...(resultStatus === 'failed' || resultStatus === 'rejected'
            ? { error: event.text?.trim() || tool.error || tool.toolName }
            : {}),
        }),
      )
      return { ...message, toolCalls: tools, streaming: true, ...(status ? { status } : {}) }
    },
    status,
  )
}

function removeEmptyAssistant(messages: readonly AgentMessage[], runId: string): AgentMessage[] {
  const id = runAssistantMessageId(runId)
  return messages.filter(
    (message) =>
      message.id !== id ||
      message.text.trim() !== '' ||
      message.toolCalls.length > 0 ||
      message.reasoning.length > 0 ||
      message.compaction !== undefined,
  )
}

/**
 * Public compaction progress (`compacting` / `compacted` /
 * `compaction_failed`) projected into the single notice owned by the run's
 * assistant message. Only progress metadata is accepted; no summary text.
 */
function compactionFromStatus(status: string | undefined): CompactionState | undefined {
  if (status === 'compacting') return { status: 'running', automatic: true, text: '' }
  if (status === 'compacted') return { status: 'done', automatic: true, text: '' }
  if (status === 'compaction_failed') return { status: 'failed', automatic: true, text: '' }
  return undefined
}

function settleCompaction(
  compaction: CompactionState | undefined,
  finalStatus: AgentRunStatus,
): CompactionState | undefined {
  if (compaction?.status !== 'running') return compaction
  return {
    ...compaction,
    status: finalStatus === 'completed' ? 'done' : finalStatus === 'cancelled' ? 'cancelled' : 'failed',
  }
}

function appendRunError(messages: readonly AgentMessage[], runId: string, runError: MessageError | undefined, now: number): AgentMessage[] {
  if (!runError) return messages as AgentMessage[]
  const id = `run:${runId}:error`
  if (messages.some((message) => message.id === id)) return messages as AgentMessage[]
  const message = runError.message?.trim() || runError.diagnostic || ''
  if (message === '') return messages as AgentMessage[]
  const errorMessage: AgentMessage = {
    id,
    kind: 'error',
    author: 'system',
    text: message,
    reasoning: [],
    toolCalls: [],
    attachments: [],
    createdAt: now,
    error: {
      ...runError,
      runId,
      message,
      severity: runError.severity ?? 'error',
    },
  }
  return [...messages, errorMessage]
}

export function applyRunEvent(
  messages: readonly AgentMessage[],
  event: AgentEvent,
  ctx: RunEventContext,
): RunEventResult {
  const afterTool = ctx.afterTool === true
  const runStatus = ctx.runStatus ?? null

  switch (event.kind) {
    case 'snapshot': {
      const next = patchAssistant(
        messages,
        event.run.runId,
        ctx.now,
        (message) => {
          const startedAt =
            typeof event.run.startedAt === 'number' && Number.isFinite(event.run.startedAt) && event.run.startedAt > 0
              ? event.run.startedAt
              : message.startedAt ?? ctx.now
          return {
            ...message,
            status: event.run.status,
            startedAt,
            streaming: true,
          }
        },
        event.run.status,
      )
      return {
        messages: next,
        // snapshot 只是连接态刷新：保留工具后的分隔标记，重连后首段正文仍与工具段落分开。
        afterTool,
        terminal: false,
        runStatus: event.run.status,
        approval: event.run.approval ?? undefined,
        needsApprovalRefresh: event.run.status === 'waiting_approval',
      }
    }

    case 'text_delta': {
      if (event.text === '') {
        return { messages: messages as AgentMessage[], afterTool, terminal: false, runStatus, approval: undefined, needsApprovalRefresh: false }
      }
      const next = patchAssistant(
        messages,
        event.runId,
        ctx.now,
        (message) => {
          const separator = afterTool && message.text.trim() !== '' ? '\n\n' : ''
          return {
            ...message,
            text: `${message.text}${separator}${event.text}`,
            streaming: true,
            ...(runStatus ? { status: runStatus } : {}),
          }
        },
        runStatus ?? undefined,
      )
      return { messages: next, afterTool: false, terminal: false, runStatus, approval: undefined, needsApprovalRefresh: false }
    }

    case 'tool_call': {
      const next = patchAssistant(
        messages,
        event.runId,
        ctx.now,
        (message) => {
          const callId = event.callId?.trim() ?? ''
          const name = event.name?.trim() ?? ''
          const created = toolFromCall(event.seq, callId || undefined, name || undefined, event.text)
          const tools = upsertTool(
            message.toolCalls,
            (tool) => (callId !== '' ? tool.id === callId : name !== '' && tool.toolName === name),
            () => created,
            (tool) => ({
              ...tool,
              toolName: name !== '' ? name : tool.toolName,
              status: 'running',
              summary: event.text && event.text.trim() !== '' ? event.text : tool.summary ?? (name || tool.toolName),
            }),
          )
          return { ...message, toolCalls: tools, streaming: true, ...(runStatus ? { status: runStatus } : {}) }
        },
        runStatus ?? undefined,
      )
      return { messages: next, afterTool: true, terminal: false, runStatus, approval: undefined, needsApprovalRefresh: false }
    }

    case 'tool_result': {
      const next = applyToolResult(messages, event, ctx.now, runStatus ?? undefined)
      return { messages: next, afterTool: true, terminal: false, runStatus, approval: undefined, needsApprovalRefresh: false }
    }

    case 'status': {
      const normalized = normalizeRunStatus(event.status) ?? event.run?.status ?? null
      const compact = compactionFromStatus(event.status)
      const waitingApproval =
        event.status === 'pending_approval' ||
        event.status === 'waiting_approval' ||
        normalized === 'waiting_approval'
      // worker `status` 事件也携带工具批次状态（complete / partial / denied）；
      // 只有明确的运行阶段词才更新运行状态，避免把“工具批次完成”误判成整轮完成。
      const knownRunStatus =
        event.status === undefined
          ? normalized !== null
          : normalizeRunStatus(event.status) !== null || event.run?.status !== undefined
      let nextStatus = waitingApproval ? 'waiting_approval' : knownRunStatus ? normalized : runStatus
      if (compact !== undefined && compact.status !== 'running' && normalized === null && runStatus === 'compacting') {
        // `compacted`/`compaction_failed` settle the compaction phase but are
        // not run-status words; the conversation continues (or terminates)
        // from the ordinary running state.
        nextStatus = 'running'
      }
      const next = patchAssistant(
        messages,
        event.runId,
        ctx.now,
        (message) => ({
          ...message,
          streaming: true,
          ...(nextStatus ? { status: nextStatus } : {}),
          ...(compact !== undefined ? { compaction: compact } : {}),
        }),
        nextStatus ?? undefined,
      )
      return {
        messages: next,
        afterTool: true,
        terminal: false,
        runStatus: nextStatus,
        approval: event.run?.approval ?? undefined,
        needsApprovalRefresh: waitingApproval,
      }
    }

    case 'terminal': {
      const finalStatus = normalizeRunStatus(event.status) ?? event.run?.status ?? 'failed'
      const completedAt =
        typeof event.run?.completedAt === 'number' && Number.isFinite(event.run.completedAt) && event.run.completedAt > 0
          ? event.run.completedAt
          : typeof event.at === 'number' && Number.isFinite(event.at) && event.at > 0
            ? event.at
            : ctx.now
      let next = patchAssistant(
        messages,
        event.runId,
        ctx.now,
        (message) => {
          const startedAt =
            typeof event.run?.startedAt === 'number' && Number.isFinite(event.run.startedAt) && event.run.startedAt > 0
              ? event.run.startedAt
              : message.startedAt
          const compact = settleCompaction(message.compaction, finalStatus)
          return {
            ...message,
            text: message.text.trim() === '' && event.text && event.text.trim() !== '' ? event.text : message.text,
            streaming: false,
            status: finalStatus,
            ...(compact !== undefined ? { compaction: compact } : {}),
            ...(startedAt !== undefined ? { startedAt } : {}),
            ...(typeof completedAt === 'number' && Number.isFinite(completedAt) && completedAt > 0
              ? { completedAt }
              : {}),
          }
        },
        finalStatus,
      )
      next = removeEmptyAssistant(next, event.runId)
      next = appendRunError(next, event.runId, event.run?.error, ctx.now)
      return {
        messages: next,
        afterTool: true,
        terminal: true,
        runStatus: finalStatus,
        approval: event.run?.approval ?? undefined,
        needsApprovalRefresh: false,
      }
    }

    case 'approval': {
      return {
        messages: messages as AgentMessage[],
        afterTool,
        terminal: false,
        runStatus,
        approval: event.approval,
        needsApprovalRefresh: false,
      }
    }

    default:
      return { messages: messages as AgentMessage[], afterTool, terminal: false, runStatus, approval: undefined, needsApprovalRefresh: false }
  }
}

/** 本地终止（例如 cancel 回执已确认终态）：只结束 UI 流态，不发伪事件。 */
export function finalizeRunMessages(
  messages: readonly AgentMessage[],
  runId: string,
  status: AgentRunStatus,
  completedAt?: number,
): AgentMessage[] {
  const id = runAssistantMessageId(runId)
  if (!messages.some((message) => message.id === id)) return messages as AgentMessage[]
  const next = messages.map((message) =>
    message.id === id
      ? (() => {
          const compact = settleCompaction(message.compaction, status)
          return {
            ...message,
            streaming: false,
            status,
            ...(compact !== undefined ? { compaction: compact } : {}),
            ...(typeof completedAt === 'number' && Number.isFinite(completedAt) && completedAt > 0
              ? { completedAt }
              : {}),
          }
        })()
      : message,
  )
  return removeEmptyAssistant(next, runId)
}

export function isTerminalStatus(status: AgentRunStatus | null | undefined): boolean {
  return isTerminalRunStatus(status)
}
