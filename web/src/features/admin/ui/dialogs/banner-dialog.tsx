import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Select } from '@/shared/ui/select'
import { Textarea } from '@/shared/ui/textarea'
import { FieldRow } from '@/shared/ui/field-row'
import {
  ANNOUNCEMENT_TITLE_MAX_RUNES,
  BANNER_LINK_MAX_RUNES,
  validateBannerLink,
  validateBannerRuns,
} from '../../model/announcement-validation'
import type { AdminRow, BannerTitleRunWrite, BannerWriteInput } from '../../model/types'

/** 窗口结束时刻不得早于开始时刻；两边都填才比较，空串表示未设置。 */
function windowValid(startsAt: string, endsAt: string): boolean {
  const start = Date.parse(startsAt.trim())
  const end = Date.parse(endsAt.trim())
  if (Number.isNaN(start) || Number.isNaN(end)) return true
  return end >= start
}

/** 读取行内既有标题分段；损坏 / 空值回落空数组。样式字段保留给编辑保存原样回传。 */
function rowTitleRuns(row: AdminRow | null): BannerTitleRunWrite[] {
  const raw = row?.titleRuns
  if (!Array.isArray(raw)) return []
  return raw.flatMap((entry) => {
    if (typeof entry !== 'object' || entry === null) return []
    const run = entry as Record<string, unknown>
    const text = typeof run.text === 'string' ? run.text : ''
    const font_size = typeof run.font_size === 'number' ? run.font_size : undefined
    const font_weight = typeof run.font_weight === 'string' ? run.font_weight : undefined
    const font_family = typeof run.font_family === 'string' ? run.font_family : undefined
    const color = typeof run.color === 'string' ? run.color : undefined
    return [{ text, font_size, font_weight, font_family, color }]
  })
}

/**
 * 常驻横幅编辑器弹窗（新建 / 编辑共用）。纯展示 + 回调；不直接发 IO，提交态与端口调用由 hook 注入。
 * 分段样式编辑器（字号 / 字重 / 颜色 / 多段重排）后置；编辑保存时既有分段样式原样保留，不重做分段。
 */

const NOTICE_TYPE_OPTIONS: ReadonlyArray<{ value: string; labelKey: MessageKey }> = [
  { value: 'notice', labelKey: 'admin.field.noticeType.notice' },
  { value: 'activity', labelKey: 'admin.field.noticeType.activity' },
  { value: 'update', labelKey: 'admin.field.noticeType.update' },
  { value: 'warning', labelKey: 'admin.field.noticeType.warning' },
]

const STATUS_OPTIONS: ReadonlyArray<{ value: string; labelKey: MessageKey }> = [
  { value: 'active', labelKey: 'admin.status.active' },
  { value: 'inactive', labelKey: 'admin.status.inactive' },
]

function rowString(row: AdminRow | null, key: string): string {
  const value = row?.[key]
  return typeof value === 'string' ? value : value === null || value === undefined ? '' : String(value)
}

function rowNumber(row: AdminRow | null, key: string, fallback: number): number {
  const value = row?.[key]
  const parsed = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(parsed) ? parsed : fallback
}

export function BannerDialog(props: {
  open: boolean
  initial: AdminRow | null
  submitting: boolean
  onSubmit: (input: BannerWriteInput) => void
  onCancel: () => void
}) {
  const t = useT()
  const [title, setTitle] = useState(() => rowString(props.initial, 'title'))
  const [noticeType, setNoticeType] = useState(() => rowString(props.initial, 'noticeType') || 'notice')
  const [link, setLink] = useState(() => rowString(props.initial, 'link'))
  const [status, setStatus] = useState(() => rowString(props.initial, 'status') || 'active')
  const [sortOrder, setSortOrder] = useState<number | null>(() => rowNumber(props.initial, 'sortOrder', 0))
  const [startsAt, setStartsAt] = useState(() => rowString(props.initial, 'startsAt'))
  const [endsAt, setEndsAt] = useState(() => rowString(props.initial, 'endsAt'))
  const [error, setError] = useState<MessageKey | null>(null)

  if (!props.open) return null

  const handleConfirm = () => {
    if (title.trim() === '') {
      setError('admin.error.empty')
      return
    }
    const existingRuns = rowTitleRuns(props.initial)
    const firstRun: BannerTitleRunWrite = existingRuns[0] ?? { text: title.trim() }
    firstRun.text = title.trim()
    const titleRuns = existingRuns.length > 0 ? existingRuns : [firstRun]
    if (validateBannerLink(link) !== null || validateBannerRuns(titleRuns) !== null || !windowValid(startsAt, endsAt)) {
      setError('admin.error.invalid')
      return
    }
    setError(null)
    props.onSubmit({
      title: title.trim(),
      titleRuns,
      noticeType,
      link: link.trim(),
      status,
      sortOrder: typeof sortOrder === 'number' && Number.isFinite(sortOrder) ? sortOrder : 0,
      startsAt: startsAt.trim() === '' ? null : startsAt.trim(),
      endsAt: endsAt.trim() === '' ? null : endsAt.trim(),
    })
  }

  const editing = props.initial !== null
  return (
    <ConfirmDialog
      open
      title={editing ? t('admin.dialog.banner.editTitle') : t('admin.dialog.banner.createTitle')}
      confirmLabel={t('admin.common.save')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={handleConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-3 px-4 pb-2">
        <FieldRow label={t('admin.field.title')} htmlFor="banner-title">
          <Textarea
            id="banner-title"
            rows={2}
            maxLength={ANNOUNCEMENT_TITLE_MAX_RUNES}
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            placeholder={t('admin.field.title.placeholder')}
          />
        </FieldRow>
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.field.noticeType')}>
            <Select
              value={noticeType}
              options={NOTICE_TYPE_OPTIONS.map((option) => ({
                value: option.value,
                label: t(option.labelKey),
              }))}
              onValueChange={setNoticeType}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.status')}>
            <Select
              value={status}
              options={STATUS_OPTIONS.map((option) => ({
                value: option.value,
                label: t(option.labelKey),
              }))}
              onValueChange={setStatus}
            />
          </FieldRow>
        </div>
        <FieldRow label={t('admin.field.link')} htmlFor="banner-link">
          <Input
            id="banner-link"
            value={link}
            maxLength={BANNER_LINK_MAX_RUNES}
            onChange={(event) => setLink(event.target.value)}
            placeholder={t('admin.field.link.placeholder')}
          />
        </FieldRow>
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.field.sortOrder')}>
            <InputNumber value={sortOrder} min={0} onChange={setSortOrder} />
          </FieldRow>
          <FieldRow label={t('admin.field.endsAt')} hint={t('admin.field.windowHint')}>
            <div className="grid grid-cols-2 gap-2">
              <Input
                aria-label={t('admin.field.startsAt')}
                value={startsAt}
                onChange={(event) => setStartsAt(event.target.value)}
                placeholder="2026-12-19T00:00:00Z"
              />
              <Input
                aria-label={t('admin.field.endsAt')}
                value={endsAt}
                onChange={(event) => setEndsAt(event.target.value)}
                placeholder="2026-12-19T23:59:59Z"
              />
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
