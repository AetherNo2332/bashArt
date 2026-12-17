import { BookOpen, FileText, Clapperboard, Film, Sparkles } from 'lucide-react'
import type { DragEvent } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'

const STEPS = [
  { icon: BookOpen, titleKey: 'drama.list.pipeline.step1.title', descKey: 'drama.list.pipeline.step1.desc' },
  { icon: FileText, titleKey: 'drama.list.pipeline.step2.title', descKey: 'drama.list.pipeline.step2.desc' },
  { icon: Sparkles, titleKey: 'drama.list.pipeline.step3.title', descKey: 'drama.list.pipeline.step3.desc' },
  { icon: Film, titleKey: 'drama.list.pipeline.step4.title', descKey: 'drama.list.pipeline.step4.desc' },
  { icon: Clapperboard, titleKey: 'drama.list.pipeline.step5.title', descKey: 'drama.list.pipeline.step5.desc' },
] as const

interface CollectionEmptyProps {
  disabled: boolean
  onPaste?: () => void
  onUpload?: () => void
}

/** 空态：拖拽建档区 + 五步流水线引导。 */
export function CollectionEmpty({ disabled, onPaste, onUpload }: CollectionEmptyProps) {
  const t = useT()

  const onDrop = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault()
    if (disabled) return
    onUpload?.()
  }

  return (
    <div className="flex flex-col gap-6">
      <div
        className="flex flex-col items-center gap-3 rounded-2xl border border-dashed border-line-strong bg-sunken px-4 py-10 text-center"
        onDragOver={(event) => event.preventDefault()}
        onDrop={onDrop}
      >
        <p className="text-title font-semibold text-fg">{t('drama.list.hero.title')}</p>
        <p className="text-body text-muted">{t('drama.list.hero.dragHint')}</p>
        <div className="flex items-center gap-2">
          <Button variant="outline" disabled={disabled} onClick={() => onPaste?.()}>
            {t('drama.list.hero.paste')}
          </Button>
          <Button variant="default" disabled={disabled} onClick={() => onUpload?.()}>
            {t('drama.list.hero.file')}
          </Button>
        </div>
      </div>

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-5">
        {STEPS.map((step, index) => (
          <div
            key={step.titleKey}
            className="flex flex-col gap-2 rounded-lg border border-line-subtle bg-surface p-3"
          >
            <div className="flex items-center gap-2">
              <span className="inline-flex h-8 w-8 items-center justify-center rounded-md bg-control-surface text-muted">
                <step.icon />
              </span>
              <span className="text-caption font-medium text-faint">{index + 1}</span>
            </div>
            <p className="text-ui font-medium text-fg">{t(step.titleKey)}</p>
            <p className="text-caption leading-[var(--lh-body)] text-muted">{t(step.descKey)}</p>
          </div>
        ))}
      </div>

      <p className="text-center text-caption text-faint">{t('drama.list.empty.hint')}</p>
    </div>
  )
}
