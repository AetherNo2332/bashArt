import { useEffect, useMemo, useState } from 'react'
import { useLocale, useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { formatCreditAmount } from '../../model/channel-pricing'
import {
  BATCH_PRICE_COLUMNS,
  batchRepriceErrorKey,
  batchRepriceImpact,
  buildBatchRepricePatch,
  emptyBatchRepriceDraft,
  setBatchPriceValue,
  summarizeBatchModels,
  toggleBatchPriceColumn,
  type BatchPriceField,
  type BatchRepriceDraft,
} from '../../model/batch-ops'
import type {
  AdminBatchResult,
  AdminChannelModelRecord,
  AdminChannelPricePatch,
} from '../../model/types'
import { ResultFailureNotice, WorkspaceDialog } from './dialog'

/**
 * 批量调价对话框（跨渠道 / 单渠道共用，受控、无 IO）：
 * 三列价格各自「启用修改」+ 积分输入，未勾选的列不下发；校验与换算全部由
 * `model/batch-ops` 与 `model/channel-pricing` 承担。提交成功展示真实 updated 数并回调清空选择；
 * 失败保留分类原因且不关窗、不假成功。
 */
export function BatchRepriceDialog(props: {
  open: boolean
  models: AdminChannelModelRecord[]
  busy: boolean
  onClose: () => void
  onSubmit: (ids: string[], patch: AdminChannelPricePatch) => Promise<AdminBatchResult>
  onSaved?: (updated: number) => Promise<void> | void
}) {
  const t = useT()
  const { locale } = useLocale()
  const [draft, setDraft] = useState<BatchRepriceDraft>(emptyBatchRepriceDraft)
  const [failure, setFailure] = useState<{ ok: false; kind: string; message: string } | null>(null)
  const [success, setSuccess] = useState<number | null>(null)
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (!props.open) return
    setDraft(emptyBatchRepriceDraft())
    setFailure(null)
    setSuccess(null)
    setSubmitting(false)
  }, [props.open])

  const build = useMemo(() => buildBatchRepricePatch(draft), [draft])
  const impact = useMemo(
    () => batchRepriceImpact(props.models, build.ok ? build.patch : {}),
    [props.models, build],
  )
  const summaries = useMemo(() => summarizeBatchModels(props.models), [props.models])
  const errorByField = useMemo(() => {
    const errors = new Map<BatchPriceField, MessageKey>()
    if (!build.ok) {
      for (const error of build.errors) {
        if (error.field) errors.set(error.field, batchRepriceErrorKey(error.reason))
      }
    }
    return errors
  }, [build])
  const noColumns = !build.ok && build.errors.some((error) => error.field === null)

  const dialogBusy = props.busy || submitting
  const canSubmit =
    build.ok && impact.changed > 0 && props.models.length > 0 && !dialogBusy && success === null

  const close = () => {
    if (!dialogBusy) props.onClose()
  }

  const submit = async () => {
    if (!build.ok || !canSubmit) return
    const ids = props.models.map((model) => model.id)
    setFailure(null)
    setSubmitting(true)
    try {
      const result = await props.onSubmit(ids, build.patch)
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
      title={t('admin.channelWorkspace.batchReprice.title', { count: String(props.models.length) })}
      description={t('admin.channelWorkspace.batchReprice.description')}
      wide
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
              {t('admin.channelWorkspace.batchReprice.submit', { count: String(impact.changed) })}
            </Button>
          </>
        )
      }
    >
      <div className="flex flex-col gap-3">
        {failure ? <ResultFailureNotice result={failure} /> : null}
        {success !== null ? (
          <Notice tone="info">
            {t('admin.channelWorkspace.batchReprice.success', { count: String(success) })}
          </Notice>
        ) : (
          <>
            <Notice tone="info">{t('admin.channelWorkspace.batchReprice.hint')}</Notice>

            <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
              {BATCH_PRICE_COLUMNS.map((column) => {
                const entry = draft[column.field]
                const errorKey = errorByField.get(column.field)
                return (
                  <section
                    key={column.field}
                    className="flex flex-col gap-2 rounded-md border border-line bg-surface p-3"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-ui font-medium text-fg">{t(column.labelKey)}</span>
                    </div>
                    <label className="flex items-center gap-2 text-caption text-muted">
                      <input
                        type="checkbox"
                        checked={entry.enabled}
                        disabled={dialogBusy}
                        aria-label={t('admin.channelWorkspace.batchReprice.enableColumn', {
                          column: t(column.labelKey),
                        })}
                        onChange={(event) =>
                          setDraft((current) =>
                            toggleBatchPriceColumn(current, column.field, event.target.checked),
                          )
                        }
                      />
                      <span>{t('admin.channelWorkspace.batchReprice.enable')}</span>
                    </label>
                    <Input
                      inputMode="decimal"
                      disabled={dialogBusy || !entry.enabled}
                      aria-label={t(column.labelKey)}
                      placeholder="0"
                      value={entry.value}
                      onChange={(event) =>
                        setDraft((current) =>
                          setBatchPriceValue(current, column.field, event.target.value),
                        )
                      }
                    />
                    {errorKey ? (
                      <p role="alert" className="text-caption text-danger">
                        {t(errorKey)}
                      </p>
                    ) : null}
                  </section>
                )
              })}
            </div>
            {noColumns ? (
              <p className="text-caption text-muted">
                {t(batchRepriceErrorKey('no_columns'))}
              </p>
            ) : null}

            <div className="flex flex-col gap-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-ui font-semibold text-fg">
                  {t('admin.channelWorkspace.batchReprice.modelsTitle', {
                    count: String(summaries.length),
                  })}
                </h3>
                <span className="text-caption text-muted tabular-nums">
                  {t('admin.channelWorkspace.batchReprice.impact', {
                    changed: String(impact.changed),
                    total: String(impact.total),
                  })}
                </span>
              </div>
              <div className="max-h-64 overflow-y-auto rounded-md border border-line bg-surface">
                <table className="w-full border-collapse text-left text-caption text-fg">
                  <thead className="border-b border-line bg-raised text-muted">
                    <tr>
                      <th className="px-3 py-2 font-medium">
                        {t('admin.channelWorkspace.batchReprice.col.model')}
                      </th>
                      <th className="px-3 py-2 font-medium">
                        {t('admin.channelWorkspace.batchReprice.col.channel')}
                      </th>
                      <th className="px-3 py-2 font-medium">
                        {t('admin.channelWorkspace.batchReprice.col.prices')}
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
                        <td className="px-3 py-2 align-top">
                          {model.priceConfigured ? (
                            <div className="flex flex-wrap gap-x-3 gap-y-1 tabular-nums">
                              <span>
                                {t('admin.channelWorkspace.batchReprice.current.unitPrice')}{' '}
                                {formatCreditAmount(model.unitPriceMicrocredits, locale)}
                              </span>
                              <span>
                                {t('admin.channelWorkspace.batchReprice.current.inputTokenPrice')}{' '}
                                {formatCreditAmount(model.inputTokenPriceMicrocredits, locale)}
                              </span>
                              <span>
                                {t('admin.channelWorkspace.batchReprice.current.outputTokenPrice')}{' '}
                                {formatCreditAmount(model.outputTokenPriceMicrocredits, locale)}
                              </span>
                            </div>
                          ) : (
                            <span className="text-muted">
                              {t('admin.channelWorkspace.tier.priceUnset')}
                            </span>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              {build.ok && impact.changed === 0 && props.models.length > 0 ? (
                <p className="text-caption text-muted">
                  {t('admin.channelWorkspace.batchReprice.noChange')}
                </p>
              ) : null}
            </div>
          </>
        )}
      </div>
    </WorkspaceDialog>
  )
}
