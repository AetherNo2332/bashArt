import type { StateCreator } from 'zustand'
import type { CanvasModelCapability, CanvasModelChoice } from './model-capability'
import type { CanvasStoreState } from './store'

/**
 * 模型目录 / 模型能力切片（外部 logicalmodel 事实的本地投影）。
 *
 * 这些数据不是画布文档：不落库、不进导出、不随画布切换清空（同一会话内可复用）；
 * 由 `hooks/use-canvas-model-catalog.ts` 经注入端口拉取写入，UI 只读。
 */
export type ModelCatalogStatus = 'idle' | 'loading' | 'ready' | 'error'

export interface ModelCapabilityEntry {
  status: 'loading' | 'ready' | 'error'
  capability?: CanvasModelCapability
}

export interface ModelCatalogSlice {
  modelCatalogChoices: CanvasModelChoice[]
  modelCatalogStatus: ModelCatalogStatus
  modelCapabilities: Record<string, ModelCapabilityEntry>

  setModelCatalogStatus(status: ModelCatalogStatus): void
  /** 换端口 / 换账号时清空目录与能力缓存。 */
  resetModelCatalog(): void
  setModelCatalogChoices(choices: CanvasModelChoice[]): void
  beginModelCapability(modelRef: string): void
  setModelCapability(modelRef: string, capability: CanvasModelCapability): void
  failModelCapability(modelRef: string): void
}

export const createModelCatalogSlice: StateCreator<CanvasStoreState, [], [], ModelCatalogSlice> = (set) => ({
  modelCatalogChoices: [],
  modelCatalogStatus: 'idle',
  modelCapabilities: {},

  setModelCatalogStatus(status) {
    set({ modelCatalogStatus: status })
  },

  resetModelCatalog() {
    set({ modelCatalogChoices: [], modelCatalogStatus: 'idle', modelCapabilities: {} })
  },

  setModelCatalogChoices(choices) {
    set({ modelCatalogChoices: choices, modelCatalogStatus: 'ready' })
  },

  beginModelCapability(modelRef) {
    set((state) => ({
      modelCapabilities: {
        ...state.modelCapabilities,
        [modelRef]: { status: 'loading' },
      },
    }))
  },

  setModelCapability(modelRef, capability) {
    set((state) => ({
      modelCapabilities: {
        ...state.modelCapabilities,
        [modelRef]: { status: 'ready', capability },
      },
    }))
  },

  failModelCapability(modelRef) {
    set((state) => ({
      modelCapabilities: {
        ...state.modelCapabilities,
        [modelRef]: { status: 'error' },
      },
    }))
  },
})