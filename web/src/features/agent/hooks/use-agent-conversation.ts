import { useRef, useState } from 'react'
import { isUnavailableTransport } from '../api/unavailable-ports'
import type { ApprovalDecision, AgentPorts } from '../api/ports'
import type { AgentPanelAdapter } from '../model/adapters/types'
import {
  addQueueEntry,
  editQueueEntry,
  promoteQueueEntry,
  removeQueueEntry,
  retryQueueEntry,
} from '../model/queue'
import { canSubmitText } from '../model/send-mode'
import { useAgentStore } from '../model/store'
import type { AgentSelection, SendMode } from '../model/types'

/**
 * 对话动作门面：草稿、发送、待发队列、审批、选择项与视图切换。
 * 真实提交 / 审批链路缺口 B-04/B-06；未接入时动作空转，主按钮与操作 disabled。
 * 队列纯操作在 model/queue，本 hook 只做端口编排与状态接线；ui 不直接取 model 写函数。
 */

type Store = ReturnType<typeof useAgentStore.getState>

export interface AgentConversationActions {
  activeView: Store['activeView']
  setActiveView: (view: Store['activeView']) => void
  messages: Store['messages']
  expandedReasoning: Store['expandedReasoning']
  toggleReasoning: (id: string) => void
  resetConversation: () => void

  draft: string
  setDraft: (text: string) => void
  sendMode: SendMode
  setSendMode: (mode: SendMode) => void
  canSubmit: boolean
  connected: boolean
  sending: boolean
  running: boolean
  stopping: boolean
  stopRun: () => void
  send: (mode: SendMode) => void

  queue: Store['queue']
  queuePaused: boolean
  queueAdd: () => void
  queueEdit: (id: string, text: string) => void
  queuePromote: (id: string) => void
  queueRemove: (id: string) => void
  queueRetry: (id: string) => void
  toggleQueuePaused: () => void

  approval: Store['approval']
  decideApproval: (decision: ApprovalDecision, reason: string) => void

  modelId: string | undefined
  setModelId: (id: string | undefined) => void
  reasoningLevel: string
  setReasoningLevel: (level: string) => void
  permissionMode: Store['permissionMode']
  setPermissionMode: (mode: Store['permissionMode']) => void
  skillIds: Store['skillIds']
  toggleSkill: (id: string) => void
}

export function useAgentConversation(args: {
  ports: AgentPorts
  adapter: AgentPanelAdapter | null
  scopeId?: string
}): AgentConversationActions {
  const activeView = useAgentStore((state) => state.activeView)
  const messages = useAgentStore((state) => state.messages)
  const expandedReasoning = useAgentStore((state) => state.expandedReasoning)
  const draft = useAgentStore((state) => state.draft)
  const sendMode = useAgentStore((state) => state.sendMode)
  const queue = useAgentStore((state) => state.queue)
  const queuePaused = useAgentStore((state) => state.queuePaused)
  const approval = useAgentStore((state) => state.approval)
  const sessionId = useAgentStore((state) => state.sessionId)
  const modelId = useAgentStore((state) => state.modelId)
  const reasoningLevel = useAgentStore((state) => state.reasoningLevel)
  const permissionMode = useAgentStore((state) => state.permissionMode)
  const skillIds = useAgentStore((state) => state.skillIds)
  const capabilities = useAgentStore((state) => state.capabilities)

  const setActiveView = useAgentStore((state) => state.setActiveView)
  const setDraft = useAgentStore((state) => state.setDraft)
  const setSendMode = useAgentStore((state) => state.setSendMode)
  const setQueue = useAgentStore((state) => state.setQueue)
  const addMessage = useAgentStore((state) => state.addMessage)
  const setApproval = useAgentStore((state) => state.setApproval)
  const toggleQueuePaused = useAgentStore((state) => state.toggleQueuePaused)
  const toggleReasoning = useAgentStore((state) => state.toggleReasoning)
  const resetConversation = useAgentStore((state) => state.resetConversation)
  const setSessionId = useAgentStore((state) => state.setSessionId)
  const setModelId = useAgentStore((state) => state.setModelId)
  const setReasoningLevel = useAgentStore((state) => state.setReasoningLevel)
  const setPermissionMode = useAgentStore((state) => state.setPermissionMode)
  const toggleSkill = useAgentStore((state) => state.toggleSkill)

  const connected = !isUnavailableTransport(args.ports.transport)
  const idRef = useRef(0)
  const nextId = () => `entry-${++idRef.current}`
  const [sending, setSending] = useState(false)
  const [stopping, setStopping] = useState(false)

  const running = messages.some((message) => message.streaming)

  const stopRun = () => {
    // 取消运行合同缺口 B-06：端口未接，动作空转；仅重置本地停止态。
    if (!connected) return
    setStopping(true)
    queueMicrotask(() => setStopping(false))
  }

  const send = (mode: SendMode) => {
    if (!connected || !canSubmitText(draft)) return
    const selection: AgentSelection = {
      mode,
      refs: [],
      prompt: draft,
      scopeId: args.scopeId,
      modelId,
      reasoningLevel,
    }
    const request = args.adapter?.buildRequest(selection, capabilities)
    if (!request) return
    setSending(true)
    args.ports.transport
      .sendMessage(sessionId, request)
      .then((receipt) => {
        if (receipt.sessionId) setSessionId(receipt.sessionId)
        receipt.messages.forEach(addMessage)
      })
      .catch(() => {
        // 提交失败回执由后续批次接入；当前端口未接，动作本就 disabled。
      })
      .finally(() => setSending(false))
    setDraft('')
  }

  const queueAdd = () => {
    if (!canSubmitText(draft)) return
    setQueue(
      addQueueEntry(queue, { id: nextId(), text: draft, mode: sendMode, status: 'pending' }),
    )
    setDraft('')
  }

  const queueEdit = (id: string, text: string) => setQueue(editQueueEntry(queue, id, text))
  const queuePromote = (id: string) => setQueue(promoteQueueEntry(queue, id))
  const queueRemove = (id: string) => setQueue(removeQueueEntry(queue, id))
  const queueRetry = (id: string) => setQueue(retryQueueEntry(queue, id))

  const decideApproval = (decision: ApprovalDecision, reason: string) => {
    if (!connected || !approval) return
    args.ports.transport
      .decideApproval(sessionId, approval.approvalId, decision, reason)
      .then(() => setApproval(null))
      .catch(() => {
        // 审批合同未接入：保持快照，操作 disabled。
      })
  }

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
    stopRun,
    send,
    queue,
    queuePaused,
    queueAdd,
    queueEdit,
    queuePromote,
    queueRemove,
    queueRetry,
    toggleQueuePaused,
    approval,
    decideApproval,
    modelId,
    setModelId,
    reasoningLevel,
    setReasoningLevel,
    permissionMode,
    setPermissionMode,
    skillIds,
    toggleSkill,
  }
}
