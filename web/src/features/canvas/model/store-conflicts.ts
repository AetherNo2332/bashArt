import type { StateCreator } from 'zustand'
import type { CanvasStoreState, ConflictEntry } from './store'
import { nextConflictId } from './store-session'

/**
 * 冲突切片：只表达"已被覆盖 / 结构不变量被拒"两类事后通知。
 * 写入本身已经发生（LWW），切片不保存任何"待裁决"状态，也不回改 document。
 */
export interface ConflictSlice {
  conflicts: ConflictEntry[]

  pushConflict(conflict: Omit<ConflictEntry, 'id' | 'createdAt'>, now: number): void
  dismissConflict(id: string): void
  clearConflicts(): void
}

export const createConflictSlice: StateCreator<CanvasStoreState, [], [], ConflictSlice> = (set) => ({
  conflicts: [],

  pushConflict(conflict, now) {
    set((state) => ({
      conflicts: [...state.conflicts, { ...conflict, id: nextConflictId(), createdAt: now }],
    }))
  },

  dismissConflict(id) {
    set((state) => ({ conflicts: state.conflicts.filter((entry) => entry.id !== id) }))
  },

  clearConflicts() {
    set({ conflicts: [] })
  },
})