import { create } from 'zustand'
import type { AuthView } from '../model/types'

/**
 * 全局登录弹窗的跨 feature UI 态：开合、视图、回跳 next。
 * 会话本身归装配层 provider；这里只存弹窗开合，不存账号信息。
 */
export interface AuthDialogState {
  open: boolean
  view: AuthView
  /** 登录成功后回跳路径（可选，由路由/装配层解释）。 */
  next: string | null
  openDialog: (view: AuthView, next?: string | null) => void
  closeDialog: () => void
}

export const useAuthDialogStore = create<AuthDialogState>((set) => ({
  open: false,
  view: 'login',
  next: null,
  openDialog: (view, next = null) => set({ open: true, view, next }),
  closeDialog: () => set({ open: false }),
}))
