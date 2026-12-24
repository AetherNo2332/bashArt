import { useEffect, useMemo, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import {
  buildChannelHeadersJson,
  headerIssueKey,
  validateChannelHeaders,
  type ChannelHeaderRow,
} from '../../model/channel-headers'
import type { AdminActionResult } from '../../model/ports'
import type { AdminChannelRecord, ChannelWriteInput } from '../../model/types'
import { ChannelHeadersEditor } from './channel-headers-editor'
import { ResultFailureNotice, WorkspaceConfirm, WorkspaceDialog } from './dialog'

/**
 * 渠道新增 / 编辑表单。
 *
 * 凭证与自定义请求头永不在展示 DTO 回显：编辑时 apiKey / secretKey 留空保留服务端旧值；
 * 请求头空表不提交 `headersJson`（保留旧值），填写任意有效请求头则整体替换。
 * 未保存离开需二次确认；写失败保留分类化原因，不关闭弹窗、不造假成功。
 */
export function ChannelFormDialog(props: {
  open: boolean
  editing: AdminChannelRecord | null
  busy: boolean
  onClose: () => void
  onSubmit: (input: ChannelWriteInput) => Promise<AdminActionResult>
}) {
  const t = useT()
  const [name, setName] = useState('')
  const [baseUrl, setBaseUrl] = useState('')
  const [apiFormat, setApiFormat] = useState('')
  const [apiKey, setApiKey] = useState('')
  const [secretKey, setSecretKey] = useState('')
  const [proxyUrl, setProxyUrl] = useState('')
  const [concurrencyLimit, setConcurrencyLimit] = useState('8')
  const [enabled, setEnabled] = useState(true)
  const [headerRows, setHeaderRows] = useState<ChannelHeaderRow[]>([])
  const [errorKey, setErrorKey] = useState<MessageKey | null>(null)
  const [failure, setFailure] = useState<{ ok: false; kind: string; message: string } | null>(null)
  const [confirmLeave, setConfirmLeave] = useState(false)

  useEffect(() => {
    if (!props.open) return
    const item = props.editing
    setName(item?.name ?? '')
    setBaseUrl(item?.baseUrl ?? '')
    setApiFormat(item?.apiFormat ?? '')
    setApiKey('')
    setSecretKey('')
    setProxyUrl(item?.proxyUrl ?? '')
    setConcurrencyLimit(String(item?.concurrencyLimit ?? 8))
    setEnabled(item?.enabled ?? true)
    setHeaderRows([])
    setErrorKey(null)
    setFailure(null)
    setConfirmLeave(false)
  }, [props.open, props.editing])

  const headersValidation = useMemo(() => validateChannelHeaders(headerRows), [headerRows])
  const headersDirty = headerRows.some((row) => row.name.trim() !== '' || row.value.trim() !== '')

  const dirty =
    name !== (props.editing?.name ?? '') ||
    baseUrl !== (props.editing?.baseUrl ?? '') ||
    apiFormat !== (props.editing?.apiFormat ?? '') ||
    apiKey !== '' ||
    secretKey !== '' ||
    proxyUrl !== (props.editing?.proxyUrl ?? '') ||
    concurrencyLimit !== String(props.editing?.concurrencyLimit ?? 8) ||
    enabled !== (props.editing?.enabled ?? true) ||
    headersDirty

  const requestClose = () => {
    if (props.busy) return
    if (dirty) {
      setConfirmLeave(true)
      return
    }
    props.onClose()
  }

  const save = async () => {
    setErrorKey(null)
    setFailure(null)
    if (!name.trim()) {
      setErrorKey('admin.channelWorkspace.form.nameRequired')
      return
    }
    if (!baseUrl.trim()) {
      setErrorKey('admin.channelWorkspace.form.baseUrlRequired')
      return
    }
    if (!props.editing && !apiKey.trim()) {
      setErrorKey('admin.channelWorkspace.form.apiKeyRequired')
      return
    }
    const limit = Number(concurrencyLimit)
    if (!Number.isInteger(limit) || limit < 0) {
      setErrorKey('admin.channelWorkspace.form.concurrencyInvalid')
      return
    }
    const headers = buildChannelHeadersJson(headerRows)
    if (!headers.ok) {
      const code = headers.formIssue ?? headers.rowIssues[0]?.code
      setErrorKey(code ? headerIssueKey(code) : 'admin.channelWorkspace.form.headersInvalid')
      return
    }
    const result = await props.onSubmit({
      name: name.trim(),
      baseUrl: baseUrl.trim(),
      apiFormat: apiFormat.trim(),
      concurrencyLimit: limit,
      enabled,
      proxyUrl: proxyUrl.trim(),
      modelsJson: '',
      headersJson: headers.headersJson,
      apiKey: apiKey.trim(),
      secretKey: secretKey.trim(),
    })
    if (result.ok) {
      props.onClose()
      return
    }
    setFailure(result)
  }

  return (
    <>
      <WorkspaceDialog
        open={props.open}
        title={t(props.editing ? 'admin.channelWorkspace.dialog.editChannel' : 'admin.channelWorkspace.dialog.createChannel')}
        description={t('admin.channelWorkspace.dialog.channelDescription')}
        busy={props.busy}
        onClose={requestClose}
        footer={
          <>
            <Button variant="ghost" size="sm" disabled={props.busy} onClick={requestClose}>
              {t('admin.common.cancel')}
            </Button>
            <Button variant="default" size="sm" disabled={props.busy} onClick={() => void save()}>
              {t('admin.common.save')}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-3">
          {props.editing ? (
            <Notice tone="info">{t('admin.channelWorkspace.form.credentialHint')}</Notice>
          ) : null}
          {errorKey ? <Notice tone="danger">{t(errorKey)}</Notice> : null}
          {failure ? <ResultFailureNotice result={failure} /> : null}

          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.form.name')}</span>
            <Input value={name} maxLength={160} onChange={(event) => setName(event.target.value)} />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.form.baseUrl')}</span>
            <Input value={baseUrl} onChange={(event) => setBaseUrl(event.target.value)} />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.form.apiFormat')}</span>
            <Input value={apiFormat} onChange={(event) => setApiFormat(event.target.value)} />
          </label>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <label className="flex flex-col gap-1">
              <span className="text-caption text-muted">
                {t(props.editing ? 'admin.channelWorkspace.form.apiKeyEdit' : 'admin.channelWorkspace.form.apiKey')}
              </span>
              <Input
                type="password"
                autoComplete="new-password"
                value={apiKey}
                placeholder={props.editing ? t('admin.channelWorkspace.form.keepCredential') : ''}
                onChange={(event) => setApiKey(event.target.value)}
              />
            </label>
            <label className="flex flex-col gap-1">
              <span className="text-caption text-muted">
                {t(props.editing ? 'admin.channelWorkspace.form.secretKeyEdit' : 'admin.channelWorkspace.form.secretKey')}
              </span>
              <Input
                type="password"
                autoComplete="new-password"
                value={secretKey}
                placeholder={props.editing ? t('admin.channelWorkspace.form.keepCredential') : ''}
                onChange={(event) => setSecretKey(event.target.value)}
              />
            </label>
          </div>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.form.proxyUrl')}</span>
            <Input value={proxyUrl} onChange={(event) => setProxyUrl(event.target.value)} />
          </label>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <label className="flex flex-col gap-1">
              <span className="text-caption text-muted">{t('admin.channelWorkspace.form.concurrency')}</span>
              <Input
                type="number"
                min={0}
                max={999}
                value={concurrencyLimit}
                onChange={(event) => setConcurrencyLimit(event.target.value)}
              />
            </label>
            <label className="flex items-center gap-2 self-end pb-2">
              <input
                type="checkbox"
                checked={enabled}
                onChange={(event) => setEnabled(event.target.checked)}
              />
              <span className="text-ui text-fg">{t('admin.channelWorkspace.form.enabled')}</span>
            </label>
          </div>
          <Notice tone="info">
            {t(
              props.editing
                ? 'admin.channelWorkspace.form.headersEditHint'
                : 'admin.channelWorkspace.form.headersNewHint',
            )}
          </Notice>
          <ChannelHeadersEditor
            rows={headerRows}
            validation={headersValidation}
            disabled={props.busy}
            onChange={setHeaderRows}
          />
        </div>
      </WorkspaceDialog>
      <WorkspaceConfirm
        open={confirmLeave}
        title={t('admin.channelWorkspace.dialog.discardTitle')}
        description={t('admin.channelWorkspace.dialog.discardBody')}
        confirmLabel={t('admin.channelWorkspace.dialog.discard')}
        danger
        onCancel={() => setConfirmLeave(false)}
        onConfirm={() => {
          setConfirmLeave(false)
          props.onClose()
        }}
      />
    </>
  )
}
