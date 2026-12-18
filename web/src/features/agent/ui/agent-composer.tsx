import {
  ArrowUp,
  Check,
  CornerUpLeft,
  ListOrdered,
  ListPlus,
  LoaderCircle,
  Plus,
  Square,
  Zap,
  type LucideIcon,
} from 'lucide-react'
import type { ReactNode } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import { cn } from '@/shared/ui/cn'
import { useDismissOnOutside } from '@/shared/hooks/use-dismiss-on-outside'
import { useAgentComposerHeight } from '../hooks/use-agent-composer-height'
import { useComposerCandidates } from '../hooks/use-composer-candidates'
import type { AgentConversationActions } from '../hooks/use-agent-conversation'
import { resolveSendAction } from '../model/send-mode'
import { canSubmitWithLimit, overLimit, showCount } from '../model/send-mode'
import { resolveSendButton, sendButtonEnabled, type SendButtonIcon } from '../model/send-button'
import { controlEnabled } from '../model/panel-config'
import type { AgentPanelConfig, ModelOption, SkillSummary } from '../model/types'
import { AgentMessageQueue } from './agent-message-queue'

/**
 * 输入器：自适应高度 textarea、/ 与 @ 候选浮层、附件入口、queue/interject 发送、停止槽位。
 * 发送规则纯判定在 model/send-mode；按钮状态机在 model/send-button；后端未接入时主按钮 disabled。
 * 外观对齐老 agent-composer：单张 raised 表面卡，把手在最上沿，工具栏左组控件 / 右组附属与提交。
 */

const SEND_ICON: Record<SendButtonIcon, LucideIcon> = {
  send: ArrowUp,
  sending: LoaderCircle,
  queue: ListPlus,
  interject: Zap,
  save: Check,
}

export interface AgentComposerProps {
  conversation: AgentConversationActions
  config: AgentPanelConfig | null
  models: readonly ModelOption[]
  skills: readonly SkillSummary[]
  /** 工具栏左组控件（模型 / 推理 / 权限），对齐老 `left` 插槽：排在「+」之后。 */
  controls?: ReactNode
  /** 提交按钮左侧的附属控件（上下文用量环），对齐老 `submitAccessory` 插槽。 */
  submitAccessory?: ReactNode
}

export function AgentComposer(props: AgentComposerProps) {
  const t = useT()
  const conversation = props.conversation
  const charLimit = props.config?.charLimit
  const { ref, height, onInput, onHandlePointerDown, nudgeHeight } = useAgentComposerHeight()

  const candidates = useComposerCandidates({
    draft: conversation.draft,
    skills: props.skills,
    mentions: [],
    onInsert: (next) => {
      conversation.setDraft(next)
      requestAnimationFrame(() => {
        const el = ref.current
        if (!el) return
        el.focus()
        el.selectionStart = el.selectionEnd = next.length
      })
    },
  })

  useDismissOnOutside({
    active: candidates.open,
    inside: '[data-agent-composer]',
    onDismiss: candidates.close,
  })

  const onKeyDown = (event: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.nativeEvent.isComposing || event.keyCode === 229) return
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

  const button = resolveSendButton({
    connected: conversation.connected,
    canSubmit: conversation.canSubmit,
    sendMode: conversation.sendMode,
    sending: conversation.sending,
  })
  const ButtonIcon = SEND_ICON[button.icon]
  const submitDisabled =
    !sendButtonEnabled({
      connected: conversation.connected,
      canSubmit: conversation.canSubmit,
      sendMode: conversation.sendMode,
    }) || !canSubmitWithLimit(conversation.draft, charLimit)

  const onResizeKey = (event: React.KeyboardEvent) => {
    if (event.key === 'ArrowUp') {
      event.preventDefault()
      nudgeHeight(20)
    } else if (event.key === 'ArrowDown') {
      event.preventDefault()
      nudgeHeight(-20)
    }
  }

  const hasTray = conversation.queue.length > 0

  return (
    <div data-agent-composer className="min-w-0 shrink-0 px-3 pb-3 pt-2">
      {/* 有队列条时外壳托住托盘与输入卡片，形成一张整卡；无队列时外壳透明。 */}
      <div
        className={cn('relative rounded-xl', hasTray && 'bg-sunken/60')}
        data-has-footer={hasTray ? '' : undefined}
      >
        {hasTray ? (
          <div className="px-3 pt-2">
            <AgentMessageQueue
              queue={conversation.queue}
              paused={conversation.queuePaused}
              busy={conversation.sending}
              onEdit={conversation.queueEdit}
              onPromote={conversation.queuePromote}
              onRemove={conversation.queueRemove}
              onRetry={conversation.queueRetry}
              onTogglePause={conversation.toggleQueuePaused}
            />
          </div>
        ) : null}

        <div className="relative flex flex-col gap-2 rounded-xl bg-raised p-3 pb-2">
      <div className="relative">
        {candidates.open ? (
          <div className="absolute bottom-full left-0 right-0 z-modal mb-2 flex max-h-40 w-full max-w-xs flex-col overflow-y-auto rounded-2xl border border-line bg-raised p-2 shadow-2xl">
            {candidates.items.length === 0 ? (
              <span className="px-2 py-1.5 text-caption text-faint">
                {t('agent.composer.candidates.empty')}
              </span>
            ) : null}
            {candidates.items.map((candidate, index) => (
              <button
                key={candidate.id}
                type="button"
                aria-selected={candidates.activeIndex === index}
                onMouseEnter={() => candidates.onHover(index)}
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => candidates.onPick(index)}
                className={cn(
                  'flex min-w-0 items-center gap-2 rounded-md px-2 py-2 text-left text-caption text-fg',
                  candidates.activeIndex === index && 'bg-line-subtle',
                )}
              >
                <span className="min-w-0 flex-1 truncate font-medium">{candidate.label}</span>
                <span className="shrink-0 text-label text-muted">
                  {candidate.kind === 'skill'
                    ? t('agent.composer.candidate.skill')
                    : t('agent.composer.candidate.model')}
                </span>
              </button>
            ))}
          </div>
        ) : null}

        <div
          role="separator"
          aria-orientation="horizontal"
          tabIndex={0}
          onPointerDown={onHandlePointerDown}
          onKeyDown={onResizeKey}
          className="group flex h-3 cursor-ns-resize touch-none place-items-center"
        >
          <span className="h-[3px] w-[34px] rounded-full bg-fg/20 transition-all duration-150 group-hover:w-[46px] group-hover:bg-fg/50" />
        </div>

        <textarea
          ref={ref}
          value={conversation.draft}
          onChange={(event) => {
            conversation.setDraft(event.target.value)
            onInput()
          }}
          onKeyDown={onKeyDown}
          onKeyDownCapture={candidates.onKeyDownCapture}
          placeholder={props.config ? t(props.config.placeholderKey as MessageKey) : t('agent.composer.placeholder')}
          disabled={!conversation.connected}
          style={{ height }}
          rows={1}
          className="min-h-[60px] w-full resize-none overflow-y-auto scrollbar-gutter-stable border-0 bg-transparent px-1 py-1 text-body leading-5 text-fg transition-[height] duration-[180ms] ease-out placeholder:text-faint focus:shadow-none focus-visible:outline-none! disabled:bg-control-surface-disabled disabled:text-fg"
        />
      </div>

      <div className="mt-0 flex min-w-0 items-center gap-2">
        <div className="flex min-w-0 flex-1 flex-nowrap items-center gap-1 overflow-hidden">
          <Dropdown
            trigger={
              <Button
                variant="subtle"
                size="icon-sm"
                className="size-7 shrink-0 rounded-full"
                disabled={!conversation.connected}
                aria-label={t('agent.composer.attach')}
              >
                <Plus className="size-4" />
              </Button>
            }
          >
            <DropdownItem disabled>{t('agent.composer.menu.upload')}</DropdownItem>
            <DropdownItem disabled>{t('agent.composer.menu.assets')}</DropdownItem>
          </Dropdown>

          {props.controls}
        </div>

        <div className="flex min-w-max flex-0 items-center justify-end gap-2">
          {showCount(conversation.draft, charLimit) ? (
            <span
              className={cn(
                'text-label tabular-nums text-muted',
                overLimit(conversation.draft, charLimit) && 'font-semibold text-danger',
              )}
              title={overLimit(conversation.draft, charLimit) ? t('agent.composer.count.over') : undefined}
            >
              {t('agent.composer.count', { used: conversation.draft.trim().length, limit: charLimit ?? 0 })}
            </span>
          ) : null}

          {props.config && controlEnabled(props.config, 'sendMode') ? (
            <button
              type="button"
              aria-pressed={conversation.sendMode === 'interject'}
              aria-label={`${t('agent.composer.sendMode.label')} · ${
                conversation.sendMode === 'queue'
                  ? t('agent.composer.queue')
                  : t('agent.composer.interject')
              }`}
              title={t('agent.composer.sendMode.label')}
              disabled={!conversation.connected}
              onClick={() =>
                conversation.setSendMode(conversation.sendMode === 'queue' ? 'interject' : 'queue')
              }
              className="inline-flex size-7 shrink-0 items-center justify-center gap-1 rounded-md px-2 text-caption text-fg transition-colors duration-[var(--motion-dur-fast)] hover:bg-line-subtle disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted disabled:hover:bg-control-surface-disabled"
            >
              {conversation.sendMode === 'queue' ? (
                <ListOrdered className="size-4" />
              ) : (
                <CornerUpLeft className="size-4" />
              )}
            </button>
          ) : null}

          {props.submitAccessory}

          {conversation.running ? (
            <button
              type="button"
              disabled={conversation.stopping}
              onClick={conversation.stopRun}
              aria-label={t('agent.composer.stop')}
              title={t('agent.composer.stopTitle')}
              className="grid size-7 shrink-0 place-items-center rounded-full border border-line-subtle bg-transparent text-danger transition-colors duration-[var(--motion-dur-fast)] hover:bg-danger-soft disabled:cursor-not-allowed disabled:text-muted"
            >
              {conversation.stopping ? (
                <LoaderCircle className="size-3.5 animate-spin" />
              ) : (
                <Square className="size-3" fill="currentColor" />
              )}
            </button>
          ) : null}

          <Button
            variant="default"
            size="sm"
            className="h-7 w-16 shrink-0 rounded-full px-0 text-label"
            disabled={submitDisabled}
            aria-busy={button.busy}
            aria-label={t(button.labelKey as MessageKey)}
            onClick={() => conversation.send(conversation.sendMode)}
          >
            <ButtonIcon className="size-3.5" />
            {t(button.labelKey as MessageKey)}
          </Button>
        </div>
      </div>
        </div>
      </div>
    </div>
  )
}
