import { Globe } from 'lucide-react'
import { LOCALE_LABELS, SUPPORTED_LOCALES } from '@/i18n'
import { useLocale, useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem, DropdownLabel } from '@/shared/ui/dropdown'

/**
 * 顶部语言菜单：仅列出当前支持的两种语言；切换经内核 changeLocale，不 reload。
 */
export function LanguageMenu({ align = 'end' }: { align?: 'start' | 'end' }) {
  const t = useT()
  const { locale, changeLocale } = useLocale()

  return (
    <Dropdown
      align={align}
      trigger={
        <Button variant="ghost" size="sm" aria-label={t('auth.common.languageLabel')}>
          <Globe className="size-4" />
          <span>{LOCALE_LABELS[locale]}</span>
        </Button>
      }
    >
      <DropdownLabel>{LOCALE_LABELS[locale]}</DropdownLabel>
      {SUPPORTED_LOCALES.map((option) => (
        <DropdownItem
          key={option}
          selected={option === locale}
          onSelect={() => changeLocale(option)}
        >
          {LOCALE_LABELS[option]}
        </DropdownItem>
      ))}
    </Dropdown>
  )
}
