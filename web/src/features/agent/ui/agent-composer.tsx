import { Paperclip, Send } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { useDismissOnOutside } from '@/shared/hooks/use-dismiss-on-outside'
import { useAgentComposerHeight } from '../hooks/use-agent-composer-height'
import type { AgentConversationActions } from '../hooks/use-agent-conversation'
import { resolveSendAction } from '../model/send-mode'
import type { AgentPanelConfig, ModelOption, SkillSummary } from '../model/types'
import { AgentMessageQueue } from './agent-message-queue'

/**
 * 输入器：自适应高度 textarea、@// 候选浮层、附件拖拽区、queue/interject 发送、待发队列。
 * 发送规则纯判定在 model/send-mode；后端未接入时主按钮 disabled + 缺口文案。
 */

export interface AgentComposerProps {
  conversation: AgentConversationActions
  config: AgentPanelConfig | null
  models: readonly ModelOption[]
  skills: readonly SkillSummary[]
}

interface Candidate {
  id: string
  label: string
  kind: 'skill' | 'model'
}

export function AgentComposer(props: AgentComposerProps) {
  const t = useT()
  const conversation = props.conversation
  const { ref, height, onInput } = useAgentComposerHeight()

  const candidates: Candidate[] = (() => {
    if (conversation.draft.startsWith('/')) {
      return props.skills.map((skill) => ({ id: skill.id, label: skill.label, kind: 'skill' as const }))
    }
    if (conversation.draft.startsWith('@')) {
      return props.models.map((model) => ({ id: model.id, label: model.label, kind: 'model' as const }))
    }
    return []
  })()

  const candidateTrigger = conversation.draft.startsWith('/') || conversation.draft.startsWith('@')
  useDismissOnOutside({
    active: candidateTrigger,
    inside: '[data-agent-composer]',
    onDismiss: () => {
      // 浮层关闭由再次选择 / 点击外部触发；draft 不变。
    },
  })

  const onKeyDown = (event: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key !== 'Enter') return
    const action = resolveSendAction(
      {
        shiftKey: event.shiftKey,
        ctrlKey: event.ctrlKey,
        metaKey: event.metaKey,
        defaultMode: conversation.sendMode,
      },
      conversation.canSubmit,
    )
    if (action === 'insert-newline') return
    event.preventDefault()
    conversation.send(action)
  }

  const submitDisabled = !conversation.canSubmit || !conversation.connected
  const sendLabel = !conversation.connected
    ? t('agent.composer.blocked')
    : conversation.sendMode === 'queue'
      ? t('agent.composer.queue')
      : t('agent.composer.interject')

  return (
    <div data-agent-composer className="flex shrink-0 flex-col gap-2 border-t border-line-subtle p-3">
      <AgentMessageQueue
        queue={conversation.queue}
        paused={conversation.queuePaused}
        onEdit={conversation.queueEdit}
        onPromote={conversation.queuePromote}
        onRemove={conversation.queueRemove}
        onRetry={conversation.queueRetry}
        onTogglePause={conversation.toggleQueuePaused}
      />

      <div className="relative">
        {candidateTrigger ? (
          <div className="absolute bottom-full left-0 right-0 z-modal mb-2 flex max-h-40 flex-col overflow-y-auto rounded-md border border-line bg-raised p-1 shadow-lg">
            {candidates.length === 0 ? (
              <span className="px-2 py-1.5 text-caption text-faint">
                {t('agent.composer.candidates.empty')}
              </span>
            ) : null}
            {candidates.map((candidate) => (
              <button
                key={candidate.id}
                type="button"
                onClick={() => conversation.setDraft(candidate.label)}
                className="flex items-center gap-2 rounded-md px-2 py-1.5 text-left text-ui text-fg hover:bg-line-subtle"
              >
                <span className="min-w-0 flex-1 truncate">{candidate.label}</span>
                <span className="text-caption text-faint">
                  {candidate.kind === 'skill' ? t('agent.composer.candidate.skill') : t('agent.composer.candidate.model')}
                </span>
              </button>
            ))}
          </div>
        ) : null}

        <textarea
          ref={ref}
          value={conversation.draft}
          onChange={(event) => {
            conversation.setDraft(event.target.value)
            onInput()
          }}
          onKeyDown={onKeyDown}
          placeholder={props.config ? t(props.config.placeholderKey as MessageKey) : t('agent.composer.placeholder')}
          disabled={!conversation.connected}
          style={{ height }}
          rows={1}
          className="w-full resize-none rounded-2xl border border-line bg-surface px-3 py-2 text-body text-fg leading-[var(--lh-body)] placeholder:text-faint focus:shadow-none focus-visible:outline-none! disabled:bg-control-surface-disabled disabled:text-faint"
        />
      </div>

      <div className="flex items-center gap-2">
        <Button
          variant="ghost"
          size="icon-sm"
          disabled={!conversation.connected}
          aria-label={t('agent.composer.attach')}
        >
          <Paperclip className="size-4" />
        </Button>
        <div className="flex items-center gap-1 rounded-md bg-control-track p-0.5">
          {(['queue', 'interject'] as const).map((mode) => (
            <button
              key={mode}
              type="button"
              aria-pressed={conversation.sendMode === mode}
              disabled={!conversation.connected}
              onClick={() => conversation.setSendMode(mode)}
              className={cn(
                'rounded-md px-2 py-1 text-caption text-muted transition-colors hover:text-fg',
                conversation.sendMode === mode && 'bg-control-selected-bg text-fg',
              )}
            >
              {mode === 'queue' ? t('agent.composer.queue') : t('agent.composer.interject')}
            </button>
          ))}
        </div>
        <div className="flex-1" />
        {!conversation.connected ? (
          <span className="text-caption text-faint">{t('agent.gap.session')}</span>
        ) : null}
        <Button
          variant="default"
          size="sm"
          disabled={submitDisabled}
          onClick={() => conversation.send(conversation.sendMode)}
        >
          <Send className="size-3.5" />
          {sendLabel}
        </Button>
      </div>
    </div>
  )
}
