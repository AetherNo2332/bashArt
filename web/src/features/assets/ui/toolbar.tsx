import { MoreHorizontal, Search, Upload } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import {
  Dropdown,
  DropdownItem,
  DropdownLabel,
  DropdownSeparator,
} from '@/shared/ui/dropdown'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import { Switch } from '@/shared/ui/switch'
import type { AssetDensity } from '../model/types'
import { DENSITY_TIERS } from '../model/density'
import { ASSET_LABEL_KEYS } from './asset-labels'

export interface ToolbarProps {
  keyword: string
  onKeyword: (value: string) => void
  density: AssetDensity
  onDensity: (density: AssetDensity) => void
  batchSelect: boolean
  onToggleBatchSelect: (next: boolean) => void
  available: boolean
  selectionCount: number
  onNew: () => void
  onBatchUpload: () => void
  onArk: () => void
  onExportAll: () => void
  onExportSelected: () => void
  onImportZip: () => void
  onUploadModel3d: () => void
}

/** 素材库工具条：新建 / 批量上传 / ARK / 更多 + 搜索 / 密度 / 批量选择开关。 */
export function Toolbar(props: ToolbarProps) {
  const t = useT()
  const {
    keyword,
    onKeyword,
    density,
    onDensity,
    batchSelect,
    onToggleBatchSelect,
    available,
    selectionCount,
    onNew,
    onBatchUpload,
    onArk,
    onExportAll,
    onExportSelected,
    onImportZip,
    onUploadModel3d,
  } = props

  const densityOptions = DENSITY_TIERS.map((tier) => ({
    value: tier.id,
    label: t(ASSET_LABEL_KEYS.density[tier.id]),
  }))

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button variant="default" size="sm" disabled={!available} onClick={onNew}>
        {t('assets.toolbar.new')}
      </Button>
      <Button variant="outline" size="sm" disabled={!available} onClick={onBatchUpload}>
        <Upload />
        {t('assets.toolbar.batchUpload')}
      </Button>
      <Button variant="outline" size="sm" disabled={!available} onClick={onArk}>
        {t('assets.toolbar.ark')}
      </Button>
      <Dropdown
        trigger={
          <Button variant="ghost" size="sm" disabled={!available} aria-label={t('assets.toolbar.more')}>
            <MoreHorizontal />
            {t('assets.toolbar.more')}
          </Button>
        }
        align="start"
      >
        <DropdownLabel>{t('assets.toolbar.more')}</DropdownLabel>
        <DropdownItem disabled={!available} onSelect={onExportAll}>
          {t('assets.more.exportAll')}
        </DropdownItem>
        <DropdownItem disabled={!available || selectionCount === 0} onSelect={onExportSelected}>
          {t('assets.more.exportSelected')}
        </DropdownItem>
        <DropdownSeparator />
        <DropdownItem disabled={!available} onSelect={onImportZip}>
          {t('assets.more.importZip')}
        </DropdownItem>
        <DropdownItem disabled={!available} onSelect={onUploadModel3d}>
          {t('assets.more.uploadModel3d')}
        </DropdownItem>
        <DropdownSeparator />
        <p className="px-3 py-2 text-caption text-faint">{t('assets.more.gap')}</p>
      </Dropdown>

      <div className="ml-auto flex items-center gap-2">
        <div className="relative">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-faint" />
          <Input
            value={keyword}
            onChange={(event) => onKeyword(event.target.value)}
            placeholder={t('assets.toolbar.searchPlaceholder')}
            aria-label={t('assets.toolbar.searchPlaceholder')}
            className="pl-8"
          />
        </div>
        <Segmented
          value={density}
          onValueChange={(value) => onDensity(value as AssetDensity)}
          options={densityOptions}
          aria-label={t('assets.toolbar.density')}
        />
        <label className="flex items-center gap-2 text-caption text-muted">
          <Switch checked={batchSelect} onCheckedChange={onToggleBatchSelect} disabled={!available} />
          {t('assets.toolbar.batchSelect')}
        </label>
      </div>
    </div>
  )
}
