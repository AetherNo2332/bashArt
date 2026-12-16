import type { ReactElement } from 'react'
import type { AlignmentGuide } from '../model/alignment'
import { nodeRect, type WorldRect } from '../model/geometry'
import type { CanvasNode } from '../model/types'

/**
 * 选中 / 框选 / 吸附辅助线层：全部是本地投影，不写字段、不响应指针。
 * - 选中节点：1px 虚线外框；
 * - 框选：半透明填充矩形；
 * - 吸附：1px 对齐线（竖线比较水平位置，横线比较垂直位置）。
 */
export function SelectionLayer(props: {
  nodes: readonly CanvasNode[]
  selection: readonly string[]
  marquee: WorldRect | null
  guides: readonly AlignmentGuide[]
}): ReactElement | null {
  const selected = new Set(props.selection)
  const selectedNodes = props.nodes.filter((node) => selected.has(node.id))

  if (selectedNodes.length === 0 && props.marquee === null && props.guides.length === 0) {
    return null
  }

  return (
    <div className="pointer-events-none absolute inset-0" data-canvas-selection-layer aria-hidden>
      {selectedNodes.map((node) => {
        const rect = nodeRect(node)
        return (
          <div
            key={node.id}
            className="absolute rounded-md border border-dashed border-node-active"
            style={{ left: rect.x, top: rect.y, width: rect.width, height: rect.height }}
          />
        )
      })}
      {props.marquee === null ? null : (
        <div
          className="absolute border border-node-active bg-[var(--canvas-selection-fill)]"
          style={{
            left: props.marquee.x,
            top: props.marquee.y,
            width: props.marquee.width,
            height: props.marquee.height,
          }}
        />
      )}
      {props.guides.map((guide, index) => (
        <div
          key={`${guide.orientation}-${guide.position}-${index}`}
          className="absolute bg-[var(--canvas-edge-beam)]"
          style={
            guide.orientation === 'x'
              ? { left: guide.position, top: guide.start, width: 1, height: guide.end - guide.start }
              : { top: guide.position, left: guide.start, height: 1, width: guide.end - guide.start }
          }
        />
      ))}
    </div>
  )
}
