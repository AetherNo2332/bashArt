import type { StateCreator } from 'zustand'
import type { FieldDraft } from './ports'
import type { CanvasStoreState } from './store'

/**
 * 草稿切片：本地未确认编辑。
 *
 * 一条不变量：**草稿只表达"我还没被权威事件确认的意图"**，
 * 不承载服务端事实；权威事件安装到该字段后由会话切片负责清理。
 */
export interface DraftSlice {
  drafts: Record<string, FieldDraft>
  /** 本地草稿期间该字段被服务端改动过（UI 必须提示）。 */
  serverChangedWhileDirty: Record<string, true>

  setDraft(draft: FieldDraft): void
  clearDraft(nodeId: string, path: string): void
  clearNodeDrafts(nodeId: string): void
}

function draftKey(nodeId: string, path: string): string {
  return `${nodeId}:${path}`
}

export const createDraftSlice: StateCreator<CanvasStoreState, [], [], DraftSlice> = (set) => ({
  drafts: {},
  serverChangedWhileDirty: {},

  setDraft(draft) {
    const key = draftKey(draft.nodeId, draft.path)
    set((state) => ({
      drafts: { ...state.drafts, [key]: draft },
      serverChangedWhileDirty: (() => {
        if (!state.serverChangedWhileDirty[key]) return state.serverChangedWhileDirty
        const next = { ...state.serverChangedWhileDirty }
        delete next[key]
        return next
      })(),
    }))
  },

  clearDraft(nodeId, path) {
    const key = draftKey(nodeId, path)
    set((state) => {
      const drafts = { ...state.drafts }
      delete drafts[key]
      const serverChangedWhileDirty = { ...state.serverChangedWhileDirty }
      delete serverChangedWhileDirty[key]
      return { drafts, serverChangedWhileDirty }
    })
  },

  clearNodeDrafts(nodeId) {
    set((state) => {
      const drafts: Record<string, FieldDraft> = {}
      for (const [key, draft] of Object.entries(state.drafts)) {
        if (draft.nodeId !== nodeId) drafts[key] = draft
      }
      const serverChangedWhileDirty: Record<string, true> = {}
      for (const [key, value] of Object.entries(state.serverChangedWhileDirty)) {
        if (!key.startsWith(`${nodeId}:`)) serverChangedWhileDirty[key] = value
      }
      return { drafts, serverChangedWhileDirty }
    })
  },
})