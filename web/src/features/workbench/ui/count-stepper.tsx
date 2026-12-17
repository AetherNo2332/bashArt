import { useT } from '@/i18n/react'
import { Segmented } from '@/shared/ui/segmented'
import { MAX_COUNT, STEPPER_OPTIONS } from '../model/types'
import type { WorkbenchKind } from '../model/types'

interface CountStepperProps {
  kind: WorkbenchKind
  count: number
  unavailable: boolean
  onChange: (value: number) => void
}

/** 生成数量：四档步进，上限按壳夹取（图片 12 / 视频 8）。 */
export function CountStepper({ kind, count, unavailable, onChange }: CountStepperProps) {
  const t = useT()
  const options = STEPPER_OPTIONS.filter((option) => option <= MAX_COUNT[kind])

  return (
    <section className="flex flex-col gap-2">
      <div className="flex items-center justify-between">
        <span className="text-label uppercase tracking-[var(--ls-caps)] text-faint">
          {t('workbench.count.label')}
        </span>
        <span className="text-caption text-faint">
          {t('workbench.count.max', { max: MAX_COUNT[kind] })}
        </span>
      </div>
      <Segmented
        aria-label={t('workbench.count.label')}
        options={options.map((option) => ({
          value: String(option),
          label: String(option),
          disabled: unavailable,
        }))}
        value={String(count)}
        onValueChange={(value) => onChange(Number(value))}
      />
    </section>
  )
}
