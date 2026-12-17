/**
 * 启动失败上报（入口静态闭包专用）。
 *
 * 零依赖、零 React、零模块级译文求值：只把 `<html>` 节点钉到 failed 态，并派发
 * `bashcanvas:boot-failed` 事件，与 index.html 启动壳监听的失败态对齐。
 * SSR / 测试环境缺少 window 时不抛错，不阻断失败态标记。
 */
export const BOOT_FAILED_EVENT = 'bashcanvas:boot-failed'

export function reportBootFailure(): void {
  if (typeof document === 'undefined') return
  document.documentElement.dataset.boot = 'failed'
  document.documentElement.dataset.bootStatus = 'failed'
  if (typeof window === 'undefined') return
  try {
    const CustomEvent = window.CustomEvent
    window.dispatchEvent(new CustomEvent(BOOT_FAILED_EVENT))
  } catch {
    // 事件派发在不可用环境下不影响 failed 态标记。
  }
}
