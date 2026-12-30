import { Plus, ShieldAlert, Trash2 } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import {
  MAX_CHANNEL_HEADERS,
  headerIssueKey,
  isSensitiveHeaderName,
  type ChannelHeaderRow,
  type ChannelHeadersValidation,
} from '../../model/channel-headers'

/**
 * 渠道自定义请求头编辑器（纯受控组件，无 IO）。
 *
 * 行草稿与校验结果都由调用方持有（校验在 model/channel-headers）；
 * 这里只做行增删、名称 / 值输入、逐行分类错误展示与敏感头脱敏提示。
 */
export function ChannelHeadersEditor(props: {
  rows: ChannelHeaderRow[]
  validation: ChannelHeadersValidation
  disabled?: boolean
  onChange: (rows: ChannelHeaderRow[]) => void
}) {
  const t = useT()
  const rows = props.rows
  const disabled = props.disabled === true
  const rowIssues = props.validation.ok ? [] : props.validation.rowIssues
  const rowErrorByIndex = new Map<number, string>()
  for (const issue of rowIssues) {
    if (!rowErrorByIndex.has(issue.rowIndex)) rowErrorByIndex.set(issue.rowIndex, t(headerIssueKey(issue.code)))
  }
  const formError =
    !props.validation.ok && props.validation.formIssue ? t(headerIssueKey(props.validation.formIssue)) : null
  const hasSensitive = rows.some((row) => isSensitiveHeaderName(row.name))

  const updateRow = (index: number, patch: Partial<ChannelHeaderRow>) => {
    props.onChange(rows.map((row, itemIndex) => (itemIndex === index ? { ...row, ...patch } : row)))
  }
  const addRow = () => {
    if (disabled || rows.length >= MAX_CHANNEL_HEADERS) return
    props.onChange([...rows, { name: '', value: '' }])
  }
  const removeRow = (index: number) => {
    if (disabled) return
    props.onChange(rows.filter((_, itemIndex) => itemIndex !== index))
  }

  return (
    <div className="flex flex-col gap-2 rounded-md border border-line bg-surface p-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="text-ui font-medium text-fg">{t('admin.channelWorkspace.headers.title')}</p>
          <p className="mt-0.5 text-caption text-muted">{t('admin.channelWorkspace.headers.hint')}</p>
        </div>
        <span className="text-caption text-muted tabular-nums">
          {t('admin.channelWorkspace.headers.count', {
            count: String(rows.length),
            max: String(MAX_CHANNEL_HEADERS),
          })}
        </span>
      </div>

      {rows.length === 0 ? (
        <p className="rounded-md border border-dashed border-line px-3 py-4 text-center text-caption text-muted">
          {t('admin.channelWorkspace.headers.empty')}
        </p>
      ) : (
        <div className="flex flex-col gap-2">
          {rows.map((row, index) => {
            const position = String(index + 1)
            const sensitive = isSensitiveHeaderName(row.name)
            const rowError = rowErrorByIndex.get(index)
            return (
              <div key={index} className="flex flex-col gap-1">
                <div className="grid min-w-0 grid-cols-[minmax(0,0.8fr)_minmax(0,1.2fr)_auto] items-center gap-2">
                  <Input
                    value={row.name}
                    disabled={disabled}
                    aria-label={t('admin.channelWorkspace.headers.nameAria', { index: position })}
                    placeholder={t('admin.channelWorkspace.headers.namePlaceholder')}
                    aria-invalid={rowError ? true : undefined}
                    onChange={(event) => updateRow(index, { name: event.target.value })}
                  />
                  <Input
                    type={sensitive ? 'password' : 'text'}
                    autoComplete="off"
                    value={row.value}
                    disabled={disabled}
                    aria-label={t('admin.channelWorkspace.headers.valueAria', { index: position })}
                    placeholder={t('admin.channelWorkspace.headers.valuePlaceholder')}
                    aria-invalid={rowError ? true : undefined}
                    onChange={(event) => updateRow(index, { value: event.target.value })}
                  />
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    disabled={disabled}
                    aria-label={t('admin.channelWorkspace.headers.removeAria', { index: position })}
                    onClick={() => removeRow(index)}
                  >
                    <Trash2 className="size-3.5" />
                  </Button>
                </div>
                <div className="flex flex-wrap items-center gap-2 px-0.5">
                  {sensitive ? (
                    <span className="inline-flex items-center gap-1 rounded border border-warning-soft bg-warning-soft px-1.5 py-0.5 text-caption text-warning">
                      <ShieldAlert className="size-3" />
                      {t('admin.channelWorkspace.headers.sensitiveBadge')}
                    </span>
                  ) : null}
                  {rowError ? <span className="text-caption text-danger">{rowError}</span> : null}
                </div>
              </div>
            )
          })}
        </div>
      )}

      {hasSensitive ? (
        <p className="flex items-start gap-1.5 text-caption text-warning">
          <ShieldAlert className="mt-0.5 size-3.5 shrink-0" />
          <span>{t('admin.channelWorkspace.headers.sensitiveHint')}</span>
        </p>
      ) : null}
      {formError ? <p className="text-caption text-danger">{formError}</p> : null}

      <div>
        <Button
          variant="outline"
          size="sm"
          disabled={disabled || rows.length >= MAX_CHANNEL_HEADERS}
          onClick={addRow}
        >
          <Plus className="size-3.5" />
          {t('admin.channelWorkspace.headers.add')}
        </Button>
      </div>
    </div>
  )
}
