import { create } from 'zustand'
import type { AuthView } from '../model/types'

/** 弹窗关闭原因：区分用户主动取消（回退安全页）与登录成功（原地放行等待会话刷新）。 */
export type AuthDialogCloseReason = 'dismiss' | 'success'

/**
 * 全局登录弹窗的跨 feature UI 态：开合、视图、回跳 next。
 * 会话本身归装配层 provider；这里只存弹窗开合，不存账号信息。
 */
export interface AuthDialogState {
  open: boolean
  view: AuthView
  /** 登录成功后回跳路径（可选，由路由/装配层解释）。 */
  next: string | null
  /** 用户主动关闭时的目标路径；RequireAuth 据此离开受保护页，避免滞留白屏。 */
  dismissedNext: string | null
  openDialog: (view: AuthView, next?: string | null) => void
  /** 弹窗已打开时切换视图（登录 / 注册 / 找回密码），不改开合与 next。 */
  setView: (view: AuthView) => void
  closeDialog: (reason?: AuthDialogCloseReason) => void
  clearDismissed: () => void
}

export const useAuthDialogStore = create<AuthDialogState>((set) => ({
  open: false,
  view: 'login',
  next: null,
  dismissedNext: null,
  openDialog: (view, next = null) => set({ open: true, view, next, dismissedNext: null }),
  setView: (view) => set({ view }),
  closeDialog: (reason = 'dismiss') =>
    set((state) => ({
      open: false,
      dismissedNext: reason === 'dismiss' ? state.next : null,
    })),
  clearDismissed: () => set({ dismissedNext: null }),
}))
