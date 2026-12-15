import { useCallback, useMemo, useState } from 'react'
import { isContainerType } from '../model/field-declarations'
import { panelHasEditableFields } from '../model/panel-fields'
import { useCanvasStore } from '../model/store'

/**
 * 浮动节点面板的**绑定策略**（"面板绑在哪个节点上"这一条不变量，只在这里判）。
 *
 * 对齐老项目 `project.tsx` 的 `dialogNodeId` 语义：
 * - `activate`：节点手势收尾（**单击未越过拖动阈值，或拖动松手**）都绑到该节点；
 *   容器（frame / submap）不是创作节点，不参与（老背板单击只切选中）；
 * - `open`：显式入口（工具条设置键、容器双击、新建节点），只校验"节点存在且声明里有可编辑字段"，
 *   不给菜单式类型名单——没有可编辑字段的类型（draw / submap）不开空面板；
 * - `close`：空白单击、ESC、右键节点、多选修饰键手势、删除节点、关闭按钮都走这里。
 *
 * 状态是**本地投影**：面板开合不入库、不进导出，换设备不还原。
 */
export interface NodePanelApi {
  panelNodeId: string | null
  open(nodeId: string): void
  activate(nodeId: string): void
  close(): void
  /** 节点被删除时只在它是当前绑定节点时收起。 */
  closeIfNode(nodeId: string): void
}

export function useNodePanel(): NodePanelApi {
  const [panelNodeId, setPanelNodeId] = useState<string | null>(null)

  const open = useCallback((nodeId: string) => {
    const node = useCanvasStore.getState().document.nodes[nodeId]
    if (!node || !panelHasEditableFields(node.type)) return
    setPanelNodeId(nodeId)
  }, [])

  const activate = useCallback(
    (nodeId: string) => {
      const node = useCanvasStore.getState().document.nodes[nodeId]
      if (!node || isContainerType(node.type)) return
      open(nodeId)
    },
    [open],
  )

  const close = useCallback(() => setPanelNodeId(null), [])

  const closeIfNode = useCallback((nodeId: string) => {
    setPanelNodeId((current) => (current === nodeId ? null : current))
  }, [])

  return useMemo(
    () => ({ panelNodeId, open, activate, close, closeIfNode }),
    [panelNodeId, open, activate, close, closeIfNode],
  )
}