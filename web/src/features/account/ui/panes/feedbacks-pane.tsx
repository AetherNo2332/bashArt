import type { FormEvent } from 'react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Segmented } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import { Tag, type TagTone } from '@/shared/ui/tag'
import { Textarea } from '@/shared/ui/textarea'
import {
  resolveFeedbackErrorKey,
  useFeedbacks,
  type FeedbackFilter,
} from '../../hooks/use-feedbacks'
import { formatRecordTime } from '../../model/format'
import type { FeedbackCategory, FeedbackStatus } from '../../model/types'
import {
  FEEDBACK_CATEGORIES,
  FEEDBACK_CONTENT_MAX_LENGTH,
  FEEDBACK_TITLE_MAX_LENGTH,
} from '../../model/validation'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

const STATUS_LABEL_KEY: Record<FeedbackStatus, MessageKey> = {
  open: 'account.feedback.status.open',
  in_progress: 'account.feedback.status.in_progress',
  resolved: 'account.feedback.status.resolved',
  archived: 'account.feedback.status.archived',
}

const STATUS_TONE: Record<FeedbackStatus, TagTone> = {
  open: 'info',
  in_progress: 'warning',
  resolved: 'success',
  archived: 'default',
}

const CATEGORY_LABEL_KEY: Record<FeedbackCategory, MessageKey> = {
  bug: 'account.feedback.category.bug',
  feature: 'account.feedback.category.feature',
  billing: 'account.feedback.category.billing',
  other: 'account.feedback.category.other',
}

function categoryLabel(category: string, t: ReturnType<typeof useT>): string {
  const key = CATEGORY_LABEL_KEY[category as FeedbackCategory]
  return key ? t(key) : category
}

/**
 * 反馈分组：提交表单（类型 / 标题 / 内容）与本人反馈列表（状态筛选 / 加载 / 空态 / 失败重试 / 管理员回复）。
 * 所有 IO 经注入端口完成，不造假数据、不吞错。
 */
export function FeedbacksPane({ ports }: PaneProps) {
  const t = useT()
  const ctrl = useFeedbacks(ports)
  const { filter, status, items, loadError, draft, fieldErrors, submitting, notice } = ctrl

  const categoryOptions = FEEDBACK_CATEGORIES.map((value) => ({
    value,
    label: t(CATEGORY_LABEL_KEY[value]),
  }))

  const filterOptions: ReadonlyArray<{ value: FeedbackFilter; label: string }> = [
    { value: 'all', label: t('account.feedback.status.all') },
    { value: 'open', label: t('account.feedback.status.open') },
    { value: 'in_progress', label: t('account.feedback.status.in_progress') },
    { value: 'resolved', label: t('account.feedback.status.resolved') },
    { value: 'archived', label: t('account.feedback.status.archived') },
  ]

  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    void ctrl.submit()
  }

  return (
    <div className="flex flex-col gap-4">
      <SettingsCard
        title={t('account.feedback.submitTitle')}
        description={t('account.feedback.submitDescription')}
      >
        <form className="flex flex-col gap-4" noValidate onSubmit={onSubmit}>
          <FieldRow label={t('account.feedback.category')} htmlFor="account-feedback-category">
            <Select
              aria-label={t('account.feedback.category')}
              value={draft.category}
              disabled={submitting}
              options={categoryOptions}
              onValueChange={(next) => ctrl.patchDraft('category', next as FeedbackCategory)}
            />
          </FieldRow>

          <FieldRow label={t('account.feedback.titleLabel')} htmlFor="account-feedback-title">
            <Input
              id="account-feedback-title"
              value={draft.title}
              maxLength={FEEDBACK_TITLE_MAX_LENGTH}
              disabled={submitting}
              placeholder={t('account.feedback.titlePlaceholder')}
              onChange={(event) => ctrl.patchDraft('title', event.target.value)}
            />
            {fieldErrors.title ? (
              <p role="alert" className="text-caption text-danger">
                {fieldErrors.title === 'empty'
                  ? t('account.feedback.validation.titleEmpty')
                  : t('account.feedback.validation.titleTooLong', {
                      max: FEEDBACK_TITLE_MAX_LENGTH,
                    })}
              </p>
            ) : null}
          </FieldRow>

          <FieldRow label={t('account.feedback.contentLabel')} htmlFor="account-feedback-content">
            <Textarea
              id="account-feedback-content"
              rows={4}
              value={draft.content}
              maxLength={FEEDBACK_CONTENT_MAX_LENGTH}
              disabled={submitting}
              placeholder={t('account.feedback.contentPlaceholder')}
              onChange={(event) => ctrl.patchDraft('content', event.target.value)}
            />
            {fieldErrors.content ? (
              <p role="alert" className="text-caption text-danger">
                {fieldErrors.content === 'empty'
                  ? t('account.feedback.validation.contentEmpty')
                  : t('account.feedback.validation.contentTooLong', {
                      max: FEEDBACK_CONTENT_MAX_LENGTH,
                    })}
              </p>
            ) : null}
          </FieldRow>

          {notice ? (
            <Notice radius="lg" tone={notice.tone}>
              {t(notice.messageKey)}
              {notice.detail ? `: ${notice.detail}` : ''}
            </Notice>
          ) : null}

          <div className="flex justify-end">
            <Button type="submit" variant="default" size="sm" disabled={submitting}>
              {submitting ? t('account.feedback.submitting') : t('account.feedback.submit')}
            </Button>
          </div>
        </form>
      </SettingsCard>

      <SettingsCard
        title={t('account.feedback.title')}
        description={t('account.feedback.description')}
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Segmented
            value={filter}
            options={filterOptions}
            onValueChange={ctrl.setFilter}
            aria-label={t('account.feedback.status')}
          />
          <Button
            variant="outline"
            size="sm"
            disabled={status === 'loading'}
            onClick={ctrl.reload}
          >
            {t('account.feedback.refresh')}
          </Button>
        </div>

        {status === 'loading' ? (
          <div role="status" className="rounded-lg border border-dashed border-line-subtle bg-sunken px-4 py-8 text-center text-ui text-muted">
            {t('account.feedback.loading')}
          </div>
        ) : status === 'error' ? (
          <div className="flex flex-col gap-3">
            <Notice
              radius="lg"
              tone={loadError?.kind === 'unavailable' ? 'warning' : 'danger'}
            >
              {t(resolveFeedbackErrorKey(loadError?.kind ?? 'unknown', 'account.feedback.loadFailed'))}
              {loadError?.message ? `: ${loadError.message}` : ''}
            </Notice>
            <div className="flex justify-end">
              <Button variant="outline" size="sm" onClick={ctrl.reload}>
                {t('account.feedback.retry')}
              </Button>
            </div>
          </div>
        ) : items.length === 0 ? (
          <EmptyState
            title={t('account.feedback.empty')}
            description={t('account.feedback.emptyHint')}
          />
        ) : (
          <ul className="flex flex-col gap-3">
            {items.map((item) => {
              const createdLabel = formatRecordTime(item.createdAt)
              const repliedLabel = item.repliedAt ? formatRecordTime(item.repliedAt) : ''
              return (
                <li
                  key={item.id}
                  className="flex flex-col gap-2 rounded-md border border-line-subtle bg-control-surface px-3 py-3"
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <Tag tone={STATUS_TONE[item.status]}>{t(STATUS_LABEL_KEY[item.status])}</Tag>
                    <Tag tone="default">{categoryLabel(item.category, t)}</Tag>
                    <span className="min-w-0 flex-1 truncate text-ui font-medium text-fg">
                      {item.title}
                    </span>
                    {createdLabel ? (
                      <span className="shrink-0 text-caption text-muted">{createdLabel}</span>
                    ) : null}
                  </div>
                  <p className="whitespace-pre-wrap break-words text-ui leading-[var(--lh-body)] text-muted">
                    {item.content}
                  </p>
                  {item.adminReply.trim().length > 0 ? (
                    <div className="flex flex-col gap-1 rounded-md border border-line-subtle bg-sunken px-3 py-2">
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-caption font-medium text-fg">
                          {t('account.feedback.adminReply')}
                        </span>
                        {repliedLabel ? (
                          <span className="text-caption text-muted">{repliedLabel}</span>
                        ) : null}
                      </div>
                      <p className="whitespace-pre-wrap break-words text-ui leading-[var(--lh-body)] text-fg">
                        {item.adminReply}
                      </p>
                    </div>
                  ) : null}
                </li>
              )
            })}
          </ul>
        )}
      </SettingsCard>
    </div>
  )
}
