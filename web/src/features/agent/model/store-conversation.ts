import type { StateCreator } from 'zustand'
import { DEFAULT_REASONING_LEVEL } from './reasoning-options'
import type {
  AgentApprovalSnapshot,
  AgentMessage,
  AgentPermissionMode,
  AgentQueueEntry,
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
  draft: string
  sendMode: SendMode
  messages: AgentMessage[]
  queue: AgentQueueEntry[]
  approval: AgentApprovalSnapshot | null
  expandedReasoning: string[]
  modelId: string | undefined
  reasoningLevel: string
  permissionMode: AgentPermissionMode
  skillIds: string[]
  setSessionId(id: string): void
  setActiveView(view: AgentPanelView): void
  setDraft(text: string): void
  setSendMode(mode: SendMode): void
  setMessages(messages: AgentMessage[]): void
  addMessage(message: AgentMessage): void
  setQueue(queue: AgentQueueEntry[]): void
  setApproval(snapshot: AgentApprovalSnapshot | null): void
  toggleReasoning(id: string): void
  setModelId(id: string | undefined): void
  setReasoningLevel(level: string): void
  setPermissionMode(mode: AgentPermissionMode): void
  toggleSkill(id: string): void
  resetConversation(): void
}

export const createConversationSlice: StateCreator<
  ConversationSlice,
  [],
  [],
  ConversationSlice
> = (set) => ({
  activeView: 'chat',
  sessionId: '',
  draft: '',
  sendMode: 'queue',
  messages: [],
  queue: [],
  approval: null,
  expandedReasoning: [],
  modelId: undefined,
  reasoningLevel: DEFAULT_REASONING_LEVEL,
  permissionMode: 'request_approval',
  skillIds: [],

  setActiveView(view) {
    set({ activeView: view })
  },

  setSessionId(id) {
    set({ sessionId: id })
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

  setReasoningLevel(level) {
    set({ reasoningLevel: level })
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

  resetConversation() {
    set({
      sessionId: '',
      draft: '',
      messages: [],
      queue: [],
      approval: null,
      expandedReasoning: [],
      modelId: undefined,
      skillIds: [],
    })
  },
})
