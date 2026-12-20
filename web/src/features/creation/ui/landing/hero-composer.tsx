import { ArrowUp } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { PromptInput, PromptInputActions, PromptInputTextarea } from '@/shared/ui/prompt-input'
import { Select } from '@/shared/ui/select'
import { SpotlightSurface } from '@/shared/ui/spotlight-surface'
import type { ComposerState } from '../../hooks/use-composer'
import type { CreationSessionApi } from '../../hooks/use-creation-session'
import type { CreationPorts } from '../../model/ports'
import { canSubmitDraft } from '../../model/session'
import type { CreationMode } from '../../model/types'

const MODE_OPTIONS: { value: CreationMode; labelKey: Parameters<ReturnType<typeof useT>>[0] }[] = [
  { value: 'image', labelKey: 'creation.mode.image' },
  { value: 'video', labelKey: 'creation.mode.video' },
  { value: 'text', labelKey: 'creation.mode.text' },
  { value: 'agent', labelKey: 'creation.mode.agent' },
]

const WEEKDAY_KEYS = [
  'creation.home.weekday.0',
  'creation.home.weekday.1',
  'creation.home.weekday.2',
  'creation.home.weekday.3',
  'creation.home.weekday.4',
  'creation.home.weekday.5',
  'creation.home.weekday.6',
] as const

function greetingKeyForHour(hour: number) {
  if (hour >= 5 && hour < 12) return 'creation.home.greetingMorning' as const
  if (hour >= 12 && hour < 18) return 'creation.home.greetingAfternoon' as const
  if (hour >= 18 && hour < 22) return 'creation.home.greetingEvening' as const
  return 'creation.home.greetingLateNight' as const
}

/**
 * 着陆主输入区：极简双层倒角质感框（外层柔和发丝槽 + 内层微高光雾面）+ 紧凑工具栏。
 * 视图只收 hooks 投影与端口结果；提交与取数规则不在本文件。
 */
export function LandingHero({
  ports,
  session,
  composer,
  greetingName,
}: {
  ports: CreationPorts
  session: CreationSessionApi
  composer: ComposerState
  greetingName?: string
}) {
  const t = useT()
  const now = new Date()
  const weekdayKey = WEEKDAY_KEYS[now.getDay()] ?? 'creation.home.weekday.0'
  const greetingKey = greetingKeyForHour(now.getHours())
  const trimmedName = greetingName?.trim() ?? ''
  // 发送按钮只由草稿决定是否可点；端口不可用时的拒绝由 use-creation-session.submit 负责。
  const canSend = canSubmitDraft(session.draft)

  return (
    <section className="mx-auto flex w-full max-w-[720px] flex-col items-center px-4 pb-8 pt-16 sm:pt-24">
      <div className="mb-10 flex w-full flex-col items-center gap-2 text-center sm:mb-12">
        <h1 className="v0-home-greeting v0-home-greeting-accent w-full break-words text-display leading-tight tracking-[-0.02em] text-fg">
          {t(greetingKey, {
            weekday: t(weekdayKey),
            name: trimmedName || t('creation.home.greetingFriend'),
          })}
        </h1>
        <p className="text-body text-muted">{t('creation.home.subtitle')}</p>
      </div>

      <SpotlightSurface className="w-full rounded-[20px]">
        <div className="w-full rounded-[20px] border border-line-subtle bg-surface p-[4px] shadow-[var(--bc-overlay-shadow)] transition-colors duration-[var(--motion-dur-fast)] ease-out-soft focus-within:border-line-strong motion-reduce:transition-none">
          <PromptInput
            value={session.draft}
            onValueChange={session.setDraft}
            onSubmit={() => {
              if (canSend) void session.submit()
            }}
            className="w-full rounded-[16px] border border-line bg-raised p-4 shadow-[var(--bc-inset)]"
          >
            <PromptInputTextarea
              placeholder={t('creation.home.inputPlaceholder')}
              rows={2}
              aria-label={t('creation.home.inputPlaceholder')}
              className="min-h-16 px-1.5 py-1 text-heading leading-relaxed text-fg placeholder:text-faint"
            />

            <PromptInputActions className="mt-2 flex flex-wrap items-center justify-between gap-2 pt-1">
              <div className="flex flex-wrap items-center gap-1">
                {composer.modes.length > 0 ? (
                  <span data-hero-mode>
                    <Select
                      className="h-7 w-auto border-0 bg-transparent px-2 text-caption font-medium text-muted shadow-none hover:bg-surface-hover hover:text-fg"
                      value={composer.mode}
                      onValueChange={(value) => composer.setMode(value as CreationMode)}
                      options={MODE_OPTIONS.filter((option) => composer.modes.includes(option.value)).map((option) => ({
                        value: option.value,
                        label: t(option.labelKey),
                      }))}
                      aria-label={t('creation.composer.mode')}
                    />
                  </span>
                ) : null}
                {composer.models.length > 0 ? (
                  <span data-hero-model>
                    <Select
                      className="h-7 w-auto border-0 bg-transparent px-2 text-caption text-faint shadow-none"
                      value={composer.modelId ?? undefined}
                      onValueChange={(value) => composer.setModelId(value)}
                      placeholder={t('creation.model.placeholder')}
                      options={composer.models.map((model) => ({ value: model.id, label: model.label }))}
                      aria-label={t('creation.model.placeholder')}
                    />
                  </span>
                ) : null}
              </div>

              <div className="flex items-center gap-1.5">
                <Button
                  variant={canSend ? 'default' : 'outline'}
                  size="icon-sm"
                  disabled={!canSend}
                  aria-label={t('creation.action.send')}
                  title={t('creation.action.send')}
                  className={cn(
                    'size-8 rounded-lg transition-colors',
                    canSend ? 'bg-accent text-accent-fg' : 'border-line bg-sunken text-muted',
                  )}
                  onClick={() => {
                    void session.submit()
                  }}
                >
                  <ArrowUp className="size-3.5" />
                </Button>
              </div>
            </PromptInputActions>
          </PromptInput>
        </div>
      </SpotlightSurface>

      {!ports.available ? (
        <p className="mt-4 max-w-md text-center text-caption leading-[var(--lh-body)] text-faint">
          {t('creation.generation.unavailableHint')}
        </p>
      ) : null}
    </section>
  )
}
