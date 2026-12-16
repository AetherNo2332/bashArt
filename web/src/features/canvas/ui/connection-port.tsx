import type { JSX, PointerEvent as ReactPointerEvent } from 'react'
import { cn } from '@/shared/ui/cn'
import { PORT_RAIL_SIZE, portHandleSize, type PortSide } from '../model/connections'

/**
 * 节点左右端口按钮（视觉投影的起点 / 落点）。
 *
 * 对齐老 `ConnectionSideRail`（canvas-node.tsx:905-995）：
 * - 只有左右两侧；命中区 80 屏幕像素，与缩放无关；
 * - 内部加号圆 `Math.max(20, 8/k)`，远看不缩成亚像素点；
 * - 显隐由外壳按 `!isConnecting && (hovered || selected || focusRelated)` 判定；
 * - `data-no-drag`：节点拖拽选择器已排除 button，端口按下不拖走节点。
 *
 * 本组件只呈现与转发指针事件；拖拽状态机在 `hooks/use-connection-drag.ts`。
 */

export type ConnectionPortHandler = (
  event: ReactPointerEvent<HTMLElement>,
  nodeId: string,
  side: PortSide,
) => void

export interface ConnectionChrome {
  isConnecting: boolean
  targetNodeId: string | null
  onPortPointerDown: ConnectionPortHandler
}

interface ConnectionPortProps {
  side: PortSide
  scale: number
  visible: boolean
  onPointerDown: ConnectionPortHandler
  nodeId: string
}

export function ConnectionPort(props: ConnectionPortProps): JSX.Element {
  const { side, scale, visible, onPointerDown, nodeId } = props
  const size = portHandleSize(scale)
  return (
    <button
      type="button"
      data-no-drag
      data-canvas-connection-rail={side}
      aria-hidden
      tabIndex={-1}
      className={cn(
        'group pointer-events-auto absolute top-1/2 z-node-active flex -translate-y-1/2 items-center justify-center touch-none cursor-crosshair rounded-full outline-none transition-opacity duration-150',
        visible ? 'opacity-100' : 'opacity-0',
      )}
      style={{
        width: PORT_RAIL_SIZE,
        height: `min(100%, ${PORT_RAIL_SIZE}px)`,
        ...(side === 'target' ? { right: '100%' } : { left: '100%' }),
      }}
      onPointerDown={(event) => onPointerDown(event, nodeId, side)}
    >
      <span
        className="absolute left-1/2 top-1/2 block"
        style={{ width: size, height: size, marginLeft: -size / 2, marginTop: -size / 2 }}
      >
        <svg aria-hidden viewBox="0 0 20 20" width={size} height={size} className="block">
          <circle cx="10" cy="10" r="9.35" fill="var(--canvas-node-fill)" />
          <circle
            cx="10"
            cy="10"
            r="9.35"
            fill="none"
            stroke="var(--canvas-node-active-stroke)"
            strokeWidth="1.2"
          />
          <path
            d="M10 6.5v7M6.5 10h7"
            fill="none"
            stroke="var(--canvas-node-active-stroke)"
            strokeWidth="1.5"
            strokeLinecap="round"
          />
        </svg>
      </span>
    </button>
  )
}
