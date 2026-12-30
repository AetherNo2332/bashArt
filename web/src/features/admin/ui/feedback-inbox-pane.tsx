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
 * 信息层级：状态指标卡 → 筛选（状态 / 类型 / 关键字）→ 行（标题 / 类型 / 状态 / 提交人 / 联系方式 / 时间）
 * → 处置抽屉（内部备注 + 可见回复两层）。
 * 提交人姓名 / 邮箱 / 联系方式均为提交时点冻结的快照（后端 mint，不回查身份表）；
 * 附件只在抽屉里列只读资源 id。筛选变更立即回到第一页重读；处置 / 删除成功后由 hook 半刷新列表。
 */
export function FeedbackInboxPane(props: { ports: AdminPorts }) {
  const t = useT()
  const ctrl = useFeedbackInbox(props.ports)
  const {
    status,
    rows,
    total,
    page,
    pageSize,
    statusFilter,
    kindFilter,
    keywordFilter,
    counts,
    deleteTarget,
    deleting,
  } = ctrl

  const loading = status === 'loading'
  const unavailable = status === 'unavailable'
  const filtered = statusFilter !== '' || kindFilter !== '' || keywordFilter !== ''
  const totalPages = Math.max(1, Math.ceil(Math.max(0, total) / Math.max(1, pageSize)))
  const canDelete = typeof props.ports.deleteFeedback === 'function'

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap gap-2">
        {FEEDBACK_STATUS_OPTIONS.map((option) => (
          <div
            key={option.value}
            className="flex min-w-24 flex-col gap-1 rounded-md border border-line bg-surface px-3 py-2"
          >
            <span className="text-caption text-muted">{t(option.labelKey)}</span>
            <span className="text-heading font-semibold text-fg">
              {counts[option.value as keyof typeof counts]}
            </span>
          </div>
        ))}
      </div>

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
            value={keywordFilter}
            disabled={loading}
            placeholder={t('admin.logs.filter.keywordPlaceholder')}
            onChange={(event) => ctrl.setKeywordFilter(event.target.value)}
            className="w-56"
          />
        </label>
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
                  {t('admin.column.email')}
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
                const submitter = row.user_name || row.user_id
                const contact = row.contact || row.user_email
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
                      {submitter}
                    </td>
                    <td className="max-w-48 truncate px-3 py-2 text-caption text-muted">{contact}</td>
                    <td className="whitespace-nowrap px-3 py-2 text-caption text-muted">
                      {formatStorageDate(row.created_at)}
                    </td>
                    <td className="px-3 py-2 text-right">
                      <div className="flex items-center justify-end gap-2">
                        <Button variant="outline" size="sm" onClick={() => ctrl.openHandle(row)}>
                          {t('admin.feedback.handle')}
                        </Button>
                        {canDelete ? (
                          <Button
                            variant="danger"
                            size="sm"
                            disabled={loading}
                            onClick={() => ctrl.requestDelete(row)}
                          >
                            {t('admin.common.delete')}
                          </Button>
                        ) : null}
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

      {deleteTarget !== null ? (
        <DeleteConfirmDialog
          title={deleteTarget.title}
          deleting={deleting}
          onCancel={ctrl.cancelDelete}
          onConfirm={ctrl.confirmDelete}
        />
      ) : null}
    </div>
  )
}

/** 删除二次确认：终态之后的显式硬删除，不可归档；不级联删素材。 */
function DeleteConfirmDialog(props: {
  title: string
  deleting: boolean
  onCancel: () => void
  onConfirm: () => void
}) {
  const t = useT()
  return (
    <Dialog.Root open onOpenChange={(next) => { if (!next) props.onCancel() }}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal flex w-[min(32rem,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 flex-col gap-3 rounded-2xl border border-line bg-elevated p-4 shadow-xl">
          <Dialog.Title className="min-w-0 text-heading font-semibold text-fg">
            {t('admin.feedback.delete.confirmTitle')}
          </Dialog.Title>
          <p className="text-ui text-fg">{t('admin.feedback.delete.confirmBody', { title: props.title })}</p>
          <div className="flex justify-end gap-2">
            <Button variant="ghost" size="sm" disabled={props.deleting} onClick={props.onCancel}>
              {t('admin.common.cancel')}
            </Button>
            <Button variant="danger" size="sm" disabled={props.deleting} onClick={props.onConfirm}>
              {t('admin.common.yes')}
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
