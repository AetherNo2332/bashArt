import { useT } from '@/i18n/react'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import type { WorkbenchModelOption, WorkbenchSpecOption } from '../model/types'

interface SpecControlsProps {
  models: WorkbenchModelOption[]
  specs: WorkbenchSpecOption[]
  modelId: string | null
  specId: string | null
  audio: boolean
  watermark: boolean
  unavailable: boolean
  onModel: (id: string | null) => void
  onSpec: (id: string | null) => void
  onAudio: () => void
  onWatermark: () => void
}

/** 模型与规格选择：模型 / 规格下拉 + 生成音频 / 水印开关。 */
export function SpecControls({
  models,
  specs,
  modelId,
  specId,
  audio,
  watermark,
  unavailable,
  onModel,
  onSpec,
  onAudio,
  onWatermark,
}: SpecControlsProps) {
  const t = useT()

  return (
    <section className="flex flex-col gap-3">
      <div className="grid grid-cols-2 gap-3">
        <div className="flex flex-col gap-1.5">
          <span className="text-label text-muted">{t('workbench.spec.model')}</span>
          <Select
            aria-label={t('workbench.spec.model')}
            placeholder={t('workbench.spec.model')}
            disabled={unavailable}
            value={modelId ?? undefined}
            onValueChange={(value) => onModel(value || null)}
            options={models.map((model) => ({ value: model.id, label: model.label }))}
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <span className="text-label text-muted">{t('workbench.spec.specification')}</span>
          <Select
            aria-label={t('workbench.spec.specification')}
            placeholder={t('workbench.spec.specification')}
            disabled={unavailable}
            value={specId ?? undefined}
            onValueChange={(value) => onSpec(value || null)}
            options={specs.map((spec) => ({ value: spec.id, label: spec.label }))}
          />
        </div>
      </div>

      <div className="flex items-center justify-between rounded-lg border border-line-subtle bg-surface px-3 py-2">
        <span className="text-ui text-fg">{t('workbench.spec.audio')}</span>
        <Switch checked={audio} disabled={unavailable} onCheckedChange={onAudio} />
      </div>
      <div className="flex items-center justify-between rounded-lg border border-line-subtle bg-surface px-3 py-2">
        <span className="text-ui text-fg">{t('workbench.spec.watermark')}</span>
        <Switch checked={watermark} disabled={unavailable} onCheckedChange={onWatermark} />
      </div>
    </section>
  )
}
