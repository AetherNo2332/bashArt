import { useEffect, useRef, useState } from 'react'
import type { PointerEvent as ReactPointerEvent } from 'react'
import type { ViewportSize } from '@/foundation/device'
import { useDevice } from '@/shared/device/device-context'
import {
  COMPACT_VIEWPORT,
  applyWidthDelta,
  clampFloatingPosition,
  keyboardWidthDelta,
  resolveLayoutKind,
  shouldInlineSidebar,
  type PanelLayoutKind,
} from '../model/layout'
import { useAgentStore } from '../model/store'
import type { PanelDocking } from '../model/types'

/**
 * 面板布局：三态尺寸（compact / docked / floating）、拖拽移动、左缘调宽、键盘方向键调宽。
 * 视口订阅与指针 / 键盘监听只挂在本 hook；几何夹取规则在 model/layout 纯函数。
 */

interface DragState {
  kind: 'move' | 'resize'
  startX: number
  startY: number
  startLeft: number
  startWidth: number
}

export interface AgentPanelLayout {
  compact: boolean
  kind: PanelLayoutKind
  width: number
  floating: { left: number; top: number }
  sidebarInline: boolean
  dockMode: 'docked' | 'floating'
  setDockMode(mode: 'docked' | 'floating'): void
  onTitlePointerDown(event: ReactPointerEvent<HTMLDivElement>): void
  onResizePointerDown(event: ReactPointerEvent<HTMLDivElement>): void
}

export function useAgentPanelLayout(args: { docking: PanelDocking }): AgentPanelLayout {
  const open = useAgentStore((state) => state.open)
  const dockMode = useAgentStore((state) => state.dockMode)
  const panelWidth = useAgentStore((state) => state.panelWidth)
  const floating = useAgentStore((state) => state.floating)
  const setDockMode = useAgentStore((state) => state.setDockMode)
  const setPanelWidth = useAgentStore((state) => state.setPanelWidth)
  const setFloating = useAgentStore((state) => state.setFloating)

  const device = useDevice()
  const [viewport, setViewport] = useState<ViewportSize>({ width: 0, height: 0 })
  const dragRef = useRef<DragState | null>(null)

  // 视口尺寸只在初始化与 resize 边界读一次并缓存；订阅更新缓存，不在指针 / 键盘热路径直读窗口。
  useEffect(() => {
    const update = () => setViewport(device.viewport.size())
    update()
    const unsubscribe = device.viewport.subscribeResize(update)
    return unsubscribe
  }, [device])

  const compact = viewport.width > 0 && viewport.width < COMPACT_VIEWPORT
  const forcedFloating = args.docking === 'floating'
  const kind: PanelLayoutKind = compact
    ? 'compact'
    : resolveLayoutKind(viewport.width, forcedFloating ? 'floating' : dockMode)

  // 拖拽移动 / 左缘调宽：指针移动与抬起监听挂在 window。
  useEffect(() => {
    const onPointerMove = (event: PointerEvent) => {
      const drag = dragRef.current
      if (!drag) return
      if (drag.kind === 'move') {
        const position = clampFloatingPosition(
          drag.startLeft + (event.clientX - drag.startX),
          drag.startY + (event.clientY - drag.startY),
          viewport.width,
          viewport.height,
        )
        setFloating(position)
      } else {
        setPanelWidth(drag.startWidth + (event.clientX - drag.startX))
      }
    }
    const onPointerUp = () => {
      dragRef.current = null
    }
    window.addEventListener('pointermove', onPointerMove)
    window.addEventListener('pointerup', onPointerUp)
    return () => {
      window.removeEventListener('pointermove', onPointerMove)
      window.removeEventListener('pointerup', onPointerUp)
    }
  }, [setFloating, setPanelWidth, viewport.width, viewport.height])

  // 键盘方向键调宽：±10，Shift ±40；输入框 / 文本域内不接管。
  useEffect(() => {
    if (!open) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return
      const target = event.target
      if (target instanceof HTMLElement) {
        const tag = target.tagName.toLowerCase()
        if (tag === 'input' || tag === 'textarea' || target.isContentEditable) return
      }
      const direction = event.key === 'ArrowRight' ? 1 : -1
      setPanelWidth(applyWidthDelta(panelWidth, keyboardWidthDelta(direction, event.shiftKey)))
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open, panelWidth, setPanelWidth])

  const onTitlePointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (kind !== 'floating') return
    dragRef.current = {
      kind: 'move',
      startX: event.clientX,
      startY: event.clientY,
      startLeft: floating.left,
      startWidth: panelWidth,
    }
  }

  const onResizePointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (kind !== 'docked') return
    dragRef.current = {
      kind: 'resize',
      startX: event.clientX,
      startY: event.clientY,
      startLeft: floating.left,
      startWidth: panelWidth,
    }
  }

  return {
    compact,
    kind,
    width: panelWidth,
    floating,
    sidebarInline: shouldInlineSidebar(viewport.width),
    dockMode,
    setDockMode,
    onTitlePointerDown,
    onResizePointerDown,
  }
}
