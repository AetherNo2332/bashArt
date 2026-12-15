import type { ComponentType } from 'react'
import { Check, Languages, Monitor, Moon, Sun } from 'lucide-react'
import { useTheme, type ThemeMode } from '@/app/providers/theme-provider'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import { Tooltip } from '@/shared/ui/tooltip'
import { LOCALE_LABELS, SUPPORTED_LOCALES, type MessageKey } from '@/i18n'
import { useLocale, useT } from '@/i18n/react'

type IconComponent = ComponentType<{ className?: string }>

const THEME_ITEMS: Array<{
  mode: ThemeMode
  icon: IconComponent
  labelKey: MessageKey
}> = [
  { mode: 'light', icon: Sun, labelKey: 'app.theme.light' },
  { mode: 'dark', icon: Moon, labelKey: 'app.theme.dark' },
  { mode: 'system', icon: Monitor, labelKey: 'app.theme.system' },
]

function ThemeIcon({ mode }: { mode: ThemeMode }) {
  const Icon = mode === 'light' ? Sun : mode === 'dark' ? Moon : Monitor
  return <Icon className="h-4 w-4" />
}

function ThemeControls() {
  const t = useT()
  const { mode, setTheme } = useTheme()

  return (
    <Tooltip label={t('app.theme.label')}>
      <Dropdown
        align="end"
        trigger={
          <Button variant="ghost" size="icon" aria-label={t('app.theme.label')}>
            <ThemeIcon mode={mode} />
          </Button>
        }
      >
        {THEME_ITEMS.map(({ mode: item, icon: Icon, labelKey }) => (
          <DropdownItem key={item} onSelect={() => setTheme(item)}>
            <span className="flex min-w-0 items-center gap-2">
              <Icon className="h-3.5 w-3.5 text-faint" />
              <span className="truncate">{t(labelKey)}</span>
              {item === mode ? <Check className="ml-auto h-3.5 w-3.5 text-accent" /> : null}
            </span>
          </DropdownItem>
        ))}
      </Dropdown>
    </Tooltip>
  )
}

function LanguageControls() {
  const t = useT()
  const { locale, changeLocale } = useLocale()

  return (
    <Tooltip label={t('app.language.label')}>
      <Dropdown
        align="end"
        trigger={
          <Button variant="ghost" size="icon" aria-label={t('app.language.label')}>
            <Languages className="h-4 w-4" />
          </Button>
        }
      >
        {SUPPORTED_LOCALES.map((item) => (
          <DropdownItem key={item} onSelect={() => void changeLocale(item)}>
            <span className="flex min-w-0 items-center gap-2">
              <span className="truncate">{LOCALE_LABELS[item]}</span>
              {item === locale ? <Check className="ml-auto h-3.5 w-3.5 text-accent" /> : null}
            </span>
          </DropdownItem>
        ))}
      </Dropdown>
    </Tooltip>
  )
}

/**
 * Product-level controls: the only place the theme and language switchers are
 * rendered. Injected into the canvas top bar via `headerActions`.
 *
 * Switching theme or locale never reloads the page or touches canvas state;
 * locale load failures keep the previous language (no fake success feedback).
 */
export function ProductControls() {
  return (
    <div className="flex shrink-0 items-center gap-1" role="group">
      <ThemeControls />
      <LanguageControls />
    </div>
  )
}
