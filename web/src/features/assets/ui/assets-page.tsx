import { useCallback, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n/index'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { createUnavailableAssetsPorts } from '../api/unavailable-ports'
import { useArkCertify } from '../hooks/use-ark-certify'
import { useAssetDrawer } from '../hooks/use-asset-drawer'
import { useAssetLibrary } from '../hooks/use-asset-library'
import { useAssetSelection } from '../hooks/use-asset-selection'
import { useBatchUpload } from '../hooks/use-batch-upload'
import type { AssetsPorts } from '../model/ports'
import type { AssetDensity, AssetItem } from '../model/types'
import { AssetDrawer } from './asset-drawer'
import { AssetFormModal } from './asset-form-modal'
import { AssetGrid } from './asset-grid'
import { BatchUploadModal } from './batch-upload-modal'
import { ArkCertifyModal } from './ark-certify-modal'
import { FilterRail } from './filter-rail'
import { StorageUsage } from './storage-usage'
import { Toolbar } from './toolbar'

interface ConfirmState {
  ids: string[]
  titleKey: MessageKey
  bodyKey: MessageKey
}

export interface AssetsPageProps {
  /** 装配层注入的端口；缺省回退未接入占位，页面仍完整渲染筛选 / 工具条 / 空态 / 表单。 */
  ports?: AssetsPorts
}

/** 素材库页面：只做编排，取数 / 写操作经 hooks 与端口，视图不直接摸 IO。 */
export function AssetsPage(props: AssetsPageProps) {
  const t = useT()
  const ports = props.ports ?? createUnavailableAssetsPorts()

  const library = useAssetLibrary(ports)
  const selection = useAssetSelection()
  const drawer = useAssetDrawer(ports)
  const batch = useBatchUpload(ports)
  const ark = useArkCertify(ports)

  const [density, setDensity] = useState<AssetDensity>('standard')
  const [batchSelect, setBatchSelect] = useState(false)
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<AssetItem | null>(null)
  const [arkOpen, setArkOpen] = useState(false)
  const [batchOpen, setBatchOpen] = useState(false)
  const [confirm, setConfirm] = useState<ConfirmState | null>(null)

  const openNew = useCallback(() => {
    setEditing(null)
    setFormOpen(true)
  }, [])

  const openEdit = useCallback((asset: AssetItem) => {
    setEditing(asset)
    setFormOpen(true)
  }, [])

  const moveToTrash = useCallback(
    (asset: AssetItem) => {
      void ports.deletion
        .remove([asset.id])
        .then(() => library.reload())
        .catch(() => undefined)
    },
    [ports, library],
  )

  const restore = useCallback(
    (asset: AssetItem) => {
      void ports.deletion
        .restore([asset.id])
        .then(() => library.reload())
        .catch(() => undefined)
    },
    [ports, library],
  )

  const askPurge = useCallback((asset: AssetItem) => {
    setConfirm({ ids: [asset.id], titleKey: 'assets.trash.confirmPurgeTitle', bodyKey: 'assets.trash.confirmPurgeBody' })
  }, [])

  const askClear = useCallback(() => {
    const trashedIds = library.filtered.map((asset) => asset.id)
    if (trashedIds.length === 0) return
    setConfirm({ ids: trashedIds, titleKey: 'assets.trash.confirmClearTitle', bodyKey: 'assets.trash.confirmClearBody' })
  }, [library.filtered])

  const confirmPurge = useCallback(() => {
    if (confirm === null) return
    void ports.deletion
      .purge(confirm.ids)
      .then(() => {
        selection.removeMany(confirm.ids)
        library.reload()
      })
      .catch(() => undefined)
    setConfirm(null)
  }, [confirm, ports, selection, library])

  const copyAsset = useCallback((_asset: AssetItem) => undefined, [])
  const downloadAsset = useCallback((_asset: AssetItem) => undefined, [])
  const moveToCategory = useCallback((_asset: AssetItem) => undefined, [])
  const noop = useCallback(() => undefined, [])

  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <header className="flex flex-col gap-1">
        <h1 className="text-title font-semibold text-fg">{t('assets.page.title')}</h1>
        <p className="text-body text-muted">{t('assets.page.subtitle')}</p>
      </header>

      <StorageUsage quota={library.quota} loading={library.loading} />

      <Toolbar
        keyword={library.filter.keyword}
        onKeyword={(keyword) => library.setFilter({ keyword })}
        density={density}
        onDensity={setDensity}
        batchSelect={batchSelect}
        onToggleBatchSelect={setBatchSelect}
        available={ports.available}
        selectionCount={selection.selected.length}
        onNew={openNew}
        onBatchUpload={() => setBatchOpen(true)}
        onArk={() => setArkOpen(true)}
        onExportAll={noop}
        onExportSelected={noop}
        onImportZip={noop}
        onUploadModel3d={noop}
      />

      <div className="flex min-h-0 flex-1 gap-3">
        <FilterRail
          activeKind={library.filter.kind}
          onKind={(kind) => library.setFilter({ kind })}
          categories={library.categories}
          activeCategory={library.filter.category}
          onCategory={(category) => library.setFilter({ category })}
          folders={library.folders}
          activeFolderId={library.filter.folderId}
          onFolder={(folderId) => library.setFilter({ folderId })}
          trashed={library.filter.trashed}
          onToggleTrashed={() => library.setFilter({ trashed: !library.filter.trashed })}
          onClearAll={askClear}
          available={ports.available}
        />
        {library.error !== null && library.filtered.length === 0 ? (
          <div
            role="alert"
            className="flex flex-1 flex-col items-center justify-center gap-3 rounded-md border border-line bg-surface p-8 text-center"
          >
            <p className="text-body text-danger">{t('assets.error.loadFailed')}</p>
            <Button variant="outline" onClick={() => library.reload()}>
              {t('assets.common.retry')}
            </Button>
          </div>
        ) : (
          <AssetGrid
            items={library.filtered}
            selection={selection}
            density={density}
            trashed={library.filter.trashed}
            hasKeyword={library.filter.keyword.trim() !== ''}
            available={ports.available}
            loading={library.loading}
            onEdit={openEdit}
            onCopy={copyAsset}
            onDownload={downloadAsset}
            onMoveToCategory={moveToCategory}
            onMoveToTrash={moveToTrash}
            onRestore={restore}
            onPurge={askPurge}
            onOpen={(asset) => drawer.open(asset.id)}
          />
        )}
      </div>

      <AssetDrawer
        asset={drawer.asset}
        loading={drawer.loading}
        available={ports.available}
        onClose={drawer.close}
        onCopy={copyAsset}
        onDownload={downloadAsset}
      />

      <AssetFormModal
        open={formOpen}
        editing={editing}
        available={ports.available}
        categories={library.categories}
        onSubmit={() => {
          setFormOpen(false)
          library.reload()
        }}
        onCancel={() => setFormOpen(false)}
      />

      <BatchUploadModal
        open={batchOpen}
        onClose={() => setBatchOpen(false)}
        api={batch}
        categories={library.categories}
        folders={library.folders}
      />

      <ArkCertifyModal open={arkOpen} onClose={() => setArkOpen(false)} api={ark} />

      {confirm ? (
        <ConfirmDialog
          open
          title={t(confirm.titleKey)}
          description={t(confirm.bodyKey, { count: confirm.ids.length })}
          confirmLabel={t('assets.common.confirm')}
          cancelLabel={t('assets.common.cancel')}
          danger
          onConfirm={confirmPurge}
          onCancel={() => setConfirm(null)}
        />
      ) : null}
    </div>
  )
}
