import { useCallback, useMemo, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n/index'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { createUnavailableAssetsPorts } from '../api/unavailable-ports'
import { collectTrashIds } from '../api/trash-ids'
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
import { LibraryPager } from './library-pager'
import { SelectionBar } from './selection-bar'
import { StorageUsage } from './storage-usage'
import { Toolbar } from './toolbar'

interface ConfirmState {
  ids: string[]
  titleKey: MessageKey
  bodyKey: MessageKey
}

function messageOf(reason: unknown): string {
  return reason instanceof Error ? reason.message : String(reason)
}

export interface AssetsPageProps {
  /** 装配层注入的端口；缺省回退未接入占位，页面仍完整渲染筛选 / 工具条 / 空态 / 表单。 */
  ports?: AssetsPorts
}

/**
 * 素材库页面：只做编排，取数 / 写操作经 hooks 与端口，视图不直接摸 IO。
 *
 * 真实接通：活跃资源分页列表、回收站分页列表、文件夹分页列表、配额、移入回收站 / 还原 /
 * 彻底删除 / 清空回收站（逐 ID 分类结果；部分失败可见，不伪造成功）。
 * 未接后端动作（新建 / 编辑、字节上传、复制 / 下载 / 移动、导入导出、ARK、扩容、文件夹改删、
 * 按文件夹筛选）由能力轴 / 缺口文案诚实禁用。
 */
export function AssetsPage(props: AssetsPageProps) {
  const t = useT()
  const ports = useMemo(() => props.ports ?? createUnavailableAssetsPorts(), [props.ports])

  const library = useAssetLibrary(ports)
  const selection = useAssetSelection()
  const drawer = useAssetDrawer()
  const batch = useBatchUpload(ports)
  const ark = useArkCertify(ports)

  const [density, setDensity] = useState<AssetDensity>('standard')
  const [batchSelect, setBatchSelect] = useState(false)
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<AssetItem | null>(null)
  const [arkOpen, setArkOpen] = useState(false)
  const [batchOpen, setBatchOpen] = useState(false)
  const [confirm, setConfirm] = useState<ConfirmState | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)

  const openNew = useCallback(() => {
    setEditing(null)
    setFormOpen(true)
  }, [])

  const openEdit = useCallback((asset: AssetItem) => {
    setEditing(asset)
    setFormOpen(true)
  }, [])

  const failAction = useCallback(
    (reason: unknown) => {
      setActionError(t('assets.error.actionFailed', { message: messageOf(reason) }))
    },
    [t],
  )

  const runTrash = useCallback(
    (ids: string[]) => {
      setActionError(null)
      void ports.deletion
        .trash(ids)
        .then((result) => {
          const skipped = result.failed.length + result.referenced.length + result.notFound.length
          const done = ids.filter((id) => result.trashed.includes(id))
          if (done.length > 0) selection.removeMany(done)
          if (skipped > 0) setActionError(t('assets.error.partial', { count: skipped }))
          library.reload()
        })
        .catch(failAction)
    },
    [ports, selection, library, t, failAction],
  )

  const runRestore = useCallback(
    (ids: string[]) => {
      setActionError(null)
      void ports.deletion
        .restore(ids)
        .then((result) => {
          const skipped = result.failed.length + result.notFound.length
          const done = ids.filter((id) => result.restored.includes(id))
          if (done.length > 0) selection.removeMany(done)
          if (skipped > 0) setActionError(t('assets.error.partial', { count: skipped }))
          library.reload()
        })
        .catch(failAction)
    },
    [ports, selection, library, t, failAction],
  )

  const moveToTrash = useCallback((asset: AssetItem) => runTrash([asset.id]), [runTrash])
  const restore = useCallback((asset: AssetItem) => runRestore([asset.id]), [runRestore])
  const trashSelected = useCallback(() => {
    if (selection.selected.length === 0) return
    runTrash([...selection.selected])
  }, [runTrash, selection.selected])
  const restoreSelected = useCallback(() => {
    if (selection.selected.length === 0) return
    runRestore([...selection.selected])
  }, [runRestore, selection.selected])

  const askPurge = useCallback((asset: AssetItem) => {
    setConfirm({
      ids: [asset.id],
      titleKey: 'assets.trash.confirmPurgeTitle',
      bodyKey: 'assets.trash.confirmPurgeBody',
    })
  }, [])

  const askPurgeSelected = useCallback(() => {
    if (selection.selected.length === 0) return
    setConfirm({
      ids: [...selection.selected],
      titleKey: 'assets.trash.confirmPurgeTitle',
      bodyKey: 'assets.trash.confirmPurgeBody',
    })
  }, [selection.selected])

  const askClear = useCallback(() => {
    setActionError(null)
    // 回收站可能分页；先逐页收集全部 ID 再确认，避免只清掉当前页却宣称“清空”。
    void collectTrashIds(ports)
      .then((ids) => {
        if (ids.length === 0) return
        setConfirm({ ids, titleKey: 'assets.trash.confirmClearTitle', bodyKey: 'assets.trash.confirmClearBody' })
      })
      .catch(failAction)
  }, [ports, failAction])

  const confirmPurge = useCallback(() => {
    if (confirm === null) return
    const ids = confirm.ids
    setConfirm(null)
    setActionError(null)
    void ports.deletion
      .purge(ids)
      .then((result) => {
        const skipped = result.failed.length + result.referenced.length + result.notFound.length
        const done = ids.filter((id) => result.deleted.includes(id))
        if (done.length > 0) selection.removeMany(done)
        if (skipped > 0) setActionError(t('assets.error.partial', { count: skipped }))
        library.reload()
      })
      .catch(failAction)
  }, [confirm, ports, selection, library, t, failAction])

  const copyAsset = useCallback((_asset: AssetItem) => undefined, [])
  const downloadAsset = useCallback((_asset: AssetItem) => undefined, [])
  const moveToCategory = useCallback((_asset: AssetItem) => undefined, [])

  const hasFilter =
    library.filter.keyword.trim() !== '' ||
    library.filter.kind !== null ||
    library.filter.category !== null ||
    library.filter.folderId !== null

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
        sort={library.filter.sort}
        onSort={(sort) => library.setFilter({ sort })}
        batchSelect={batchSelect}
        onToggleBatchSelect={setBatchSelect}
        available={ports.available}
        capabilities={ports.capabilities}
        arkEnabled={ark.enabled}
        onNew={openNew}
        onBatchUpload={() => setBatchOpen(true)}
        onArk={() => setArkOpen(true)}
      />

      {actionError !== null ? (
        <div
          role="alert"
          className="rounded-md border border-danger-soft bg-surface px-3 py-2 text-label text-danger"
        >
          {actionError}
        </div>
      ) : null}

      <SelectionBar
        count={selection.selected.length}
        trashed={library.filter.trashed}
        available={ports.available && ports.capabilities.lifecycle}
        onTrash={trashSelected}
        onRestore={restoreSelected}
        onPurge={askPurgeSelected}
        onClear={selection.clear}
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
          capabilities={ports.capabilities}
        />
        <div className="flex min-h-0 min-w-0 flex-1 flex-col gap-2">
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
              hasFilter={hasFilter}
              available={ports.available}
              capabilities={ports.capabilities}
              multiSelect={batchSelect}
              loading={library.loading}
              onEdit={openEdit}
              onCopy={copyAsset}
              onDownload={downloadAsset}
              onMoveToCategory={moveToCategory}
              onMoveToTrash={moveToTrash}
              onRestore={restore}
              onPurge={askPurge}
              onOpen={drawer.open}
            />
          )}
          <LibraryPager
            page={library.filter.page}
            pageSize={library.filter.pageSize}
            total={library.total}
            loading={library.loading}
            onPage={(page) => library.setFilter({ page })}
          />
        </div>
      </div>

      <AssetDrawer
        asset={drawer.asset}
        loading={drawer.loading}
        available={ports.available}
        fileOpsAvailable={ports.capabilities.fileOps}
        onClose={drawer.close}
        onCopy={copyAsset}
        onDownload={downloadAsset}
      />

      <AssetFormModal
        open={formOpen}
        editing={editing}
        available={ports.available}
        editable={ports.capabilities.edit}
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
