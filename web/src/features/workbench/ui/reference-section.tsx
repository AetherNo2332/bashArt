import { Film, Frame, ImagePlus } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import type { WorkbenchSlot, WorkbenchSlotKind, WorkbenchSlotRef } from '../model/types'

interface ReferenceSectionProps {
  slots: WorkbenchSlot[]
  unavailable: boolean
  onPick: (slotKind: WorkbenchSlotKind, current: WorkbenchSlotRef[]) => void
}

const SLOT_ICONS: Record<WorkbenchSlotKind, typeof Frame> = {
  firstFrame: Frame,
  lastFrame: Film,
  reference: ImagePlus,
}

/** 参考素材：首帧 / 尾帧 / 参考槽位，从素材库选择（端口未接入时 disabled）。 */
export function ReferenceSection({ slots, unavailable, onPick }: ReferenceSectionProps) {
  const t = useT()

  const labelKey = (kind: WorkbenchSlotKind) =>
    kind === 'firstFrame'
      ? 'workbench.reference.slot.firstFrame'
      : kind === 'lastFrame'
        ? 'workbench.reference.slot.lastFrame'
        : 'workbench.reference.slot.reference'

  return (
    <section className="flex flex-col gap-2">
      <span className="text-label uppercase tracking-[var(--ls-caps)] text-faint">
        {t('workbench.reference.label')}
      </span>
      <div className="flex flex-col gap-2">
        {slots.map((slot) => {
          const Icon = SLOT_ICONS[slot.kind]
          return (
            <div
              key={slot.kind}
              className="flex items-center gap-3 rounded-lg border border-line-subtle bg-surface p-3"
            >
              <span className="inline-flex h-control-sm w-control-sm shrink-0 items-center justify-center rounded-md bg-control-surface text-muted">
                <Icon />
              </span>
              <div className="flex min-w-0 flex-1 flex-col gap-1">
                <span className="text-ui text-fg">{t(labelKey(slot.kind))}</span>
                {slot.refs.length === 0 ? (
                  <span className="text-caption text-faint">
                    {t('workbench.reference.emptySlot')}
                  </span>
                ) : (
                  <div className="flex flex-wrap gap-1.5">
                    {slot.refs.map((ref) => (
                      <span
                        key={ref.resourceId}
                        className="inline-flex max-w-40 items-center gap-1 rounded-md border border-tag-border bg-tag-bg px-2 py-0.5 text-caption text-tag-fg"
                      >
                        <span className="truncate">{ref.label}</span>
                      </span>
                    ))}
                  </div>
                )}
              </div>
              <Button
                variant="outline"
                size="sm"
                disabled={unavailable}
                onClick={() => onPick(slot.kind, slot.refs)}
              >
                <ImagePlus />
                {t('workbench.reference.chooseFromLibrary')}
              </Button>
            </div>
          )
        })}
      </div>
    </section>
  )
}
