import * as Dialog from '@radix-ui/react-dialog'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { EmptyState } from '@/shared/ui/empty-state'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { Textarea } from '@/shared/ui/textarea'
import { useFeedbacks } from '../hooks/use-feedbacks'
import { StatusBadge } from './controls/status-badge'
import type { AdminPorts } from '../model/ports'
import type { AdminFeedbackStatus } from '../model/types'

/**
 * 后台「反馈收件箱」分诊面板：
 * - 状态 / 分类 / 关键词筛选；
 * - 点击行打开详情抽屉，更新状态（open | in_progress | resolved）与管理员回复（CAS expectedRevision）；
 * - 归档与删除均经二次确认；409 冲突显式提示刷新。
 */
export function FeedbacksPanel(props: { ports: AdminPorts }) {
  const t = useT()
  const fb = useFeedbacks(props.ports)

  const statusFilterOptions = [
    { value: '', label: t('admin.filter.all') },
    { value: 'open', label: t('admin.feedbacks.status.open') },
    { value: 'in_progress', label: t('admin.feedbacks.status.in_progress') },
    { value: 'resolved', label: t('admin.feedbacks.status.resolved') },
    { value: 'archived', label: t('admin.feedbacks.status.archived') },
  ]

  const categoryFilterOptions = [
    { value: '', label: t('admin.filter.all') },
    { value: 'bug', label: t('admin.feedbacks.category.bug') },
    { value: 'feature', label: t('admin.feedbacks.category.feature') },
    { value: 'billing', label: t('admin.feedbacks.category.billing') },
    { value: 'other', label: t('admin.feedbacks.category.other') },
  ]

  const editStatusOptions = [
    { value: 'open', label: t('admin.feedbacks.status.open') },
    { value: 'in_progress', label: t('admin.feedbacks.status.in_progress') },
    { value: 'resolved', label: t('admin.feedbacks.status.resolved') },
  ]

  const selected = fb.selected
  const isArchived = selected?.status === 'archived'

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <div className="w-40">
          <Select
            value={fb.statusFilter}
            options={statusFilterOptions}
            placeholder={t('admin.feedbacks.filter.status')}
            onValueChange={(next) => fb.setStatusFilter(next)}
          />
        </div>
        <div className="w-40">
          <Select
            value={fb.categoryFilter}
            options={categoryFilterOptions}
            placeholder={t('admin.feedbacks.filter.category')}
            onValueChange={(next) => fb.setCategoryFilter(next)}
          />
        </div>
        <Input
          value={fb.keyword}
          onChange={(event) => fb.setKeyword(event.target.value)}
          placeholder={t('admin.feedbacks.filter.keywordPlaceholder')}
          aria-label={t('admin.feedbacks.filter.keyword')}
          className="max-w-64"
        />
        <Button variant="default" size="sm" disabled={fb.loading} onClick={fb.applySearch}>
          {t('admin.feedbacks.filter.apply')}
        </Button>
        <Button variant="ghost" size="sm" disabled={fb.loading} onClick={fb.reloadList}>
          {t('admin.feedbacks.action.refresh')}
        </Button>
      </div>

      {fb.loadFailed ? (
        <Notice tone="danger">{t('admin.feedbacks.loadFailed')}</Notice>
      ) : null}
      {fb.notice ? (
        <Notice tone={fb.notice.tone}>
          {t(fb.notice.messageKey)}
          {fb.notice.detail ? ` · ${fb.notice.detail}` : ''}
        </Notice>
      ) : null}

      {fb.loading ? (
        <p className="text-caption text-muted">{t('admin.common.loading')}</p>
      ) : !fb.loadFailed && fb.rows.length === 0 ? (
        <EmptyState
          variant="prominent"
          title={t('admin.common.emptyTitle')}
          description={t('admin.feedbacks.emptyHint')}
        />
      ) : fb.rows.length > 0 ? (
        <div className="overflow-x-auto rounded-md border border-line bg-surface">
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.title')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.kind')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.status')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.user')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.time')}
                </th>
              </tr>
            </thead>
            <tbody>
              {fb.rows.map((row) => {
                const rowId = String(row.id ?? '')
                return (
                  <tr
                    key={rowId}
                    onClick={() => void fb.openDetail(rowId)}
                    className="h-11 cursor-pointer border-b border-line last:border-b-0 hover:bg-raised"
                  >
                    <td className="max-w-72 truncate px-3 py-2 text-fg">
                      {String(row.title ?? '')}
                    </td>
                    <td className="px-3 py-2 text-fg">{String(row.kind ?? '')}</td>
                    <td className="px-3 py-2">
                      <StatusBadge status={String(row.status ?? '')} />
                    </td>
                    <td className="max-w-44 truncate px-3 py-2 font-mono text-caption text-muted">
                      {String(row.userId ?? '')}
                    </td>
                    <td className="max-w-44 truncate px-3 py-2 text-caption text-muted">
                      {String(row.time ?? '')}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      ) : null}

      {selected !== null ? (
        <Dialog.Root open onOpenChange={(next) => (next ? undefined : fb.closeDetail())}>
          <Dialog.Portal>
            <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
            <Dialog.Content className="fixed right-0 top-0 z-modal flex h-full w-[min(560px,calc(100vw-2rem))] flex-col gap-3 border-l border-line bg-elevated shadow-xl">
              <div className="flex items-start justify-between gap-3 border-b border-line-subtle px-4 py-3">
                <div className="min-w-0">
                  <Dialog.Title className="truncate text-heading font-semibold text-fg">
                    {selected.title}
                  </Dialog.Title>
                  <p className="mt-1 font-mono text-caption text-muted">
                    {selected.id} · v{selected.revision}
                  </p>
                </div>
                <Button variant="ghost" size="sm" onClick={fb.closeDetail}>
                  {t('admin.common.close')}
                </Button>
              </div>

              <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 py-3">
                {fb.detailLoading ? (
                  <p className="text-caption text-muted">{t('admin.common.loading')}</p>
                ) : null}
                {fb.notice ? (
                  <Notice tone={fb.notice.tone}>
                    {t(fb.notice.messageKey)}
                    {fb.notice.detail ? ` · ${fb.notice.detail}` : ''}
                  </Notice>
                ) : null}

                <dl className="grid grid-cols-2 gap-2 text-caption">
                  <div>
                    <dt className="text-muted">{t('admin.column.user')}</dt>
                    <dd className="font-mono text-fg">{selected.userId}</dd>
                  </div>
                  <div>
                    <dt className="text-muted">{t('admin.column.kind')}</dt>
                    <dd className="text-fg">{selected.category}</dd>
                  </div>
                  <div>
                    <dt className="text-muted">{t('admin.column.status')}</dt>
                    <dd>
                      <StatusBadge status={selected.status} />
                    </dd>
                  </div>
                  <div>
                    <dt className="text-muted">{t('admin.column.time')}</dt>
                    <dd className="text-fg">{selected.createdAt}</dd>
                  </div>
                </dl>

                <div className="flex flex-col gap-1">
                  <span className="text-caption font-semibold text-muted">
                    {t('admin.feedbacks.detail.content')}
                  </span>
                  <div className="whitespace-pre-wrap rounded-md border border-line bg-surface p-3 text-ui text-fg">
                    {selected.content}
                  </div>
                </div>

                <div className="flex flex-col gap-1.5">
                  <span className="text-caption font-semibold text-muted">
                    {t('admin.feedbacks.detail.status')}
                  </span>
                  <Select
                    value={fb.draftStatus}
                    options={editStatusOptions}
                    disabled={isArchived || fb.submitting}
                    onValueChange={(next) => fb.setDraftStatus(next as AdminFeedbackStatus)}
                  />
                </div>

                <div className="flex flex-col gap-1.5">
                  <span className="text-caption font-semibold text-muted">
                    {t('admin.feedbacks.detail.reply')}
                  </span>
                  <Textarea
                    rows={4}
                    value={fb.draftReply}
                    disabled={isArchived || fb.submitting}
                    placeholder={t('admin.feedbacks.detail.replyPlaceholder')}
                    aria-label={t('admin.feedbacks.detail.reply')}
                    onChange={(event) => fb.setDraftReply(event.target.value)}
                  />
                </div>

                {selected.repliedAt ? (
                  <p className="text-caption text-muted">
                    {t('admin.feedbacks.detail.repliedMeta', {
                      by: selected.repliedBy || '—',
                      at: selected.repliedAt,
                    })}
                  </p>
                ) : null}
                {selected.archivedAt ? (
                  <p className="text-caption text-muted">
                    {t('admin.feedbacks.detail.archivedMeta', { at: selected.archivedAt })}
                  </p>
                ) : null}
              </div>

              <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line-subtle px-4 py-3">
                <div className="flex items-center gap-2">
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={fb.submitting}
                    onClick={() => void fb.openDetail(selected.id)}
                  >
                    {t('admin.feedbacks.action.refresh')}
                  </Button>
                  {!isArchived ? (
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={fb.submitting}
                      onClick={() => fb.setConfirm({ type: 'archive', item: selected })}
                    >
                      {t('admin.feedbacks.action.archive')}
                    </Button>
                  ) : null}
                  <Button
                    variant="danger"
                    size="sm"
                    disabled={fb.submitting}
                    onClick={() => fb.setConfirm({ type: 'delete', item: selected })}
                  >
                    {t('admin.common.delete')}
                  </Button>
                </div>
                <Button
                  variant="default"
                  size="sm"
                  disabled={isArchived || fb.submitting}
                  onClick={() => void fb.saveDetail()}
                >
                  {t('admin.common.save')}
                </Button>
              </div>
            </Dialog.Content>
          </Dialog.Portal>
        </Dialog.Root>
      ) : null}

      <ConfirmDialog
        open={fb.confirm !== null}
        title={
          fb.confirm?.type === 'archive'
            ? t('admin.feedbacks.confirm.archiveTitle')
            : t('admin.feedbacks.confirm.deleteTitle')
        }
        description={
          fb.confirm?.type === 'archive'
            ? t('admin.feedbacks.confirm.archiveBody')
            : t('admin.feedbacks.confirm.deleteBody')
        }
        confirmLabel={
          fb.confirm?.type === 'archive'
            ? t('admin.feedbacks.action.archive')
            : t('admin.common.delete')
        }
        cancelLabel={t('admin.common.cancel')}
        danger={fb.confirm?.type === 'delete'}
        onConfirm={() => void fb.executeConfirm()}
        onCancel={() => fb.setConfirm(null)}
      />
    </div>
  )
}
