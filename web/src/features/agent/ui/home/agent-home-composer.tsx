import { ArrowUp, Square } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import type { AgentConversationActions } from '../../hooks/use-agent-conversation'

export interface AgentHomeComposerProps {
  conversation: AgentConversationActions
}

/**
 * 首页整页对话输入器：P0 仅文本发送 / 停止；
 * 不接入附件、@/技能候选、队列、模型/推理/权限控件。
 */
export function AgentHomeComposer({ conversation }: AgentHomeComposerProps) {
  const t = useT()
  const textareaRef = useRef<HTMLTextAreaElement>(null)

  useEffect(() => {
    textareaRef.current?.focus()
  }, [])

  const onKeyDown = (event: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.nativeEvent.isComposing || event.keyCode === 229) return
    if (event.key !== 'Enter' || event.shiftKey) return
    event.preventDefault()
    conversation.send('queue')
  }

  const submitDisabled = !conversation.canSubmit || !conversation.connected || conversation.sending

  return (
    <div data-agent-home-composer className="shrink-0 px-4 pb-4 pt-2 sm:px-6">
      <div className="mx-auto flex w-full max-w-[760px] flex-col gap-2 rounded-2xl border border-line-subtle bg-raised p-3 shadow-raised">
        <textarea
          ref={textareaRef}
          value={conversation.draft}
          onChange={(event) => conversation.setDraft(event.target.value)}
          onKeyDown={onKeyDown}
          disabled={!conversation.connected}
          placeholder={t('agent.home.placeholder')}
          aria-label={t('agent.composer.input')}
          rows={2}
          className="max-h-48 min-h-[60px] w-full resize-none border-0 bg-transparent px-1 py-1 text-body leading-6 text-fg outline-none placeholder:text-faint"
        />
        <div className="flex items-center justify-end gap-2">
          {conversation.running ? (
            <button
              type="button"
              disabled={conversation.stopping || !conversation.canStop}
              onClick={conversation.stopRun}
              aria-label={t('agent.composer.stop')}
              className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full border border-line-subtle bg-transparent px-3 text-caption font-medium text-danger transition-colors hover:border-danger hover:bg-danger-soft focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--bc-focus)] disabled:cursor-not-allowed disabled:text-muted"
            >
              <Square className="size-3.5" fill="currentColor" aria-hidden="true" />
              <span>{t('agent.composer.stop')}</span>
            </button>
          ) : (
            <button
              type="button"
              disabled={submitDisabled}
              aria-busy={conversation.sending}
              aria-label={t('agent.composer.send')}
              onClick={() => conversation.send('queue')}
              className={cn(
                'inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full px-3 text-caption font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--bc-focus)]',
                submitDisabled
                  ? 'cursor-not-allowed bg-control-surface-disabled text-muted'
                  : 'bg-accent text-accent-fg shadow-button-primary hover:bg-accent-hover active:bg-accent-active',
              )}
            >
              <ArrowUp className="size-4" aria-hidden="true" />
              <span>{t('agent.composer.send')}</span>
            </button>
          )}
        </div>
      </div>
    </div>
  )
}
