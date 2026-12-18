import { useShallow } from 'zustand/react/shallow'
import { nodeRect, type WorldRect } from '../model/geometry'
import { useCanvasStore } from '../model/store'

/**
 * 单个节点的几何矩形订阅（节点粒度隔离）。
 *
 * 选择器返回 `{x,y,width,height}`，`useShallow` 做逐值比较：节点内容字段变化
 * （prompt / content / status 等）不会让只关心几何的订阅者（边、选中框）重渲染。
 */
export function useNodeRect(nodeId: string): WorldRect | null {
  return useCanvasStore(
    useShallow((state) => {
      const node = state.document.nodes[nodeId]
      return node ? nodeRect(node) : null
    }),
  )
}