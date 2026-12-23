import { ArrowUp } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { InputBezel, PromptInput, PromptInputActions, PromptInputTextarea } from '@/shared/ui/prompt-input'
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

const GREETING_KEYS = {
  morning: [
    'creation.home.greetingMorning.1',
    'creation.home.greetingMorning.2',
    'creation.home.greetingMorning.3',
  ],
  afternoon: [
    'creation.home.greetingAfternoon.1',
    'creation.home.greetingAfternoon.2',
    'creation.home.greetingAfternoon.3',
  ],
  evening: [
    'creation.home.greetingEvening.1',
    'creation.home.greetingEvening.2',
    'creation.home.greetingEvening.3',
  ],
  lateNight: [
    'creation.home.greetingLateNight.1',
    'creation.home.greetingLateNight.2',
    'creation.home.greetingLateNight.3',
  ],
} as const

function greetingKeyForNow(now: Date) {
  const hour = now.getHours()
  const day = now.getDay()
  const bucket =
    hour >= 5 && hour < 12
      ? GREETING_KEYS.morning
      : hour >= 12 && hour < 18
        ? GREETING_KEYS.afternoon
        : hour >= 18 && hour < 22
          ? GREETING_KEYS.evening
          : GREETING_KEYS.lateNight
  return bucket[(day + hour) % bucket.length] ?? bucket[0]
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
  const greetingKey = greetingKeyForNow(now)
  const trimmedName = greetingName?.trim() ?? ''
  // 发送按钮只由草稿决定是否可点；端口不可用时的拒绝由 use-creation-session.submit 负责。
  const canSend = canSubmitDraft(session.draft)

  return (
    <section className="mx-auto flex w-full max-w-[720px] flex-col items-center px-4 pb-6 pt-12 sm:pt-16">
      <div className="mb-7 flex w-full flex-col items-center gap-2 text-center sm:mb-8">
        <h1 className="v0-home-greeting w-full break-words text-display font-semibold leading-tight tracking-[-0.025em] text-fg">
          <span>{t(greetingKey, { weekday: t(weekdayKey) })}</span>
          <span className="v0-home-greeting-accent font-normal">
            {trimmedName || t('creation.home.greetingFriend')}
          </span>
        </h1>
        <p className="text-body text-muted">{t('creation.home.subtitle')}</p>
      </div>

      <SpotlightSurface className="w-full rounded-shell">
        <InputBezel>
          <PromptInput
            value={session.draft}
            onValueChange={session.setDraft}
            onSubmit={() => {
              if (canSend) void session.submit()
            }}
            className="w-full p-4"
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
        </InputBezel>
      </SpotlightSurface>

      {!ports.available ? (
        <p className="mt-3 max-w-xl text-center text-caption leading-[var(--lh-body)] text-faint">
          {t('creation.generation.unavailableHint')}
        </p>
      ) : null}
    </section>
  )
}
