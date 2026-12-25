import { useStore } from 'zustand'
import { useAgentStore, type AgentStoreApi } from '../model/store'
import type { AgentRunStatus } from '../model/types'

/**
 * 头部状态副标题纯派生：审批快照优先；其次取最后一条消息的运行状态；
 * 待命且无消息 → 「新对话」。状态色映射：失败 danger / 取消·拒绝 muted / 等待审批 warning / 其余进行中成功。
 */

export type AgentStatusTone = 'success' | 'warning' | 'danger' | 'muted'

interface AgentStatus {
  status: AgentRunStatus | 'newChat'
  labelKey: string
  tone: AgentStatusTone
}

const STATUS_TONE: Record<AgentRunStatus, AgentStatusTone> = {
  idle: 'muted',
  queued: 'success',
  running: 'success',
  waiting_model: 'success',
  waiting_tool: 'success',
  waiting_resource: 'success',
  waiting_approval: 'warning',
  completed: 'success',
  failed: 'danger',
  cancelled: 'muted',
  rejected: 'muted',
  compacting: 'success',
}

const STATUS_LABEL_KEY: Record<AgentRunStatus, string> = {
  idle: 'agent.status.idle',
  queued: 'agent.status.queued',
  running: 'agent.status.running',
  waiting_model: 'agent.status.waitingModel',
  waiting_tool: 'agent.status.waitingTool',
  waiting_resource: 'agent.status.waitingResource',
  waiting_approval: 'agent.status.waitingApproval',
  completed: 'agent.status.completed',
  failed: 'agent.status.failed',
  cancelled: 'agent.status.cancelled',
  rejected: 'agent.status.rejected',
  compacting: 'agent.status.compacting',
}

export function useAgentPanelStatus(store: AgentStoreApi = useAgentStore): AgentStatus {
  const approval = useStore(store, (state) => state.approval)
  const messages = useStore(store, (state) => state.messages)
  const runStatus = useStore(store, (state) => state.runStatus)

  if (approval) {
    return { status: 'waiting_approval', labelKey: STATUS_LABEL_KEY.waiting_approval, tone: 'warning' }
  }

  if (runStatus !== null) {
    return { status: runStatus, labelKey: STATUS_LABEL_KEY[runStatus], tone: STATUS_TONE[runStatus] }
  }

  const last = messages[messages.length - 1]
  const status: AgentRunStatus = last?.status ?? 'idle'
  if (status === 'idle' && messages.length === 0) {
    return { status: 'newChat', labelKey: 'agent.status.newChat', tone: 'muted' }
  }
  return { status, labelKey: STATUS_LABEL_KEY[status], tone: STATUS_TONE[status] }
}
