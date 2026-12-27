import { useEffect, useRef, useState } from 'react'
import { useStore } from 'zustand'
import { useT } from '@/i18n/react'
import { isUnavailableTransport } from '../api/unavailable-ports'
import type { ApprovalDecision, AgentPorts } from '../api/ports'
import type { AgentPanelAdapter } from '../model/run-request/contract'
import {
  addQueueEntry,
  editQueueEntry,
  promoteQueueEntry,
  removeQueueEntry,
  visibleQueueEntries,
} from '../model/queue'
import { isActiveRunStatus, isTerminalRunStatus } from '../model/run-status'
import { resolveReasoningLevel } from '@/lib/reasoning-levels'
import { applySessionSnapshot } from '../model/session-snapshot'
import {
  applyRunEvent,
  finalizeRunMessages,
  runAssistantMessageId,
} from '../model/run-stream'
import { canSubmitText } from '../model/send-mode'
import { useAgentStore, type AgentStoreApi } from '../model/store'
import { emptyContextUsage } from '../model/context-usage'
import { classifyLoadSessionError } from './use-agent-data'
import type {
  AgentEvent,
  AgentMessage,
  AgentPanelDeclaration,
  AgentQueueView,
  AgentRunDetail,
  AgentRunRequest,
  AgentRunStatus,
  AgentRunSummary,
  AgentSelection,
  MessageError,
  RefSelection,
  SendMode,
  SkillSummary,
} from '../model/types'

/**
 * 对话动作门面：草稿、发送、真实 SSE 流式事件、停止、待发队列、审批与选择项。
 *
 * - 发送：调用真实 transport.sendMessage（app 适配器固定幂等键，成功轮换；失败恢复草稿）；
 * - 流式：发送后 / 面板挂载时对当前 run 订阅 run 级 SSE（afterSeq 从头重放），
 *   snapshot / text_delta / tool_call / tool_result / status / terminal 经纯归约进入消息流；
 *   unmount / 重置 / 切换 run 时 abort 订阅；断线先回读 getRun 对账，不伪造 terminal；
 * - 停止：调用真实 transport.cancelRun（POST /agent/runs/{rid}/cancel），失败展示错误卡；
 * - 队列：合同匹配时走真实 getQueue / updateQueue / editQueuedMessage / withdraw，
 *   revision CAS 冲突或失败展示错误并回读；无真实队列能力的 mock 保留本地 UI 降级；
 * - 没有真实端点的能力（技能 / 上下文 / 轨迹）不在此伪造。
 *
 * 运行 id 发现：发送回执当前不带 run_id，且后端只有 run 级 SSE；这里用有界的
 * listRuns 发现（仅解析缺失的 run id 与 terminal 后的下一条 run，次数固定后停止），
 * 进度与状态变化本身只消费 SSE / getRun 对账，不做周期轮询。
 */

type Store = ReturnType<typeof useAgentStore.getState>

export interface AgentConversationActions {
  activeView: Store['activeView']
  setActiveView: (view: Store['activeView']) => void
  messages: Store['messages']
  expandedReasoning: Store['expandedReasoning']
  toggleReasoning: (id: string) => void
  resetConversation: (options?: { clearPreferences?: boolean }) => void

  draft: string
  setDraft: (text: string) => void
  sendMode: SendMode
  setSendMode: (mode: SendMode) => void
  canSubmit: boolean
  connected: boolean
  sending: boolean
  running: boolean
  stopping: boolean
  canStop: boolean
  stopRun: () => void
  send: (mode: SendMode) => void
  startPrompt: (prompt: string, options: { idempotencyKey: string }) => void
  /** 非终态事件流中断后重新建立订阅，从最后已消费 seq 严格续读。 */
  retryRun: () => void

  runId: string | null
  runStatus: AgentRunStatus | null

  queue: Store['queue']
  queuePaused: boolean
  queueBusy: boolean
  queueError: string | null
  queueAdd: () => void
  queueEdit: (id: string, text: string) => void
  queuePromote: (id: string) => void
  queueRemove: (id: string) => void
  toggleQueuePaused: () => void

  approval: Store['approval']
  approvalSubmitting: boolean
  decideApproval: (decision: ApprovalDecision, reason: string) => void

  modelId: string | undefined
  setModelId: (id: string | undefined) => void
  reasoningLevel: string
  setReasoningLevel: (level: string, options?: { explicit?: boolean }) => void
  permissionMode: Store['permissionMode']
  setPermissionMode: (mode: Store['permissionMode']) => void
  skillIds: Store['skillIds']
  toggleSkill: (id: string) => void
  selectSkill: (id: string) => void

  deleteSession: (sessionId: string) => void
  switchSession: (sessionId: string) => void
  renameSession: (sessionId: string, title: string) => void
  archiveSession: (sessionId: string) => void
  refreshContext: () => void
  refreshTrace: () => void
  traceLoading: boolean
}

function buildSkillRefs(
  skillIds: readonly string[],
  skills: readonly SkillSummary[],
): RefSelection[] {
  if (skillIds.length === 0) return []
  const byId = new Map(skills.map((skill) => [skill.id, skill.label]))
  const seen = new Set<string>()
  const out: RefSelection[] = []
  for (const rawId of skillIds) {
    const id = rawId.trim()
    if (id === '' || seen.has(id)) continue
    seen.add(id)
    out.push({ kind: 'skill', refId: id, label: byId.get(id) ?? id })
  }
  return out
}

function isSessionRunActive(state: Pick<Store, 'runId' | 'runStatus'>): boolean {
  return state.runId !== null && isActiveRunStatus(state.runStatus)
}

function errorDetail(error: unknown): string {
  if (typeof error === 'object' && error !== null) {
    const record = error as { code?: unknown; message?: unknown; kind?: unknown; status?: unknown }
    const code =
      typeof record.code === 'string' && record.code.trim() !== ''
        ? record.code.trim()
        : typeof record.kind === 'string'
          ? record.kind
          : ''
    const message = typeof record.message === 'string' ? record.message.trim() : ''
    if (code !== '' && message !== '' && message !== code) return `${code}: ${message}`
    return code || message
  }
  if (error instanceof Error) return error.message
  return error === undefined || error === null ? '' : String(error)
}

function isAbortLike(error: unknown): boolean {
  return (
    (typeof error === 'object' && error !== null && (error as { kind?: unknown }).kind === 'aborted') ||
    (error instanceof Error && error.name === 'AbortError')
  )
}

/** 单次有界等待（非周期定时器）：仅用于 run id 发现的退避，不用于状态轮询。 */
function abortableDelay(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    if (signal.aborted) {
      resolve()
      return
    }
    let settled = false
    const finish = () => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      signal.removeEventListener('abort', finish)
      resolve()
    }
    const timer = setTimeout(finish, ms)
    signal.addEventListener('abort', finish, { once: true })
  })
}

export function useAgentConversation(args: {
  ports: AgentPorts
  adapter: AgentPanelAdapter | null
  declaration: AgentPanelDeclaration | null
  /** 业务域目标对象 id；缺省时回落到声明的 scope.id（例如画布路由的 canvasId）。 */
  scopeId?: string
  /** 页面级固定定位选择项（bindings.selections）：随每次发送并入 refs。 */
  selections?: readonly RefSelection[]
  /** 注入独立 store（整页工作区）；缺省沿用全局单例（悬浮面板）。 */
  store?: AgentStoreApi
  /** 删除或归档当前激活会话成功后的可选回调（整页壳用于回跳 /agent/new）。 */
  onActiveSessionRemoved?: () => void
}): AgentConversationActions {
  const t = useT()
  const conversationStore = args.store ?? useAgentStore
  const activeView = useStore(conversationStore, (state) => state.activeView)
  const messages = useStore(conversationStore, (state) => state.messages)
  const expandedReasoning = useStore(conversationStore, (state) => state.expandedReasoning)
  const draft = useStore(conversationStore, (state) => state.draft)
  const sendMode = useStore(conversationStore, (state) => state.sendMode)
  const queue = useStore(conversationStore, (state) => state.queue)
  const queuePaused = useStore(conversationStore, (state) => state.queuePaused)
  const approval = useStore(conversationStore, (state) => state.approval)
  const sessionId = useStore(conversationStore, (state) => state.sessionId)
  const runId = useStore(conversationStore, (state) => state.runId)
  const runStatus = useStore(conversationStore, (state) => state.runStatus)
  const modelId = useStore(conversationStore, (state) => state.modelId)
  const reasoningLevel = useStore(conversationStore, (state) => state.reasoningLevel)
  const permissionMode = useStore(conversationStore, (state) => state.permissionMode)
  const skillIds = useStore(conversationStore, (state) => state.skillIds)
  const capabilities = useStore(conversationStore, (state) => state.capabilities)
  const models = useStore(conversationStore, (state) => state.models)

  const setActiveView = useStore(conversationStore, (state) => state.setActiveView)
  const setDraft = useStore(conversationStore, (state) => state.setDraft)
  const setSendMode = useStore(conversationStore, (state) => state.setSendMode)
  const setMessages = useStore(conversationStore, (state) => state.setMessages)
  const addMessage = useStore(conversationStore, (state) => state.addMessage)
  const setQueue = useStore(conversationStore, (state) => state.setQueue)
  const setQueuePaused = useStore(conversationStore, (state) => state.setQueuePaused)
  const setApproval = useStore(conversationStore, (state) => state.setApproval)
  const toggleQueuePausedLocal = useStore(conversationStore, (state) => state.toggleQueuePaused)
  const toggleReasoning = useStore(conversationStore, (state) => state.toggleReasoning)
  const resetConversationStore = useStore(conversationStore, (state) => state.resetConversation)
  const setSessionId = useStore(conversationStore, (state) => state.setSessionId)
  const setRun = useStore(conversationStore, (state) => state.setRun)
  const setRunStatus = useStore(conversationStore, (state) => state.setRunStatus)
  const setModelId = useStore(conversationStore, (state) => state.setModelId)
  const setReasoningLevel = useStore(conversationStore, (state) => state.setReasoningLevel)
  const setPermissionMode = useStore(conversationStore, (state) => state.setPermissionMode)
  const toggleSkill = useStore(conversationStore, (state) => state.toggleSkill)
  const selectSkill = useStore(conversationStore, (state) => state.selectSkill)
  const setSessions = useStore(conversationStore, (state) => state.setSessions)
  const setContext = useStore(conversationStore, (state) => state.setContext)
  const setTrace = useStore(conversationStore, (state) => state.setTrace)
  const setDataLoading = useStore(conversationStore, (state) => state.setDataLoading)
  const setDataError = useStore(conversationStore, (state) => state.setDataError)

  const connected = !isUnavailableTransport(args.ports.transport)

  const tRef = useRef(t)
  tRef.current = t
  const transportRef = useRef(args.ports.transport)
  transportRef.current = args.ports.transport
  const adapterRef = useRef(args.adapter)
  adapterRef.current = args.adapter
  const declarationRef = useRef(args.declaration)
  declarationRef.current = args.declaration
  const onActiveSessionRemovedRef = useRef(args.onActiveSessionRemoved)
  onActiveSessionRemovedRef.current = args.onActiveSessionRemoved

  const mountedRef = useRef(true)
  const sendingRef = useRef(false)
  const stoppingRef = useRef(false)
  const sessionGenRef = useRef(0)

  const [sending, setSending] = useState(false)
  const [stopping, setStopping] = useState(false)
  const [queueBusy, setQueueBusy] = useState(false)
  const [queueError, setQueueError] = useState<string | null>(null)
  const [approvalSubmitting, setApprovalSubmitting] = useState(false)
  const [traceLoading, setTraceLoading] = useState(false)
  const [runRetryNonce, setRunRetryNonce] = useState(0)

  const streamRef = useRef<{ runId: string; controller: AbortController } | null>(null)
  const streamCursorRef = useRef<{ runId: string | null; seq: number; afterTool: boolean }>({
    runId: null,
    seq: 0,
    afterTool: false,
  })
  const retryRequestedRef = useRef<string | null>(null)
  const attachRunRef = useRef<string | null>(null)
  const handledRunIdsRef = useRef<Set<string>>(new Set())
  const expectMoreRunsRef = useRef(false)
  const queueRevisionRef = useRef<number | null>(null)
  const queueLoadedForRef = useRef('')
  const inFlightMessageIdRef = useRef('')
  const entrySeqRef = useRef(0)

  const sendAbortRef = useRef<AbortController | null>(null)
  const discoveryAbortRef = useRef<AbortController | null>(null)
  const queueAbortRef = useRef<AbortController | null>(null)
  const cancelAbortRef = useRef<AbortController | null>(null)
  const approvalAbortRef = useRef<AbortController | null>(null)
  const switchAbortRef = useRef<AbortController | null>(null)
  const contextAbortRef = useRef<AbortController | null>(null)
  const traceAbortRef = useRef<AbortController | null>(null)
  const sessionActionAbortRef = useRef<AbortController | null>(null)

  const abortSessionRequests = () => {
    sessionGenRef.current += 1
    streamRef.current?.controller.abort()
    streamRef.current = null
    sendAbortRef.current?.abort()
    discoveryAbortRef.current?.abort()
    queueAbortRef.current?.abort()
    cancelAbortRef.current?.abort()
    approvalAbortRef.current?.abort()
    switchAbortRef.current?.abort()
    contextAbortRef.current?.abort()
    traceAbortRef.current?.abort()
    handledRunIdsRef.current.clear()
    streamCursorRef.current = { runId: null, seq: 0, afterTool: false }
    retryRequestedRef.current = null
    attachRunRef.current = null
    expectMoreRunsRef.current = false
    queueRevisionRef.current = null
    queueLoadedForRef.current = ''
    inFlightMessageIdRef.current = ''
    sendingRef.current = false
    stoppingRef.current = false
    if (mountedRef.current) {
      setSending(false)
      setStopping(false)
      setQueueBusy(false)
      setApprovalSubmitting(false)
      setTraceLoading(false)
      setQueueError(null)
    }
    setQueuePaused(false)
  }

  // 账号范围切换：清掉旧账号的 run / 队列 / 在途请求跟踪缓存（会话态由宿主重置）。
  const scopeRef = useRef(args.ports.accountScope)
  useEffect(() => {
    if (scopeRef.current === args.ports.accountScope) return
    scopeRef.current = args.ports.accountScope
    sessionActionAbortRef.current?.abort()
    abortSessionRequests()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [args.ports.accountScope])

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
      streamRef.current?.controller.abort()
      sendAbortRef.current?.abort()
      discoveryAbortRef.current?.abort()
      queueAbortRef.current?.abort()
      cancelAbortRef.current?.abort()
      approvalAbortRef.current?.abort()
      switchAbortRef.current?.abort()
      contextAbortRef.current?.abort()
      traceAbortRef.current?.abort()
      sessionActionAbortRef.current?.abort()
    }
  }, [])

  // 模型能力决定可用的 reasoning 等级：切模型后若当前等级不再受支持，
  // 回落到该模型声明的 default（或无 default 时 off），不把非法值发给服务端。
  useEffect(() => {
    if (models.length === 0) return
    const model = models.find((item) => item.id === modelId) ?? models[0]
    const next = resolveReasoningLevel(model?.reasoning, reasoningLevel)
    if (next === reasoningLevel) return
    setReasoningLevel(next, { explicit: false })
  }, [models, modelId, reasoningLevel, setReasoningLevel])

  // 会话 / 声明范围变化：真实队列可用时读取服务端队列；旧队列读取随 effect 作废。
  useEffect(() => {
    if (!connected || sessionId === '') return
    const transport = transportRef.current
    if (typeof transport.getQueue !== 'function') return
    if (queueLoadedForRef.current === sessionId) return
    queueLoadedForRef.current = sessionId
    const controller = new AbortController()
    queueAbortRef.current = controller
    setQueueError(null)
    transport
      .getQueue(sessionId, controller.signal)
      .then((view) => {
        if (controller.signal.aborted || !mountedRef.current) return
        applyQueueView(view)
      })
      .catch((error) => {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current) return
        queueLoadedForRef.current = ''
        setQueueError(tRef.current('agent.error.queueSyncFailed'))
      })
    return () => {
      controller.abort()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connected, sessionId, args.ports.transport])

  const applyQueueView = (view: AgentQueueView) => {
    queueRevisionRef.current = view.revision
    queueLoadedForRef.current = conversationStore.getState().sessionId
    const currentInFlight = inFlightMessageIdRef.current
    if (currentInFlight !== '') {
      const serverItem = view.items.find((entry) => entry.id === currentInFlight)
      if (
        (view.activeRunMessageId && view.activeRunMessageId === currentInFlight) ||
        !serverItem ||
        serverItem.status === 'failed'
      ) {
        inFlightMessageIdRef.current = ''
      }
    }
    const visible = visibleQueueEntries({
      items: view.items,
      paused: view.paused,
      activeRunMessageId: view.activeRunMessageId,
      inFlightMessageId: inFlightMessageIdRef.current,
    })
    setQueue(visible)
    setQueuePaused(view.paused)
    if (visible.some((entry) => entry.status !== 'failed')) expectMoreRunsRef.current = true
    setQueueError(null)
  }

  const showError = (id: string, message: string, error: Omit<MessageError, 'message'> = {}) => {
    if (!mountedRef.current) return
    const current = conversationStore.getState().messages
    const next: AgentMessage[] = current.filter((item) => item.id !== id)
    next.push({
      id,
      kind: 'error',
      author: 'system',
      text: message,
      reasoning: [],
      toolCalls: [],
      attachments: [],
      createdAt: Date.now(),
      status: 'failed',
      error: { ...error, message },
    })
    setMessages(next)
  }

  const refreshQueue = async (sid: string, signal?: AbortSignal, gen = sessionGenRef.current): Promise<void> => {
    const transport = transportRef.current
    if (!sid || typeof transport.getQueue !== 'function') return
    try {
      const view = await transport.getQueue(sid, signal)
      if (signal?.aborted || !mountedRef.current || gen !== sessionGenRef.current) return
      applyQueueView(view)
    } catch (error) {
      if (signal?.aborted || isAbortLike(error) || !mountedRef.current || gen !== sessionGenRef.current) return
      setQueueError(tRef.current('agent.error.queueSyncFailed'))
    }
  }

  const sessionListRequest = useRef(0)
  const refreshSessions = (scope: AgentPanelDeclaration['scope'] | undefined): void => {
    const transport = transportRef.current
    if (!scope || !mountedRef.current) return
    const request = ++sessionListRequest.current
    void transport
      .listSessions(scope)
      .then((list) => {
        if (mountedRef.current && request === sessionListRequest.current) setSessions(list)
      })
      .catch(() => {
        // 会话列表刷新失败不影响本次发送 / 流式；保留现有列表。
      })
  }

  const refreshRunDetail = async (targetRunId: string, gen = sessionGenRef.current): Promise<AgentRunDetail | null> => {
    const transport = transportRef.current
    if (typeof transport.getRun !== 'function') return null
    try {
      const detail = await transport.getRun(targetRunId)
      if (!mountedRef.current || gen !== sessionGenRef.current) return detail
      if (detail.approval) setApproval(detail.approval)
      setRunStatus(detail.run.status)
      return detail
    } catch {
      return null
    }
  }

  const applyTerminalFromDetail = (detail: AgentRunDetail, currentAfterTool = true) => {
    const event: AgentEvent = {
      seq: detail.run.latestSeq,
      kind: 'terminal',
      runId: detail.run.runId,
      status: detail.run.status,
      run: detail.run,
      at: Date.now(),
    }
    const state = conversationStore.getState()
    const result = applyRunEvent(state.messages, event, {
      afterTool: currentAfterTool,
      runStatus: state.runStatus,
      now: Date.now(),
    })
    if (result.runStatus !== null) setRunStatus(result.runStatus)
    if (result.messages !== state.messages) setMessages(result.messages)
    if (result.approval !== undefined) setApproval(result.approval)
    if (detail.approval) setApproval(detail.approval)
  }

  const handleRunFinished = (finishedRunId: string): void => {
    if (!mountedRef.current) return
    const state = conversationStore.getState()
    if (state.runStatus === 'failed') {
      const hasError = state.messages.some(
        (message) =>
          message.kind === 'error' &&
          (message.error?.runId === finishedRunId || message.id === `run:${finishedRunId}:error`),
      )
      if (!hasError) {
        showError(`run:${finishedRunId}:error`, tRef.current('agent.error.runFailed'), {
          runId: finishedRunId,
          severity: 'error',
        })
      }
    }
    if (state.sessionId !== '') {
      inFlightMessageIdRef.current = ''
      const scope = declarationRef.current?.scope
      if (scope?.kind === 'home' && state.runStatus === 'completed') refreshSessions(scope)
      void refreshQueue(state.sessionId, undefined, sessionGenRef.current)
      refreshContext(state.sessionId, sessionGenRef.current)
      refreshTrace()
    }
    if (expectMoreRunsRef.current || state.queue.length > 0) {
      expectMoreRunsRef.current = false
      void discoverAndAttach(state.sessionId)
    }
  }

  const handleStreamInterrupted = async (
    targetRunId: string,
    signal: AbortSignal,
    error: unknown,
    gen = sessionGenRef.current,
  ): Promise<void> => {
    if (signal.aborted || !mountedRef.current || gen !== sessionGenRef.current) return
    const detail = await refreshRunDetail(targetRunId, gen)
    if (signal.aborted || !mountedRef.current || gen !== sessionGenRef.current) return
    if (detail && isTerminalRunStatus(detail.run.status)) {
      // getRun 返回真实终态：按权威 run 状态收尾，不猜文本 / 不伪造 SSE 帧。
      applyTerminalFromDetail(detail)
      handleRunFinished(targetRunId)
      return
    }
    const state = conversationStore.getState()
    const status = state.runStatus ?? 'failed'
    setMessages(finalizeRunMessages(state.messages, targetRunId, status, Date.now()))
    const diagnostic = error === undefined ? 'stream_closed' : errorDetail(error) || 'stream_error'
    showError(`run:${targetRunId}:stream-error`, tRef.current('agent.error.streamInterrupted'), {
      runId: targetRunId,
      severity: 'error',
      diagnostic,
    })
  }

  const consumeRun = async (
    targetRunId: string,
    signal: AbortSignal,
    afterSeq: number | null,
  ): Promise<void> => {
    const transport = transportRef.current
    const gen = sessionGenRef.current
    const sid = conversationStore.getState().sessionId
    const cursor = streamCursorRef.current
    let afterTool = cursor.runId === targetRunId && afterSeq !== null ? cursor.afterTool : false
    let lastStatus = conversationStore.getState().runStatus
    let sawTerminal = false
    try {
      for await (const event of transport.subscribeEvents(sid, null, signal, {
        runId: targetRunId,
        afterSeq,
      })) {
        if (signal.aborted || gen !== sessionGenRef.current) return
        const state = conversationStore.getState()
        const result = applyRunEvent(state.messages, event, {
          afterTool,
          runStatus: lastStatus,
          now: Date.now(),
        })
        afterTool = result.afterTool
        const previousSeq =
          streamCursorRef.current.runId === targetRunId ? streamCursorRef.current.seq : 0
        streamCursorRef.current = {
          runId: targetRunId,
          seq: Math.max(previousSeq, Number.isFinite(event.seq) ? event.seq : 0),
          afterTool: result.afterTool,
        }
        if (result.runStatus !== null) lastStatus = result.runStatus
        if (result.runStatus !== null && result.runStatus !== state.runStatus) {
          setRunStatus(result.runStatus)
        }
        if (result.messages !== state.messages) setMessages(result.messages)
        if (result.approval !== undefined) setApproval(result.approval)
        if (result.needsApprovalRefresh) void refreshRunDetail(targetRunId, gen)
        if (result.terminal) {
          sawTerminal = true
          break
        }
      }
    } catch (error) {
      if (signal.aborted || isAbortLike(error) || gen !== sessionGenRef.current) return
      await handleStreamInterrupted(targetRunId, signal, error, gen)
      return
    }
    if (signal.aborted || gen !== sessionGenRef.current) return
    if (sawTerminal) {
      handleRunFinished(targetRunId)
      return
    }
    await handleStreamInterrupted(targetRunId, signal, undefined, gen)
  }

  const attachRun = (run: AgentRunSummary): void => {
    if (handledRunIdsRef.current.has(run.runId)) return
    handledRunIdsRef.current.add(run.runId)
    attachRunRef.current = run.runId
    setRun(run.runId, run.status)
  }

  /**
   * 有界 run id 发现：发送回执不带 run_id、调度器异步创建 run；只解析缺失的 run id
   * （以及 terminal 后可能存在的下一条 run），固定次数后停止，不承担状态轮询。
   */
  const discoverAndAttach = async (sid: string, signal?: AbortSignal): Promise<boolean> => {
    const transport = transportRef.current
    const gen = sessionGenRef.current
    if (!sid || typeof transport.listRuns !== 'function') return false
    const own = signal === undefined ? new AbortController() : null
    const effective = signal ?? own!.signal
    if (own) discoveryAbortRef.current = own
    const delays = [0, 400, 1000, 1800]
    for (const delay of delays) {
      if (delay > 0) await abortableDelay(delay, effective)
      if (effective.aborted || !mountedRef.current || gen !== sessionGenRef.current) return false
      let runs: AgentRunSummary[]
      try {
        runs = await transport.listRuns(sid, effective)
      } catch (error) {
        if (effective.aborted || isAbortLike(error)) return false
        continue
      }
      if (effective.aborted || !mountedRef.current || gen !== sessionGenRef.current) return false
      const newest = runs[0]
      if (!newest) continue
      if (!handledRunIdsRef.current.has(newest.runId)) {
        attachRun(newest)
        return true
      }
      if (isActiveRunStatus(newest.status)) return true
      // newest 是已知终态 run：继续等待调度器创建下一条（有界）。
    }
    if (!effective.aborted && mountedRef.current && gen === sessionGenRef.current && inFlightMessageIdRef.current !== '') {
      inFlightMessageIdRef.current = ''
      void refreshQueue(sid, undefined, gen)
    }
    return false
  }

  // runId 变化（发送后发现 / 打开会话恢复 / terminal 后的下一条 run）或手动重试重连时建立订阅；
  // unmount、重置或切换 run 时 abort。终态历史 run 不在挂载时自动重放。
  useEffect(() => {
    if (!connected || !runId) return
    const state = conversationStore.getState()
    const attachRequested = attachRunRef.current === runId
    if (attachRequested) attachRunRef.current = null
    const retryRequested = retryRequestedRef.current === runId
    if (retryRequested) retryRequestedRef.current = null
    handledRunIdsRef.current.add(runId)
    const hasStreaming = state.messages.some(
      (message) => message.id === runAssistantMessageId(runId) && message.streaming,
    )
    if (
      !attachRequested &&
      !retryRequested &&
      !hasStreaming &&
      !isActiveRunStatus(state.runStatus)
    ) {
      return
    }
    if (retryRequested) {
      const current = conversationStore.getState().messages
      const cleaned = current.filter((message) => message.id !== `run:${runId}:stream-error`)
      if (cleaned.length !== current.length) setMessages(cleaned)
    }
    const cursor = streamCursorRef.current
    const afterSeq = cursor.runId === runId && cursor.seq > 0 ? cursor.seq : null
    const controller = new AbortController()
    streamRef.current = { runId, controller }
    void consumeRun(runId, controller.signal, afterSeq)
    return () => {
      controller.abort()
      if (streamRef.current?.runId === runId) streamRef.current = null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connected, runId, runRetryNonce])

  const resetConversation = (options?: { clearPreferences?: boolean }) => {
    abortSessionRequests()
    setContext(emptyContextUsage())
    setTrace({ requests: 0, totalUsed: 0, cacheHitRatio: null }, [])
    setDataLoading(false)
    setDataError(null)
    resetConversationStore(options)
  }

  const switchSession = (targetSessionId: string) => {
    const trimmed = targetSessionId.trim()
    if (!connected || trimmed === '') return
    abortSessionRequests()
    const gen = sessionGenRef.current
    setSessionId('')
    setRun(null, null)
    setDraft('')
    setMessages([])
    setQueue([])
    setApproval(null)
    setContext(emptyContextUsage())
    setTrace({ requests: 0, totalUsed: 0, cacheHitRatio: null }, [])
    setDataError(null)

    const transport = transportRef.current
    if (typeof transport.loadSession !== 'function') {
      setDataError('open-session')
      setDataLoading(false)
      return
    }
    setDataLoading(true)
    const controller = new AbortController()
    switchAbortRef.current = controller
    void transport
      .loadSession(trimmed, controller.signal)
      .then((snapshot) => {
        if (controller.signal.aborted || !mountedRef.current || gen !== sessionGenRef.current) return
        setDataLoading(false)
        setDataError(null)
        applySessionSnapshot(conversationStore, snapshot, {
          onActiveRun: (activeRun) => {
            attachRun(activeRun)
            setRunRetryNonce((value) => value + 1)
          },
        })
      })
      .catch((error) => {
        if (
          controller.signal.aborted ||
          isAbortLike(error) ||
          !mountedRef.current ||
          gen !== sessionGenRef.current
        ) {
          return
        }
        setDataError(classifyLoadSessionError(error))
        setDataLoading(false)
      })
  }

  const refreshContext = (targetSessionId?: string, gen = sessionGenRef.current): void => {
    if (!connected) return
    const transport = transportRef.current
    const sid = (targetSessionId ?? conversationStore.getState().sessionId).trim()
    if (!sid || typeof transport.getContext !== 'function') return
    contextAbortRef.current?.abort()
    const controller = new AbortController()
    contextAbortRef.current = controller
    void transport
      .getContext(sid, controller.signal)
      .then((nextContext) => {
        if (
          controller.signal.aborted ||
          !mountedRef.current ||
          gen !== sessionGenRef.current ||
          conversationStore.getState().sessionId !== sid
        ) {
          return
        }
        setContext(nextContext)
      })
      .catch(() => {
        // 上下文刷新失败时保留现有读数，避免跨 run 闪空。
      })
  }

  const refreshTrace = () => {
    if (!connected) return
    const transport = transportRef.current
    const sid = conversationStore.getState().sessionId
    if (!sid || typeof transport.getTrace !== 'function') return
    traceAbortRef.current?.abort()
    const controller = new AbortController()
    traceAbortRef.current = controller
    const gen = sessionGenRef.current
    setTraceLoading(true)
    void transport
      .getTrace(sid, controller.signal)
      .then((trace) => {
        if (
          controller.signal.aborted ||
          !mountedRef.current ||
          gen !== sessionGenRef.current ||
          conversationStore.getState().sessionId !== sid
        ) {
          return
        }
        setTrace(trace.stats, trace.rows)
      })
      .catch(() => {
        // 轨迹按需刷新失败时保留现有读数，不伪造空值覆盖。
      })
      .finally(() => {
        if (!controller.signal.aborted && mountedRef.current) setTraceLoading(false)
      })
  }

  const stopRun = () => {
    const transport = transportRef.current
    const state = conversationStore.getState()
    const targetRunId = state.runId
    if (!connected || stoppingRef.current) return
    if (!targetRunId) return
    if (typeof transport.cancelRun !== 'function') {
      showError(
        `run:${targetRunId}:cancel-error`,
        tRef.current('agent.error.cancelFailed'),
        { runId: targetRunId, severity: 'error', diagnostic: 'cancel_unavailable' },
      )
      return
    }
    stoppingRef.current = true
    setStopping(true)
    const controller = new AbortController()
    cancelAbortRef.current = controller
    void transport
      .cancelRun(targetRunId, undefined, controller.signal)
      .then((result) => {
        if (controller.signal.aborted || !mountedRef.current) return
        setRunStatus(result.status)
        if (isTerminalRunStatus(result.status)) {
          const currentState = conversationStore.getState()
          const next = finalizeRunMessages(currentState.messages, targetRunId, result.status, Date.now())
          if (next !== currentState.messages) setMessages(next)
          if (currentState.sessionId !== '') {
            refreshContext(currentState.sessionId, sessionGenRef.current)
          }
        }
      })
      .catch((error) => {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current) return
        const detail = errorDetail(error)
        showError(`run:${targetRunId}:cancel-error`, tRef.current('agent.error.cancelFailed'), {
          runId: targetRunId,
          severity: 'error',
          ...(detail !== '' ? { diagnostic: detail } : {}),
        })
      })
      .finally(() => {
        stoppingRef.current = false
        if (mountedRef.current) setStopping(false)
      })
  }

  /**
   * 发送一条用户消息并落地回执：加入用户气泡、刷新队列/会话、挂接或发现 run。
   * 普通发送与「审批拒绝理由」共用，保证两条入口的回执语义一致。
   */
  const deliverRequest = async (
    state: ReturnType<typeof useAgentStore.getState>,
    request: AgentRunRequest,
    signal: AbortSignal,
    gen: number,
    activeAtSend: boolean,
    optimisticId?: string,
  ): Promise<void> => {
    const transport = transportRef.current
    if (activeAtSend) expectMoreRunsRef.current = true
    const receipt = await transport.sendMessage(state.sessionId, request, signal)
    if (signal.aborted || !mountedRef.current || gen !== sessionGenRef.current) return
    if (receipt.sessionId && receipt.sessionId !== state.sessionId) {
      handledRunIdsRef.current.clear()
      queueRevisionRef.current = null
      queueLoadedForRef.current = ''
      inFlightMessageIdRef.current = ''
      setSessionId(receipt.sessionId)
    }
    const latestState = conversationStore.getState()
    const canTrackRun = Boolean(receipt.runId) || typeof transport.listRuns === 'function'
    // Suppress the message just sent into an idle, unpaused session from
    // flashing inside the pending queue tray before the scheduler claims it.
    if (!activeAtSend && !latestState.queuePaused && receipt.messageId && canTrackRun) {
      inFlightMessageIdRef.current = receipt.messageId
    }
    let replacedOptimistic = false
    for (const message of receipt.messages) {
      const current = conversationStore.getState().messages
      if (optimisticId && !replacedOptimistic && message.kind === 'user') {
        const optIndex = current.findIndex((item) => item.id === optimisticId || item.clientKey === optimisticId)
        if (optIndex >= 0) {
          replacedOptimistic = true
          const next = [...current]
          // 原地替换并保留稳定 clientKey，避免气泡卸载重挂二次播放入场动画。
          next[optIndex] = { ...message, clientKey: optimisticId }
          setMessages(next)
          continue
        }
      }
      if (!current.some((item) => item.id === message.id)) addMessage(message)
    }
    const sid = receipt.sessionId || state.sessionId
    if (sid !== '') void refreshQueue(sid, undefined, gen)
    refreshSessions(declarationRef.current?.scope)
    if (receipt.runId) {
      attachRun({
        runId: receipt.runId,
        sessionId: sid,
        status: 'queued',
        latestSeq: 0,
      })
    } else if (sid !== '') {
      await discoverAndAttach(sid, signal)
    }
  }

  const submitPrompt = (mode: SendMode, promptOverride?: string, explicitIdempotencyKey?: string) => {
    if (!connected || sendingRef.current) return
    const state = conversationStore.getState()
    const prompt = promptOverride !== undefined ? promptOverride.trim() : state.draft
    if (!canSubmitText(prompt)) return
    const adapter = adapterRef.current
    if (!adapter) return
    const selection: AgentSelection = {
      mode,
      refs: [...(args.selections ?? []), ...buildSkillRefs(state.skillIds, state.skills)],
      prompt,
      scopeId: args.scopeId ?? declarationRef.current?.scope.id,
      scopeKind: declarationRef.current?.scope.kind,
      modelId: state.modelId,
      reasoningLevel: state.reasoningLevel,
    }
    const built = adapter.buildRequest(selection, state.capabilities)
    if (!built) return
    const request =
      explicitIdempotencyKey !== undefined && explicitIdempotencyKey !== ''
        ? { ...built, idempotencyKey: explicitIdempotencyKey }
        : built
    sendingRef.current = true
    setSending(true)
    setDraft('')
    // 清掉上一次发送失败的提示，避免旧错误与新提交混淆。
    const withoutSendError = conversationStore.getState().messages.filter((message) => message.id !== 'send:error')
    if (withoutSendError.length !== conversationStore.getState().messages.length) setMessages(withoutSendError)
    const controller = new AbortController()
    sendAbortRef.current = controller
    const activeAtSend = isSessionRunActive(state)
    if (!activeAtSend) {
      // 上一次运行已终态：新提交开始前清掉旧运行态，避免头部继续显示旧状态。
      setRun(null, null)
    }
    // 空闲会话立即乐观落入用户气泡，避免发送等待 HTTP 往返期间界面毫无反应；
    // 首页首发复用 `page:pending:<idempotencyKey>` 作为稳定 clientKey，避免衔接时双闪。
    let optimisticId: string | undefined
    if (!activeAtSend) {
      entrySeqRef.current += 1
      optimisticId =
        explicitIdempotencyKey !== undefined && explicitIdempotencyKey !== ''
          ? `page:pending:${explicitIdempotencyKey}`
          : `local:user:${Date.now()}-${entrySeqRef.current}`
      const currentMessages = conversationStore.getState().messages
      if (!currentMessages.some((item) => item.id === optimisticId || item.clientKey === optimisticId)) {
        addMessage({
          id: optimisticId,
          clientKey: optimisticId,
          kind: 'user',
          author: 'user',
          text: prompt,
          reasoning: [],
          toolCalls: [],
          attachments: [],
          createdAt: Date.now(),
        })
      }
    }

    const runSend = async () => {
      const gen = sessionGenRef.current
      try {
        await deliverRequest(state, request, controller.signal, gen, activeAtSend, optimisticId)
      } catch (error) {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current || gen !== sessionGenRef.current) return
        if (optimisticId) {
          const currentMessages = conversationStore.getState().messages
          const rolledBack = currentMessages.filter(
            (item) => item.id !== optimisticId && item.clientKey !== optimisticId,
          )
          if (rolledBack.length !== currentMessages.length) setMessages(rolledBack)
        }
        const detail = errorDetail(error)
        showError('send:error', tRef.current('agent.error.sendFailed'), {
          severity: 'error',
          retryText: prompt,
          ...(detail !== '' ? { diagnostic: detail } : {}),
        })
        // 失败后若用户没有输入新内容，恢复草稿以便重试；同内容重试会复用同一幂等键。
        if (conversationStore.getState().draft === '') setDraft(prompt)
      } finally {
        sendingRef.current = false
        if (mountedRef.current) setSending(false)
      }
    }
    void runSend()
  }

  const send = (mode: SendMode) => {
    submitPrompt(mode)
  }

  const startPrompt = (prompt: string, options: { idempotencyKey: string }) => {
    submitPrompt('queue', prompt, options.idempotencyKey)
  }

  const retryRun = () => {
    const state = conversationStore.getState()
    const targetRunId = state.runId
    if (!connected || !targetRunId) return
    retryRequestedRef.current = targetRunId
    setRunRetryNonce((value) => value + 1)
  }

  const queueAdd = () => {
    if (!connected || !canSubmitText(draft)) return
    const transport = transportRef.current
    if (typeof transport.getQueue === 'function') {
      // 真实队列由后端维护：排队发送即 send(queue_mode=queue)，随后回读服务端队列。
      send('queue')
      return
    }
    entrySeqRef.current += 1
    setQueue(
      addQueueEntry(queue, {
        id: `entry-${Date.now()}-${entrySeqRef.current}`,
        text: draft,
        mode: sendMode,
        status: 'pending',
      }),
    )
    setDraft('')
  }

  const localQueueFallback = (): boolean => {
    const transport = transportRef.current
    const hasServerQueue =
      typeof transport.getQueue === 'function' || typeof transport.updateQueue === 'function'
    return !hasServerQueue
  }

  const queueEdit = (id: string, text: string) => {
    if (!connected) return
    if (localQueueFallback()) {
      setQueue(editQueueEntry(conversationStore.getState().queue, id, text))
      return
    }
    const transport = transportRef.current
    const state = conversationStore.getState()
    const sid = state.sessionId
    const rev = queueRevisionRef.current
    if (!sid || rev === null || typeof transport.editQueuedMessage !== 'function') {
      setQueueError(tRef.current('agent.error.queueUpdateFailed'))
      return
    }
    setQueueBusy(true)
    setQueueError(null)
    const controller = new AbortController()
    queueAbortRef.current = controller
    void transport
      .editQueuedMessage(sid, id, text, rev, controller.signal)
      .then((result) => {
        if (controller.signal.aborted || !mountedRef.current) return
        queueRevisionRef.current = result.revision
        const latest = conversationStore.getState().queue
        setQueue(
          latest.map((entry) =>
            entry.id === id ? { ...entry, text: result.entry.text, mode: result.entry.mode } : entry,
          ),
        )
      })
      .catch((error) => {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current) return
        setQueueError(tRef.current('agent.error.queueUpdateFailed'))
        void refreshQueue(sid, controller.signal)
      })
      .finally(() => {
        if (!controller.signal.aborted && mountedRef.current) setQueueBusy(false)
      })
  }

  const queuePromote = (id: string) => {
    if (!connected) return
    if (localQueueFallback()) {
      setQueue(promoteQueueEntry(conversationStore.getState().queue, id))
      return
    }
    const transport = transportRef.current
    const state = conversationStore.getState()
    const sid = state.sessionId
    const rev = queueRevisionRef.current
    if (!sid || rev === null || typeof transport.updateQueue !== 'function') {
      setQueueError(tRef.current('agent.error.queueUpdateFailed'))
      return
    }
    setQueueBusy(true)
    setQueueError(null)
    const controller = new AbortController()
    queueAbortRef.current = controller
    void transport
      .updateQueue(sid, { expectedRevision: rev, promoteMessageId: id }, controller.signal)
      .then((view) => {
        if (!controller.signal.aborted && mountedRef.current) applyQueueView(view)
      })
      .catch((error) => {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current) return
        setQueueError(tRef.current('agent.error.queueUpdateFailed'))
        void refreshQueue(sid, controller.signal)
      })
      .finally(() => {
        if (!controller.signal.aborted && mountedRef.current) setQueueBusy(false)
      })
  }

  const queueRemove = (id: string) => {
    if (!connected) return
    if (localQueueFallback()) {
      setQueue(removeQueueEntry(conversationStore.getState().queue, id))
      return
    }
    const transport = transportRef.current
    const state = conversationStore.getState()
    const sid = state.sessionId
    const rev = queueRevisionRef.current
    if (!sid || rev === null || typeof transport.removeQueuedMessage !== 'function') {
      setQueueError(tRef.current('agent.error.queueUpdateFailed'))
      return
    }
    setQueueBusy(true)
    setQueueError(null)
    const controller = new AbortController()
    queueAbortRef.current = controller
    void transport
      .removeQueuedMessage(sid, id, rev, controller.signal)
      .then((view) => {
        if (!controller.signal.aborted && mountedRef.current) applyQueueView(view)
      })
      .catch((error) => {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current) return
        setQueueError(tRef.current('agent.error.queueUpdateFailed'))
        void refreshQueue(sid, controller.signal)
      })
      .finally(() => {
        if (!controller.signal.aborted && mountedRef.current) setQueueBusy(false)
      })
  }

  const toggleQueuePaused = () => {
    if (!connected) return
    if (localQueueFallback()) {
      toggleQueuePausedLocal()
      return
    }
    const transport = transportRef.current
    const state = conversationStore.getState()
    const sid = state.sessionId
    if (!sid || typeof transport.getQueue !== 'function' || typeof transport.updateQueue !== 'function') {
      setQueueError(tRef.current('agent.error.queueSyncFailed'))
      return
    }
    setQueueBusy(true)
    setQueueError(null)
    const controller = new AbortController()
    queueAbortRef.current = controller
    const mutate = async () => {
      try {
        let rev = queueRevisionRef.current
        if (rev === null) {
          const view = await transport.getQueue!(sid, controller.signal)
          if (controller.signal.aborted || !mountedRef.current) return
          applyQueueView(view)
          rev = view.revision
        }
        const next = await transport.updateQueue!(
          sid,
          { expectedRevision: rev, paused: !state.queuePaused },
          controller.signal,
        )
        if (!controller.signal.aborted && mountedRef.current) applyQueueView(next)
      } catch (error) {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current) return
        setQueueError(tRef.current('agent.error.queueUpdateFailed'))
        void refreshQueue(sid, controller.signal)
      } finally {
        if (!controller.signal.aborted && mountedRef.current) setQueueBusy(false)
      }
    }
    void mutate()
  }

  /**
   * 把拒绝理由作为一条普通用户消息发给 Agent。审批决定本身只发 decision +
   * idempotency_key；reason 不进审批合同，也绝不改变授权。
   *
   * mode 用 interject（现有语义为“当前 run 结束后优先被 claim 的下一条消息”，
   * 不是 run 内 steer）。固定幂等键保证同一审批的自动重试 / 重放不重复落库。
   * 若发送失败：审批已经生效，不保留审批卡；把文案填回输入框让用户手动重发。
   */
  const reportApprovalReasonFailure = (approvalId: string, reasonText: string, detail = ''): void => {
    if (!mountedRef.current) return
    showError(`approval:${approvalId}:reason-error`, tRef.current('agent.error.approvalReasonSendFailed'), {
      severity: 'error',
      retryText: reasonText,
      ...(detail !== '' ? { diagnostic: detail } : {}),
    })
    if (conversationStore.getState().draft === '') setDraft(reasonText)
  }

  const sendApprovalReason = (approvalId: string, reasonText: string): void => {
    const adapter = adapterRef.current
    if (!adapter) {
      reportApprovalReasonFailure(approvalId, reasonText, 'adapter_unavailable')
      return
    }
    const state = conversationStore.getState()
    const selection: AgentSelection = {
      mode: 'interject',
      refs: [...(args.selections ?? []), ...buildSkillRefs(state.skillIds, state.skills)],
      prompt: reasonText,
      scopeId: args.scopeId ?? declarationRef.current?.scope.id,
      scopeKind: declarationRef.current?.scope.kind,
      modelId: state.modelId,
      reasoningLevel: state.reasoningLevel,
    }
    const built = adapter.buildRequest(selection, state.capabilities)
    if (!built) {
      reportApprovalReasonFailure(approvalId, reasonText, 'request_unavailable')
      return
    }
    const request: AgentRunRequest = { ...built, idempotencyKey: `agent-approval-reason:${approvalId}` }
    const activeAtSend = isSessionRunActive(state)
    const controller = new AbortController()
    approvalAbortRef.current = controller
    const gen = sessionGenRef.current
    void deliverRequest(state, request, controller.signal, gen, activeAtSend).catch((error) => {
      if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current || gen !== sessionGenRef.current) return
      const detail = errorDetail(error)
      reportApprovalReasonFailure(approvalId, reasonText, detail)
    })
  }

  const decideApproval = (decision: ApprovalDecision, reason: string) => {
    if (!connected || !approval || approvalSubmitting) return
    const target = approval
    const reasonText = reason.trim()
    setApprovalSubmitting(true)
    const controller = new AbortController()
    approvalAbortRef.current = controller
    void args.ports.transport
      // reason 不进入审批决定：审批链只认 decision + 幂等键；拒绝理由单独作为用户消息发送。
      .decideApproval(sessionId, target.approvalId, decision, '')
      .then(() => {
        // 后端暂不支持 defer，保留审批卡避免误清未处理审批。
        if (!controller.signal.aborted && mountedRef.current && decision !== 'defer') {
          setApproval(null)
        }
        // 拒绝成功且填写了理由：以用户消息发给 Agent（不进审批决定）。
        if (decision === 'skip' && reasonText !== '') {
          sendApprovalReason(
            target.approvalId,
            tRef.current('agent.approval.reasonMessage', { reason: reasonText }),
          )
        }
      })
      .catch((error) => {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current) return
        const detail = errorDetail(error)
        showError(`approval:${target.approvalId}:error`, tRef.current('agent.error.approvalFailed'), {
          ...(runId ? { runId } : {}),
          severity: 'error',
          ...(detail !== '' ? { diagnostic: detail } : {}),
        })
      })
      .finally(() => {
        if (mountedRef.current) setApprovalSubmitting(false)
      })
  }

  const deleteSession = (targetSessionId: string) => {
    if (!connected || targetSessionId === '') return
    const transport = transportRef.current
    if (typeof transport.deleteSession !== 'function') return
    const controller = new AbortController()
    sessionActionAbortRef.current = controller
    void transport
      .deleteSession(targetSessionId, controller.signal)
      .then((result) => {
        if (controller.signal.aborted || !mountedRef.current) return
        if (result.deleted) {
          const state = conversationStore.getState()
          setSessions(state.sessions.filter((session) => session.sessionId !== targetSessionId))
          if (state.sessionId === targetSessionId) {
            resetConversation()
            onActiveSessionRemovedRef.current?.()
          }
          refreshSessions(declarationRef.current?.scope)
        }
      })
      .catch((error) => {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current) return
        const detail = errorDetail(error)
        showError(`session:${targetSessionId}:delete-error`, tRef.current('agent.error.sessionDeleteFailed'), {
          severity: 'error',
          ...(detail !== '' ? { diagnostic: detail } : {}),
        })
      })
  }

  const renameSession = (targetSessionId: string, title: string) => {
    const trimmed = title.trim()
    if (!connected || targetSessionId === '' || trimmed === '') return
    const transport = transportRef.current
    if (typeof transport.renameSession !== 'function') return
    const controller = new AbortController()
    sessionActionAbortRef.current = controller
    void transport
      .renameSession(targetSessionId, trimmed, controller.signal)
      .then((updated) => {
        if (controller.signal.aborted || !mountedRef.current) return
        const state = conversationStore.getState()
        const exists = state.sessions.some((session) => session.sessionId === targetSessionId)
        setSessions(
          exists
            ? state.sessions.map((session) => (session.sessionId === targetSessionId ? updated : session))
            : [updated, ...state.sessions],
        )
        refreshSessions(declarationRef.current?.scope)
      })
      .catch((error) => {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current) return
        const detail = errorDetail(error)
        showError(`session:${targetSessionId}:rename-error`, tRef.current('agent.error.sessionRenameFailed'), {
          severity: 'error',
          ...(detail !== '' ? { diagnostic: detail } : {}),
        })
      })
  }

  const archiveSession = (targetSessionId: string) => {
    if (!connected || targetSessionId === '') return
    const transport = transportRef.current
    if (typeof transport.archiveSession !== 'function') return
    const controller = new AbortController()
    sessionActionAbortRef.current = controller
    void transport
      .archiveSession(targetSessionId, controller.signal)
      .then(() => {
        if (controller.signal.aborted || !mountedRef.current) return
        const state = conversationStore.getState()
        setSessions(state.sessions.filter((session) => session.sessionId !== targetSessionId))
        if (state.sessionId === targetSessionId) {
          resetConversation()
          onActiveSessionRemovedRef.current?.()
        }
        refreshSessions(declarationRef.current?.scope)
      })
      .catch((error) => {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current) return
        const detail = errorDetail(error)
        showError(`session:${targetSessionId}:archive-error`, tRef.current('agent.error.sessionArchiveFailed'), {
          severity: 'error',
          ...(detail !== '' ? { diagnostic: detail } : {}),
        })
      })
  }

  const streaming = messages.some((message) => message.streaming)
  const activeFromRun = runId !== null && isActiveRunStatus(runStatus)
  const running = streaming || activeFromRun
  const canStop =
    connected &&
    runId !== null &&
    typeof args.ports.transport.cancelRun === 'function' &&
    (running || isActiveRunStatus(runStatus))

  return {
    activeView,
    setActiveView,
    messages,
    expandedReasoning,
    toggleReasoning,
    resetConversation,
    draft,
    setDraft,
    sendMode,
    setSendMode,
    canSubmit: canSubmitText(draft),
    connected,
    sending,
    running,
    stopping,
    canStop,
    stopRun,
    send,
    startPrompt,
    retryRun,
    runId,
    runStatus,
    queue,
    queuePaused,
    queueBusy,
    queueError,
    queueAdd,
    queueEdit,
    queuePromote,
    queueRemove,
    toggleQueuePaused,
    approval,
    approvalSubmitting,
    decideApproval,
    modelId,
    setModelId,
    reasoningLevel,
    setReasoningLevel,
    permissionMode,
    setPermissionMode,
    skillIds,
    toggleSkill,
    selectSkill,
    deleteSession,
    switchSession,
    renameSession,
    archiveSession,
    refreshContext: () => refreshContext(),
    refreshTrace,
    traceLoading,
  }
}
