import { create } from 'zustand'
import type { Command, ReasonCode } from './types'
import { createConflictSlice, type ConflictSlice } from './store-conflicts'
import { createDraftSlice, type DraftSlice } from './store-drafts'
import { createModelCatalogSlice, type ModelCatalogSlice } from './store-models'
import { createNoticeSlice, type NoticeSlice } from './store-notices'
import { createSessionSlice, type SessionSlice } from './store-session'
import { createUiSlice, type UiSlice } from './store-ui'

/**
 * 本域会话真源（Zustand 实例）。
 *
 * 只由三处写入：快照（Read.Canvas）、订阅事件、回执水位——全部在 `store-session`。
 * 派生视图（selectors）不回写；视觉边是投影，另存 localforage，不进这里作为服务端事实。
 * 这里的 Zustand 是**域内会话镜像**，不是全局缓存，也不替代 Query 的 scope 键隔离。
 *
 * 结构：一个实例、四条切片，按不变量分文件（文件体量守卫 G16 兜底，不写巨型文件）。
 * - `store-session`：document / revision / cursor / 在途命令 / 连接状态
 * - `store-drafts`：本地草稿与"服务端已变"标记
 * - `store-conflicts`：superseded / blocked 两类事后通知
 * - `store-notices`：切模型归一标注（ChangeOp.notes）的呈现队列
 * - `store-models`：模型目录 / 模型能力的本地投影（数据归 logicalmodel 能力包）
 * - `store-ui`：视觉边、选中集合、性能档位
 */

export type SyncStatus = 'loading' | 'live' | 'degraded' | 'error'

export type PerformanceMode = 'auto' | 'balanced' | 'performance'

export interface PendingOp {
  command: Command
  startedAt: number
}

export interface ConflictEntry {
  id: string
  kind: 'superseded' | 'blocked'
  nodeId: string
  path?: string
  reason?: ReasonCode | 'unknown'
  serverVersion?: number
  createdAt: number
}

export type CanvasStoreState = SessionSlice &
  DraftSlice &
  ConflictSlice &
  NoticeSlice &
  ModelCatalogSlice &
  UiSlice

export type { ConflictSlice, DraftSlice, ModelCatalogSlice, NoticeSlice, SessionSlice, UiSlice }

export const useCanvasStore = create<CanvasStoreState>()((...args) => ({
  ...createSessionSlice(...args),
  ...createDraftSlice(...args),
  ...createConflictSlice(...args),
  ...createNoticeSlice(...args),
  ...createModelCatalogSlice(...args),
  ...createUiSlice(...args),
}))