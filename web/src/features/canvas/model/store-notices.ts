import type { StateCreator } from 'zustand'
import type { AppliedSettingNote, SettingNote } from './types'
import type { CanvasStoreState } from './store'

/**
 * 设定提示切片：只承接权威变更事件里的切模型归一标注（`ChangeOp.notes`）。
 *
 * 与冲突条不同：标注不是冲突、不需要裁决，也不回改 document——写入已由写核在同一
 * revision 内完成，这里只把"哪些字段被按模型能力调整 / 清空"呈现给用户并可关闭。
 */
export interface SettingNoticeEntry {
  id: string
  nodeId: string
  note: SettingNote
}

export interface NoticeSlice {
  settingNotices: SettingNoticeEntry[]
  pushSettingNotices(notes: readonly AppliedSettingNote[]): void
  dismissSettingNotice(id: string): void
  clearSettingNotices(): void
}

let noticeSeq = 0

function nextNoticeId(): string {
  noticeSeq += 1
  return `sn${noticeSeq}`
}

export const createNoticeSlice: StateCreator<CanvasStoreState, [], [], NoticeSlice> = (set) => ({
  settingNotices: [],

  pushSettingNotices(notes) {
    if (notes.length === 0) return
    set((state) => ({
      settingNotices: [
        ...state.settingNotices,
        ...notes.map(({ nodeId, note }) => ({ id: nextNoticeId(), nodeId, note })),
      ],
    }))
  },

  dismissSettingNotice(id) {
    set((state) => ({ settingNotices: state.settingNotices.filter((entry) => entry.id !== id) }))
  },

  clearSettingNotices() {
    set({ settingNotices: [] })
  },
})