import { useCallback, useId, useState } from 'react'
import { ChevronDown } from 'lucide-react'
import { useT } from '@/i18n/react'
import { useDismissOnOutside } from '@/shared/hooks/use-dismiss-on-outside'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { useAdminSkillSearch } from '../hooks/use-admin-skill-search'
import type { AdminPorts } from '../model/ports'
import type { SkillSearchOption } from '../model/skill-curation-options'
import { StatusBadge } from './controls/status-badge'

export interface SkillSearchPickerProps {
  ports: AdminPorts
  /** Selected skill id (controlled). */
  value: string
  onChange: (option: SkillSearchOption) => void
  /** Stable name for data attributes and the outside-dismiss boundary. */
  name?: string
  disabled?: boolean
  ariaLabel?: string
  placeholder?: string
  className?: string
}

/**
 * Event-driven skill search dropdown shared by the default-skill composer and
 * curation assignments. Opening the panel loads one catalog page; the search
 * button / Enter runs a keyword query through `ports.listSkills`. Results show
 * name, slug, versionLabel, status and id so operators never guess an id.
 */
export function SkillSearchPicker(props: SkillSearchPickerProps) {
  const t = useT()
  const autoName = useId()
  const pickerName = props.name ?? autoName
  const { keyword, setKeyword, options, total, phase, search, reset } = useAdminSkillSearch(
    props.ports,
  )
  const [open, setOpen] = useState(false)
  const [picked, setPicked] = useState<SkillSearchOption | null>(null)

  const close = useCallback(() => setOpen(false), [])
  useDismissOnOutside({
    active: open,
    inside: `[data-skill-picker="${pickerName}"]`,
    onDismiss: close,
  })

  const openPanel = () => {
    if (props.disabled) return
    reset()
    setOpen(true)
    void search('')
  }

  const handleSelect = (option: SkillSearchOption) => {
    setPicked(option)
    setOpen(false)
    props.onChange(option)
  }

  const hasValue = props.value.trim() !== ''
  const selected = picked && picked.id === props.value ? picked : null
  const triggerText = selected
    ? selected.name
    : hasValue
      ? props.value
      : (props.placeholder ?? t('admin.skillCuration.picker.choose'))

  return (
    <div
      className={props.className ?? 'relative'}
      data-skill-picker={pickerName}
      onKeyDown={(event) => {
        if (event.key === 'Escape' && open) {
          event.stopPropagation()
          setOpen(false)
        }
      }}
    >
      <div className="relative">
        <Button
          type="button"
          variant="outline"
          size="sm"
          data-skill-picker-trigger
          aria-haspopup="listbox"
          aria-expanded={open}
          aria-label={props.ariaLabel ?? t('admin.skillCuration.picker.label')}
          disabled={props.disabled}
          className="w-full justify-between"
          onClick={() => (open ? setOpen(false) : openPanel())}
        >
          <span className="flex min-w-0 items-center gap-2">
            <span className="truncate">{triggerText}</span>
            {selected && selected.versionLabel ? (
              <span className="shrink-0 text-caption text-muted">{selected.versionLabel}</span>
            ) : null}
          </span>
          <ChevronDown className="size-4 shrink-0" />
        </Button>

        {open ? (
          <div
            data-skill-picker-panel
            className="absolute left-0 top-full z-modal mt-1 flex w-[26rem] max-w-[85vw] flex-col gap-2 rounded-lg border border-line bg-raised p-3 shadow-lg"
          >
            <div className="flex items-center gap-2">
              <Input
                data-skill-search-input
                surface="sunken"
                value={keyword}
                placeholder={t('admin.skillCuration.picker.searchPlaceholder')}
                aria-label={t('admin.skillCuration.picker.searchLabel')}
                onChange={(event) => setKeyword(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === 'Enter') {
                    event.preventDefault()
                    void search(keyword)
                  }
                }}
              />
              <Button
                type="button"
                variant="outline"
                size="sm"
                data-skill-search-submit
                disabled={phase === 'loading'}
                onClick={() => void search(keyword)}
              >
                {t('admin.skillCuration.picker.search')}
              </Button>
            </div>

            {phase === 'loading' ? (
              <p data-skill-search-loading className="text-caption text-muted">
                {t('admin.skillCuration.picker.loading')}
              </p>
            ) : null}

            {phase === 'failed' ? (
              <Notice tone="danger">
                <span className="flex flex-wrap items-center gap-2">
                  <span data-skill-search-failed>
                    {t('admin.skillCuration.picker.failed')}
                  </span>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    data-skill-search-retry
                    onClick={() => void search(keyword)}
                  >
                    {t('admin.skillCuration.picker.retry')}
                  </Button>
                </span>
              </Notice>
            ) : null}

            {phase === 'ready' && options.length === 0 ? (
              <p data-skill-search-empty className="text-caption text-muted">
                {t('admin.skillCuration.picker.empty')}
              </p>
            ) : null}

            {options.length > 0 ? (
              <>
                <ul
                  role="listbox"
                  aria-label={t('admin.skillCuration.picker.searchLabel')}
                  className="flex max-h-64 flex-col gap-1 overflow-y-auto"
                >
                  {options.map((option) => (
                    <li key={option.id}>
                      <button
                        type="button"
                        role="option"
                        aria-selected={option.id === props.value}
                        data-skill-option
                        data-skill-id={option.id}
                        className="flex w-full flex-col gap-0.5 rounded-md px-2 py-1.5 text-left hover:bg-menu-item-hover focus-visible:bg-menu-item-hover"
                        onClick={() => handleSelect(option)}
                      >
                        <span className="flex items-center justify-between gap-2">
                          <span className="truncate text-ui text-fg">{option.name}</span>
                          {option.status ? <StatusBadge status={option.status} /> : null}
                        </span>
                        <span className="truncate font-mono text-caption text-muted">
                          {[option.slug || option.id, option.versionLabel, option.id]
                            .filter(Boolean)
                            .join(' · ')}
                        </span>
                      </button>
                    </li>
                  ))}
                </ul>
                {total > options.length ? (
                  <p className="text-caption text-muted">
                    {t('admin.skillCuration.picker.more', {
                      total,
                      shown: options.length,
                    })}
                  </p>
                ) : null}
              </>
            ) : null}
          </div>
        ) : null}
      </div>
    </div>
  )
}
