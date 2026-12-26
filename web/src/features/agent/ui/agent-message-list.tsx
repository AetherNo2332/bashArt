import type { ReactNode } from 'react'
import { Check, Copy, CircleDot } from 'lucide-react'
import { useT } from '@/i18n/react'
import { useCopyText } from '../hooks/use-copy-text'
import type { AgentMessage, ReplyOption } from '../model/types'
import { AgentCompactionNotice } from './agent-compaction-notice'
import { AgentErrorCard } from './agent-error-card'
import { AgentMarkdown } from './agent-markdown'
import { AgentMediaBatchBar } from './agent-media-batch-bar'
import { AgentMemoryCard } from './agent-memory-card'
import { AgentMessageAttachments } from './agent-message-attachments'
import { AgentOperationFeed } from './agent-operation-feed'
import { AgentPlanBar } from './agent-plan-bar'
import { AgentQuestionBar } from './agent-question-bar'
import { AgentReasoningGroup } from './agent-reasoning-group'

/**
 * 消息列表（全应用唯一一份）：用户 / 助手 / 工具 / 错误 / 系统各气泡分型渲染。
 * 业务域不得复制本列表；域差异只走 config 声明与适配器端口。
 */

const INTERJECTION_KEY = {
  sent: 'agent.message.interjection.sent',
  delivered: 'agent.message.interjection.delivered',
  undelivered: 'agent.message.interjection.undelivered',
  withdrawn: 'agent.message.interjection.withdrawn',
} as const

function InterjectionTag({ status }: { status: NonNullable<AgentMessage['interjection']> }) {
  const t = useT()
  const tone =
    status === 'undelivered'
      ? 'bg-danger-soft text-danger'
      : status === 'withdrawn'
        ? 'bg-control-surface text-muted line-through'
        : 'bg-control-surface text-muted'
  return (
    <span className={`inline-flex items-center gap-1 rounded-md px-2 py-px text-label ${tone}`}>
      {t(INTERJECTION_KEY[status])}
    </span>
  )
}

function CopyButton({ text }: { text: string }) {
  const t = useT()
  const { copied, failed, copy } = useCopyText()
  const label = copied ? t('agent.message.copied') : failed ? t('agent.message.copyFailed') : t('agent.message.copy')
  return (
    <div className="agent-message-actions mt-0.5 flex items-center gap-1">
      <button
        type="button"
        aria-label={t('agent.message.copy')}
        onClick={(event) => copy(text, event.currentTarget)}
        className="inline-flex h-[22px] items-center gap-[3px] rounded-md px-1.5 text-label text-muted transition-colors hover:bg-control-surface-hover hover:text-fg"
      >
        {copied ? <Check className="size-3 text-success" /> : <Copy className="size-3" />}
        <span aria-live="polite">{label}</span>
      </button>
    </div>
  )
}

interface MessageBubbleProps {
  message: AgentMessage
  expanded: boolean
  onToggleReasoning: () => void
  onRetry: () => void
  canRetry: boolean
  onFocusNode?: (nodeId: string) => void
  onPickOption?: (text: string) => void
}

function MessageBubble({ message, expanded, onToggleReasoning, onRetry, canRetry, onFocusNode, onPickOption }: MessageBubbleProps) {
  if (message.kind === 'user') {
    return (
      <div className="group/message flex flex-col items-end gap-1 animate-agent-slide-in" data-agent-enter="user">
        <div className="max-w-[82%] rounded-2xl rounded-br-sm bg-control-surface px-4 py-2.5 text-fg">
          <p className="whitespace-pre-wrap text-body leading-6 [overflow-wrap:anywhere]">{message.text}</p>
        </div>
        <div className="opacity-0 transition-opacity duration-[var(--motion-dur-fast)] group-hover/message:opacity-100 focus-within:opacity-100">
          <CopyButton text={message.text} />
        </div>
      </div>
    )
  }

  if (message.kind === 'error') {
    return (
      <div className="flex justify-start animate-agent-rise">
        <AgentErrorCard error={message.error ?? { message: message.text }} canRetry={canRetry} onRetry={onRetry} />
      </div>
    )
  }

  if (message.kind === 'system') {
    return (
      <div className="flex items-start gap-2 animate-agent-rise">
        <span className="grid size-5 shrink-0 place-items-center rounded-full bg-sunken text-muted">
          <CircleDot className="size-3" />
        </span>
        <div className="min-w-0 flex-1 py-0.5 leading-5 text-muted">
          {message.text}
          {message.meta ? <span className="ml-2 text-label text-muted">{message.meta}</span> : null}
        </div>
      </div>
    )
  }

  const questionOptions: readonly ReplyOption[] | readonly string[] = message.question
    ? message.question.options
    : message.replyOptions ?? []

  return (
    <div
      className="group/message flex flex-col gap-1 animate-agent-rise"
      data-agent-enter=""
      aria-busy={message.streaming || undefined}
    >
      {message.interjection ? <InterjectionTag status={message.interjection} /> : null}

      {message.reasoning.map((entry) => (
        <AgentReasoningGroup
          key={entry.id}
          entry={entry}
          expanded={expanded}
          onToggle={onToggleReasoning}
          count={message.reasoning.length}
        />
      ))}

      {message.text ? <AgentMarkdown source={message.text} streaming={message.streaming} /> : null}
      {message.streaming && message.text ? (
        <span aria-hidden className="animate-agent-caret ml-0.5 inline-block w-[0.42em] h-[1.05em] align-[-0.12em] bg-current opacity-55" />
      ) : null}

      <AgentOperationFeed tools={message.toolCalls} live={message.streaming === true} onFocusNode={onFocusNode} />

      <AgentMessageAttachments attachments={message.attachments} />

      {message.plan ? <AgentPlanBar steps={message.plan.steps} stopped={message.plan.stopped === true} /> : null}

      {questionOptions.length > 0 ? (
        <AgentQuestionBar
          options={questionOptions}
          title={message.question?.question}
          allowFreeform={message.question?.allowFreeform ?? true}
          onPick={(text) => onPickOption?.(text)}
        />
      ) : null}

      {message.memoryUpdate ? <AgentMemoryCard memory={message.memoryUpdate} /> : null}
      {message.compaction ? <AgentCompactionNotice compaction={message.compaction} /> : null}
      {message.mediaBatch ? <AgentMediaBatchBar batch={message.mediaBatch} onFocusNode={onFocusNode} /> : null}

      {message.meta ? <div className="mt-1 text-label text-muted">{message.meta}</div> : null}

      {message.text ? <CopyButton text={message.text} /> : null}
    </div>
  )
}

export interface AgentMessageListProps {
  messages: readonly AgentMessage[]
  expandedReasoning: readonly string[]
  onToggleReasoning: (id: string) => void
  onRetryMessage: (message: AgentMessage) => void
  connected: boolean
  onFocusNode?: (nodeId: string) => void
  onPickOption?: (text: string) => void
  /** 消息列尾部的附加内容（如审批卡），随消息一起滚动，对齐老面板审批卡位于会话滚动区内。 */
  footer?: ReactNode
}

export function AgentMessageList(props: AgentMessageListProps) {
  const t = useT()

  if (props.messages.length === 0) {
    return (
      <div className="flex min-h-full min-w-0 flex-1 flex-col items-center justify-center gap-2 px-6 py-8 text-center">
        <span className="text-title font-medium text-fg">{t('agent.welcome.title')}</span>
        <span className="text-caption text-muted">{t('agent.welcome.empty')}</span>
      </div>
    )
  }

  return (
    // 滚动由外层会话区（[data-agent-conversation]）承担；本组件只负责消息列排版，
    // 不做第二个滚动容器（避免嵌套滚动与高度塌陷）。
    <div className="flex min-w-0 flex-col px-4 pt-6 pb-4">
      <div className="mx-auto flex w-full min-w-0 max-w-[960px] flex-col gap-5">
        {props.messages.map((message) => (
          <MessageBubble
            key={message.id}
            message={message}
            expanded={props.expandedReasoning.includes(message.id)}
            onToggleReasoning={() => props.onToggleReasoning(message.id)}
            onRetry={() => props.onRetryMessage(message)}
            canRetry={props.connected}
            onFocusNode={props.onFocusNode}
            onPickOption={props.onPickOption}
          />
        ))}
        {props.footer}
      </div>
    </div>
  )
}
