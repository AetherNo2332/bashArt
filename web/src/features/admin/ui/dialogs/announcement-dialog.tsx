import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import { FieldRow } from '@/shared/ui/field-row'
import {
  ANNOUNCEMENT_CONTENT_MAX_RUNES,
  ANNOUNCEMENT_IMAGE_ID_MAX_RUNES,
  ANNOUNCEMENT_TITLE_MAX_RUNES,
  validateAnnouncementDraft,
} from '../../model/announcement-validation'
import type { AdminRow, AnnouncementWriteInput } from '../../model/types'

/**
 * 公告编辑器弹窗（新建 / 编辑共用）。纯展示 + 回调；不直接发 IO，提交态与端口调用由 hook 注入。
 * 标题分段与素材选择器不在本弹窗范围（见 lane 报告后置项）。
 */

const LEVEL_OPTIONS: ReadonlyArray<{ value: string; labelKey: MessageKey }> = [
  { value: 'info', labelKey: 'admin.field.level.info' },
  { value: 'success', labelKey: 'admin.field.level.success' },
  { value: 'warning', labelKey: 'admin.field.level.warning' },
  { value: 'critical', labelKey: 'admin.field.level.critical' },
]

function rowString(row: AdminRow | null, key: string): string {
  const value = row?.[key]
  return typeof value === 'string' ? value : ''
}

export function AnnouncementDialog(props: {
  open: boolean
  initial: AdminRow | null
  submitting: boolean
  onSubmit: (input: AnnouncementWriteInput) => void
  onCancel: () => void
}) {
  const t = useT()
  const [title, setTitle] = useState(() => rowString(props.initial, 'title'))
  const [content, setContent] = useState(() => rowString(props.initial, 'content'))
  const [imageResourceId, setImageResourceId] = useState(() => rowString(props.initial, 'imageResourceId'))
  const [level, setLevel] = useState(() => rowString(props.initial, 'level') || 'info')
  const [pinned, setPinned] = useState(() => props.initial?.pinned === true)
  const [error, setError] = useState<MessageKey | null>(null)

  if (!props.open) return null

  const handleConfirm = () => {
    const errors = validateAnnouncementDraft({
      title,
      content,
      imageResourceId,
      level,
    })
    if (errors.title === 'empty') {
      setError('admin.error.empty')
      return
    }
    if (
      errors.title === 'too_long' ||
      errors.content === 'too_long' ||
      errors.imageResourceId === 'too_long' ||
      errors.level === 'invalid_level'
    ) {
      setError('admin.error.invalid')
      return
    }
    setError(null)
    props.onSubmit({
      title: title.trim(),
      content: content.trim(),
      imageResourceId: imageResourceId.trim(),
      level,
      pinned,
    })
  }

  const editing = props.initial !== null
  return (
    <ConfirmDialog
      open
      title={editing ? t('admin.dialog.announcement.editTitle') : t('admin.dialog.announcement.createTitle')}
      confirmLabel={t('admin.common.save')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={handleConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-3 px-4 pb-2">
        <FieldRow label={t('admin.field.title')} htmlFor="announcement-title">
          <Input
            id="announcement-title"
            value={title}
            maxLength={ANNOUNCEMENT_TITLE_MAX_RUNES}
            onChange={(event) => setTitle(event.target.value)}
            placeholder={t('admin.field.title.placeholder')}
          />
        </FieldRow>
        <FieldRow label={t('admin.field.content')} htmlFor="announcement-content">
          <Textarea
            id="announcement-content"
            rows={4}
            maxLength={ANNOUNCEMENT_CONTENT_MAX_RUNES}
            value={content}
            onChange={(event) => setContent(event.target.value)}
            placeholder={t('admin.field.content.placeholder')}
          />
        </FieldRow>
        <FieldRow label={t('admin.field.imageResourceId')} htmlFor="announcement-image">
          <Input
            id="announcement-image"
            value={imageResourceId}
            maxLength={ANNOUNCEMENT_IMAGE_ID_MAX_RUNES}
            onChange={(event) => setImageResourceId(event.target.value)}
            placeholder={t('admin.field.imageResourceId.placeholder')}
          />
        </FieldRow>
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.field.level')}>
            <Select
              value={level}
              options={LEVEL_OPTIONS.map((option) => ({
                value: option.value,
                label: t(option.labelKey),
              }))}
              onValueChange={setLevel}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.pinned')}>
            <div className="flex h-9 items-center">
              <Switch checked={pinned} onCheckedChange={setPinned} />
            </div>
          </FieldRow>
        </div>
        {error !== null ? <p className="text-caption text-danger">{t(error)}</p> : null}
        {props.submitting ? (
          <p className="text-caption text-muted">{t('admin.dialog.submitting')}</p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}
