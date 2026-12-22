import { useEffect } from 'react'

/**
 * 离开保护：表单存在未提交草稿（`dirty`）时，拦截浏览器关闭 / 刷新 / 离开页面。
 *
 * 口径：
 * - 只在 `dirty` 期间挂 `beforeunload`；保存 / 重置后转 false 即卸载监听，不常驻空转；
 * - 浏览器原生离开语义（关闭标签、刷新、输入框外跳转）由本 hook 兜底；
 *   SPA 内路由切换的守卫归 `app/` 装配层，业务域不直读路由（G23）。
 */
export function useLeaveGuard(dirty: boolean): void {
  useEffect(() => {
    if (!dirty) return

    const onBeforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault()
      // 兼容旧浏览器：设置 returnValue 即弹出原生确认框。
      event.returnValue = ''
    }

    window.addEventListener('beforeunload', onBeforeUnload)
    return () => window.removeEventListener('beforeunload', onBeforeUnload)
  }, [dirty])
}
