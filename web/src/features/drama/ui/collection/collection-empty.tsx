import { BookOpenText, ClipboardPaste, Plus } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'

const STEPS = [
  {
    titleKey: 'drama.list.pipeline.step1.title',
    descKey: 'drama.list.pipeline.step1.desc',
  },
  {
    titleKey: 'drama.list.pipeline.step2.title',
    descKey: 'drama.list.pipeline.step2.desc',
  },
  {
    titleKey: 'drama.list.pipeline.step3.title',
    descKey: 'drama.list.pipeline.step3.desc',
  },
  {
    titleKey: 'drama.list.pipeline.step4.title',
    descKey: 'drama.list.pipeline.step4.desc',
  },
  {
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
    <div className="bc-drama-drop flex min-h-[440px] flex-1 flex-col items-center justify-center gap-4 rounded-2xl border-[1.5px] border-dashed border-line-strong px-6 py-10 text-center">
      <span className="grid size-[72px] place-items-center rounded-2xl bg-surface text-accent shadow-md">
        <BookOpenText aria-hidden className="size-7" />
      </span>
      <div className="flex max-w-[560px] flex-col gap-1.5">
        <h2 className="text-title font-semibold text-fg">{t('drama.list.empty.title')}</h2>
        <p className="text-body leading-[1.7] text-muted">{t('drama.list.empty.hint')}</p>
      </div>
      <div className="flex flex-wrap items-center justify-center gap-2">
        <Button variant="default" size="lg" disabled={disabled} onClick={() => onPaste?.()}>
          <Plus />
          {t('drama.list.action.new')}
        </Button>
        <Button variant="outline" size="lg" disabled={disabled} onClick={() => onPaste?.()}>
          <ClipboardPaste />
          {t('drama.list.action.paste')}
        </Button>
      </div>
      <div className="flex flex-wrap items-center justify-center gap-2">
        {STEPS.map((step, index) => (
          <span
            key={step.titleKey}
            title={t(step.descKey)}
            className="inline-flex h-8 items-center gap-2 rounded-full border border-line bg-surface pl-2 pr-4 text-label text-muted"
          >
            <span className="grid size-5 place-items-center rounded-full bg-accent-soft text-label font-semibold tabular-nums text-accent">
              {index + 1}
            </span>
            {t(step.titleKey)}
          </span>
        ))}
      </div>
    </div>
  )
}
