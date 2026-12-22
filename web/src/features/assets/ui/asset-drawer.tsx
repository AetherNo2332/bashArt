import { Download, ShieldCheck, X } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Tag } from '@/shared/ui/tag'
import { factsSummary } from '../model/format'
import type { AssetItem } from '../model/types'
import { assetIcon } from './asset-icon'
import { ASSET_LABEL_KEYS } from '../model/labels'

export interface AssetDrawerProps {
  asset: AssetItem | null
  loading: boolean
  available: boolean
  /** 复制 / 下载是否已接真实文件动作；当前装配层为 false（诚实禁用 + 缺口说明）。 */
  fileOpsAvailable: boolean
  onClose: () => void
  onCopy: (asset: AssetItem) => void
  onDownload: (asset: AssetItem) => void
}

/** 素材档案抽屉：类型化预览、标签、方舟认证占位、规格 facts、所属项目、复制 / 下载。 */
export function AssetDrawer(props: AssetDrawerProps) {
  const t = useT()
  const { asset, loading, available, fileOpsAvailable, onClose, onCopy, onDownload } = props

  if (asset === null) return null
  const Icon = assetIcon(asset.kind)
  const facts = factsSummary(asset.facts)
  const unnamed = asset.name.trim() === ''
  const canFileOps = available && fileOpsAvailable

  return (
    <>
      <div className="fixed inset-0 z-overlay bg-overlay" onClick={onClose} />
      <aside className="fixed right-0 top-0 z-modal flex h-full w-80 flex-col gap-4 overflow-y-auto border-l border-line bg-elevated p-4">
        <header className="flex items-center justify-between">
          <h2 className="text-heading font-semibold text-fg">{t('assets.drawer.title')}</h2>
          <Button variant="ghost" size="icon-sm" onClick={onClose} aria-label={t('assets.common.close')}>
            <X />
          </Button>
        </header>

        <div className="flex h-40 items-center justify-center rounded-lg bg-sunken">
          <Icon className="size-10 text-faint" aria-hidden />
        </div>

        <div className="flex flex-col gap-1">
          <p className="text-heading font-semibold text-fg">
            {unnamed ? t('assets.card.unnamed') : asset.name}
          </p>
          <p className="text-label text-muted">{t(ASSET_LABEL_KEYS.cover[asset.kind])}</p>
          <p className="flex items-baseline gap-2 text-caption text-muted">
            <span>{t('assets.drawer.resourceId')}</span>
            <span className="min-w-0 flex-1 truncate font-mono text-faint">{asset.id}</span>
          </p>
        </div>

        {asset.tags.length > 0 ? (
          <div className="flex flex-wrap gap-1">
            {asset.tags.map((tag) => (
              <Tag key={tag} variant="filter">
                {tag}
              </Tag>
            ))}
          </div>
        ) : null}

        {asset.deletionPending || asset.deletionError !== '' ? (
          <section className="flex flex-col gap-1 rounded-md border border-warning-soft bg-surface p-3">
            {asset.deletionPending ? <Tag tone="warning">{t('assets.trash.deletionPending')}</Tag> : null}
            {asset.deletionError !== '' ? (
              <p className="text-caption text-danger">
                {t('assets.trash.deletionError', { error: asset.deletionError })}
              </p>
            ) : null}
          </section>
        ) : null}

        <section className="flex flex-col gap-2 rounded-md border border-line bg-surface p-3">
          <div className="flex items-center gap-2 text-ui text-fg">
            <ShieldCheck className="size-4" />
            {t('assets.drawer.arkSection')}
          </div>
          <p className="text-caption text-muted">{t('assets.drawer.arkGap')}</p>
        </section>

        <section className="flex flex-col gap-2">
          <p className="text-label uppercase tracking-[var(--ls-caps)] text-muted">
            {t('assets.drawer.facts')}
          </p>
          {facts.length > 0 ? (
            <ul className="flex flex-col gap-1 text-ui text-muted">
              {facts.map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
          ) : (
            <p className="text-caption text-muted">{t('assets.drawer.previewUnavailable')}</p>
          )}
        </section>

        <section className="flex flex-col gap-1">
          <p className="text-label uppercase tracking-[var(--ls-caps)] text-muted">
            {t('assets.drawer.project')}
          </p>
          <p className="text-ui text-muted">{asset.source || '—'}</p>
        </section>

        <footer className="mt-auto flex flex-col gap-2 pt-2">
          <div className="flex gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={!canFileOps}
              title={canFileOps ? undefined : t('assets.drawer.fileGap')}
              onClick={() => onCopy(asset)}
            >
              {t('assets.drawer.copy')}
            </Button>
            <Button
              variant="default"
              size="sm"
              disabled={!canFileOps}
              title={canFileOps ? undefined : t('assets.drawer.fileGap')}
              onClick={() => onDownload(asset)}
            >
              <Download />
              {t('assets.drawer.download')}
            </Button>
          </div>
          {!canFileOps ? <p className="text-caption text-muted">{t('assets.drawer.fileGap')}</p> : null}
        </footer>
        {loading ? <p className="text-caption text-muted">{t('assets.common.loading')}</p> : null}
      </aside>
    </>
  )
}
