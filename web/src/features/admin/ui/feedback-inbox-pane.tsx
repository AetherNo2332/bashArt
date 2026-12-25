import * as Dialog from '@radix-ui/react-dialog'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { Tag } from '@/shared/ui/tag'
import { useFeedbackInbox } from '../hooks/use-feedback-inbox'
import {
  FEEDBACK_KIND_OPTIONS,
  FEEDBACK_STATUS_OPTIONS,
  feedbackKindOption,
  feedbackStatusOption,
} from '../model/feedback-query'
import { formatStorageDate } from '../model/format'
import type { AdminPorts } from '../model/ports'
import { FeedbackHandleDialog } from './dialogs/feedback-handle-dialog'

/**
 * 用户反馈收件箱（feedback 能力包管理端轴）。
 *
 * 信息层级：筛选（状态 / 类型）→ 行（标题 / 类型 / 状态 / 提交人 / 时间）→ 处置抽屉。
 * 提交人只展示后端给的 user_id（无昵称来源时不臆造）；附件只在抽屉里列只读资源 id。
 * 筛选变更立即回到第一页重读；处置成功后由 hook 半刷新列表（服务端为准）。
 */
export function FeedbackInboxPane(props: { ports: AdminPorts }) {
  const t = useT()
  const ctrl = useFeedbackInbox(props.ports)
  const { status, rows, total, page, pageSize, statusFilter, kindFilter, keywordFilter } = ctrl

  const loading = status === 'loading'
  const unavailable = status === 'unavailable'
  const filtered = statusFilter !== '' || kindFilter !== '' || keywordFilter !== ''
  const totalPages = Math.max(1, Math.ceil(Math.max(0, total) / Math.max(1, pageSize)))

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-end gap-2 rounded-md border border-line bg-surface p-3">
        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.feedback.filter.status')}</span>
          <Select
            aria-label={t('admin.feedback.filter.status')}
            value={statusFilter}
            disabled={loading}
            onValueChange={ctrl.setStatusFilter}
            options={[
              { value: '', label: t('admin.filter.all') },
              ...FEEDBACK_STATUS_OPTIONS.map((option) => ({
                value: option.value,
                label: t(option.labelKey),
              })),
            ]}
            className="w-40"
          />
        </label>
        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.feedback.filter.kind')}</span>
          <Select
            aria-label={t('admin.feedback.filter.kind')}
            value={kindFilter}
            disabled={loading}
            onValueChange={ctrl.setKindFilter}
            options={[
              { value: '', label: t('admin.filter.all') },
              ...FEEDBACK_KIND_OPTIONS.map((option) => ({
                value: option.value,
                label: t(option.labelKey),
              })),
            ]}
            className="w-40"
          />
        </label>
        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.feedback.filter.keyword')}</span>
          <Input
            aria-label={t('admin.feedback.filter.keyword')}
            value={ctrl.keywordInput}
            disabled={loading}
            placeholder={t('admin.feedback.filter.keywordPlaceholder')}
            onChange={(event) => ctrl.setKeywordInput(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Enter') {
                event.preventDefault()
                ctrl.applyKeyword()
              }
            }}
            className="w-56"
          />
        </label>
        <Button variant="outline" size="sm" disabled={loading} onClick={ctrl.applyKeyword}>
          {t('admin.feedback.search')}
        </Button>
        <Button variant="ghost" size="sm" disabled={loading} onClick={ctrl.reload}>
          {t('admin.feedback.refresh')}
        </Button>
      </div>

      {ctrl.notice ? (
        <Notice tone={ctrl.notice.tone}>
          {t(ctrl.notice.messageKey)}
          {ctrl.notice.detail ? ': ' + ctrl.notice.detail : ''}
        </Notice>
      ) : null}

      {unavailable ? (
        <EmptyState variant="muted" title={t('admin.feedback.unavailable')} description={t('admin.feedback.description')} />
      ) : loading ? (
        <p className="text-caption text-muted">{t('admin.common.loading')}</p>
      ) : rows.length === 0 ? (
        <EmptyState
          variant="prominent"
          title={filtered ? t('admin.common.filteredTitle') : t('admin.common.emptyTitle')}
          description={filtered ? t('admin.common.filteredHint') : t('admin.common.emptyHint')}
        />
      ) : (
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
                <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
                  {t('admin.column.actions')}
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => {
                const kind = feedbackKindOption(row.kind)
                const state = feedbackStatusOption(row.status)
                return (
                  <tr key={row.id} className="border-b border-line last:border-b-0 hover:bg-raised">
                    <td className="max-w-72 truncate px-3 py-2 text-fg">{row.title}</td>
                    <td className="px-3 py-2">
                      <Tag tone={kind?.tone ?? 'default'}>
                        {kind === null ? row.kind : t(kind.labelKey)}
                      </Tag>
                    </td>
                    <td className="px-3 py-2">
                      <Tag tone={state?.tone ?? 'default'}>
                        {state === null ? row.status : t(state.labelKey)}
                      </Tag>
                    </td>
                    <td className="max-w-48 truncate px-3 py-2 font-mono text-caption text-muted">
                      {row.user_id}
                    </td>
                    <td className="whitespace-nowrap px-3 py-2 text-caption text-muted">
                      {formatStorageDate(row.created_at)}
                    </td>
                    <td className="px-3 py-2 text-right">
                      <div className="inline-flex items-center gap-2">
                        <Button variant="outline" size="sm" onClick={() => ctrl.openHandle(row)}>
                          {t('admin.feedback.handle')}
                        </Button>
                        <Button variant="ghost" size="sm" onClick={() => ctrl.openDelete(row)}>
                          {t('admin.feedback.delete')}
                        </Button>
                      </div>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-caption text-muted">
          {t('admin.pagination.summary', {
            page: String(page),
            pages: String(totalPages),
            total: String(total),
          })}
        </p>
        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={loading || page <= 1}
            onClick={() => ctrl.goPage(page - 1)}
          >
            {t('admin.pagination.prev')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={loading || page >= totalPages}
            onClick={() => ctrl.goPage(page + 1)}
          >
            {t('admin.pagination.next')}
          </Button>
        </div>
      </div>

      <FeedbackHandleDialog
        open={ctrl.selected !== null}
        row={ctrl.selected}
        draftStatus={ctrl.draftStatus}
        draftNote={ctrl.draftNote}
        draftReply={ctrl.draftReply}
        submitting={ctrl.submitting}
        onStatusChange={ctrl.setDraftStatus}
        onNoteChange={ctrl.setDraftNote}
        onReplyChange={ctrl.setDraftReply}
        onSubmit={ctrl.submit}
        onCancel={ctrl.closeHandle}
      />

      <Dialog.Root
        open={ctrl.deleteTarget !== null}
        onOpenChange={(next) => {
          if (!next) ctrl.closeDelete()
        }}
      >
        <Dialog.Portal>
          <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
          <Dialog.Content className="fixed left-1/2 top-1/2 z-modal flex w-[min(420px,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 flex-col gap-4 rounded-2xl border border-line bg-elevated p-5 shadow-xl">
            <Dialog.Title className="text-heading font-semibold text-fg">
              {t('admin.feedback.deleteConfirm.title')}
            </Dialog.Title>
            <Dialog.Description className="text-ui text-muted">
              {t('admin.feedback.deleteConfirm.body', {
                title: ctrl.deleteTarget?.title ?? '',
              })}
            </Dialog.Description>
            <div className="flex justify-end gap-2">
              <Button variant="ghost" size="sm" disabled={ctrl.deleting} onClick={ctrl.closeDelete}>
                {t('admin.common.cancel')}
              </Button>
              <Button
                variant="danger"
                size="sm"
                disabled={ctrl.deleting}
                onClick={ctrl.confirmDelete}
              >
                {ctrl.deleting ? t('admin.common.saving') : t('admin.feedback.delete')}
              </Button>
            </div>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
    </div>
  )
}
