import {
  ArrowUp,
  Check,
  CornerUpLeft,
  FolderOpen,
  ImagePlus,
  ListOrdered,
  ListPlus,
  LoaderCircle,
  Lock,
  Plus,
  Square,
  X,
  type LucideIcon,
} from 'lucide-react'
import { useMemo, type ReactNode } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import { cn } from '@/shared/ui/cn'
import { useDismissOnOutside } from '@/shared/hooks/use-dismiss-on-outside'
import {
  COMPOSER_MAX_HEIGHT,
  COMPOSER_MIN_HEIGHT,
  useAgentComposerHeight,
} from '../hooks/use-agent-composer-height'
import { useComposerCandidates } from '../hooks/use-composer-candidates'
import type { AgentConversationActions } from '../hooks/use-agent-conversation'
import { effectiveSkillChips } from '../model/composer-tokens'
import { resolveSendAction } from '../model/send-mode'
import { canSubmitWithLimit, overLimit, showCount } from '../model/send-mode'
import { resolveSendButton, sendButtonEnabled, type SendButtonIcon } from '../model/send-button'
import { controlEnabled } from '../model/panel-config'
import type { AgentPanelConfig, ModelOption, SkillSummary } from '../model/types'
import { AgentMessageQueue } from './agent-message-queue'

/**
 * 输入器：自适应高度 textarea、/ 与 @ 候选浮层、附件入口、queue/interject 发送、停止槽位。
 * 发送规则纯判定在 model/send-mode；按钮状态机在 model/send-button；后端未接入时仅主按钮 disabled。
 * 外观逐项对齐老 `agent-composer` / `.agent-composer-*`：单张 raised 表面卡、顶部把手、工具栏左控件右提交。
 * 输入框本身不因后端未接入而禁用——草稿是本地态，未接后端时仍可编辑，只禁用提交类动作。
 */

const SEND_ICON: Record<SendButtonIcon, LucideIcon> = {
  send: ArrowUp,
  sending: LoaderCircle,
  queue: ListPlus,
  interject: ArrowUp,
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
  /** 整页模式下约束输入卡片最大宽度。 */
  innerClassName?: string
  /** 仅整页 /agent/* 开启共享元素 View Transition 名称，避免与首页输入框或浮窗冲突。 */
  viewTransition?: boolean
  /** 挂载时自动聚焦输入框。 */
  autoFocus?: boolean
}

export function AgentComposer(props: AgentComposerProps) {
  const t = useT()
  const conversation = props.conversation
  const charLimit = props.config?.charLimit
  const { ref, height, onInput, onHandlePointerDown, nudgeHeight } = useAgentComposerHeight()
  const skillChips = useMemo(
    () => effectiveSkillChips(props.skills, conversation.skillIds),
    [props.skills, conversation.skillIds],
  )

  const candidates = useComposerCandidates({
    draft: conversation.draft,
    skills: props.skills,
    mentions: [],
    selectedSkillIds: conversation.skillIds,
    onInsert: (next) => {
      conversation.setDraft(next)
      requestAnimationFrame(() => {
        const el = ref.current
        if (!el) return
        el.focus()
        el.selectionStart = el.selectionEnd = next.length
      })
    },
    onSelectSkill: (id) => conversation.selectSkill(id),
  })

  // 默认 / 锁定技能自动生效且不可移除；只有用户选中的 chip 才提供 X。
  const removeSkill = (id: string) => {
    const chip = skillChips.find((item) => item.id === id)
    if (!chip || chip.locked) return
    if (!conversation.skillIds.includes(id)) return
    conversation.toggleSkill(id)
  }

  useDismissOnOutside({
    active: candidates.open,
    inside: '[data-agent-composer]',
    onDismiss: candidates.close,
  })

  const onKeyDown = (event: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.nativeEvent.isComposing || event.keyCode === 229) return
    if (event.key !== 'Enter') return
    // 未接入后端时不能发送：Enter 退回换行，草稿仍留在输入框里（对齐老 PromptEditor 的 sendOnEnter=false）。
    const action = resolveSendAction(
      {
        shiftKey: event.shiftKey,
        ctrlKey: event.ctrlKey,
        metaKey: event.metaKey,
        defaultMode: conversation.sendMode,
      },
      conversation.connected && conversation.canSubmit,
    )
    if (action === 'insert-newline') return
    event.preventDefault()
    conversation.send(action)
  }

  // 对齐老提交状态机：空闲时主按钮是「发送」，运行中才按默认发送方式显示「排队 / 插队」。
  const button = resolveSendButton({
    connected: conversation.connected,
    canSubmit: conversation.canSubmit,
    sendMode: conversation.sendMode,
    submitMode: conversation.running ? undefined : 'send',
    sending: conversation.sending,
  })
  const ButtonIcon = SEND_ICON[button.icon]
  const submitDisabled =
    !sendButtonEnabled({
      connected: conversation.connected,
      canSubmit: conversation.canSubmit,
      sendMode: conversation.sendMode,
    }) ||
    !canSubmitWithLimit(conversation.draft, charLimit) ||
    conversation.sending

  const onResizeKey = (event: React.KeyboardEvent<HTMLButtonElement>) => {
    if (event.key === 'ArrowUp') {
      event.preventDefault()
      nudgeHeight(20)
    } else if (event.key === 'ArrowDown') {
      event.preventDefault()
      nudgeHeight(-20)
    }
  }

  const hasTray = conversation.queue.length > 0
  const isOverLimit = overLimit(conversation.draft, charLimit)

  return (
    <div
      data-agent-composer
      onWheelCapture={(event) => event.stopPropagation()}
      className="min-w-0 shrink-0 px-4 pb-6 pt-2 max-sm:pb-[max(var(--space-4),env(safe-area-inset-bottom))]"
    >
      {/* 有队列条时外壳托住托盘与双层倒角输入卡，形成一张整卡；无队列时外壳透明。 */}
      <div
        className={cn(
          'relative rounded-shell',
          props.viewTransition && 'bc-vt-composer',
          hasTray && 'bg-sunken/60',
          props.innerClassName,
        )}
        data-has-footer={hasTray ? '' : undefined}
      >
        {hasTray ? (
          <div className="px-3 py-2">
            <AgentMessageQueue
              queue={conversation.queue}
              paused={conversation.queuePaused}
              busy={conversation.sending || conversation.queueBusy}
              onEdit={conversation.queueEdit}
              onPromote={conversation.queuePromote}
              onRemove={conversation.queueRemove}
              onTogglePause={conversation.toggleQueuePaused}
            />
          </div>
        ) : null}

        {conversation.queueError ? (
          <div role="alert" className="px-3 pt-2 text-caption text-danger">
            {conversation.queueError}
          </div>
        ) : null}

        <div className="bc-bezel-shell">
        <div className="bc-bezel-core relative flex flex-col gap-2 p-3 pb-2.5">
          <div className="relative">
            {candidates.open ? (
              <div
                data-composer-candidates
                className="absolute bottom-full left-0 z-modal mb-2 flex max-h-60 w-full max-w-sm flex-col overflow-y-auto rounded-2xl bg-raised p-2 shadow-2xl"
              >
                {candidates.items.length === 0 ? (
                  <span className="px-2 py-1.5 text-caption text-faint">
                    {t('agent.composer.candidates.empty')}
                  </span>
                ) : null}
                {candidates.items.map((candidate, index) => (
                  <button
                    key={candidate.id}
                    type="button"
                    data-candidate-id={candidate.id}
                    data-candidate-kind={candidate.kind}
                    aria-selected={candidates.activeIndex === index}
                    onMouseEnter={() => candidates.onHover(index)}
                    onMouseDown={(event) => event.preventDefault()}
                    onClick={() => candidates.onPick(index)}
                    className={cn(
                      'flex w-full min-w-0 flex-col gap-0.5 rounded-md px-2 py-2 text-left text-caption text-fg',
                      candidates.activeIndex === index && 'bg-control-surface-hover',
                    )}
                  >
                    <span className="flex w-full min-w-0 items-center gap-2">
                      <span className="min-w-0 flex-1 truncate font-medium">{candidate.label}</span>
                      <span className="shrink-0 text-label text-muted">
                        {candidate.kind === 'skill'
                          ? t('agent.composer.candidate.skill')
                          : t('agent.composer.candidate.model')}
                      </span>
                    </span>
                    {candidate.description ? (
                      <span className="w-full truncate text-label text-faint">
                        {candidate.description}
                      </span>
                    ) : null}
                  </button>
                ))}
              </div>
            ) : null}

            <button
              type="button"
              role="separator"
              aria-orientation="horizontal"
              aria-label={t('agent.composer.resize')}
              aria-valuemin={COMPOSER_MIN_HEIGHT}
              aria-valuemax={COMPOSER_MAX_HEIGHT}
              aria-valuenow={height}
              onPointerDown={onHandlePointerDown}
              onKeyDown={onResizeKey}
              className="group grid h-3 w-full cursor-ns-resize touch-none place-items-center rounded-none border-0 bg-transparent p-0 focus-visible:outline-none"
            >
              <span className="h-[3px] w-[30px] rounded-full bg-fg/10 transition-[width,background-color] duration-150 group-hover:w-[44px] group-hover:bg-fg/40 group-focus-visible:w-[44px] group-focus-visible:bg-fg/40 group-active:w-[44px] group-active:bg-fg/40" />
            </button>

            <textarea
              ref={ref}
              autoFocus={props.autoFocus}
              value={conversation.draft}
              onChange={(event) => {
                conversation.setDraft(event.target.value)
                onInput()
              }}
              onKeyDown={onKeyDown}
              onKeyDownCapture={candidates.onKeyDownCapture}
              placeholder={
                props.config
                  ? t(props.config.placeholderKey as MessageKey)
                  : t('agent.composer.placeholder')
              }
              aria-label={t('agent.composer.input')}
              style={{ height }}
              rows={1}
              className="thin-scrollbar max-h-[min(240px,34vh)] min-h-[60px] w-full resize-none overflow-x-hidden overflow-y-auto border-0 bg-transparent px-1 py-1 text-body leading-5 text-fg transition-[height] duration-[180ms] ease-out placeholder:text-faint focus:shadow-none focus-visible:outline-none!"
            />
          </div>

          {skillChips.length > 0 ? (
            <div
              data-agent-skill-chips
              role="list"
              aria-label={t('agent.control.skills')}
              className="flex min-w-0 flex-wrap items-center gap-1.5 px-1"
            >
              {skillChips.map((chip) => (
                <span
                  key={chip.id}
                  role="listitem"
                  data-skill-chip={chip.id}
                  data-skill-locked={chip.locked ? '' : undefined}
                  title={chip.locked ? t('agent.settings.defaultSkillNote') : chip.label}
                  className={cn(
                    'inline-flex min-w-0 max-w-full items-center gap-1 rounded-full py-0.5 pl-2 text-caption leading-5',
                    chip.locked
                      ? 'bg-control-surface pr-2 text-muted'
                      : 'bg-control-selected-bg pr-0.5 text-control-selected-fg',
                  )}
                >
                  {chip.locked ? <Lock className="size-3 shrink-0" aria-hidden="true" /> : null}
                  <span className="min-w-0 truncate">{chip.label}</span>
                  {chip.locked ? null : (
                    <button
                      type="button"
                      data-skill-remove={chip.id}
                      aria-label={`${t('agent.queue.remove')} ${chip.label}`}
                      title={`${t('agent.queue.remove')} ${chip.label}`}
                      onMouseDown={(event) => event.preventDefault()}
                      onClick={() => removeSkill(chip.id)}
                      className="grid size-5 shrink-0 place-items-center rounded-full border-0 bg-transparent p-0 text-current opacity-70 transition-opacity duration-[var(--motion-dur-fast)] ease-out hover:bg-control-surface-hover hover:opacity-100 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-[var(--bc-focus)]"
                    >
                      <X className="size-3" aria-hidden="true" />
                    </button>
                  )}
                </span>
              ))}
            </div>
          ) : null}

          <div className="flex min-w-0 items-center gap-2">
            <div className="flex min-w-0 flex-1 flex-nowrap items-center gap-1 overflow-hidden">
              <Dropdown
                side="top"
                trigger={
                  <button
                    type="button"
                    className="grid size-7 shrink-0 place-items-center rounded-full border-0 bg-control-surface p-0 text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out hover:bg-control-surface-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--bc-focus)] disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted disabled:hover:bg-control-surface-disabled disabled:hover:text-muted"
                    disabled={!conversation.connected}
                    aria-label={t('agent.composer.add')}
                    title={t('agent.composer.addTitle')}
                  >
                    <Plus className="size-4" aria-hidden="true" />
                  </button>
                }
              >
                <DropdownItem disabled>
                  <span className="inline-flex items-center gap-2">
                    <ImagePlus className="size-3.5" />
                    {t('agent.composer.menu.upload')}
                  </span>
                </DropdownItem>
                <DropdownItem disabled>
                  <span className="inline-flex items-center gap-2">
                    <FolderOpen className="size-3.5" />
                    {t('agent.composer.menu.assets')}
                  </span>
                </DropdownItem>
              </Dropdown>

              {props.controls}
            </div>

            <div className="flex min-w-max flex-none items-center justify-end gap-2">
              {showCount(conversation.draft, charLimit) ? (
                <span
                  className={cn(
                    'flex-none whitespace-nowrap text-label tabular-nums text-muted',
                    isOverLimit && 'font-semibold text-danger',
                  )}
                  title={
                    isOverLimit
                      ? t('agent.composer.count.over')
                      : t('agent.composer.count.title', { limit: charLimit ?? 0 })
                  }
                >
                  {t('agent.composer.count', {
                    used: conversation.draft.trim().length,
                    limit: charLimit ?? 0,
                  })}
                </span>
              ) : null}

              {props.config && controlEnabled(props.config, 'sendMode') ? (
                <button
                  type="button"
                  aria-label={`${t('agent.composer.sendMode.label')} · ${
                    conversation.sendMode === 'queue'
                      ? t('agent.composer.queue')
                      : t('agent.composer.interject')
                  }`}
                  title={t('agent.composer.sendMode.label')}
                  onClick={() =>
                    conversation.setSendMode(conversation.sendMode === 'queue' ? 'interject' : 'queue')
                  }
                  className="inline-flex size-7 shrink-0 items-center justify-center gap-1 rounded-md border-0 bg-transparent p-0 text-caption text-fg transition-colors duration-[var(--motion-dur-fast)] ease-out hover:bg-control-surface-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--bc-focus)]"
                >
                  {conversation.sendMode === 'queue' ? (
                    <ListOrdered className="size-4" aria-hidden="true" />
                  ) : (
                    <CornerUpLeft className="size-4" aria-hidden="true" />
                  )}
                </button>
              ) : null}

              {props.submitAccessory}

              {conversation.running ? (
                <button
                  type="button"
                  disabled={conversation.stopping || !conversation.canStop}
                  onClick={conversation.stopRun}
                  aria-label={t('agent.composer.stop')}
                  title={t('agent.composer.stopTitle')}
                  className="grid size-7 shrink-0 place-items-center rounded-full border border-line-subtle bg-transparent p-0 text-danger transition-colors duration-[var(--motion-dur-fast)] ease-out hover:border-danger hover:bg-danger-soft focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--bc-focus)] disabled:cursor-not-allowed disabled:text-muted disabled:hover:border-line-subtle disabled:hover:bg-transparent"
                >
                  {conversation.stopping ? (
                    <LoaderCircle className="size-3.5 animate-spin" aria-hidden="true" />
                  ) : (
                    <Square className="size-3" fill="currentColor" aria-hidden="true" />
                  )}
                </button>
              ) : null}

              <button
                type="button"
                disabled={submitDisabled}
                aria-busy={button.busy}
                aria-label={t(button.labelKey as MessageKey)}
                title={t(button.labelKey as MessageKey)}
                data-sending={conversation.sending || undefined}
                onClick={() => conversation.send(conversation.sendMode)}
                className="bc-send-btn grid size-8 shrink-0 place-items-center rounded-full border-0 bg-accent p-0 text-accent-fg shadow-button-primary outline-none transition-[background-color,color,transform] duration-[var(--motion-dur-fast)] ease-out hover:bg-accent-hover active:scale-90 active:bg-accent-active active:shadow-button-primary-active focus-visible:ring-2 focus-visible:ring-current/35 disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted disabled:shadow-none disabled:hover:bg-control-surface-disabled disabled:active:scale-100 disabled:active:bg-control-surface-disabled"
              >
                <ButtonIcon className={cn('size-4', button.busy && 'animate-spin')} aria-hidden="true" />
              </button>
            </div>
          </div>
        </div>
        </div>
      </div>
    </div>
  )
}
