import type { StateCreator } from 'zustand'
import type { VisualEdge } from './ports'
import type { DerivedEdge } from './types'
import type { CanvasStoreState, PerformanceMode } from './store'

/**
 * UI 切片：纯本地投影（视觉边、选中集合、性能档位）。
 * 不入库、不进导出、换设备不保证还原；服务端事实不写这里。
 */
export interface UiSlice {
  /** 读面返回的派生边（服务端装配，无 ID 稳定性承诺）。 */
  viewEdges: DerivedEdge[]
  visualEdges: VisualEdge[]
  selection: string[]
  /** 本地选中的连线 id（不落库；只服务于高亮 / 删除入口）。 */
  selectedEdgeId: string | null
  performanceMode: PerformanceMode
  performanceReason: PerformanceMode

  setVisualEdges(edges: VisualEdge[]): void
  setSelection(nodeIds: string[]): void
  setSelectedEdgeId(edgeId: string | null): void
  setPerformanceMode(mode: PerformanceMode, reason: PerformanceMode): void
}

export const createUiSlice: StateCreator<CanvasStoreState, [], [], UiSlice> = (set) => ({
  viewEdges: [],
  visualEdges: [],
  selection: [],
  selectedEdgeId: null,
  performanceMode: 'auto',
  performanceReason: 'auto',

  setVisualEdges(edges) {
    set({ visualEdges: edges })
  },

  setSelection(nodeIds) {
    set({ selection: nodeIds })
  },

  setSelectedEdgeId(edgeId) {
    set({ selectedEdgeId: edgeId })
  },

  setPerformanceMode(mode, reason) {
    set({ performanceMode: mode, performanceReason: reason })
  },
})