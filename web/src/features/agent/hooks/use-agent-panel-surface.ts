import { useEffect, useRef } from 'react'
import { useStore } from 'zustand'
import { useAgentStore, type AgentStoreApi } from '../model/store'

/**
 * 面板开合表面：Ctrl/⌘+J 全局开合；账号范围切换即关闭并清会话态。
 * 全局键盘监听只挂在本 hook；JSX 内不出现事件监听（G16）。
 */

export interface AgentPanelSurface {
  open: boolean
  toggle: () => void
  close: () => void
  openPanel: () => void
}

export function useAgentPanelSurface(args: {
  accountScope: string
  store?: AgentStoreApi
}): AgentPanelSurface {
  const surfaceStore = args.store ?? useAgentStore
  const open = useStore(surfaceStore, (state) => state.open)
  const togglePanel = useStore(surfaceStore, (state) => state.togglePanel)
  const closePanel = useStore(surfaceStore, (state) => state.closePanel)
  const setOpen = useStore(surfaceStore, (state) => state.setOpen)
  const setAccountScope = useStore(surfaceStore, (state) => state.setAccountScope)
  const resetConversation = useStore(surfaceStore, (state) => state.resetConversation)

  const scopeRef = useRef(args.accountScope)

  // 账号切换：作废旧会话态与投递草稿，关闭面板（旧账号消息 / 审批不串到新会话）。
  useEffect(() => {
    if (scopeRef.current === args.accountScope) return
    scopeRef.current = args.accountScope
    setAccountScope(args.accountScope)
    resetConversation()
    closePanel()
  }, [args.accountScope, closePanel, resetConversation, setAccountScope])

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      const mod = event.metaKey || event.ctrlKey
      if (mod && !event.altKey && event.key.toLowerCase() === 'j') {
        event.preventDefault()
        togglePanel()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [togglePanel])

  return { open, toggle: togglePanel, close: closePanel, openPanel: () => setOpen(true) }
}
