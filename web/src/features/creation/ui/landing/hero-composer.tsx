import { ArrowUp, Clapperboard, FileText, Image as ImageIcon, RefreshCw, Sparkles } from 'lucide-react'
import { m, useReducedMotion } from 'motion/react'
import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { motionTokens } from '@/shared/ui/motion-tokens'
import { PromptInput, PromptInputActions, PromptInputTextarea } from '@/shared/ui/prompt-input'
import { Select } from '@/shared/ui/select'
import { SpotlightSurface } from '@/shared/ui/spotlight-surface'
import { TextureButton } from '@/shared/ui/texture-button'
import { TextureCard } from '@/shared/ui/texture-card'
import type { ComposerState } from '../../hooks/use-composer'
import type { CreationSessionApi } from '../../hooks/use-creation-session'
import type { CreationPorts } from '../../model/ports'
import { rotateSuggestions } from '../../model/catalog'
import { canSubmitDraft } from '../../model/session'
import type { CreationMode } from '../../model/types'

const MODE_OPTIONS: { value: CreationMode; labelKey: Parameters<ReturnType<typeof useT>>[0] }[] = [
  { value: 'image', labelKey: 'creation.mode.image' },
  { value: 'video', labelKey: 'creation.mode.video' },
  { value: 'text', labelKey: 'creation.mode.text' },
  { value: 'agent', labelKey: 'creation.mode.agent' },
]

const SUGGESTION_ICONS = [Clapperboard, ImageIcon, Sparkles, FileText] as const

/**
 * 着陆主输入区：对齐 legacy V0HomeLaunchpad（TextureCard 四层发丝框 + 紧凑工具栏 + TextureButton 快捷胶囊）。
 * 视图只收 hooks 投影与端口结果；提交与取数规则不在本文件。
 */
export function LandingHero({
  ports,
  session,
  composer,
}: {
  ports: CreationPorts
  session: CreationSessionApi
  composer: ComposerState
}) {
  const t = useT()
  const reducedMotion = useReducedMotion()
  const [suggestionBatch, setSuggestionBatch] = useState(0)

  const suggestionKeys = [
    'creation.suggestion.1',
    'creation.suggestion.2',
    'creation.suggestion.3',
    'creation.suggestion.4',
    'creation.suggestion.5',
    'creation.suggestion.6',
    'creation.suggestion.7',
    'creation.suggestion.8',
  ] as const
  const todayKey = new Date().toISOString().slice(0, 10)
  const suggestions = rotateSuggestions(
    suggestionKeys.map((key) => t(key)),
    todayKey,
    4,
    suggestionBatch * 4,
  )
  // 发送按钮只由草稿决定是否可点；端口不可用时的拒绝由 use-creation-session.submit 负责。
  const canSend = canSubmitDraft(session.draft)

  return (
    <section className="mx-auto flex w-full max-w-[720px] flex-col items-center px-4 pb-8 pt-16 sm:pt-24">
      <div className="mb-10 flex w-full flex-col items-center gap-2 text-center sm:mb-12">
        <h1 className="v0-home-greeting w-full break-words text-display font-semibold leading-tight tracking-[-0.025em] text-fg">
          {t('creation.home.greeting')}
        </h1>
        <p className="text-body text-muted">{t('creation.home.subtitle')}</p>
      </div>

      <SpotlightSurface className="w-full rounded-[24px]">
        <TextureCard className="v0-home-prompt w-full transition-shadow focus-within:ring-1 focus-within:ring-line-strong motion-reduce:transition-none">
        <PromptInput
          value={session.draft}
          onValueChange={session.setDraft}
          onSubmit={() => {
            if (canSend) void session.submit()
          }}
          className="w-full rounded-[20px] border-0 bg-transparent p-3 shadow-none"
        >
          <PromptInputTextarea
            placeholder={t('creation.home.inputPlaceholder')}
            rows={2}
            aria-label={t('creation.home.inputPlaceholder')}
            className="min-h-14 px-1.5 py-1 text-heading leading-relaxed text-fg placeholder:text-faint"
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
                  'size-7 rounded-lg transition-colors',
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
        </TextureCard>
      </SpotlightSurface>

      <div className="mt-5 flex flex-wrap items-center justify-center gap-2.5">
        {suggestions.map((suggestion, index) => {
          const Icon = SUGGESTION_ICONS[index % SUGGESTION_ICONS.length]!
          return (
            <m.span
              key={suggestion}
              className="inline-flex"
              initial={reducedMotion ? false : { opacity: 0, y: 4 }}
              animate={{ opacity: 1, y: 0 }}
              transition={{
                duration: reducedMotion ? 0 : motionTokens.duration.state,
                delay: reducedMotion ? 0 : index * 0.035,
                ease: motionTokens.easing.enter,
              }}
            >
              <TextureButton
                variant="secondary"
                className="h-10 w-auto text-muted hover:text-fg"
                innerClassName="gap-2 px-3.5 text-body font-medium"
                onClick={() => session.setDraft(suggestion)}
              >
                <Icon aria-hidden className="size-4 text-faint" />
                <span>{suggestion}</span>
              </TextureButton>
            </m.span>
          )
        })}
        <m.span
          className="inline-flex"
          initial={reducedMotion ? false : { opacity: 0, y: 4 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{
            duration: reducedMotion ? 0 : motionTokens.duration.state,
            delay: reducedMotion ? 0 : 4 * 0.035,
            ease: motionTokens.easing.enter,
          }}
        >
          <TextureButton
            variant="minimal"
            data-suggestions-refresh
            className="h-10 w-auto text-muted hover:text-fg"
            innerClassName="gap-1.5 px-3 text-caption font-medium"
            onClick={() => setSuggestionBatch((batch) => batch + 1)}
          >
            <RefreshCw aria-hidden className="size-3.5 text-faint" />
            <span>{t('creation.suggestions.refresh')}</span>
          </TextureButton>
        </m.span>
      </div>

      {!ports.available ? (
        <p className="mt-4 max-w-md text-center text-caption leading-[var(--lh-body)] text-faint">
          {t('creation.generation.unavailableHint')}
        </p>
      ) : null}
    </section>
  )
}
