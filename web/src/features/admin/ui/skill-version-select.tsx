import { useCallback, useId, useState } from 'react'
import { ChevronDown } from 'lucide-react'
import { useT } from '@/i18n/react'
import { useDismissOnOutside } from '@/shared/hooks/use-dismiss-on-outside'
import { Button } from '@/shared/ui/button'
import type { AdminSkillDetail } from '../model/types'
import { skillVersionChoices } from '../model/skill-curation-options'

export interface SkillVersionSelectProps {
  detail: AdminSkillDetail
  /** Concrete version id (or '' for the unpinned follow-current fallback). */
  value: string
  onChange: (versionId: string) => void
  ariaLabel: string
  placeholder?: string
  /** Stable name for data attributes and the outside-dismiss boundary. */
  name?: string
  disabled?: boolean
  className?: string
}

/**
 * Version dropdown fed by `getAdminSkill(id)` versions. Current version is
 * always offered; an empty versions list falls back to currentVersionId and
 * versionLabel. Never accepts free-typed version ids.
 */
export function SkillVersionSelect(props: SkillVersionSelectProps) {
  const t = useT()
  const autoName = useId()
  const selectName = props.name ?? autoName
  const [open, setOpen] = useState(false)
  const close = useCallback(() => setOpen(false), [])
  useDismissOnOutside({
    active: open,
    inside: `[data-version-select="${selectName}"]`,
    onDismiss: close,
  })

  const choices = skillVersionChoices(props.detail, props.value)
  const current = choices.find((choice) => choice.id === props.value) ?? null
  const label =
    current?.label || props.value || props.placeholder || t('admin.skillCuration.version.choose')

  return (
    <div className={props.className ?? 'relative'} data-version-select={selectName}>
      <div className="relative">
        <Button
          type="button"
          variant="outline"
          size="sm"
          data-version-select-trigger
          aria-haspopup="listbox"
          aria-expanded={open}
          aria-label={props.ariaLabel}
          disabled={props.disabled}
          className="w-full justify-between"
          onClick={() => setOpen((prev) => !prev)}
          onKeyDown={(event) => {
            if (event.key === 'Escape') setOpen(false)
          }}
        >
          <span className="truncate">{label}</span>
          <ChevronDown className="size-4 shrink-0" />
        </Button>

        {open ? (
          <div
            data-version-select-panel
            className="absolute left-0 top-full z-modal mt-1 flex min-w-52 flex-col gap-1 rounded-lg border border-line bg-raised p-1 shadow-lg"
            onKeyDown={(event) => {
              if (event.key === 'Escape') setOpen(false)
            }}
          >
            <ul role="listbox" aria-label={props.ariaLabel}>
              {choices.map((choice) => {
                const selected = choice.id === props.value
                const textLabel =
                  choice.label || t('admin.skillCuration.version.unpinned')
                return (
                  <li key={choice.id || '__unpinned__'}>
                    <button
                      type="button"
                      role="option"
                      aria-selected={selected}
                      data-version-option
                      data-version-id={choice.id}
                      className="flex min-h-8 w-full items-center justify-between gap-2 rounded-md px-2 py-1 text-left text-ui text-fg hover:bg-menu-item-hover focus-visible:bg-menu-item-hover data-[selected=true]:bg-menu-item-selected"
                      data-selected={selected ? 'true' : 'false'}
                      onClick={() => {
                        props.onChange(choice.id)
                        setOpen(false)
                      }}
                    >
                      <span className="truncate">{textLabel}</span>
                      {choice.isCurrent ? (
                        <span className="shrink-0 text-caption text-muted">
                          {t('admin.skillCuration.version.current')}
                        </span>
                      ) : null}
                    </button>
                  </li>
                )
              })}
            </ul>
          </div>
        ) : null}
      </div>
    </div>
  )
}
