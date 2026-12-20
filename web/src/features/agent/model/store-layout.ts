import type { StateCreator } from 'zustand'
import { DEFAULT_PANEL_WIDTH } from './layout'

/**
 * 面板布局切片：停靠 / 浮动模式、宽度 / 高度、浮动位置、队列暂停。
 * 持久化偏好留给端口 / 后续批次；本切片只持有内存态。
 */

export interface LayoutSlice {
  dockMode: 'docked' | 'floating'
  panelWidth: number
  panelHeight: number
  floating: { left: number; top: number }
  queuePaused: boolean
  setDockMode(mode: 'docked' | 'floating'): void
  setPanelWidth(width: number): void
  setPanelHeight(height: number): void
  setFloating(position: { left: number; top: number }): void
  setQueuePaused(paused: boolean): void
  toggleQueuePaused(): void
}

export const createLayoutSlice: StateCreator<LayoutSlice, [], [], LayoutSlice> = (set) => ({
  dockMode: 'docked',
  panelWidth: DEFAULT_PANEL_WIDTH,
  panelHeight: 560,
  floating: { left: 0, top: 0 },
  queuePaused: false,

  setDockMode(mode) {
    set({ dockMode: mode })
  },

  setPanelWidth(width) {
    set({ panelWidth: width })
  },

  setPanelHeight(height) {
    set({ panelHeight: height })
  },

  setFloating(position) {
    set({ floating: position })
  },

  setQueuePaused(paused) {
    set({ queuePaused: paused })
  },

  toggleQueuePaused() {
    set((state) => ({ queuePaused: !state.queuePaused }))
  },
})
