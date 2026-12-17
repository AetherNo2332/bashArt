import { memo, type ReactElement, type RefObject } from 'react'
import { useNodeRect } from '../hooks/use-node-rect'
import { useCanvasStore } from '../model/store'

/**
 * 选中 / 框选 / 吸附辅助线层：全部是本地投影，不写字段、不响应指针。
 * - 选中节点：1px 虚线外框（按节点 id 订阅几何，内容编辑 / 其它节点变动不牵动）；
 * - 框选矩形与对齐线：常驻元素，位置 / 显隐由手势帧任务经 ref 直写，手势期不触发 React 提交。
 */
const SelectionOutline = memo(function SelectionOutline({ nodeId }: { nodeId: string }): ReactElement | null {
  const rect = useNodeRect(nodeId)
  if (!rect) return null
  return (
    <div
      className="absolute rounded-md border border-dashed border-node-active"
      style={{ left: rect.x, top: rect.y, width: rect.width, height: rect.height }}
    />
  )
})

export const SelectionLayer = memo(function SelectionLayer(props: {
  marqueeRef: RefObject<HTMLDivElement | null>
  guideXRef: RefObject<HTMLDivElement | null>
  guideYRef: RefObject<HTMLDivElement | null>
}): ReactElement {
  const { marqueeRef, guideXRef, guideYRef } = props
  const selection = useCanvasStore((state) => state.selection)

  return (
    <div className="pointer-events-none absolute inset-0" data-canvas-selection-layer aria-hidden>
      {selection.map((nodeId) => (
        <SelectionOutline key={nodeId} nodeId={nodeId} />
      ))}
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
})