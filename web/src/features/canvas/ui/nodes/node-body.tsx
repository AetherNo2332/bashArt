import type { ComponentType, JSX } from 'react'
import type { CanvasNode, FieldValue, NodeType } from '../../model/types'
import { AudioNode } from './audio-node'
import { DrawingNode } from './drawing-node'
import { ImageNode } from './image-node'
import { TextNode } from './text-node'
import { VideoNode } from './video-node'

/**
 * 普通节点内容体的唯一分派点：一张类型 → 组件表，不写三元链 / if 链。
 * frame / submap 早返回自己的外壳（不在本表）；`unknown` / `convert` 返回 null，
 * 由 `canvas-node.tsx` 落 `NodeStatusContent`。
 */
// D-CANVAS-08 convert 不在分派表里 → 返回 null 走空态/未知兜底；见 docs/build/canvas-node-types-batch-2026-12-15.md §10
export interface NodeBodyProps {
  node: CanvasNode
  onCommitField(nodeId: string, path: string, value: FieldValue): void
}

const BODY_RENDERERS: Partial<Record<NodeType, ComponentType<NodeBodyProps>>> = {
  text: TextNode,
  draw: DrawingNode,
  image: ImageNode,
  video: VideoNode,
  audio: AudioNode,
}

export function NodeBody(props: NodeBodyProps): JSX.Element | null {
  const Body = BODY_RENDERERS[props.node.type]
  return Body ? <Body node={props.node} onCommitField={props.onCommitField} /> : null
}
