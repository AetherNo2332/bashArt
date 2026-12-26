import type { StateCreator } from 'zustand'
import { DEFAULT_REASONING_LEVEL } from '@/lib/reasoning-levels'
import type {
  AgentApprovalSnapshot,
  AgentMessage,
  AgentPermissionMode,
  AgentQueueEntry,
  AgentRunStatus,
  SendMode,
} from './types'

/** 面板内视图：对话 / 历史 / 设置 / 轨迹。 */
export type AgentPanelView = 'chat' | 'history' | 'settings' | 'trace'

/**
 * 对话切片：草稿、发送方式、本地消息投影、待发队列、审批快照、折叠态与选择项。
 * 服务端会话 / 事件流缺口 B-06/B-02；本切片只维护前端外壳态，不做整份文档快照。
 */

export interface ConversationSlice {
  activeView: AgentPanelView
  sessionId: string
  /** 当前正在跟踪 / 已结束的最近一次运行 id（真实后端 run）。 */
  runId: string | null
  /** 当前运行状态（来自真实 run / SSE / 取消回执）。 */
  runStatus: AgentRunStatus | null
  draft: string
  sendMode: SendMode
  messages: AgentMessage[]
  queue: AgentQueueEntry[]
  approval: AgentApprovalSnapshot | null
  expandedReasoning: string[]
  modelId: string | undefined
  reasoningLevel: string
  /** 是否已被用户、启动参数或历史会话显式指定（区分初始占位 'off'）。 */
  reasoningExplicit: boolean
  permissionMode: AgentPermissionMode
  skillIds: string[]
  setSessionId(id: string): void
  setRun(runId: string | null, status: AgentRunStatus | null): void
  setRunStatus(status: AgentRunStatus | null): void
  setActiveView(view: AgentPanelView): void
  setDraft(text: string): void
  setSendMode(mode: SendMode): void
  setMessages(messages: AgentMessage[]): void
  addMessage(message: AgentMessage): void
  setQueue(queue: AgentQueueEntry[]): void
  setApproval(snapshot: AgentApprovalSnapshot | null): void
  toggleReasoning(id: string): void
  setModelId(id: string | undefined): void
  setReasoningLevel(level: string, options?: { explicit?: boolean }): void
  setPermissionMode(mode: AgentPermissionMode): void
  toggleSkill(id: string): void
  /** 幂等选中（已存在则保持原状），与 `toggleSkill` 的切换语义区分。 */
  selectSkill(id: string): void
  setSkillIds(ids: string[]): void
  resetConversation(options?: { clearPreferences?: boolean }): void
}

export const createConversationSlice: StateCreator<
  ConversationSlice,
  [],
  [],
  ConversationSlice
> = (set) => ({
  activeView: 'chat',
  sessionId: '',
  runId: null,
  runStatus: null,
  draft: '',
  sendMode: 'queue',
  messages: [],
  queue: [],
  approval: null,
  expandedReasoning: [],
  modelId: undefined,
  reasoningLevel: DEFAULT_REASONING_LEVEL,
  reasoningExplicit: false,
  permissionMode: 'request_approval',
  skillIds: [],

  setActiveView(view) {
    set({ activeView: view })
  },

  setSessionId(id) {
    set({ sessionId: id })
  },

  setRun(runId, status) {
    set({ runId, runStatus: status })
  },

  setRunStatus(status) {
    set({ runStatus: status })
  },

  setDraft(text) {
    set({ draft: text })
  },

  setSendMode(mode) {
    set({ sendMode: mode })
  },

  setMessages(messages) {
    set({ messages })
  },

  addMessage(message) {
    set((state) => ({ messages: [...state.messages, message] }))
  },

  setQueue(queue) {
    set({ queue })
  },

  setApproval(snapshot) {
    set({ approval: snapshot })
  },

  toggleReasoning(id) {
    set((state) => ({
      expandedReasoning: state.expandedReasoning.includes(id)
        ? state.expandedReasoning.filter((entry) => entry !== id)
        : [...state.expandedReasoning, id],
    }))
  },

  setModelId(id) {
    set({ modelId: id })
  },

  setReasoningLevel(level, options) {
    set({
      reasoningLevel: level,
      reasoningExplicit: options?.explicit ?? true,
    })
  },

  setPermissionMode(mode) {
    set({ permissionMode: mode })
  },

  toggleSkill(id) {
    set((state) => ({
      skillIds: state.skillIds.includes(id)
        ? state.skillIds.filter((entry) => entry !== id)
        : [...state.skillIds, id],
    }))
  },

  selectSkill(id) {
    const normalized = id.trim()
    if (normalized === '') return
    set((state) =>
      state.skillIds.includes(normalized)
        ? state
        : { skillIds: [...state.skillIds, normalized] },
    )
  },

  setSkillIds(ids) {
    set({ skillIds: [...new Set(ids.map((id) => id.trim()).filter((id) => id !== ''))] })
  },

  resetConversation(options) {
    set({
      sessionId: '',
      runId: null,
      runStatus: null,
      draft: '',
      messages: [],
      queue: [],
      approval: null,
      expandedReasoning: [],
      skillIds: [],
      ...(options?.clearPreferences
        ? {
            modelId: undefined,
            reasoningLevel: DEFAULT_REASONING_LEVEL,
            reasoningExplicit: false,
          }
        : {}),
    })
  },
})
