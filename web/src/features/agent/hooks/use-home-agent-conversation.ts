import { useEffect, useRef, useState } from 'react'
import type { AgentPorts } from '../api/ports'
import { createAgentStore } from '../model/store'
import { platformPanelDeclaration } from '../model/configs/platform'
import { registerBuiltinAgentPanelAdapters } from '../model/run-request'
import { getAgentPanelAdapter } from '../model/run-request/registry'
import { useAgentConversation, type AgentConversationActions } from './use-agent-conversation'

/**
 * 首页整页对话控制器：每次挂载创建独立局部 store，使用既有会话协议管线
 * （startPrompt / 续聊 / SSE / 取消 / 错误恢复），与悬浮面板全局单例互不可见。
 */

registerBuiltinAgentPanelAdapters()

export function useHomeAgentConversation(args: {
  ports: AgentPorts
  start: { prompt: string; idempotencyKey: string }
}): AgentConversationActions {
  const [store] = useState(() => createAgentStore())
  const adapter = getAgentPanelAdapter('platform')
  const conversation = useAgentConversation({
    ports: args.ports,
    adapter,
    declaration: platformPanelDeclaration,
    scopeId: 'self',
    store,
  })
  const startedKeyRef = useRef<string | null>(null)

  useEffect(() => {
    if (startedKeyRef.current === args.start.idempotencyKey) return
    startedKeyRef.current = args.start.idempotencyKey
    conversation.startPrompt(args.start.prompt, { idempotencyKey: args.start.idempotencyKey })
    // startPrompt 每次渲染新建函数引用，但同一 start 键由 startedKeyRef 守卫只消费一次。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [args.start.idempotencyKey, args.start.prompt])

  return conversation
}
