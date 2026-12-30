import { useEffect, useRef, useState } from 'react'
import { useStore } from 'zustand'
import { useT } from '@/i18n/react'
import { isUnavailableTransport } from '../api/unavailable-ports'
import type { ApprovalDecision, AgentPorts } from '../api/ports'
import type { AgentPanelAdapter } from '../model/run-request/contract'
import {
  advanceQueueViewCursor,
  addQueueEntry,
  editQueueEntry,
  isNewSessionRevision,
  isQueueViewFresh,
  pendingQueueMessageIds,
  pickRunForQueuedMessages,
  promoteQueueEntry,
  removeQueueEntry,
  shouldSyncActiveRunStatus,
  visibleQueueEntries,
} from '../model/queue'
import { isActiveRunStatus, isTerminalRunStatus } from '../model/run-status'
import { resolveReasoningLevel } from '@/lib/reasoning-levels'
import { applySessionSnapshot } from '../model/session-snapshot'
import {
  applyRunEvent,
  createRunEventLedger,
  finalizeRunMessages,
  isRunEventConsumed,
  markRunEventConsumed,
  resetRunEventLedger,
  runAssistantMessageId,
  type RunEventLedger,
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
  AgentSessionEvent,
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
 * - 会话级真源：对 `GET /agent/sessions/{sid}/events` 订阅 `snapshot` / `state`，以服务端
 *   推送的 queue 与 active_run 驱动队列、run 挂接与状态（同 revision 的 active_run.status
 *   变化也生效）；断线重连 / 退避 / Last-Event-ID 由能力层 adapter 负责，这里不轮询；
 * - 快完成兜底：只有收到「新 revision」、仍有未匹配的发送 messageId、且 active_run_id
 *   为空时，才做一次 listRuns 按 messageId 精确挂接（绝不 runs[0] 猜测、同 revision 只试一次）；
 * - 停止：调用真实 transport.cancelRun（POST /agent/runs/{rid}/cancel），失败展示错误卡；
 * - 队列：合同匹配时走真实 getQueue / updateQueue / editQueuedMessage / withdraw，
 *   revision CAS 冲突或失败展示错误并回读；无真实队列能力的 mock 保留本地 UI 降级；
 * - 没有真实端点的能力（技能 / 上下文 / 轨迹）不在此伪造。
 *
 * 运行 id 发现：发送回执只带 messageId（通常不带 run_id），调度器异步建 run。Session SSE
 * 的 active_run 是主源；极快完成导致 active_run 已清空时，才按上述一次性 listRuns 兜底。
 * 不支持 Session SSE 的 mock / demo / unavailable 端口保留诚实降级：在发送回执 / 终态 /
 * 队列回包等真实触发点做一次性 listRuns（同样按 messageId 精确匹配），不再有任何固定延迟
 * 循环或定时轮询。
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
  if (typeof error !== 'object' || error === null) return false
  const record = error as { kind?: unknown; name?: unknown }
  return record.kind === 'aborted' || record.name === 'AbortError'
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
  const streamCursorRef = useRef<RunEventLedger & { afterTool: boolean }>({
    ...createRunEventLedger(),
    afterTool: false,
  })
  const retryRequestedRef = useRef<string | null>(null)
  const attachRunRef = useRef<string | null>(null)
  const handledRunIdsRef = useRef<Set<string>>(new Set())
  /** runId → 派发它的用户消息 id；终态只释放同一消息的发送状态。 */
  const runMessageIdsRef = useRef<Map<string, string>>(new Map())
  /** 已发出或服务端队列中真实存在、尚未匹配到 run 的消息 id；跨终态保留。 */
  const pendingMessageIdsRef = useRef<Set<string>>(new Set())
  /** 已处理过终态收尾的 run，避免 SSE / getRun / cancel 三条路径重复收尾。 */
  const finishedRunIdsRef = useRef<Set<string>>(new Set())
  const queueActiveRunIdRef = useRef('')
  const queueRevisionRef = useRef<number | null>(null)
  /** 队列请求先后：后发起的读 / 写回执才允许覆盖先前的状态。 */
  const queueRequestOrderRef = useRef(0)
  const queueAppliedOrderRef = useRef(0)
  const queueLoadedForRef = useRef('')
  const inFlightMessageIdRef = useRef('')
  const entrySeqRef = useRef(0)
  /** 最近一次被接受的 Session SSE revision（只用于判定「新 revision」兜底，不用于丢弃）。 */
  const lastSseRevisionRef = useRef<number | null>(null)
  /** 最近一次落地的完整队列视图（用于清 inFlight 后按同一事实重新计算可见项）。 */
  const lastQueueViewRef = useRef<AgentQueueView | null>(null)
  /** 一次性 listRuns 兜底的在途请求（新触发时中止旧请求）。 */
  const fallbackAbortRef = useRef<AbortController | null>(null)
  const fallbackInFlightRef = useRef<Promise<boolean> | null>(null)
  /**
   * 降级端口（无 Session SSE）下已完成的一次性 listRuns 触发签名（activeRunId + 待匹配消息集）。
   * 发送回执与随后挂载的队列回读可能指向同一事实：同签名不重复发起第二次 listRuns；
   * 任一成功响应后记录，listRuns 失败不记录（下一次真实触发可重试）。
   */
  const coalescedAttemptKeyRef = useRef<string | null>(null)
  /**
   * 服务端已宣告活跃、但本地当前 run 尚未终态（Run SSE terminal 未到）而不能立即接管的 run；
   * 当前 run 收尾时再挂接，避免丢失上一个 run 的正文 / terminal。
   */
  const deferredRunRef = useRef<AgentRunSummary | null>(null)

  const sendAbortRef = useRef<AbortController | null>(null)
  const sessionStreamAbortRef = useRef<AbortController | null>(null)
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
    sessionStreamAbortRef.current?.abort()
    sessionStreamAbortRef.current = null
    fallbackAbortRef.current?.abort()
    fallbackAbortRef.current = null
    fallbackInFlightRef.current = null
    coalescedAttemptKeyRef.current = null
    deferredRunRef.current = null
    queueAbortRef.current?.abort()
    cancelAbortRef.current?.abort()
    approvalAbortRef.current?.abort()
    switchAbortRef.current?.abort()
    contextAbortRef.current?.abort()
    traceAbortRef.current?.abort()
    handledRunIdsRef.current.clear()
    runMessageIdsRef.current.clear()
    pendingMessageIdsRef.current.clear()
    finishedRunIdsRef.current.clear()
    streamCursorRef.current = { ...createRunEventLedger(), afterTool: false }
    retryRequestedRef.current = null
    attachRunRef.current = null
    queueActiveRunIdRef.current = ''
    queueRevisionRef.current = null
    queueRequestOrderRef.current = 0
    queueAppliedOrderRef.current = 0
    queueLoadedForRef.current = ''
    inFlightMessageIdRef.current = ''
    lastSseRevisionRef.current = null
    lastQueueViewRef.current = null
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
      sessionStreamAbortRef.current?.abort()
      fallbackAbortRef.current?.abort()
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
    const sid = sessionId
    const gen = sessionGenRef.current
    void requestQueueView(sid, controller.signal, gen).then((got) => {
      if (!got || controller.signal.aborted) return
      if (!applyQueueView(got.view, got.order, sid)) return
      // 打开 / 恢复会话后，如果服务端队列里已有待发项或活跃 run，按真实队列接续
      // （Session SSE 由 state 接续；降级端口只做一次性精确挂接）。
      resyncFromQueueView(got.view, sid)
    })
    return () => {
      controller.abort()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connected, sessionId, args.ports.transport])

  const nextQueueOrder = (): number => {
    queueRequestOrderRef.current += 1
    return queueRequestOrderRef.current
  }

  /** 队列回读防旧覆盖：后发起的请求 / 更新的 revision 才允许落地。 */
  const queueViewIsFresh = (view: AgentQueueView, order: number): boolean => {
    return isQueueViewFresh(
      { revision: queueRevisionRef.current, appliedOrder: queueAppliedOrderRef.current },
      view,
      order,
    )
  }

  const applyQueueView = (
    view: AgentQueueView,
    order: number,
    sid = conversationStore.getState().sessionId,
  ): boolean => {
    if (conversationStore.getState().sessionId !== sid) return false
    if (!queueViewIsFresh(view, order)) return false
    const nextCursor = advanceQueueViewCursor(
      { revision: queueRevisionRef.current, appliedOrder: queueAppliedOrderRef.current },
      view,
      order,
    )
    queueAppliedOrderRef.current = nextCursor.appliedOrder
    queueRevisionRef.current = nextCursor.revision
    queueLoadedForRef.current = sid
    // 保存完整（未按可见性过滤的）服务端视图：清 inFlight 后可原地重算可见项。
    lastQueueViewRef.current = { ...view, items: view.items.map((entry) => ({ ...entry })) }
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
    // 服务端队列就是候选真源：真实待发项（失败项除外）与 active 消息进入追踪；
    // failed 项保持可见但不再等待 run。
    for (const entry of view.items) {
      if (entry.status === 'failed') pendingMessageIdsRef.current.delete(entry.id)
      else pendingMessageIdsRef.current.add(entry.id)
    }
    const activeMessageId = view.activeRunMessageId?.trim() ?? ''
    if (activeMessageId !== '') pendingMessageIdsRef.current.add(activeMessageId)
    queueActiveRunIdRef.current = view.activeRunId?.trim() ?? ''
    if (queueActiveRunIdRef.current !== '' && activeMessageId !== '') {
      runMessageIdsRef.current.set(queueActiveRunIdRef.current, activeMessageId)
    }
    const visible = visibleQueueEntries({
      items: view.items,
      paused: view.paused,
      activeRunMessageId: view.activeRunMessageId,
      inFlightMessageId: inFlightMessageIdRef.current,
    })
    setQueue(visible)
    setQueuePaused(view.paused)
    setQueueError(null)
    return true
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

  const requestQueueView = async (
    sid: string,
    signal?: AbortSignal,
    gen = sessionGenRef.current,
    options: { silent?: boolean } = {},
  ): Promise<{ view: AgentQueueView; order: number } | null> => {
    const transport = transportRef.current
    if (!sid || typeof transport.getQueue !== 'function') return null
    const order = nextQueueOrder()
    try {
      const view = await transport.getQueue(sid, signal)
      if (signal?.aborted || !mountedRef.current || gen !== sessionGenRef.current) return null
      if (conversationStore.getState().sessionId !== sid) return null
      return { view, order }
    } catch (error) {
      if (signal?.aborted || isAbortLike(error) || !mountedRef.current || gen !== sessionGenRef.current) return null
      if (!options.silent) {
        if (queueLoadedForRef.current === sid) queueLoadedForRef.current = ''
        setQueueError(tRef.current('agent.error.queueSyncFailed'))
      }
      return null
    }
  }

  const refreshQueue = async (
    sid: string,
    signal?: AbortSignal,
    gen = sessionGenRef.current,
    options: { silent?: boolean } = {},
  ): Promise<AgentQueueView | null> => {
    const got = await requestQueueView(sid, signal, gen, options)
    if (!got) return null
    return applyQueueView(got.view, got.order, sid) ? got.view : null
  }

  /**
   * 用刚回读的服务端队列重新同步当前 run：
   * - 队列里出现 activeRunId / activeRunMessageId（例如首次队列回读之后才被调度）→ 接入；
   * - Session SSE 可用时这里不再做任何发现：active_run 由 SSE state 驱动，后续 run 由
   *   新 revision 的一次性兜底接续；
   * - 降级（无 Session SSE）时，未暂停且仍有真实排队 / active → 做一次 listRuns 精确挂接。
   */
  const resyncFromQueueView = (view: AgentQueueView, sid: string): void => {
    if (!mountedRef.current) return
    const state = conversationStore.getState()
    if (state.sessionId !== sid) return
    // 当前 run 仍活跃时先不抢接另一条 run：它自己的终态 / 重连会对账。
    if (state.runId !== null && isActiveRunStatus(state.runStatus)) return
    const activeNext =
      typeof view.activeRunId === 'string' &&
      view.activeRunId !== '' &&
      view.activeRunId !== state.runId &&
      !handledRunIdsRef.current.has(view.activeRunId)
    const hasPending = view.items.some((entry) => entry.status !== 'failed')
    if (!activeNext && (view.paused || !hasPending)) return
    if (typeof transportRef.current.subscribeSessionEvents === 'function') return
    void attachFromRunsOnce(sid, {
      coalesce: true,
      ...(activeNext && view.activeRunId ? { activeRunId: view.activeRunId } : {}),
    })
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
      // 迟到详情不得修改当前另一个 run 的状态 / 审批。
      const live = conversationStore.getState()
      if (live.runId !== targetRunId) return detail
      // 已经收尾的终态不能被迟到的非终态回读改回进行中（例如审批刷新与 terminal 竞态）。
      if (isTerminalRunStatus(live.runStatus) && !isTerminalRunStatus(detail.run.status)) return detail
      if (detail.approval) setApproval(detail.approval)
      setRunStatus(detail.run.status)
      return detail
    } catch {
      return null
    }
  }

  const applyTerminalFromDetail = (detail: AgentRunDetail, currentAfterTool = true) => {
    const state = conversationStore.getState()
    // 旧 run 的迟到终态不得改当前另一个 run 的消息 / 状态。
    if (state.runId !== detail.run.runId) return
    if (detail.run.messageId) runMessageIdsRef.current.set(detail.run.runId, detail.run.messageId)
    const event: AgentEvent = {
      seq: detail.run.latestSeq,
      kind: 'terminal',
      runId: detail.run.runId,
      status: detail.run.status,
      run: detail.run,
      at: Date.now(),
    }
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
    // SSE terminal / getRun 终态 / cancel 回执可能都宣告同一 run 结束：只收尾一次。
    if (finishedRunIdsRef.current.has(finishedRunId)) return
    finishedRunIdsRef.current.add(finishedRunId)
    const state = conversationStore.getState()
    // 只释放与这条 finished Run 对应的发送 / 追踪状态；刚发出的新消息追踪必须保留。
    const finishedMessageId = runMessageIdsRef.current.get(finishedRunId) ?? ''
    if (finishedMessageId !== '') {
      if (inFlightMessageIdRef.current === finishedMessageId) inFlightMessageIdRef.current = ''
      pendingMessageIdsRef.current.delete(finishedMessageId)
      runMessageIdsRef.current.delete(finishedRunId)
    }
    if (state.runId === finishedRunId && state.runStatus === 'failed') {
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
    const sid = state.sessionId
    if (sid === '') return
    // 服务端已宣告的下一活跃 run 若因当前 run 尚未收尾而被暂缓，现在可以接管。
    attachDeferredRun()
    const scope = declarationRef.current?.scope
    if (state.runId === finishedRunId && state.runStatus === 'completed' && scope?.kind === 'home') {
      refreshSessions(scope)
    }
    refreshContext(sid, sessionGenRef.current)
    refreshTrace()
    const gen = sessionGenRef.current
    void (async () => {
      // 回读服务端真实队列做对账；SSE 主源下后续 run 由 state / 新 revision 兜底接续。
      const view = await refreshQueue(sid, undefined, gen)
      if (!mountedRef.current || gen !== sessionGenRef.current) return
      const live = conversationStore.getState()
      if (live.sessionId !== sid) return
      if (live.runId !== null && isActiveRunStatus(live.runStatus)) return
      if (typeof transportRef.current.subscribeSessionEvents === 'function') return
      // 降级（无 Session SSE）：只做一次性精确挂接，不轮询 / 不递归重试。
      const activeNext =
        view !== null &&
        typeof view.activeRunId === 'string' &&
        view.activeRunId !== '' &&
        view.activeRunId !== finishedRunId &&
        !handledRunIdsRef.current.has(view.activeRunId)
      const queued = view !== null && view.items.some((entry) => entry.status !== 'failed')
      const waiting = pendingMessageIdsRef.current.size > 0
      if (view !== null) {
        if (!activeNext && !queued && !waiting) return
        if (view.paused && !activeNext) return
        void attachFromRunsOnce(sid, {
          coalesce: true,
          ...(activeNext && view.activeRunId ? { activeRunId: view.activeRunId } : {}),
        })
        return
      }
      // 无真实队列能力 / 回读失败 / 回包过期：仅在确有尚未匹配的发送时尝试一次。
      if (waiting) void attachFromRunsOnce(sid, { coalesce: true })
    })()
  }

  const handleStreamInterrupted = async (
    targetRunId: string,
    signal: AbortSignal,
    error: unknown,
    gen = sessionGenRef.current,
  ): Promise<void> => {
    if (signal.aborted || !mountedRef.current || gen !== sessionGenRef.current) return
    if (conversationStore.getState().runId !== targetRunId) return
    const detail = await refreshRunDetail(targetRunId, gen)
    if (signal.aborted || !mountedRef.current || gen !== sessionGenRef.current) return
    if (conversationStore.getState().runId !== targetRunId) return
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
    resetRunEventLedger(cursor, targetRunId)
    let afterTool = afterSeq !== null ? cursor.afterTool : false
    let lastStatus = conversationStore.getState().runId === targetRunId ? conversationStore.getState().runStatus : null
    let sawTerminal = false
    try {
      for await (const event of transport.subscribeEvents(sid, null, signal, {
        runId: targetRunId,
        afterSeq,
      })) {
        if (signal.aborted || gen !== sessionGenRef.current) return
        // 旧 run 的迟到帧 / 迟到 terminal 不得修改当前另一个 run 的消息与状态。
        if (conversationStore.getState().runId !== targetRunId) return
        const eventRunId = event.kind === 'snapshot' ? event.run.runId : (event.runId ?? targetRunId)
        if (eventRunId !== targetRunId) continue
        // 原始级判重：(seq, kind)。snapshot 沿用恢复游标 seq，永远只刷新状态不判重；
        // 同一帧拆出的 approval + status 同 seq 不同 kind，两者都要生效；文本不去重。
        if (isRunEventConsumed(cursor, targetRunId, event)) continue
        const state = conversationStore.getState()
        const result = applyRunEvent(state.messages, event, {
          afterTool,
          runStatus: lastStatus,
          now: Date.now(),
        })
        afterTool = result.afterTool
        markRunEventConsumed(cursor, targetRunId, event)
        cursor.afterTool = result.afterTool
        if (event.kind === 'snapshot' && event.run.messageId) {
          runMessageIdsRef.current.set(targetRunId, event.run.messageId)
        }
        if (event.kind === 'terminal' && event.run?.messageId) {
          runMessageIdsRef.current.set(targetRunId, event.run.messageId)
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
    if (conversationStore.getState().runId !== targetRunId) return
    if (sawTerminal) {
      handleRunFinished(targetRunId)
      return
    }
    await handleStreamInterrupted(targetRunId, signal, undefined, gen)
  }

  const attachRun = (run: AgentRunSummary): boolean => {
    if (handledRunIdsRef.current.has(run.runId)) return false
    const state = conversationStore.getState()
    // 已有另一条活跃 run 时不抢占：下一条 run 只在旧 run 终态后由 Session SSE / 一次性兜底接续。
    if (state.runId !== null && state.runId !== run.runId && isActiveRunStatus(state.runStatus)) {
      return false
    }
    handledRunIdsRef.current.add(run.runId)
    attachRunRef.current = run.runId
    const messageId = run.messageId?.trim() ?? ''
    if (messageId !== '') {
      runMessageIdsRef.current.set(run.runId, messageId)
      pendingMessageIdsRef.current.delete(messageId)
    }
    setRun(run.runId, run.status)
    return true
  }

  /**
   * 清掉尚未被认领的 inFlight 并重算可见队列项：真实排队 / 失败项必须可见，不能被
   * 一次性兜底失败或超时永久隐藏。只重放同一份最近视图（相同 revision、更高 order 可应用），
   * 不重新发请求。
   */
  const revealQueuedInFlight = (sid: string): void => {
    if (!mountedRef.current) return
    const state = conversationStore.getState()
    if (state.sessionId !== sid) return
    if (inFlightMessageIdRef.current === '') return
    // 本地仍有活跃 run 时可见性由 activeRunMessageId 决定；不凭兜底结果改动它。
    if (state.runId !== null && isActiveRunStatus(state.runStatus)) return
    inFlightMessageIdRef.current = ''
    const last = lastQueueViewRef.current
    if (!last) return
    const order = nextQueueOrder()
    applyQueueView(last, order, sid)
  }

  /**
   * 一次性精确挂接（替换旧的 [0, 400, 1000, 1800] 定时发现；不再有任何延迟循环 / 定时轮询）：
   * 用 listRuns 的 AgentRunSummary 按 messageId（及已处理 run 集合）挑选本轮 run，
   * 绝不回落 runs[0]；已终态的本轮也照常挂接重放。
   *
   * 调用方：
   * - Session SSE 主源：仅在「新 revision + active_run_id 为空 + 仍有未匹配发送」时每
   *   revision 调用一次（下一次新 revision 才可再试）；
   * - 无 Session SSE 的降级端口：在发送回执 / 终态 / 队列回包 / retryRun 等触发点各调用一次。
   *
   * `coalesce` 让同一时刻多个降级触发共享一次在途 listRuns；SSE 新 revision 触发时不
   * coalesce，而是中止旧请求并按最新 pending 再试。
   */
  const attachFromRunsOnce = (
    sid: string,
    options: { activeRunId?: string; coalesce?: boolean; force?: boolean } = {},
  ): Promise<boolean> => {
    if (options.coalesce && fallbackInFlightRef.current) return fallbackInFlightRef.current
    const attemptKey = `${options.activeRunId?.trim() ?? ''}|${Array.from(pendingMessageIdsRef.current).sort().join(',')}`
    if (options.coalesce && !options.force && coalescedAttemptKeyRef.current === attemptKey) {
      return Promise.resolve(false)
    }
    const transport = transportRef.current
    const listRuns = transport.listRuns
    const gen = sessionGenRef.current
    if (!sid || typeof listRuns !== 'function') return Promise.resolve(false)
    const run = async (): Promise<boolean> => {
      if (!mountedRef.current || gen !== sessionGenRef.current) return false
      if (conversationStore.getState().sessionId !== sid) return false
      fallbackAbortRef.current?.abort()
      const controller = new AbortController()
      fallbackAbortRef.current = controller
      let runs: AgentRunSummary[]
      try {
        runs = await listRuns.call(transport, sid, controller.signal)
        if (options.coalesce) coalescedAttemptKeyRef.current = attemptKey
      } catch (error) {
        if (fallbackAbortRef.current === controller) fallbackAbortRef.current = null
        if (isAbortLike(error) || controller.signal.aborted) return false
        if (!mountedRef.current || gen !== sessionGenRef.current) return false
        if (conversationStore.getState().sessionId !== sid) return false
        // 单次尝试失败不循环重试：清掉 inFlight 让真实排队项可见，等下一次状态变化。
        revealQueuedInFlight(sid)
        return false
      }
      if (fallbackAbortRef.current === controller) fallbackAbortRef.current = null
      if (controller.signal.aborted || !mountedRef.current || gen !== sessionGenRef.current) return false
      const after = conversationStore.getState()
      if (after.sessionId !== sid) return false
      const candidates = new Set<string>(pendingMessageIdsRef.current)
      const lastView = lastQueueViewRef.current
      if (lastView) {
        for (const id of pendingQueueMessageIds(lastView)) candidates.add(id)
      } else {
        for (const entry of after.queue) {
          if (entry.status !== 'failed') candidates.add(entry.id)
        }
      }
      const activeRunId = options.activeRunId?.trim() ?? lastView?.activeRunId?.trim() ?? ''
      const match = pickRunForQueuedMessages(runs, candidates, handledRunIdsRef.current, activeRunId)
      const activeLocal = after.runId !== null && isActiveRunStatus(after.runStatus)
      if (match) {
        if (match.runId === after.runId) return false
        if (activeLocal || !attachRun(match)) {
          // 本地当前 run 尚未收尾（Run SSE terminal 未到）：先记住服务端已宣告的活跃 / 已完成 run，
          // 等当前 run 收尾时再挂接，绝不抢占导致上一个 run 的正文 / terminal 丢失。
          if (!handledRunIdsRef.current.has(match.runId)) deferredRunRef.current = match
          return false
        }
        return true
      }
      if (!activeLocal) revealQueuedInFlight(sid)
      return false
    }
    const promise = run()
    fallbackInFlightRef.current = promise
    void promise.finally(() => {
      if (fallbackInFlightRef.current === promise) fallbackInFlightRef.current = null
    })
    return promise
  }

  /** 当前 run 已收尾后，挂接服务端已宣告但此前因本地仍有活跃 run 而暂缓的 run。 */
  const attachDeferredRun = (): boolean => {
    const deferred = deferredRunRef.current
    if (!deferred) return false
    if (handledRunIdsRef.current.has(deferred.runId)) {
      deferredRunRef.current = null
      return false
    }
    const state = conversationStore.getState()
    if (state.runId === deferred.runId) {
      deferredRunRef.current = null
      return false
    }
    if (state.runId !== null && isActiveRunStatus(state.runStatus)) return false
    const attached = attachRun(deferred)
    if (attached) deferredRunRef.current = null
    return attached
  }

  /**
   * 消费 Session SSE 帧：queue 走 applyQueueView 的 revision / order 守卫（旧 revision 丢弃；
   * 同 revision 带新 order 允许落地），active_run 驱动 Run 挂接与状态同步。
   * 极快完成兜底只在新 SSE revision 且 active_run 已清空、仍有未匹配发送时触发一次 listRuns。
   */
  const consumeSessionEvent = (event: AgentSessionEvent, sid: string, gen: number): void => {
    if (!mountedRef.current || gen !== sessionGenRef.current) return
    if (event.sessionId !== sid) return
    if (conversationStore.getState().sessionId !== sid) return
    const order = nextQueueOrder()
    const isNewRevision = isNewSessionRevision(lastSseRevisionRef.current, event.revision)
    // revision 更旧 / order 更早的 SSE 帧与队列回包一样作废（无法覆盖更新的 HTTP 回执）。
    if (!applyQueueView(event.queue, order, sid)) return
    lastSseRevisionRef.current = event.revision
    const activeRun = event.activeRun
    if (activeRun) {
      const messageId = activeRun.messageId?.trim() ?? ''
      if (messageId !== '') runMessageIdsRef.current.set(activeRun.runId, messageId)
      const state = conversationStore.getState()
      if (state.runId === activeRun.runId) {
        if (deferredRunRef.current?.runId === activeRun.runId) deferredRunRef.current = null
        // 同 revision 的 running ↔ waiting_approval 变化要同步；终态不被迟到非终态回退。
        if (shouldSyncActiveRunStatus(state.runStatus, activeRun.status)) {
          setRunStatus(activeRun.status)
        }
      } else if (!handledRunIdsRef.current.has(activeRun.runId)) {
        if (state.runId !== null && isActiveRunStatus(state.runStatus)) {
          deferredRunRef.current = activeRun
        } else if (!attachRun(activeRun)) {
          deferredRunRef.current = activeRun
        }
      }
      return
    }
    // active_run === null 不伪造结束；仅当确实出现新 revision 且还有未匹配发送时做一次精确兜底。
    if (!isNewRevision) return
    if ((event.queue.activeRunId?.trim() ?? '') !== '') return
    if (pendingMessageIdsRef.current.size === 0) return
    void attachFromRunsOnce(sid)
  }

  // runId 变化（发送后挂接 / 打开会话恢复 / terminal 后的下一条 run）或手动重试重连时建立订阅；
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

  // Session 级 SSE（queue + active_run 主源）：sessionId 非空、已连接且适配器具备该轴时订阅。
  // 首发拿到新 sessionId 后靠 sessionId 变化自动重订阅（首帧 snapshot 即当下状态）；
  // 切会话 / 重置 / 卸载 / transport 变化由 cleanup 立即 abort，旧事件按 signal + sid + gen 守卫丢弃。
  // 断线重连、Last-Event-ID 与退避全在能力层 adapter；这里不安排任何定时器 / 轮询。
  useEffect(() => {
    if (!connected || sessionId === '') return
    const transport = transportRef.current
    const subscribe = transport.subscribeSessionEvents
    if (typeof subscribe !== 'function') return
    const sid = sessionId
    const gen = sessionGenRef.current
    const controller = new AbortController()
    sessionStreamAbortRef.current = controller
    void (async () => {
      try {
        for await (const event of subscribe.call(transport, sid, controller.signal)) {
          if (controller.signal.aborted || !mountedRef.current || gen !== sessionGenRef.current) return
          if (conversationStore.getState().sessionId !== sid) return
          consumeSessionEvent(event, sid, gen)
        }
      } catch (error) {
        // 403/404 等不可重连错误或已中止：停止消费，保留已有事实，不伪造状态。
        if (controller.signal.aborted || isAbortLike(error)) return
      }
    })()
    return () => {
      controller.abort()
      if (sessionStreamAbortRef.current === controller) sessionStreamAbortRef.current = null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connected, sessionId, args.ports.transport])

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
        const currentState = conversationStore.getState()
        const stillCurrent = currentState.runId === targetRunId
        const alreadyTerminal = stillCurrent && isTerminalRunStatus(currentState.runStatus)
        // 迟到的 cancel 回执不得覆盖当前另一个 run 的状态 / 不得把已完成改写成已取消。
        if (stillCurrent && !alreadyTerminal) setRunStatus(result.status)
        if (isTerminalRunStatus(result.status)) {
          const finalStatus = stillCurrent && alreadyTerminal ? currentState.runStatus! : result.status
          const next = finalizeRunMessages(currentState.messages, targetRunId, finalStatus, Date.now())
          if (next !== currentState.messages) setMessages(next)
          if (stillCurrent) {
            // 取消已确认终态：释放该 run 的旧流追踪，不再消费它的后续帧。
            if (streamRef.current?.runId === targetRunId) {
              streamRef.current.controller.abort()
              streamRef.current = null
            }
          }
          if (stillCurrent && currentState.sessionId !== '') {
            refreshContext(currentState.sessionId, sessionGenRef.current)
          }
          handleRunFinished(targetRunId)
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
   * 发送一条用户消息并落地回执：加入用户气泡、刷新队列/会话、挂接 run。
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
    const receipt = await transport.sendMessage(state.sessionId, request, signal)
    if (signal.aborted || !mountedRef.current || gen !== sessionGenRef.current) return
    if (receipt.sessionId && receipt.sessionId !== state.sessionId) {
      // 首发 / 换会话：旧会话的 run 追踪全部作废（刚发出的 messageId 在下面重新登记）。
      sessionStreamAbortRef.current?.abort()
      sessionStreamAbortRef.current = null
      fallbackAbortRef.current?.abort()
      fallbackAbortRef.current = null
      fallbackInFlightRef.current = null
      coalescedAttemptKeyRef.current = null
      deferredRunRef.current = null
      handledRunIdsRef.current.clear()
      runMessageIdsRef.current.clear()
      pendingMessageIdsRef.current.clear()
      finishedRunIdsRef.current.clear()
      queueRevisionRef.current = null
      queueRequestOrderRef.current = 0
      queueAppliedOrderRef.current = 0
      queueActiveRunIdRef.current = ''
      queueLoadedForRef.current = ''
      inFlightMessageIdRef.current = ''
      lastSseRevisionRef.current = null
      lastQueueViewRef.current = null
      setSessionId(receipt.sessionId)
    }
    const latestState = conversationStore.getState()
    const supportsSessionEvents = typeof transport.subscribeSessionEvents === 'function'
    const canTrackRun =
      Boolean(receipt.runId) ||
      typeof transport.listRuns === 'function' ||
      supportsSessionEvents
    const messageId = receipt.messageId?.trim() ?? ''
    // 回执的 messageId 是本次发送的精确身份：在匹配到 run 之前一直保留追踪。
    if (messageId !== '' && canTrackRun) pendingMessageIdsRef.current.add(messageId)
    // Suppress the message just sent into an idle, unpaused session from
    // flashing inside the pending queue tray before the scheduler claims it.
    if (!activeAtSend && !latestState.queuePaused && messageId !== '' && canTrackRun) {
      inFlightMessageIdRef.current = messageId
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
    if (sid !== '') void refreshQueue(sid, undefined, gen, { silent: true })
    refreshSessions(declarationRef.current?.scope)
    if (receipt.runId) {
      const receiptRun: AgentRunSummary = {
        runId: receipt.runId,
        sessionId: sid,
        ...(messageId !== '' ? { messageId } : {}),
        status: 'queued',
        latestSeq: 0,
      }
      const attached = attachRun(receiptRun)
      if (!attached && !handledRunIdsRef.current.has(receiptRun.runId)) {
        // 已有另一条本地活跃 run（其 terminal 未到）：记住真实 runId，等当前 run 收尾后接管。
        deferredRunRef.current = receiptRun
      }
    } else if (sid !== '' && !supportsSessionEvents) {
      // Session SSE 可用时由 snapshot / state（active_run 或新 revision 兜底）接续，不在回执处另起发现；
      // 降级端口做一次精确 listRuns（不循环、不延迟重试）。
      const live = conversationStore.getState()
      const activeNow = live.runId !== null && isActiveRunStatus(live.runStatus)
      // 当前 run 仍活跃时，本次消息是真实排队的后续；等它终态后再按实际顺序接续。
      if (!activeNow) await attachFromRunsOnce(sid, { coalesce: true })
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
    if (!connected) return
    if (targetRunId) {
      retryRequestedRef.current = targetRunId
      setRunRetryNonce((value) => value + 1)
      return
    }
    // 没有已挂接 run：重连时回读真实队列做对账；SSE 主源下接续靠 state / 新 revision 兜底，
    // 仅缺 Session SSE 的降级端口做一次性 listRuns 精确挂接（不轮询）。
    const sid = state.sessionId
    if (sid === '') return
    const gen = sessionGenRef.current
    void (async () => {
      const view = await refreshQueue(sid, undefined, gen, { silent: true })
      if (!mountedRef.current || gen !== sessionGenRef.current) return
      const live = conversationStore.getState()
      if (live.sessionId !== sid) return
      if (live.runId !== null && isActiveRunStatus(live.runStatus)) return
      if (typeof transportRef.current.subscribeSessionEvents === 'function') return
      const activeNext =
        view !== null &&
        typeof view.activeRunId === 'string' &&
        view.activeRunId !== '' &&
        !handledRunIdsRef.current.has(view.activeRunId)
      const waiting = pendingMessageIdsRef.current.size > 0
      const queued = view !== null && view.items.some((entry) => entry.status !== 'failed')
      if (activeNext || waiting || (queued && view !== null && !view.paused)) {
        void attachFromRunsOnce(sid, {
          coalesce: true,
          force: true,
          ...(activeNext && view?.activeRunId ? { activeRunId: view.activeRunId } : {}),
        })
      }
    })()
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
    const order = nextQueueOrder()
    const gen = sessionGenRef.current
    void transport
      .editQueuedMessage(sid, id, text, rev, controller.signal)
      .then((result) => {
        if (controller.signal.aborted || !mountedRef.current) return
        if (gen !== sessionGenRef.current || conversationStore.getState().sessionId !== sid) return
        // 编辑回执只带新 revision：比已应用状态旧（后发起的暂停 / 撤回 / 队列回读已落地）就丢弃。
        if (order < queueAppliedOrderRef.current) return
        if (queueRevisionRef.current !== null && result.revision < queueRevisionRef.current) return
        queueAppliedOrderRef.current = Math.max(queueAppliedOrderRef.current, order)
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
        if (gen !== sessionGenRef.current) return
        setQueueError(tRef.current('agent.error.queueUpdateFailed'))
        void refreshQueue(sid, controller.signal).then((view) => {
          if (view) resyncFromQueueView(view, sid)
        })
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
    const order = nextQueueOrder()
    const gen = sessionGenRef.current
    void transport
      .updateQueue(sid, { expectedRevision: rev, promoteMessageId: id }, controller.signal)
      .then((view) => {
        if (controller.signal.aborted || !mountedRef.current) return
        if (gen !== sessionGenRef.current || conversationStore.getState().sessionId !== sid) return
        if (!applyQueueView(view, order, sid)) return
        // 插队在未暂停的队列上会立即触发派发：按真实队列 / active 消息接续。
        resyncFromQueueView(view, sid)
      })
      .catch((error) => {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current) return
        if (gen !== sessionGenRef.current) return
        setQueueError(tRef.current('agent.error.queueUpdateFailed'))
        void refreshQueue(sid, controller.signal).then((view) => {
          if (view) resyncFromQueueView(view, sid)
        })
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
    const order = nextQueueOrder()
    const gen = sessionGenRef.current
    void transport
      .removeQueuedMessage(sid, id, rev, controller.signal)
      .then((view) => {
        if (controller.signal.aborted || !mountedRef.current) return
        if (gen !== sessionGenRef.current || conversationStore.getState().sessionId !== sid) return
        // 已撤回的消息不再作为后续 run 候选；其余真实排队项保持可见。
        pendingMessageIdsRef.current.delete(id)
        if (applyQueueView(view, order, sid)) resyncFromQueueView(view, sid)
      })
      .catch((error) => {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current) return
        if (gen !== sessionGenRef.current) return
        setQueueError(tRef.current('agent.error.queueUpdateFailed'))
        void refreshQueue(sid, controller.signal).then((view) => {
          if (view) resyncFromQueueView(view, sid)
        })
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
    const gen = sessionGenRef.current
    const mutate = async () => {
      try {
        let rev = queueRevisionRef.current
        if (rev === null) {
          const got = await requestQueueView(sid, controller.signal, gen)
          if (!got || controller.signal.aborted || !mountedRef.current) return
          if (gen !== sessionGenRef.current || conversationStore.getState().sessionId !== sid) return
          applyQueueView(got.view, got.order, sid)
          rev = got.view.revision
        }
        const order = nextQueueOrder()
        const next = await transport.updateQueue!(
          sid,
          { expectedRevision: rev, paused: !state.queuePaused },
          controller.signal,
        )
        if (controller.signal.aborted || !mountedRef.current) return
        if (gen !== sessionGenRef.current || conversationStore.getState().sessionId !== sid) return
        // 恢复（resume）可能让服务端立刻派发下一条：用回执视图重新同步；暂停则只更新状态。
        if (applyQueueView(next, order, sid)) resyncFromQueueView(next, sid)
      } catch (error) {
        if (controller.signal.aborted || isAbortLike(error) || !mountedRef.current) return
        if (gen !== sessionGenRef.current) return
        setQueueError(tRef.current('agent.error.queueUpdateFailed'))
        void refreshQueue(sid, controller.signal).then((view) => {
          if (view) resyncFromQueueView(view, sid)
        })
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
