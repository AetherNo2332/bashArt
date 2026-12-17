import { Check, Copy, File, Film, Image as ImageIcon, Music } from 'lucide-react'
import { useT } from '@/i18n/react'
import { useCopyText } from '../hooks/use-copy-text'
import type { AgentMessage, MediaAttachment } from '../model/types'
import { AgentErrorCard } from './agent-error-card'
import { AgentMarkdown } from './agent-markdown'
import { AgentReasoningGroup } from './agent-reasoning-group'
import { AgentToolCard } from './agent-tool-card'

/**
 * 消息列表（全应用唯一一份）：用户 / 助手 / 工具 / 错误 / 系统各气泡分型渲染。
 * 业务域不得复制本列表；域差异只走 config 声明与适配器端口。
 */

const ATTACHMENT_ICON = {
  image: ImageIcon,
  video: Film,
  audio: Music,
  file: File,
} as const

function AttachmentGrid({ attachments }: { attachments: readonly MediaAttachment[] }) {
  if (attachments.length === 0) return null
  return (
    <div className="flex flex-wrap gap-2">
      {attachments.map((attachment) => {
        const Icon = ATTACHMENT_ICON[attachment.kind]
        return (
          <div
            key={attachment.id}
            className="flex h-16 w-16 flex-col items-center justify-center gap-1 rounded-md border border-line-subtle bg-sunken px-1"
          >
            <Icon className="size-4 text-muted" />
            <span className="max-w-full truncate text-caption text-muted">{attachment.label}</span>
          </div>
        )
      })}
    </div>
  )
}

function CopyButton({ text }: { text: string }) {
  const t = useT()
  const { copied, copy } = useCopyText()
  return (
    <button
      type="button"
      onClick={() => copy(text)}
      aria-label={t('agent.message.copy')}
      className="inline-flex size-6 items-center justify-center rounded-xs text-faint transition-colors hover:bg-line-subtle hover:text-fg"
    >
      {copied ? <Check className="size-3.5 text-success" /> : <Copy className="size-3.5" />}
    </button>
  )
}

function MessageBubble({
  message,
  expanded,
  onToggleReasoning,
  onRetry,
  canRetry,
}: {
  message: AgentMessage
  expanded: boolean
  onToggleReasoning: () => void
  onRetry: () => void
  canRetry: boolean
}) {
  if (message.kind === 'user') {
    return (
      <div className="flex justify-end">
        <div className="flex max-w-[88%] flex-col gap-1 rounded-2xl bg-accent px-3 py-2 text-accent-fg">
          <p className="whitespace-pre-wrap text-body [overflow-wrap:anywhere]">{message.text}</p>
          <div className="flex justify-end">
            <CopyButton text={message.text} />
          </div>
        </div>
      </div>
    )
  }

  if (message.kind === 'error') {
    return (
      <div className="flex justify-start">
        <div className="max-w-[88%]">
          <AgentErrorCard error={message.error ?? { message: message.text }} canRetry={canRetry} onRetry={onRetry} />
        </div>
      </div>
    )
  }

  if (message.kind === 'system') {
    return (
      <div className="flex justify-center">
        <span className="text-caption text-faint">{message.text}</span>
      </div>
    )
  }

  return (
    <div className="flex justify-start">
      <div className="flex max-w-[88%] flex-col gap-2 rounded-2xl border border-line-subtle bg-surface px-3 py-2">
        {message.reasoning.map((entry) => (
          <AgentReasoningGroup
            key={entry.id}
            entry={entry}
            expanded={expanded}
            onToggle={onToggleReasoning}
          />
        ))}
        {message.text ? <AgentMarkdown source={message.text} /> : null}
        {message.toolCalls.map((call) => (
          <AgentToolCard key={call.id} call={call} />
        ))}
        <AttachmentGrid attachments={message.attachments} />
        {message.text ? <CopyButton text={message.text} /> : null}
      </div>
    </div>
  )
}

export interface AgentMessageListProps {
  messages: readonly AgentMessage[]
  expandedReasoning: readonly string[]
  onToggleReasoning: (id: string) => void
  onRetryMessage: (message: AgentMessage) => void
  connected: boolean
}

export function AgentMessageList(props: AgentMessageListProps) {
  const t = useT()

  if (props.messages.length === 0) {
    return (
      <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-2 px-6 py-8 text-center">
        <span className="text-heading font-medium text-fg">{t('agent.welcome.title')}</span>
        <span className="text-caption text-muted">{t('agent.welcome.empty')}</span>
      </div>
    )
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-3 py-3">
      {props.messages.map((message) => (
        <MessageBubble
          key={message.id}
          message={message}
          expanded={props.expandedReasoning.includes(message.id)}
          onToggleReasoning={() => props.onToggleReasoning(message.id)}
          onRetry={() => props.onRetryMessage(message)}
          canRetry={props.connected}
        />
      ))}
    </div>
  )
}
