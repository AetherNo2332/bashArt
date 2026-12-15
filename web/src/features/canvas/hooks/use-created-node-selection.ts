import { useEffect, useRef } from 'react'
import type { CanvasNode } from '../model/types'

/**
 * 新建节点后自动选中。
 *
 * 回执不安装节点（变更权威是订阅事件），所以创建那一刻拿不到 node id；
 * 这里只做一件事：记住"刚发过创建"，等新 id 第一次出现在本地视图时把它选中。
 * 不做轮询、不猜 id、不伪造节点。
 */
export function useCreatedNodeSelection(
  nodes: readonly CanvasNode[],
  onCreated: (nodeId: string) => void,
) {
  const knownRef = useRef<Set<string>>(new Set())
  const pendingRef = useRef(false)

  const markPending = () => {
    pendingRef.current = true
  }

  useEffect(() => {
    const known = knownRef.current
    if (!pendingRef.current) {
      for (const node of nodes) known.add(node.id)
      return
    }
    const fresh = nodes.find((node) => !known.has(node.id))
    for (const node of nodes) known.add(node.id)
    if (fresh) {
      pendingRef.current = false
      onCreated(fresh.id)
    }
  }, [nodes, onCreated])

  return { markPending }
}