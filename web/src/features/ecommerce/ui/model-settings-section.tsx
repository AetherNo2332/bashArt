import { useT } from '@/i18n/react'
import { InputNumber } from '@/shared/ui/input-number'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { ComposerBlock } from './composer-block'
import type {
  EcommerceClarityOption,
  EcommerceModelOption,
  EcommerceRatioOption,
} from '../model/types'
import { MAX_COUNT } from '../model/types'

/** 模型与生成参数：模型 / 比例 / 清晰度 / 张数 / 模特开关；目录缺失时 disabled。 */
export function ModelSettingsSection(props: {
  models: EcommerceModelOption[]
  ratios: EcommerceRatioOption[]
  clarities: EcommerceClarityOption[]
  modelId: string | null
  ratioId: string | null
  clarityId: string | null
  count: number
  modelPhotos: boolean
  unavailable: boolean
  onModel: (id: string | null) => void
  onRatio: (id: string | null) => void
  onClarity: (id: string | null) => void
  onCount: (value: number) => void
  onToggleModelPhotos: () => void
}) {
  const t = useT()
  const {
    models,
    ratios,
    clarities,
    modelId,
    ratioId,
    clarityId,
    count,
    modelPhotos,
    unavailable,
    onModel,
    onRatio,
    onClarity,
    onCount,
    onToggleModelPhotos,
  } = props

  return (
    <ComposerBlock title={t('ecommerce.spec.model')}>
      <div className="flex flex-col gap-2">
        <Select
          aria-label={t('ecommerce.spec.model')}
          value={modelId ?? undefined}
          placeholder={t('ecommerce.gap.catalog')}
          disabled={unavailable}
          options={models.map((model) => ({ value: model.id, label: model.label }))}
          onValueChange={(value) => onModel(value)}
        />
        <div className="grid grid-cols-2 gap-2">
          <Select
            aria-label={t('ecommerce.spec.ratio')}
            value={ratioId ?? undefined}
            placeholder={t('ecommerce.spec.ratio')}
            disabled={unavailable}
            options={ratios.map((ratio) => ({ value: ratio.id, label: ratio.label }))}
            onValueChange={(value) => onRatio(value)}
          />
          <Select
            aria-label={t('ecommerce.spec.clarity')}
            value={clarityId ?? undefined}
            placeholder={t('ecommerce.spec.clarity')}
            disabled={unavailable}
            options={clarities.map((clarity) => ({ value: clarity.id, label: clarity.label }))}
            onValueChange={(value) => onClarity(value)}
          />
        </div>
        <div className="flex items-center gap-3">
          <div className="flex flex-1 flex-col gap-1">
            <span className="text-caption text-muted">{t('ecommerce.spec.count')}</span>
            <InputNumber
              value={count}
              min={1}
              max={MAX_COUNT}
              disabled={unavailable}
              onChange={(value) => onCount(value ?? 1)}
            />
          </div>
          <label className="flex items-center gap-2 pt-4">
            <Switch checked={modelPhotos} disabled={unavailable} onCheckedChange={onToggleModelPhotos} />
            <span className="text-caption text-fg">{t('ecommerce.spec.modelPhotos')}</span>
          </label>
        </div>
        <p className="text-caption text-faint">{t('ecommerce.spec.countMax', { max: MAX_COUNT })}</p>
      </div>
    </ComposerBlock>
  )
}
