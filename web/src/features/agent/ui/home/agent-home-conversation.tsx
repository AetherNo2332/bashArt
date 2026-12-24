import { useT } from '@/i18n/react'
import type { AgentPorts } from '../../api/ports'
import type { AgentMessage } from '../../model/types'
import { useHomeAgentConversation } from '../../hooks/use-home-agent-conversation'
import { AgentMessageList } from '../agent-message-list'
import { AgentHomeComposer } from './agent-home-composer'
import { AgentHomeHeader } from './agent-home-header'

export interface AgentHomeStart {
  prompt: string
  idempotencyKey: string
}

export interface AgentHomeConversationProps {
  ports: AgentPorts
  start: AgentHomeStart
  onExit: () => void
}

/**
 * 首页整页对话页面面（方案 A）：挂在 AppShell 顶栏下，占满工作区。
 * 使用页面局部 store + 既有会话管线；消息渲染复用全应用唯一 AgentMessageList；
 * 不读取/写全局悬浮面板 store，不渲染浮窗 chrome/停靠/拖拽/队列/审批控件。
 */
export function AgentHomeConversation({ ports, start, onExit }: AgentHomeConversationProps) {
  const t = useT()
  const conversation = useHomeAgentConversation({ ports, start })

  const hasUserOrError = conversation.messages.some(
    (message) => message.kind === 'user' || message.kind === 'error',
  )
  const pendingUser: AgentMessage | null = hasUserOrError
    ? null
    : {
        id: `home:pending:${start.idempotencyKey}`,
        kind: 'user',
        author: 'user',
        text: start.prompt,
        reasoning: [],
        toolCalls: [],
        attachments: [],
        createdAt: 0,
      }
  const displayMessages: AgentMessage[] = pendingUser
    ? [pendingUser, ...conversation.messages]
    : conversation.messages

  const appendDraft = (text: string) => {
    conversation.setDraft(conversation.draft ? `${conversation.draft} ${text}` : text)
  }

  return (
    <div
      data-agent-home-conversation
      className="flex h-full min-h-0 w-full flex-col bg-app text-fg"
    >
      <AgentHomeHeader onExit={onExit} />
      <div className="mx-auto flex min-h-0 w-full max-w-[760px] flex-1 flex-col">
        <div className="thin-scrollbar min-h-0 flex-1 overflow-y-auto">
          {!conversation.connected ? (
            <div
              role="alert"
              className="mx-auto flex max-w-[60ch] flex-col items-center justify-center gap-2 px-6 py-8 text-center text-body text-danger"
            >
              {t('agent.home.unavailable')}
            </div>
          ) : displayMessages.length === 0 ? (
            <div className="flex min-h-full flex-col items-center justify-center gap-2 px-6 py-8 text-center">
              <span className="text-title font-medium text-fg">{t('agent.home.emptyTitle')}</span>
              <span className="text-caption leading-1.7 text-muted">{t('agent.home.emptyHint')}</span>
            </div>
          ) : (
            <AgentMessageList
              messages={displayMessages}
              expandedReasoning={conversation.expandedReasoning}
              onToggleReasoning={conversation.toggleReasoning}
              onRetryMessage={(message) => {
                const retry = message.error?.retryText
                if (retry !== undefined) {
                  conversation.setDraft(retry)
                  return
                }
                if (message.id.endsWith(':stream-error')) conversation.retryRun()
              }}
              connected={conversation.connected}
              onPickOption={appendDraft}
            />
          )}
        </div>
        <AgentHomeComposer conversation={conversation} />
      </div>
    </div>
  )
}
