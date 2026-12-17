import type { StateCreator } from 'zustand'

/**
 * 面板开合与账号范围切片（纯本地 UI 态，不入库、不进导出）。
 * 服务端事实与会话数据不进这里；账号切换即清状态的语义在 hook 层组合。
 */

export interface SurfaceSlice {
  open: boolean
  accountScope: string
  unavailable: boolean
  /** 业务页投递的一次性草稿（先到先得，消费后清空）。 */
  prefill: string | null
  setOpen(open: boolean): void
  closePanel(): void
  togglePanel(): void
  setAccountScope(scope: string): void
  markUnavailable(): void
  setPrefill(text: string): void
  consumePrefill(): string | null
}

export const createSurfaceSlice: StateCreator<SurfaceSlice, [], [], SurfaceSlice> = (set) => ({
  open: false,
  accountScope: '',
  unavailable: false,
  prefill: null,

  setOpen(open) {
    set({ open })
  },

  closePanel() {
    set({ open: false })
  },

  togglePanel() {
    set((state) => ({ open: !state.open }))
  },

  setAccountScope(scope) {
    set({ accountScope: scope })
  },

  markUnavailable() {
    set({ unavailable: true })
  },

  setPrefill(text) {
    set({ prefill: text })
  },

  consumePrefill() {
    let next: string | null = null
    set((state) => {
      next = state.prefill
      return { prefill: null }
    })
    return next
  },
})
