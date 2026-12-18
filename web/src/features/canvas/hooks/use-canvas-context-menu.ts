import { useCallback, useEffect, useMemo, useState } from 'react'
import { useDismissOnOutside } from '@/shared/hooks/use-dismiss-on-outside'

/**
 * 右键菜单的开合与关闭语义：
 * - 打开由画布/节点回调触发，位置取屏幕坐标 + 世界坐标（"在此新建"要用）；
 * - 关闭：点击菜单外部（走 `useDismissOnOutside` 统一模式）、Escape、窗口 resize / 滚动
 *   （位置会失真，直接关——这两条是本浮层特有，不在通用 hook 里）。
 * 展示组件只收 `target` 与回调，自己不装监听。
 */

/** 菜单内部选择器：展示层容器 `data-canvas-context-menu`，稳定常量避免重挂监听。 */
const MENU_INSIDE = '[data-canvas-context-menu]'

export interface CanvasContextTarget {
  kind: 'node' | 'canvas'
  nodeId?: string
  world: { x: number; y: number }
  client: { x: number; y: number }
}

export function useCanvasContextMenu() {
  const [target, setTarget] = useState<CanvasContextTarget | null>(null)

  const close = useCallback(() => setTarget(null), [])

  const openNode = useCallback(
    (nodeId: string, world: { x: number; y: number }, client: { x: number; y: number }) => {
      setTarget({ kind: 'node', nodeId, world, client })
    },
    [],
  )

  const openCanvas = useCallback((world: { x: number; y: number }, client: { x: number; y: number }) => {
    setTarget({ kind: 'canvas', world, client })
  }, [])

  // 点菜单外部 → 关（统一 hook，捕获阶段 pointerdown）。
  useDismissOnOutside({
    active: target !== null,
    inside: MENU_INSIDE,
    onDismiss: close,
  })

  // 本浮层特有：Escape、窗口 resize / 滚动（菜单位置用固定屏幕坐标，变化即失真）。
  useEffect(() => {
    if (target === null) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') close()
    }
    const onDismiss = () => close()
    window.addEventListener('keydown', onKeyDown)
    window.addEventListener('resize', onDismiss)
    window.addEventListener('wheel', onDismiss, { passive: true })
    return () => {
      window.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('resize', onDismiss)
      window.removeEventListener('wheel', onDismiss)
    }
  }, [target, close])

  return useMemo(
    () => ({ target, openNode, openCanvas, close }),
    [target, openNode, openCanvas, close],
  )
}