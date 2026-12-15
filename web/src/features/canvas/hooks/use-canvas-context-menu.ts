import { useCallback, useEffect, useState } from 'react'

/**
 * 右键菜单的开合与关闭语义（唯一一处窗口监听）：
 * - 打开由画布/节点回调触发，位置取屏幕坐标 + 世界坐标（"在此新建"要用）；
 * - 关闭：点击菜单外部、Escape、窗口 resize / 滚动（位置会失真，直接关）。
 * 展示组件只收 `target` 与回调，自己不装监听。
 */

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

  useEffect(() => {
    if (target === null) return
    const onPointerDown = (event: PointerEvent) => {
      const element = event.target as HTMLElement | null
      if (element?.closest('[data-canvas-context-menu]')) return
      setTarget(null)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setTarget(null)
    }
    const onDismiss = () => setTarget(null)
    window.addEventListener('pointerdown', onPointerDown, true)
    window.addEventListener('keydown', onKeyDown)
    window.addEventListener('resize', onDismiss)
    window.addEventListener('wheel', onDismiss, { passive: true })
    return () => {
      window.removeEventListener('pointerdown', onPointerDown, true)
      window.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('resize', onDismiss)
      window.removeEventListener('wheel', onDismiss)
    }
  }, [target])

  return { target, openNode, openCanvas, close }
}