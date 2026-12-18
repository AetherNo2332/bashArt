import { create } from 'zustand'
import { createConversationSlice, type ConversationSlice } from './store-conversation'
import { createDataSlice, type DataSlice } from './store-data'
import { createLayoutSlice, type LayoutSlice } from './store-layout'
import { createSurfaceSlice, type SurfaceSlice } from './store-surface'

/**
 * agent 域前端外壳真源（Zustand 单实例）。
 *
 * 只持有本地 UI 态与服务端派生投影：开合、布局、草稿、队列、审批快照、目录与轨迹。
 * 服务端会话 / 事件 / 模型目录 / 技能目录缺口未接，不在这里造服务端事实；
 * 持久化偏好留给端口与后续批次（feature 内禁 localStorage，G4）。
 */

export type AgentStoreState = SurfaceSlice & LayoutSlice & ConversationSlice & DataSlice

export type { ConversationSlice, DataSlice, LayoutSlice, SurfaceSlice }

export const useAgentStore = create<AgentStoreState>()((...args) => ({
  ...createSurfaceSlice(...args),
  ...createLayoutSlice(...args),
  ...createConversationSlice(...args),
  ...createDataSlice(...args),
}))
