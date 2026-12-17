import type { StateCreator } from 'zustand'
import { DEFAULT_DOCK_WIDTH, clampPanelWidth } from './layout'

/**
 * 面板布局切片：停靠 / 浮动模式、宽度、浮动位置、队列暂停。
 * 持久化偏好留给端口 / 后续批次；本切片只持有内存态。
 */

export interface LayoutSlice {
  dockMode: 'docked' | 'floating'
  panelWidth: number
  floating: { left: number; top: number }
  queuePaused: boolean
  setDockMode(mode: 'docked' | 'floating'): void
  setPanelWidth(width: number): void
  setFloating(position: { left: number; top: number }): void
  toggleQueuePaused(): void
}

export const createLayoutSlice: StateCreator<LayoutSlice, [], [], LayoutSlice> = (set) => ({
  dockMode: 'docked',
  panelWidth: DEFAULT_DOCK_WIDTH,
  floating: { left: 0, top: 0 },
  queuePaused: false,

  setDockMode(mode) {
    set({ dockMode: mode })
  },

  setPanelWidth(width) {
    set({ panelWidth: clampPanelWidth(width) })
  },

  setFloating(position) {
    set({ floating: position })
  },

  toggleQueuePaused() {
    set((state) => ({ queuePaused: !state.queuePaused }))
  },
})
