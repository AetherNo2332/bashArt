import type { ReactElement, RefObject } from 'react'
import { nodeRect } from '../model/geometry'
import type { CanvasNode } from '../model/types'

/**
 * 选中 / 框选 / 吸附辅助线层：全部是本地投影，不写字段、不响应指针。
 * - 选中节点：1px 虚线外框（数据通道，随 store selection 渲染）；
 * - 框选矩形与对齐线：常驻元素，位置 / 显隐由手势帧任务经 ref 直写，手势期不触发 React 提交。
 */
export function SelectionLayer(props: {
  nodes: readonly CanvasNode[]
  selection: readonly string[]
  marqueeRef: RefObject<HTMLDivElement | null>
  guideXRef: RefObject<HTMLDivElement | null>
  guideYRef: RefObject<HTMLDivElement | null>
}): ReactElement {
  const { nodes, selection, marqueeRef, guideXRef, guideYRef } = props
  const selected = new Set(selection)
  const selectedNodes = nodes.filter((node) => selected.has(node.id))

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
      <div
        ref={marqueeRef}
        data-canvas-marquee
        className="absolute border border-node-active bg-[var(--canvas-selection-fill)]"
        style={{ display: 'none' }}
      />
      <div
        ref={guideXRef}
        data-alignment-guide="x"
        className="absolute bg-[var(--canvas-edge-beam)]"
        style={{ display: 'none' }}
      />
      <div
        ref={guideYRef}
        data-alignment-guide="y"
        className="absolute bg-[var(--canvas-edge-beam)]"
        style={{ display: 'none' }}
      />
    </div>
  )
}
