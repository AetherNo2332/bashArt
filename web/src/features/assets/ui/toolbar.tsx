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
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import type { AssetCapabilityFlags } from '../model/ports'
import type { AssetDensity, AssetSort } from '../model/types'
import { ASSET_SORTS } from '../model/types'
import { DENSITY_TIERS } from '../model/density'
import { ASSET_LABEL_KEYS } from '../model/labels'

export interface ToolbarProps {
  keyword: string
  onKeyword: (value: string) => void
  density: AssetDensity
  onDensity: (density: AssetDensity) => void
  sort: AssetSort
  onSort: (sort: AssetSort) => void
  batchSelect: boolean
  onToggleBatchSelect: (next: boolean) => void
  available: boolean
  capabilities: AssetCapabilityFlags
  arkEnabled: boolean
  onNew: () => void
  onBatchUpload: () => void
  onArk: () => void
}

/**
 * 素材库工具条：新建 / 批量上传 / ARK / 更多 + 搜索 / 排序 / 密度 / 批量选择开关。
 * 真实接通的只有搜索、排序、密度与批量选择；未接后端动作（新建、批量上传字节、
 * ARK 外部服务、导入导出 / 3D）按能力轴 disabled 并带缺口说明，不出现可点无响应。
 */
export function Toolbar(props: ToolbarProps) {
  const t = useT()
  const {
    keyword,
    onKeyword,
    density,
    onDensity,
    sort,
    onSort,
    batchSelect,
    onToggleBatchSelect,
    available,
    capabilities,
    arkEnabled,
    onNew,
    onBatchUpload,
    onArk,
  } = props

  const densityOptions = DENSITY_TIERS.map((tier) => ({
    value: tier.id,
    label: t(ASSET_LABEL_KEYS.density[tier.id]),
  }))
  const sortOptions = ASSET_SORTS.map((value) => ({
    value,
    label: t(ASSET_LABEL_KEYS.sort[value]),
  }))

  const canNew = available && capabilities.edit
  const canBatch = available && capabilities.upload
  const canArk = available && arkEnabled
  const canFileOps = available && capabilities.fileOps

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        variant="default"
        size="sm"
        disabled={!canNew}
        title={canNew ? undefined : t('assets.form.gap')}
        onClick={onNew}
      >
        {t('assets.toolbar.new')}
      </Button>
      <Button
        variant="outline"
        size="sm"
        disabled={!canBatch}
        title={canBatch ? undefined : t('assets.batch.gap')}
        onClick={onBatchUpload}
      >
        <Upload />
        {t('assets.toolbar.batchUpload')}
      </Button>
      <Button
        variant="outline"
        size="sm"
        disabled={!canArk}
        title={canArk ? undefined : t('assets.ark.gap')}
        onClick={onArk}
      >
        {t('assets.toolbar.ark')}
      </Button>
      <Dropdown
        trigger={
          <Button
            variant="ghost"
            size="sm"
            disabled={!canFileOps}
            title={canFileOps ? undefined : t('assets.more.gap')}
            aria-label={t('assets.toolbar.more')}
          >
            <MoreHorizontal />
            {t('assets.toolbar.more')}
          </Button>
        }
        align="start"
      >
        <DropdownLabel>{t('assets.toolbar.more')}</DropdownLabel>
        <DropdownItem disabled>{t('assets.more.exportAll')}</DropdownItem>
        <DropdownItem disabled>{t('assets.more.exportSelected')}</DropdownItem>
        <DropdownSeparator />
        <DropdownItem disabled>{t('assets.more.importZip')}</DropdownItem>
        <DropdownItem disabled>{t('assets.more.uploadModel3d')}</DropdownItem>
        <DropdownSeparator />
        <p className="px-3 py-2 text-caption text-muted">{t('assets.more.gap')}</p>
      </Dropdown>

      <div className="ml-auto flex items-center gap-2">
        <div className="relative">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-faint" />
          <Input
            value={keyword}
            onChange={(event) => onKeyword(event.target.value)}
            placeholder={t('assets.toolbar.searchPlaceholder')}
            aria-label={t('assets.toolbar.searchPlaceholder')}
            disabled={!available}
            className="pl-8"
          />
        </div>
        <Select
          value={sort}
          onValueChange={(value) => onSort(value as AssetSort)}
          options={sortOptions}
          disabled={!available}
          aria-label={t('assets.toolbar.sort')}
        />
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
