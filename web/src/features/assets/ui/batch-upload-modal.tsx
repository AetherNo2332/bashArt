import * as Dialog from '@radix-ui/react-dialog'
import { Upload } from 'lucide-react'
import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Select } from '@/shared/ui/select'
import { Tag } from '@/shared/ui/tag'
import { formatBytes } from '../model/format'
import type { AssetFolder, UploadStatus } from '../model/types'
import type { BatchUploadApi } from '../hooks/use-batch-upload'
import { ASSET_LABEL_KEYS } from '../model/labels'

export interface BatchUploadModalProps {
  open: boolean
  onClose: () => void
  api: BatchUploadApi
  categories: string[]
  folders: AssetFolder[]
}

const STATUS_TONE: Record<UploadStatus, 'default' | 'info' | 'success' | 'danger'> = {
  queued: 'default',
  uploading: 'info',
  done: 'success',
  failed: 'danger',
}

/** 批量上传弹窗：分类 / 文件夹 / 标签预选 + 拖拽区 + 每项进度 / 状态 + 4 并发口径。 */
export function BatchUploadModal(props: BatchUploadModalProps) {
  const t = useT()
  const { open, onClose, api, categories, folders } = props
  const [category, setCategory] = useState('')
  const [folderId, setFolderId] = useState('')
  const [tags, setTags] = useState('')

  const categoryOptions = [
    { value: '', label: t('assets.batch.category') },
    ...categories.map((cat) => ({ value: cat, label: cat })),
  ]
  const folderOptions = [
    { value: '', label: t('assets.batch.folder') },
    ...folders.map((folder) => ({ value: folder.id, label: folder.name })),
  ]

  const pending = api.items.filter((item) => item.status === 'queued' || item.status === 'failed')

  return (
    <Dialog.Root open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-standard),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-2xl border border-line bg-elevated shadow-xl">
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">
            {t('assets.batch.title')}
          </Dialog.Title>

          <div className="flex flex-col gap-3 px-4 py-4">
            <div className="grid gap-3 sm:grid-cols-3">
              <Select
                value={category}
                onValueChange={setCategory}
                options={categoryOptions}
                disabled={!api.enabled}
                aria-label={t('assets.batch.category')}
              />
              <Select
                value={folderId}
                onValueChange={setFolderId}
                options={folderOptions}
                disabled={!api.enabled}
                aria-label={t('assets.batch.folder')}
              />
              <input
                value={tags}
                onChange={(event) => setTags(event.target.value)}
                placeholder={t('assets.batch.tags')}
                disabled={!api.enabled}
                className="h-9 w-full rounded-md border border-transparent bg-control-surface px-3 text-ui text-fg placeholder:text-faint disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted"
              />
            </div>

            <div className="flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-line-strong bg-sunken p-6 text-center">
              <Upload className="size-6 text-faint" aria-hidden />
              <span className="text-body font-medium text-fg">{t('assets.batch.dragArea')}</span>
              <span className="text-label text-muted">{t('assets.batch.dragHint')}</span>
            </div>

            {api.items.length > 0 ? (
              <ul className="flex max-h-56 flex-col gap-2 overflow-y-auto">
                {api.items.map((item) => (
                  <li key={item.key} className="flex items-center gap-3 rounded-md border border-line bg-surface px-3 py-2">
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-label text-fg">{item.name}</p>
                      <p className="text-label text-muted">{formatBytes(item.sizeBytes)}</p>
                    </div>
                    <Tag tone={STATUS_TONE[item.status]}>
                      {t(ASSET_LABEL_KEYS.status[item.status])}
                    </Tag>
                    <div className="h-1.5 w-20 overflow-hidden rounded-full bg-control-surface">
                      <div className="h-full bg-accent" style={{ width: `${item.progress}%` }} />
                    </div>
                    {item.status === 'failed' ? (
                      <Button variant="ghost" size="sm" disabled={!api.enabled} onClick={() => api.retry(item.key)}>
                        {t('assets.batch.retry')}
                      </Button>
                    ) : null}
                    <Button variant="ghost" size="sm" disabled={!api.enabled} onClick={() => api.removeEntry(item.key)}>
                      {t('assets.batch.remove')}
                    </Button>
                  </li>
                ))}
              </ul>
            ) : null}

            {!api.enabled ? <p className="text-caption text-muted">{t('assets.batch.gap')}</p> : null}
          </div>

          <div className="flex items-center justify-between gap-2 px-4 pb-3">
            <span className="text-caption text-muted">{t('assets.batch.concurrency', { count: api.concurrency })}</span>
            <div className="flex gap-2">
              <Button variant="ghost" size="sm" disabled={!api.enabled} onClick={api.clearDone}>
                {t('assets.batch.clearDone')}
              </Button>
              <Button
                variant="default"
                size="sm"
                disabled={!api.enabled || pending.length === 0}
                onClick={() =>
                  api.start({ folderId: folderId || null, category, tags: tags.split(',').map((tag) => tag.trim()).filter(Boolean) })
                }
              >
                {t('assets.batch.start')}
              </Button>
            </div>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
