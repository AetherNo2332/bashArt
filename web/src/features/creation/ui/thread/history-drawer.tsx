import { Download, Pencil, Trash2, X } from 'lucide-react'
import { useT } from '@/i18n/react'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import type { HistoryDrawerApi } from '../../hooks/use-history-drawer'
import type { HistoryBucketKey } from '../../model/types'

const GROUP_LABEL_KEYS: Record<HistoryBucketKey, 'creation.history.group.today' | 'creation.history.group.yesterday' | 'creation.history.group.week' | 'creation.history.group.earlier'> = {
  today: 'creation.history.group.today',
  yesterday: 'creation.history.group.yesterday',
  week: 'creation.history.group.week',
  earlier: 'creation.history.group.earlier',
}

/**
 * 会话历史抽屉：搜索 / 分组 / 重命名 / 删除确认 / 导出。
 * 历史读模型（B-06）未接入时列表为空；写动作经端口回退返回 false / null。
 */
export function HistoryDrawer({ drawer, available }: { drawer: HistoryDrawerApi; available: boolean }) {
  const t = useT()

  if (!drawer.open) return null

  return (
    <div className="fixed inset-0 z-overlay">
      <button
        type="button"
        aria-label={t('creation.thread.history')}
        className="absolute inset-0 bg-overlay"
        onClick={() => drawer.setOpen(false)}
      />
      <aside className="absolute right-0 top-0 flex h-full w-[min(320px,calc(100vw-2rem))] flex-col border-l border-line bg-elevated shadow-xl">
        <div className="flex items-center justify-between border-b border-line-subtle px-4 py-3">
          <span className="text-heading font-medium text-fg">{t('creation.history.title')}</span>
          <Button variant="ghost" size="icon-sm" onClick={() => drawer.setOpen(false)}>
            <X />
          </Button>
        </div>

        <div className="px-4 py-3">
          <Input
            value={drawer.keyword}
            onChange={(event) => drawer.setKeyword(event.target.value)}
            placeholder={t('creation.history.searchPlaceholder')}
            aria-label={t('creation.history.searchPlaceholder')}
          />
        </div>

        <div className="flex-1 overflow-y-auto px-4 pb-4">
          {drawer.groups.length === 0 ? (
            <div className="flex flex-col items-center gap-2 rounded-lg border border-dashed border-line-subtle bg-sunken px-4 py-8 text-center">
              <p className="text-ui text-muted">{t('creation.history.empty')}</p>
              <p className="text-caption leading-[var(--lh-body)] text-faint">
                {t('creation.history.emptyHint')}
              </p>
            </div>
          ) : (
            drawer.groups.map((group) => (
              <div key={group.key} className="flex flex-col gap-2 py-2">
                <span className="text-label uppercase tracking-[var(--ls-caps)] text-faint">
                  {t(GROUP_LABEL_KEYS[group.key])}
                </span>
                {group.entries.map((entry) => (
                  <div
                    key={entry.id}
                    className="flex items-center gap-2 rounded-md border border-line-subtle bg-surface px-3 py-2"
                  >
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-ui text-fg">{entry.title}</p>
                      <p className="text-caption text-faint">{entry.messageCount}</p>
                    </div>
                    <Dropdown
                      trigger={
                        <Button variant="ghost" size="icon-sm" title={t('creation.history.rename')}>
                          <Pencil />
                        </Button>
                      }
                    >
                      <DropdownItem onSelect={() => drawer.startRename(entry)}>
                        {t('creation.history.rename')}
                      </DropdownItem>
                      <DropdownItem
                        disabled={!available}
                        onSelect={() => void drawer.exportEntry(entry)}
                      >
                        <Download />
                        {t('creation.history.export')}
                      </DropdownItem>
                      <DropdownItem destructive onSelect={() => drawer.requestDelete(entry)}>
                        <Trash2 />
                        {t('creation.history.delete')}
                      </DropdownItem>
                    </Dropdown>
                  </div>
                ))}
              </div>
            ))
          )}
        </div>

        {drawer.groups.length === 0 ? (
          <p className="px-4 pb-3 text-caption text-faint">{t('creation.history.unavailable')}</p>
        ) : null}
      </aside>

      <ConfirmDialog
        open={drawer.renameTarget !== null}
        title={t('creation.history.renameTitle')}
        confirmLabel={t('creation.history.rename')}
        cancelLabel={t('creation.gallery.category.all')}
        onConfirm={() => {
          void drawer.confirmRename()
        }}
        onCancel={drawer.cancelRename}
      >
        <div className="px-4 pb-2">
          <Input
            value={drawer.renameTitle}
            onChange={(event) => drawer.setRenameTitle(event.target.value)}
            aria-label={t('creation.history.renameTitle')}
          />
        </div>
      </ConfirmDialog>

      <ConfirmDialog
        open={drawer.deleteTarget !== null}
        title={t('creation.history.deleteConfirm')}
        description={t('creation.history.deleteConfirmDescription')}
        danger
        confirmLabel={t('creation.history.delete')}
        cancelLabel={t('creation.gallery.category.all')}
        onConfirm={() => {
          void drawer.confirmDelete()
        }}
        onCancel={drawer.cancelDelete}
      />
    </div>
  )
}
