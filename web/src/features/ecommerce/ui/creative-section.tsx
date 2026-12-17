import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Select } from '@/shared/ui/select'
import { ComposerBlock } from './composer-block'
import type {
  EcommerceCreativeGroup,
  EcommerceCreativeOption,
  EcommerceCreativeOptions,
} from '../model/types'
import { CREATIVE_GROUPS } from '../model/types'

const GROUP_KEYS: Record<EcommerceCreativeGroup, MessageKey> = {
  tone: 'ecommerce.creative.tone',
  fontStyle: 'ecommerce.creative.fontStyle',
  colorRhythm: 'ecommerce.creative.colorRhythm',
  infoDensity: 'ecommerce.creative.infoDensity',
  layout: 'ecommerce.creative.layout',
}

/** 文案与视觉创意项：调性 / 字体 / 色彩节奏 / 信息密度 / 版式。 */
export function CreativeSection(props: {
  options: EcommerceCreativeOption[]
  creative: EcommerceCreativeOptions
  unavailable: boolean
  onCreative: (group: EcommerceCreativeGroup, value: string | null) => void
}) {
  const t = useT()
  const { options, creative, unavailable, onCreative } = props

  return (
    <ComposerBlock title={t('ecommerce.creative.label')}>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        {CREATIVE_GROUPS.map((group) => {
          const groupOptions = options.filter((option) => option.group === group)
          return (
            <Select
              key={group}
              aria-label={t(GROUP_KEYS[group]!)}
              value={creative[group] ?? undefined}
              placeholder={t(GROUP_KEYS[group]!)}
              disabled={unavailable}
              options={groupOptions.map((option) => ({ value: option.id, label: option.label }))}
              onValueChange={(value) => onCreative(group, value)}
            />
          )
        })}
      </div>
    </ComposerBlock>
  )
}
