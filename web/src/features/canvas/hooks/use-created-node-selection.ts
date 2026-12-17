import { useCallback, useEffect, useMemo, useRef } from 'react'
import { useCanvasStore } from '../model/store'
import type { CanvasNode } from '../model/types'

/**
 * 新建节点后自动选中。
 *
 * 回执不安装节点（变更权威是订阅事件），所以创建那一刻拿不到 node id；
 * 这里只做一件事：记住"刚发过创建"，等新 id 第一次出现在本地视图时把它选中。
 * 不做轮询、不猜 id、不伪造节点。
 *
 * 粒度：直接订阅 store 的 `document.nodes` 引用变化，不把节点列表接进页面 React 渲染。
 */
export function useCreatedNodeSelection(onCreated: (nodeId: string) => void) {
  const knownRef = useRef<Set<string>>(new Set())
  const pendingRef = useRef(false)
  const onCreatedRef = useRef(onCreated)
  onCreatedRef.current = onCreated

  const markPending = useCallback(() => {
    pendingRef.current = true
  }, [])

  useEffect(() => {
    const handleNodes = (nodes: Record<string, CanvasNode>) => {
      const known = knownRef.current
      if (!pendingRef.current) {
        for (const node of Object.values(nodes)) known.add(node.id)
        return
      }
      const values = Object.values(nodes)
      const fresh = values.find((node) => !known.has(node.id))
      for (const node of values) known.add(node.id)
      if (fresh) {
        pendingRef.current = false
        onCreatedRef.current(fresh.id)
      }
    }

    handleNodes(useCanvasStore.getState().document.nodes)
    return useCanvasStore.subscribe((state, previous) => {
      if (state.document.nodes === previous.document.nodes) return
      handleNodes(state.document.nodes)
    })
  }, [])

  return useMemo(() => ({ markPending }), [markPending])
}