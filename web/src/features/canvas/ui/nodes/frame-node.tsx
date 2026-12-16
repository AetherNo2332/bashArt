import type { JSX } from 'react'
import { ContainerShell, type ContainerNodeProps } from './container-shell'

/**
 * frame（背板）容器：外壳 + 标题栏 + 虚线内容区，交互透传给装配层。
 */
// D-CANVAS-01 折叠/展开未实现，不画 disabled 假按钮；见 docs/build/canvas-node-types-batch-2026-12-15.md §10
// D-CANVAS-06 没有“移入背板”入口，UI 子节点数恒 0；见 docs/build/canvas-node-types-batch-2026-12-15.md §10
export function FrameNode(props: ContainerNodeProps): JSX.Element {
  return <ContainerShell {...props} variant="frame" />
}
