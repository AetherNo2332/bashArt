import { useEffect, useMemo, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Notice } from '@/shared/ui/notice'
import type { ProtocolMetadataDTO } from '@/capabilities/protocol'
import {
  batchProtocolCapability,
  batchProtocolErrorKey,
  batchProtocolImpact,
  summarizeBatchModels,
  validateBatchProtocol,
} from '../../model/batch-ops'
import type { AdminBatchResult, AdminChannelModelRecord } from '../../model/types'
import { ResultFailureNotice, WorkspaceDialog } from './dialog'
import { ProtocolPicker } from './protocol-picker'

/**
 * 批量修改协议对话框（跨渠道 / 单渠道共用，受控、无 IO）：
 * 从协议目录选择目标协议（复用 `protocol-catalog` 搜索 / 分组与 `ProtocolPicker`），
 * 展示受影响模型清单与数量；未选择协议、目标与当前协议全部一致时禁用提交。
 * 提交成功展示真实 updated 数并回调清空选择；失败保留分类原因且不关窗。
 */
export function BatchProtocolDialog(props: {
  open: boolean
  models: AdminChannelModelRecord[]
  protocols: readonly ProtocolMetadataDTO[]
  protocolsError?: unknown
  onRetryProtocols?: () => void
  busy: boolean
  onClose: () => void
  onSubmit: (ids: string[], protocol: string) => Promise<AdminBatchResult>
  onSaved?: (updated: number) => Promise<void> | void
}) {
  const t = useT()
  const [protocolId, setProtocolId] = useState('')
  const [failure, setFailure] = useState<{ ok: false; kind: string; message: string } | null>(null)
  const [success, setSuccess] = useState<number | null>(null)
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (!props.open) return
    setProtocolId('')
    setFailure(null)
    setSuccess(null)
    setSubmitting(false)
  }, [props.open])

  const capability = useMemo(() => batchProtocolCapability(props.models), [props.models])
  const validation = useMemo(
    () => validateBatchProtocol(props.models, props.protocols, protocolId),
    [props.models, props.protocols, protocolId],
  )
  const impact = useMemo(() => batchProtocolImpact(props.models, protocolId), [props.models, protocolId])
  const summaries = useMemo(() => summarizeBatchModels(props.models), [props.models])

  const dialogBusy = props.busy || submitting
  const canSubmit = validation.ok && impact.changed > 0 && !dialogBusy && success === null

  const close = () => {
    if (!dialogBusy) props.onClose()
  }

  const submit = async () => {
    if (!validation.ok || !canSubmit) return
    const ids = props.models.map((model) => model.id)
    setFailure(null)
    setSubmitting(true)
    try {
      const result = await props.onSubmit(ids, validation.protocol)
      if (!result.ok) {
        setFailure(result)
        return
      }
      setSuccess(result.updated)
      try {
        await props.onSaved?.(result.updated)
      } catch {
        // 保存已成功；刷新失败由调用方负责提示，不回滚成功事实。
      }
    } catch (err) {
      const shaped = err as Partial<{ kind: string; message: string }>
      setFailure({
        ok: false,
        kind: typeof shaped?.kind === 'string' ? shaped.kind : 'unknown',
        message: typeof shaped?.message === 'string' ? shaped.message : '',
      })
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <WorkspaceDialog
      open={props.open}
      title={t('admin.channelWorkspace.batchProtocol.title', { count: String(props.models.length) })}
      description={t('admin.channelWorkspace.batchProtocol.description')}
      busy={dialogBusy}
      onClose={close}
      footer={
        success !== null ? (
          <Button variant="default" size="sm" onClick={props.onClose}>
            {t('admin.common.close')}
          </Button>
        ) : (
          <>
            <Button variant="ghost" size="sm" disabled={dialogBusy} onClick={close}>
              {t('admin.common.cancel')}
            </Button>
            <Button
              variant="default"
              size="sm"
              disabled={!canSubmit}
              onClick={() => void submit()}
            >
              {t('admin.channelWorkspace.batchProtocol.submit')}
            </Button>
          </>
        )
      }
    >
      <div className="flex flex-col gap-3">
        {failure ? <ResultFailureNotice result={failure} /> : null}
        {success !== null ? (
          <Notice tone="info">
            {t('admin.channelWorkspace.batchProtocol.success', { count: String(success) })}
          </Notice>
        ) : (
          <>
            {props.models.length === 0 ? (
              <Notice tone="warning">{t(batchProtocolErrorKey('no_models'))}</Notice>
            ) : null}
            {capability.mixed ? (
              <Notice tone="warning">
                {t('admin.channelWorkspace.batchProtocol.mixedCapability')}
              </Notice>
            ) : null}

            <ProtocolPicker
              protocols={props.protocols}
              capability={capability.capability}
              value={protocolId}
              error={props.protocolsError}
              disabled={dialogBusy}
              onRetry={props.onRetryProtocols}
              onChange={(next) => {
                setProtocolId(next)
                setFailure(null)
              }}
            />

            {!validation.ok && validation.reason === 'protocol_empty' ? (
              <p className="text-caption text-muted">{t(batchProtocolErrorKey('protocol_empty'))}</p>
            ) : null}

            <Notice tone="info">{t('admin.channelWorkspace.batchProtocol.hint')}</Notice>

            <div className="flex flex-col gap-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-ui font-semibold text-fg">
                  {t('admin.channelWorkspace.batchProtocol.modelsTitle', {
                    count: String(summaries.length),
                  })}
                </h3>
                <span className="text-caption text-muted tabular-nums">
                  {t('admin.channelWorkspace.batchProtocol.impact', {
                    changed: String(impact.changed),
                    total: String(impact.total),
                  })}
                </span>
              </div>
              <div className="max-h-48 overflow-y-auto rounded-md border border-line bg-surface">
                <table className="w-full border-collapse text-left text-caption text-fg">
                  <thead className="border-b border-line bg-raised text-muted">
                    <tr>
                      <th className="px-3 py-2 font-medium">
                        {t('admin.channelWorkspace.batchProtocol.col.model')}
                      </th>
                      <th className="px-3 py-2 font-medium">
                        {t('admin.channelWorkspace.batchProtocol.col.channel')}
                      </th>
                      <th className="px-3 py-2 font-medium">
                        {t('admin.channelWorkspace.batchProtocol.col.protocol')}
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {summaries.map((model) => (
                      <tr key={model.id} className="border-b border-line-subtle last:border-b-0">
                        <td className="px-3 py-2 align-top">
                          <div className="font-medium">{model.name}</div>
                          <div className="font-mono text-muted">{model.modelKey}</div>
                        </td>
                        <td className="px-3 py-2 align-top">{model.channelName}</td>
                        <td className="px-3 py-2 align-top font-mono">
                          {model.protocol || t('admin.channelWorkspace.unconfigured')}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              {validation.ok && impact.changed === 0 && props.models.length > 0 ? (
                <p className="text-caption text-muted">
                  {t('admin.channelWorkspace.batchProtocol.noChange')}
                </p>
              ) : null}
            </div>
          </>
        )}
      </div>
    </WorkspaceDialog>
  )
}
