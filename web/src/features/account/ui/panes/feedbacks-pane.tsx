import { useRef, useState, type ChangeEvent } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n/index'
import { Button } from '@/shared/ui/button'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { Tag, type TagTone } from '@/shared/ui/tag'
import { Textarea } from '@/shared/ui/textarea'
import { EmptyState } from '@/shared/ui/empty-state'
import { formatRecordTime } from '../../model/format'
import {
  FEEDBACK_ATTACHMENT_MAX,
  FEEDBACK_KINDS,
  feedbackAttachmentKind,
  validateFeedbackDraft,
  type FeedbackDraftErrors,
} from '../../model/validation'
import { useFeedbacks } from '../../hooks/use-feedbacks'
import type { FeedbackStatus } from '../../model/types'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

/** 状态 → 标签语义色；closed 为终态「已关闭」，不做独立归档。 */
const STATUS_TONE: Record<FeedbackStatus, TagTone> = {
  pending: 'info',
  processing: 'warning',
  resolved: 'success',
  closed: 'default',
}

/** 状态文案键（显式字面量，动态键不经 MessageKey 联合）。 */
const STATUS_KEY: Record<FeedbackStatus, MessageKey> = {
  pending: 'account.feedback.status.pending',
  processing: 'account.feedback.status.processing',
  resolved: 'account.feedback.status.resolved',
  closed: 'account.feedback.status.closed',
}

/** 分类文案键（对齐后端 `api.Kind*`）。 */
const KIND_KEY: Record<(typeof FEEDBACK_KINDS)[number], MessageKey> = {
  bug: 'account.feedback.kind.bug',
  feature: 'account.feedback.kind.feature',
  improvement: 'account.feedback.kind.improvement',
  other: 'account.feedback.kind.other',
}

/** 校验错误文案键。 */
const ERROR_KEYS: Record<
  keyof FeedbackDraftErrors,
  Partial<Record<string, MessageKey>>
> = {
  title: {
    empty: 'account.feedback.error.title.empty',
    tooLong: 'account.feedback.error.title.tooLong',
  },
  content: { tooLong: 'account.feedback.error.content.tooLong' },
  contact: { tooLong: 'account.feedback.error.contact.tooLong' },
  kind: { invalid: 'account.feedback.error.kind.invalid' },
}

interface FeedbackForm {
  title: string
  kind: string
  content: string
  contact: string
}

const EMPTY_FORM: FeedbackForm = { title: '', kind: FEEDBACK_KINDS[0], content: '', contact: '' }

/**
 * 反馈面板：提交表单（标题 / 类型 / 描述 / 联系方式 / 附件上传）+ 本人反馈列表。
 * 附件只存资源 id；上传经 assets 摄入链路，类型白名单与存在性 / 归属以后端门禁为准。
 */
export function FeedbacksPane({ ports }: PaneProps) {
  const t = useT()
  const kindOptions = FEEDBACK_KINDS.map((kind) => ({
    value: kind,
    label: t(KIND_KEY[kind]),
  }))
  const fileInputRef = useRef<HTMLInputElement>(null)
  const [form, setForm] = useState<FeedbackForm>(EMPTY_FORM)
  const [attachmentIds, setAttachmentIds] = useState<string[]>([])
  const [attachmentBusy, setAttachmentBusy] = useState(false)
  const [errors, setErrors] = useState<FeedbackDraftErrors>({})
  const [submitting, setSubmitting] = useState(false)
  const [notice, setNotice] = useState<{ tone: 'info' | 'danger'; text: string } | null>(null)
  const { items, filter, setFilter, loading, error, refresh } = useFeedbacks(ports)

  const patch = <K extends keyof FeedbackForm>(key: K, value: FeedbackForm[K]) => {
    setForm((prev) => ({ ...prev, [key]: value }))
    setErrors((prev) => ({ ...prev, [key]: undefined }))
  }

  const addAttachment = async (file: File) => {
    if (attachmentIds.length >= FEEDBACK_ATTACHMENT_MAX) {
      setNotice({ tone: 'danger', text: t('account.feedback.error.attachments.tooMany', { max: FEEDBACK_ATTACHMENT_MAX }) })
      return
    }
    if (!feedbackAttachmentKind(file)) {
      setNotice({ tone: 'danger', text: t('account.feedback.form.attachmentTypeInvalid') })
      return
    }
    setAttachmentBusy(true)
    const result = await ports.uploadFeedbackAttachment(file)
    setAttachmentBusy(false)
    if (result.ok) {
      setAttachmentIds((prev) => [...prev, result.resourceId])
      setNotice(null)
    } else {
      setNotice({ tone: 'danger', text: result.message || t('account.feedback.form.attachmentUploadFailed') })
    }
  }

  const onPickFiles = (event: ChangeEvent<HTMLInputElement>) => {
    const picked = Array.from(event.target.files ?? [])
    event.target.value = ''
    for (const file of picked) void addAttachment(file)
  }

  const removeAttachment = (id: string) => {
    setAttachmentIds((prev) => prev.filter((item) => item !== id))
  }

  const submit = async () => {
    const draft = {
      title: form.title.trim(),
      kind: form.kind,
      content: form.content.trim(),
      contact: form.contact.trim(),
      attachmentIds,
    }
    const nextErrors = validateFeedbackDraft(draft)
    setErrors(nextErrors)
    if (Object.keys(nextErrors).length > 0) return

    setSubmitting(true)
    setNotice(null)
    const result = await ports.submitFeedback(draft)
    setSubmitting(false)
    if (result.ok) {
      setForm(EMPTY_FORM)
      setAttachmentIds([])
      setNotice({ tone: 'info', text: t('account.feedback.submitSuccess') })
      setFilter('all')
      refresh()
    } else {
      setNotice({ tone: 'danger', text: result.message || t('account.feedback.submitFailed') })
    }
  }

  const errorText = (key: keyof FeedbackDraftErrors): string | undefined => {
    const issue = errors[key]
    if (!issue) return undefined
    const keyMessage = ERROR_KEYS[key]?.[issue]
    return keyMessage ? t(keyMessage) : undefined
  }

  return (
    <SettingsCard title={t('account.feedback.title')} description={t('account.feedback.description')}>
      <form className="flex flex-col gap-3" onSubmit={(event) => { event.preventDefault(); void submit() }}>
        <FieldRow label={t('account.feedback.form.title')} htmlFor="feedback-title">
          <Input
            id="feedback-title"
            value={form.title}
            onChange={(event) => patch('title', event.target.value)}
            aria-label={t('account.feedback.form.title')}
          />
        </FieldRow>
        {errorText('title') ? <p className="text-caption text-danger">{errorText('title')}</p> : null}

        <FieldRow label={t('account.feedback.form.kind')} htmlFor="feedback-kind">
          <Select
            value={form.kind}
            options={kindOptions}
            onValueChange={(value) => patch('kind', value)}
            aria-label={t('account.feedback.form.kind')}
          />
        </FieldRow>
        {errorText('kind') ? <p className="text-caption text-danger">{errorText('kind')}</p> : null}

        <FieldRow label={t('account.feedback.form.content')} htmlFor="feedback-content">
          <Textarea
            id="feedback-content"
            rows={4}
            value={form.content}
            onChange={(event) => patch('content', event.target.value)}
            aria-label={t('account.feedback.form.content')}
          />
        </FieldRow>
        {errorText('content') ? <p className="text-caption text-danger">{errorText('content')}</p> : null}

        <FieldRow
          label={t('account.feedback.form.contact')}
          hint={t('account.feedback.form.contactHint')}
          htmlFor="feedback-contact"
        >
          <Input
            id="feedback-contact"
            value={form.contact}
            onChange={(event) => patch('contact', event.target.value)}
            aria-label={t('account.feedback.form.contact')}
          />
        </FieldRow>
        {errorText('contact') ? <p className="text-caption text-danger">{errorText('contact')}</p> : null}

        <FieldRow
          label={t('account.feedback.form.attachments')}
          hint={t('account.feedback.form.attachmentsHint', { max: FEEDBACK_ATTACHMENT_MAX })}
          htmlFor="feedback-attachments"
        >
          <div className="flex flex-col gap-2">
            <div className="flex items-center gap-2">
              <input
                ref={fileInputRef}
                id="feedback-attachments"
                type="file"
                accept="image/*,video/*"
                multiple
                className="hidden"
                onChange={onPickFiles}
              />
              <Button
                type="button"
                variant="subtle"
                size="sm"
                disabled={attachmentBusy || attachmentIds.length >= FEEDBACK_ATTACHMENT_MAX}
                onClick={() => fileInputRef.current?.click()}
              >
                {t('account.feedback.form.uploadAttachment')}
              </Button>
              {attachmentBusy ? (
                <span className="text-caption text-muted">{t('account.feedback.form.attachmentUploading')}</span>
              ) : null}
            </div>
            {attachmentIds.length > 0 ? (
              <ul className="flex flex-wrap gap-1.5">
                {attachmentIds.map((id) => (
                  <li key={id}>
                    <Tag
                      tone="default"
                      closable
                      closeLabel={t('account.feedback.form.attachmentRemove')}
                      onClose={() => removeAttachment(id)}
                    >
                      {id}
                    </Tag>
                  </li>
                ))}
              </ul>
            ) : null}
          </div>
        </FieldRow>

        {notice ? (
          <Notice tone={notice.tone} radius="lg">
            {notice.text}
          </Notice>
        ) : null}

        <div className="flex items-center justify-end gap-2">
          <Button variant="outline" size="sm" type="submit" disabled={submitting || attachmentBusy}>
            {t('account.feedback.submit')}
          </Button>
        </div>
      </form>

      <div className="flex flex-wrap gap-2">
        {(['all', 'pending', 'processing', 'resolved', 'closed'] as const).map((status) => (
          <Button
            key={status}
            size="sm"
            variant={filter === status ? 'outline' : 'subtle'}
            aria-pressed={filter === status}
            onClick={() => setFilter(status)}
          >
            {t(status === 'all' ? 'account.feedback.all' : STATUS_KEY[status])}
          </Button>
        ))}
      </div>
      {loading ? (
        <p role="status">{t('account.feedback.loading')}</p>
      ) : error !== null ? (
        <Notice tone="danger">
          {t('account.feedback.loadFailed')} {error}
          <Button size="sm" variant="subtle" onClick={refresh}>{t('account.feedback.retry')}</Button>
        </Notice>
      ) : items.length === 0 ? (
        <EmptyState title={t('account.feedback.empty')} description={t('account.feedback.emptyHint')} />
      ) : (
        <ul className="flex flex-col gap-2">
          {items.map((item) => (
            <li
              key={item.id}
              className="flex flex-col gap-2 rounded-md border border-line-subtle bg-control-surface px-3 py-2"
            >
              <div className="flex items-center gap-3">
                <Tag tone={STATUS_TONE[item.status] ?? 'default'}>
                  {t(STATUS_KEY[item.status] ?? STATUS_KEY.closed)}
                </Tag>
                <Tag tone="default">{t(KIND_KEY[item.kind as (typeof FEEDBACK_KINDS)[number]] ?? KIND_KEY.other)}</Tag>
                <span className="min-w-0 flex-1 truncate text-ui text-fg">{item.title}</span>
                <span className="shrink-0 text-caption text-muted">{formatRecordTime(item.createdAt)}</span>
              </div>
              {item.content ? <p className="whitespace-pre-wrap break-words text-ui">{item.content}</p> : null}
              {item.reply ? (
                <p className="text-caption text-muted">
                  <span className="text-fg">{t('account.feedback.reply')}：</span>
                  {item.reply}
                </p>
              ) : null}
              {item.attachmentIds.length > 0 ? (
                <p className="text-caption text-muted">
                  {t('account.feedback.attachments', { count: item.attachmentIds.length })}
                  {item.attachmentIds.join('、')}
                </p>
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </SettingsCard>
  )
}
