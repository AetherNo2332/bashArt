import { ArrowUp } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { InputBezel, PromptInput, PromptInputActions, PromptInputTextarea } from '@/shared/ui/prompt-input'
import { SpotlightSurface } from '@/shared/ui/spotlight-surface'
import type { HomeAgentEntry } from '../../hooks/use-home-agent-entry'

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
 * 着陆主输入区：极简双层倒角质感框（外层柔和发丝槽 + 内层微高光雾面）。
 * 视图只收 hooks 投影与入口回调；提交与登录门禁规则不在本文件。
 */
export function LandingHero({
  entry,
  greetingName,
}: {
  entry: HomeAgentEntry
  greetingName?: string
}) {
  const t = useT()
  const now = new Date()
  const weekdayKey = WEEKDAY_KEYS[now.getDay()] ?? 'creation.home.weekday.0'
  const greetingKey = greetingKeyForNow(now)
  const trimmedName = greetingName?.trim() ?? ''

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
            value={entry.draft}
            onValueChange={entry.setDraft}
            onSubmit={() => {
              if (entry.canSend) void entry.submit()
            }}
            className="w-full p-4"
          >
            <PromptInputTextarea
              placeholder={t('creation.home.inputPlaceholder')}
              rows={2}
              aria-label={t('creation.home.inputPlaceholder')}
              className="min-h-16 px-1.5 py-1 text-heading leading-relaxed text-fg placeholder:text-faint"
            />

            <PromptInputActions className="mt-2 flex flex-wrap items-center justify-end gap-2 pt-1">
              <Button
                variant={entry.canSend ? 'default' : 'outline'}
                size="icon-sm"
                disabled={!entry.canSend}
                aria-label={t('creation.home.send')}
                title={t('creation.home.send')}
                className={cn(
                  'size-8 rounded-lg transition-colors',
                  entry.canSend ? 'bg-accent text-accent-fg' : 'border-line bg-sunken text-muted',
                )}
                onClick={() => {
                  void entry.submit()
                }}
              >
                <ArrowUp className="size-3.5" />
              </Button>
            </PromptInputActions>
          </PromptInput>
        </InputBezel>
      </SpotlightSurface>
    </section>
  )
}
