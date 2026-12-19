import { BookOpenText, Clapperboard, FileText, Film, Plus, Sparkles } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'

const STEPS = [
  {
    icon: BookOpenText,
    titleKey: 'drama.list.pipeline.step1.title',
    descKey: 'drama.list.pipeline.step1.desc',
  },
  {
    icon: FileText,
    titleKey: 'drama.list.pipeline.step2.title',
    descKey: 'drama.list.pipeline.step2.desc',
  },
  {
    icon: Sparkles,
    titleKey: 'drama.list.pipeline.step3.title',
    descKey: 'drama.list.pipeline.step3.desc',
  },
  {
    icon: Film,
    titleKey: 'drama.list.pipeline.step4.title',
    descKey: 'drama.list.pipeline.step4.desc',
  },
  {
    icon: Clapperboard,
    titleKey: 'drama.list.pipeline.step5.title',
    descKey: 'drama.list.pipeline.step5.desc',
  },
] as const

interface CollectionEmptyProps {
  disabled: boolean
  onPaste?: () => void
}

export function CollectionEmpty({ disabled, onPaste }: CollectionEmptyProps) {
  const t = useT()

  return (
    <div className="bc-drama-drop flex min-h-[28rem] flex-1 flex-col items-center justify-center gap-5 rounded-2xl border border-dashed border-line-strong px-6 py-12 text-center">
      <span className="grid size-[72px] place-items-center rounded-2xl bg-raised text-fg shadow-md">
        <BookOpenText aria-hidden className="size-7" />
      </span>
      <div className="flex max-w-[560px] flex-col gap-2">
        <h2 className="text-title font-semibold text-fg">{t('drama.list.empty.title')}</h2>
        <p className="text-ui leading-[var(--lh-body)] text-muted">
          {t('drama.list.empty.hint')}
        </p>
      </div>
      <Button variant="default" size="lg" disabled={disabled} onClick={() => onPaste?.()}>
        <Plus />
        {t('drama.list.action.new')}
      </Button>
      <div className="flex flex-wrap items-center justify-center gap-2">
        {STEPS.map((step, index) => (
          <span
            key={step.titleKey}
            title={t(step.descKey)}
            className="inline-flex h-8 items-center gap-2 rounded-full border border-line bg-surface pl-2 pr-4 text-label text-muted"
          >
            <span className="grid size-5 place-items-center rounded-full bg-control-selected-bg text-label font-semibold tabular-nums text-fg">
              {index + 1}
            </span>
            <step.icon aria-hidden className="size-3.5 text-faint" />
            {t(step.titleKey)}
          </span>
        ))}
      </div>
    </div>
  )
}
