import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import { FieldRow } from '@/shared/ui/field-row'
import type { AdminRow, ChannelWriteInput } from '../../model/types'

/**
 * 渠道编辑器弹窗（新建 / 编辑共用）。纯展示 + 回调；不直接发 IO，提交态与端口调用由 hook 注入。
 * 凭证不在展示 DTO 回显：编辑时 apiKey / secretKey 留空即保留旧值（后端 merge 语义）。
 */

function rowString(row: AdminRow | null, key: string): string {
  const value = row?.[key]
  return typeof value === 'string' ? value : ''
}

function rowModelsText(row: AdminRow | null): string {
  const value = row?.models
  return Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string').join('\n') : ''
}

/** 多行 / 逗号分隔模型清单 → 去空去重的字符串数组。 */
function parseModelsText(raw: string): string[] {
  const seen = new Set<string>()
  const models: string[] = []
  for (const part of raw.split(/[\n,]/)) {
    const model = part.trim()
    if (model === '' || seen.has(model)) continue
    seen.add(model)
    models.push(model)
  }
  return models
}

function rowNumber(row: AdminRow | null, key: string, fallback: number): number {
  const value = row?.[key]
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback
}

export function ChannelDialog(props: {
  open: boolean
  initial: AdminRow | null
  submitting: boolean
  onSubmit: (input: ChannelWriteInput) => void
  onCancel: () => void
}) {
  const t = useT()
  const editing = props.initial !== null
  const [name, setName] = useState(() => rowString(props.initial, 'name'))
  const [baseUrl, setBaseUrl] = useState(() => rowString(props.initial, 'baseUrl'))
  const [apiFormat, setApiFormat] = useState(() => rowString(props.initial, 'apiFormat'))
  const [concurrencyLimit, setConcurrencyLimit] = useState(() => rowNumber(props.initial, 'concurrencyLimit', 8))
  const [enabled, setEnabled] = useState(() => props.initial?.status === true)
  const [proxyUrl, setProxyUrl] = useState(() => rowString(props.initial, 'proxyUrl'))
  const [modelsText, setModelsText] = useState(() => rowModelsText(props.initial))
  const [apiKey, setApiKey] = useState('')
  const [secretKey, setSecretKey] = useState('')
  const [error, setError] = useState<MessageKey | null>(null)

  if (!props.open) return null

  const handleConfirm = () => {
    if (name.trim() === '' || baseUrl.trim() === '') {
      setError('admin.error.empty')
      return
    }
    // 新建必须提供 API Key；编辑留空表示保留旧凭证（后端 merge 语义）。
    if (!editing && apiKey.trim() === '') {
      setError('admin.error.empty')
      return
    }
    if (Number.isNaN(concurrencyLimit) || concurrencyLimit < 0) {
      setError('admin.error.invalidNumber')
      return
    }
    setError(null)
    props.onSubmit({
      name: name.trim(),
      baseUrl: baseUrl.trim(),
      apiFormat: apiFormat.trim(),
      concurrencyLimit,
      enabled,
      proxyUrl: proxyUrl.trim(),
      models: parseModelsText(modelsText),
      apiKey: apiKey.trim(),
      secretKey: secretKey.trim(),
    })
  }

  return (
    <ConfirmDialog
      open
      title={editing ? t('admin.dialog.channel.editTitle') : t('admin.dialog.channel.createTitle')}
      confirmLabel={t('admin.common.save')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={handleConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-3 px-4 pb-2">
        <FieldRow label={t('admin.field.name')} htmlFor="channel-name">
          <Input
            id="channel-name"
            value={name}
            onChange={(event) => setName(event.target.value)}
            placeholder={t('admin.field.name.placeholder')}
          />
        </FieldRow>
        <FieldRow label={t('admin.field.baseUrl')} htmlFor="channel-base-url">
          <Input
            id="channel-base-url"
            value={baseUrl}
            onChange={(event) => setBaseUrl(event.target.value)}
            placeholder={t('admin.field.baseUrl.placeholder')}
          />
        </FieldRow>
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.field.apiFormat')} htmlFor="channel-api-format">
            <Input
              id="channel-api-format"
              value={apiFormat}
              onChange={(event) => setApiFormat(event.target.value)}
              placeholder={t('admin.field.apiFormat.placeholder')}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.concurrencyLimit')} htmlFor="channel-concurrency">
            <Input
              id="channel-concurrency"
              type="number"
              min={0}
              value={concurrencyLimit}
              onChange={(event) => setConcurrencyLimit(Number(event.target.value))}
            />
          </FieldRow>
        </div>
        <FieldRow label={t('admin.field.proxyUrl')} htmlFor="channel-proxy-url">
          <Input
            id="channel-proxy-url"
            value={proxyUrl}
            onChange={(event) => setProxyUrl(event.target.value)}
            placeholder={t('admin.field.proxyUrl.placeholder')}
          />
        </FieldRow>
        <FieldRow label={t('admin.field.models')} htmlFor="channel-models">
          <Textarea
            id="channel-models"
            rows={2}
            value={modelsText}
            onChange={(event) => setModelsText(event.target.value)}
            placeholder={t('admin.field.models.placeholder')}
          />
        </FieldRow>
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.field.apiKey')} htmlFor="channel-api-key">
            <Input
              id="channel-api-key"
              type="password"
              value={apiKey}
              onChange={(event) => setApiKey(event.target.value)}
              placeholder={t('admin.field.apiKey.placeholder')}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.secretKey')} htmlFor="channel-secret-key">
            <Input
              id="channel-secret-key"
              type="password"
              value={secretKey}
              onChange={(event) => setSecretKey(event.target.value)}
              placeholder={t('admin.field.secretKey.placeholder')}
            />
          </FieldRow>
        </div>
        <FieldRow label={t('admin.field.enabled')}>
          <div className="flex h-9 items-center">
            <Switch checked={enabled} onCheckedChange={setEnabled} />
          </div>
        </FieldRow>
        {error !== null ? <p className="text-caption text-danger">{t(error)}</p> : null}
        {props.submitting ? (
          <p className="text-caption text-muted">{t('admin.dialog.submitting')}</p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}
