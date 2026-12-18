import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Popover } from '@/shared/ui/popover'
import { Select } from '@/shared/ui/select'
import { ComposerBlock } from './composer-block'
import type {
  EcommerceLanguageOption,
  EcommercePlatformOption,
  EcommerceRegionOption,
} from '../model/types'

function MultiToggle(props: {
  label: string
  selected: string[]
  options: ReadonlyArray<{ id: string; label: string }>
  disabled: boolean
  onToggle: (id: string) => void
}) {
  const { label, selected, options, disabled, onToggle } = props
  return (
    <Popover
      trigger={
        <Button variant="outline" size="md" disabled={disabled} className="w-full justify-between">
          <span className="truncate">{selected.length > 0 ? `${label} · ${selected.length}` : label}</span>
        </Button>
      }
    >
      <div className="flex max-h-64 flex-col gap-1 overflow-y-auto">
        {options.map((option) => {
          const active = selected.includes(option.id)
          return (
            <button
              key={option.id}
              type="button"
              aria-pressed={active}
              disabled={disabled}
              onClick={() => onToggle(option.id)}
              className={
                active
                  ? 'flex min-h-9 items-center rounded-md bg-control-selected-bg px-3 text-ui text-fg disabled:cursor-not-allowed'
                  : 'flex min-h-9 items-center rounded-md px-3 text-ui text-muted hover:bg-line-subtle disabled:cursor-not-allowed disabled:hover:bg-transparent'
              }
            >
              {option.label}
            </button>
          )
        })}
      </div>
    </Popover>
  )
}

/** 投放平台 / 语言 / 地区选择器；目录缺失时空态 + 可筛外壳，不把目录硬编码为业务真源。 */
export function MarketSection(props: {
  platforms: EcommercePlatformOption[]
  languages: EcommerceLanguageOption[]
  regions: EcommerceRegionOption[]
  selectedPlatforms: string[]
  languageId: string | null
  selectedRegions: string[]
  unavailable: boolean
  onTogglePlatform: (id: string) => void
  onLanguage: (id: string | null) => void
  onToggleRegion: (id: string) => void
}) {
  const t = useT()
  const {
    platforms,
    languages,
    regions,
    selectedPlatforms,
    languageId,
    selectedRegions,
    unavailable,
    onTogglePlatform,
    onLanguage,
    onToggleRegion,
  } = props

  if (platforms.length === 0 && languages.length === 0 && regions.length === 0) {
    return (
      <ComposerBlock title={t('ecommerce.market.label')}>
        <p className="text-caption text-muted">{t('ecommerce.market.emptyCatalog')}</p>
      </ComposerBlock>
    )
  }

  return (
    <ComposerBlock title={t('ecommerce.market.label')}>
      <div className="flex flex-col gap-2">
        <MultiToggle
          label={t('ecommerce.market.platforms')}
          selected={selectedPlatforms}
          options={platforms}
          disabled={unavailable}
          onToggle={onTogglePlatform}
        />
        <Select
          aria-label={t('ecommerce.market.language')}
          value={languageId ?? undefined}
          placeholder={t('ecommerce.market.languagePlaceholder')}
          disabled={unavailable}
          options={languages.map((language) => ({ value: language.id, label: language.label }))}
          onValueChange={(value) => onLanguage(value)}
        />
        <MultiToggle
          label={t('ecommerce.market.regions')}
          selected={selectedRegions}
          options={regions}
          disabled={unavailable}
          onToggle={onToggleRegion}
        />
      </div>
    </ComposerBlock>
  )
}
