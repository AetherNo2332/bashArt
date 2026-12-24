import * as Dialog from '@radix-ui/react-dialog'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Select } from '@/shared/ui/select'
import { Tag } from '@/shared/ui/tag'
import { Textarea } from '@/shared/ui/textarea'
import {
  FEEDBACK_STATUS_OPTIONS,
  feedbackKindOption,
  feedbackStatusOption,
} from '../../model/feedback-query'
import { formatStorageDate } from '../../model/format'
import type { AdminFeedbackRow } from '../../model/types'

/**
 * 反馈处置抽屉：只做「改状态 + 写内部备注 + 写可见回复」这一条处置不变量。
 *
 * 正文 / 类型 / 提交人 / 时间 / 附件均为只读事实：提交人姓名 / 邮箱 / 联系方式为提交时点快照，
 * 附件只展示资源 id（不拉取素材 URL、不做下载）。内部备注仅管理员可见，官方答复对用户可见，两层分开。
 * 保存后的刷新由 hook 负责。
 */
export function FeedbackHandleDialog(props: {
  open: boolean
  row: AdminFeedbackRow | null
  draftStatus: string
  draftNote: string
  draftReply: string
  submitting: boolean
  onStatusChange: (next: string) => void
  onNoteChange: (next: string) => void
  onReplyChange: (next: string) => void
  onSubmit: () => void
  onCancel: () => void
}) {
  const t = useT()
  const row = props.row
  const kind = row === null ? null : feedbackKindOption(row.kind)
  const status = row === null ? null : feedbackStatusOption(row.status)

  return (
    <Dialog.Root
      open={props.open && row !== null}
      onOpenChange={(next) => {
        if (!next) props.onCancel()
      }}
    >
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal flex max-h-[85vh] w-[min(var(--modal-width-wide),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 flex-col gap-3 rounded-2xl border border-line bg-elevated shadow-xl">
          <header className="flex items-start justify-between gap-3 px-4 pt-3">
            <Dialog.Title className="min-w-0 text-heading font-semibold text-fg">
              {row === null ? '' : row.title}
            </Dialog.Title>
            <Button variant="ghost" size="sm" onClick={props.onCancel}>
              {t('admin.common.close')}
            </Button>
          </header>

          {row === null ? null : (
            <div className="flex min-h-0 flex-col gap-4 overflow-y-auto px-4 pb-4">
              <div className="flex flex-wrap items-center gap-2">
                <Tag tone={kind?.tone ?? 'default'}>
                  {kind === null ? row.kind : t(kind.labelKey)}
                </Tag>
                <Tag tone={status?.tone ?? 'default'}>
                  {status === null ? row.status : t(status.labelKey)}
                </Tag>
                <Tag tone="default">
                  {row.user_name || row.user_id}
                </Tag>
                {row.user_email ? <Tag tone="default">{row.user_email}</Tag> : null}
                {row.contact && row.contact !== row.user_email ? (
                  <Tag tone="default">{row.contact}</Tag>
                ) : null}
                <Tag tone="default">
                  {t('admin.feedback.meta.createdAt', { time: formatStorageDate(row.created_at) })}
                </Tag>
              </div>

              <div className="flex flex-col gap-1.5">
                <p className="text-caption font-semibold text-muted">
                  {t('admin.feedback.field.content')}
                </p>
                <p className="whitespace-pre-wrap text-ui leading-[var(--lh-body)] text-fg">
                  {row.content}
                </p>
              </div>

              <div className="flex flex-col gap-1.5">
                <p className="text-caption font-semibold text-muted">
                  {t('admin.feedback.field.attachments')}
                </p>
                {row.attachment_resource_ids.length === 0 ? (
                  <p className="text-caption text-muted">{t('admin.feedback.attachmentsEmpty')}</p>
                ) : (
                  <ul className="flex flex-wrap gap-1.5">
                    {row.attachment_resource_ids.map((id) => (
                      <li key={id}>
                        <Tag tone="default">{id}</Tag>
                      </li>
                    ))}
                  </ul>
                )}
              </div>

              {row.reply ? (
                <div className="flex flex-col gap-1.5">
                  <p className="text-caption font-semibold text-muted">
                    {t('admin.feedback.field.reply')}
                  </p>
                  <p className="whitespace-pre-wrap text-ui leading-[var(--lh-body)] text-fg">
                    {row.reply}
                  </p>
                  {row.replied_at ? (
                    <p className="text-caption text-muted">{formatStorageDate(row.replied_at)}</p>
                  ) : null}
                </div>
              ) : null}

              {row.handled_by !== undefined && row.handled_by !== '' ? (
                <div className="flex flex-col gap-1.5">
                  <p className="text-caption font-semibold text-muted">
                    {t('admin.feedback.field.handling')}
                  </p>
                  <p className="text-caption text-muted">
                    {t('admin.feedback.meta.handled', {
                      actor: row.handled_by,
                      time: formatStorageDate(row.handled_at ?? ''),
                    })}
                  </p>
                </div>
              ) : null}

              <label className="flex flex-col gap-1.5">
                <span className="text-caption font-semibold text-muted">
                  {t('admin.feedback.field.status')}
                </span>
                <Select
                  aria-label={t('admin.feedback.field.status')}
                  value={props.draftStatus}
                  disabled={props.submitting}
                  onValueChange={props.onStatusChange}
                  options={FEEDBACK_STATUS_OPTIONS.map((option) => ({
                    value: option.value,
                    label: t(option.labelKey),
                  }))}
                  className="w-48"
                />
              </label>

              <label className="flex flex-col gap-1.5">
                <span className="text-caption font-semibold text-muted">
                  {t('admin.feedback.field.adminNote')}
                </span>
                <Textarea
                  aria-label={t('admin.feedback.field.adminNote')}
                  value={props.draftNote}
                  rows={4}
                  disabled={props.submitting}
                  placeholder={t('admin.feedback.field.adminNotePlaceholder')}
                  onChange={(event) => props.onNoteChange(event.target.value)}
                />
              </label>

              <label className="flex flex-col gap-1.5">
                <span className="text-caption font-semibold text-muted">
                  {t('admin.feedback.field.reply')}
                </span>
                <Textarea
                  aria-label={t('admin.feedback.field.reply')}
                  value={props.draftReply}
                  rows={3}
                  disabled={props.submitting}
                  placeholder={t('admin.feedback.field.replyPlaceholder')}
                  onChange={(event) => props.onReplyChange(event.target.value)}
                />
              </label>

              <div className="flex justify-end gap-2">
                <Button variant="ghost" size="sm" disabled={props.submitting} onClick={props.onCancel}>
                  {t('admin.common.cancel')}
                </Button>
                <Button
                  variant="default"
                  size="sm"
                  disabled={props.submitting || props.draftStatus === ''}
                  onClick={props.onSubmit}
                >
                  {props.submitting ? t('admin.common.saving') : t('admin.feedback.save')}
                </Button>
              </div>
            </div>
          )}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
