import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Notice, type NoticeTone } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { configById } from '../../model/route'
import type { AdminPorts, AdminWriteResult } from '../../model/ports'
import type {
  AdminPaymentChannelCatalog,
  AdminPaymentChannelConfig,
  AdminPaymentChannelWrite,
  AdminPaymentProbeResult,
  AdminPaymentProduct,
  AdminPaymentSettings,
  AdminRow,
  AdminRowValue,
} from '../../model/types'
import { StatusBadge } from '../controls/status-badge'
import { PaymentChannelDialog } from '../dialogs/payment-channel-dialog'

/**
 * 支付渠道配置管理面专用面板（P1a）。
 *
 * 由 `admin-shell.tsx` 的 ConfigBody 按 config.id 分派；字段清单、支付方式、能力、
 * 列与动作文案全部来自后端 manifest 派生数据与注册表声明，不手写渠道 key 映射表。
 * 三个面板各自消费 `AdminPorts` 注入的能力轴，不发 fetch、不伪造数据或成功回执。
 */

type Toast = { tone: NoticeTone; text: string } | null

function failureText(result: AdminWriteResult, fallback: MessageKey): string {
  return result.ok ? '' : result.message || ''
}

// ── 渠道配置 ────────────────────────────────────────────────────────────────

export function PaymentChannelsPane(props: { ports: AdminPorts }) {
  const t = useT()
  const config = configById('payment-channels')
  const [catalog, setCatalog] = useState<AdminPaymentChannelCatalog[]>([])
  const [configs, setConfigs] = useState<AdminPaymentChannelConfig[]>([])
  const [status, setStatus] = useState<'loading' | 'ready' | 'unavailable'>('loading')
  const [reloadKey, setReloadKey] = useState(0)
  const [toast, setToast] = useState<Toast>(null)
  const [selected, setSelected] = useState<{
    catalog: AdminPaymentChannelCatalog
    config: AdminPaymentChannelConfig | null
  } | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const [probing, setProbing] = useState(false)
  const [probeResult, setProbeResult] = useState<AdminPaymentProbeResult | null>(null)
  const [dialogError, setDialogError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    setStatus('loading')
    void (async () => {
      try {
        const [nextCatalog, nextConfigs] = await Promise.all([
          props.ports.listPaymentChannelCatalog(),
          props.ports.listPaymentChannelConfigs(),
        ])
        if (!alive) return
        if (nextCatalog === null || nextConfigs === null) {
          setStatus('unavailable')
          return
        }
        setCatalog(nextCatalog)
        setConfigs(nextConfigs)
        setStatus('ready')
      } catch {
        if (alive) setStatus('unavailable')
      }
    })()
    return () => {
      alive = false
    }
  }, [props.ports, reloadKey])

  const byId = new Map(configs.map((entry) => [entry.channelId, entry]))
  const columns = config?.columns ?? []
  const toolbarActions = config?.actions ?? []
  const rowActions = config?.rowActions ?? []

  const reload = () => setReloadKey((key) => key + 1)

  const openConfigure = async (entry: AdminPaymentChannelCatalog) => {
    setDialogError(null)
    setProbeResult(null)
    let latest = byId.get(entry.id) ?? null
    try {
      const fetched = await props.ports.getPaymentChannelConfig(entry.id)
      if (fetched !== null) latest = fetched
    } catch {
      // 单渠道读取失败时退回到列表已拿到的快照，不假装不存在。
    }
    setSelected({ catalog: entry, config: latest })
  }

  const handleSave = async (write: AdminPaymentChannelWrite) => {
    if (selected === null) return
    setSubmitting(true)
    setDialogError(null)
    try {
      const result = await props.ports.savePaymentChannelConfig(selected.catalog.id, write)
      if (result.ok) {
        setSelected(null)
        setToast({
          tone: 'info',
          text: t('admin.dialog.paymentChannel.saveSuccess', { version: result.revision ?? 0 }),
        })
        reload()
      } else {
        const detail = failureText(result, 'admin.dialog.paymentChannel.saveFailed')
        setDialogError(t('admin.dialog.paymentChannel.saveFailed', { detail }))
      }
    } catch (err) {
      const detail = err instanceof Error ? err.message : String(err)
      setDialogError(t('admin.dialog.paymentChannel.saveFailed', { detail }))
    } finally {
      setSubmitting(false)
    }
  }

  const handleProbe = async () => {
    if (selected === null) return
    setProbing(true)
    try {
      const result = await props.ports.probePaymentChannel(selected.catalog.id)
      setProbeResult(result)
    } catch (err) {
      setProbeResult({
        ok: false,
        message: err instanceof Error ? err.message : String(err),
      })
    } finally {
      setProbing(false)
    }
  }

  const handleRowAction = async (intent: string, entry: AdminPaymentChannelCatalog) => {
    const current = byId.get(entry.id) ?? null
    if (intent === 'editPaymentChannelConfig') {
      await openConfigure(entry)
      return
    }
    if (intent === 'enablePaymentChannel') {
      const result = await props.ports.enablePaymentChannel(entry.id, !(current?.enabled ?? false))
      setToast(
        result.ok
          ? { tone: 'info', text: t('admin.channel.toggle.done') }
          : { tone: 'danger', text: t('admin.channel.toggle.failed') + (result.message ? `: ${result.message}` : '') },
      )
      if (result.ok) reload()
      return
    }
    if (intent === 'probePaymentChannel') {
      try {
        const probe = await props.ports.probePaymentChannel(entry.id)
        if (probe === null) {
          setToast({ tone: 'warning', text: t('admin.dialog.paymentChannel.unavailable') })
          return
        }
        setToast({
          tone: probe.ok ? 'info' : 'danger',
          text: t(
            (probe.ok
              ? 'admin.dialog.paymentChannel.probeOk'
              : 'admin.dialog.paymentChannel.probeFailed') as MessageKey,
            { detail: probe.message },
          ),
        })
      } catch (err) {
        setToast({
          tone: 'danger',
          text: t('admin.dialog.paymentChannel.probeFailed', {
            detail: err instanceof Error ? err.message : String(err),
          }),
        })
      }
    }
  }

  return (
    <div className="flex flex-col gap-3">
      {toolbarActions.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2">
          {toolbarActions.map((action) => (
            <Button
              key={action.key}
              variant={action.variant ?? 'outline'}
              size="sm"
              disabled={status === 'unavailable' || action.disabled === true}
              onClick={action.intent === 'refreshPaymentChannelCatalog' ? reload : undefined}
            >
              {t(action.labelKey as MessageKey)}
            </Button>
          ))}
        </div>
      ) : null}

      {toast ? <Notice tone={toast.tone}>{toast.text}</Notice> : null}
      {status === 'unavailable' ? (
        <Notice tone="warning">{t('admin.dialog.paymentChannel.unavailable')}</Notice>
      ) : null}

      {catalog.length === 0 ? (
        <EmptyState
          variant="prominent"
          title={t('admin.common.emptyTitle')}
          description={t('admin.common.emptyHint')}
        />
      ) : (
        <div className="overflow-x-auto rounded-md border border-line bg-surface">
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                {columns.map((column) => (
                  <th
                    key={column.key}
                    className="px-3 py-2 text-left text-caption font-semibold text-muted"
                  >
                    {t(column.labelKey as MessageKey)}
                  </th>
                ))}
                {rowActions.length > 0 ? (
                  <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
                    {t('admin.column.actions')}
                  </th>
                ) : null}
              </tr>
            </thead>
            <tbody>
              {catalog.map((entry) => {
                const current = byId.get(entry.id)
                const row: AdminRow = {
                  id: entry.id,
                  channel: entry.label,
                  status: current?.status ?? 'unconfigured',
                  paymentMethods: Object.entries(entry.paymentMethods)
                    .map(([key, label]) => label || key)
                    .join(' · '),
                  version: current?.version ?? 0,
                  time: current?.updatedAt ?? '',
                }
                return (
                  <tr
                    key={entry.id}
                    className="h-11 border-b border-line last:border-b-0 hover:bg-raised"
                  >
                    {columns.map((column) => {
                      const value = row[column.key] ?? null
                      const text = value === null ? '' : String(value)
                      return (
                        <td key={column.key} className="max-w-64 truncate px-3 py-2 text-fg">
                          {column.toneKey === 'badge' ? <StatusBadge status={text} /> : text}
                        </td>
                      )
                    })}
                    {rowActions.length > 0 ? (
                      <td className="px-3 py-2">
                        <div className="flex justify-end gap-1.5">
                          {rowActions.map((action) => (
                            <Button
                              key={action.key}
                              variant={action.variant ?? 'outline'}
                              size="sm"
                              disabled={status === 'unavailable'}
                              onClick={
                                action.intent !== undefined
                                  ? () => void handleRowAction(action.intent, entry)
                                  : undefined
                              }
                            >
                              {t(action.labelKey as MessageKey)}
                            </Button>
                          ))}
                        </div>
                      </td>
                    ) : null}
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}

      {selected !== null ? (
        <PaymentChannelDialog
          key={selected.catalog.id}
          open
          catalog={selected.catalog}
          config={selected.config}
          submitting={submitting}
          probing={probing}
          probeResult={probeResult}
          error={dialogError}
          onSubmit={(write) => void handleSave(write)}
          onProbe={() => void handleProbe()}
          onCancel={() => setSelected(null)}
        />
      ) : null}
    </div>
  )
}

// ── 商品目录（读面 + 写面）──────────────────────────────────────────────────

const EMPTY_PRODUCT: AdminPaymentProduct = {
  id: '',
  name: '',
  kind: 'credits',
  microcredits: 0,
  priceCents: 0,
  currency: 'CNY',
  stock: 0,
  active: true,
  storageBytes: 0,
  storageDays: 0,
  durationMode: 'days',
  perUserLimit: 0,
}

/** 商品分页大小：后端默认 30 / 上限 100，管理员页取 20。 */
const PRODUCT_PAGE_SIZE = 20

/** 列表行 → 编辑草稿；行由 payment 端口按 wire 字段投影，这里只做形状搬运。 */
function draftFromRow(row: AdminRow): AdminPaymentProduct {
  const text = (value: AdminRowValue | undefined): string =>
    value === null || value === undefined ? '' : String(value)
  const num = (value: AdminRowValue | undefined): number => {
    const parsed = Number(value ?? 0)
    return Number.isFinite(parsed) ? parsed : 0
  }
  const microcredits = row.microcredits
  return {
    id: text(row.id),
    name: text(row.name),
    kind: text(row.kind),
    microcredits:
      typeof microcredits === 'number' || typeof microcredits === 'string' ? microcredits : 0,
    priceCents: num(row.priceCents),
    currency: text(row.currency),
    stock: num(row.stock),
    active: row.active === true,
    storageBytes: num(row.storageBytes),
    storageDays: num(row.storageDays),
    durationMode: text(row.durationMode) === 'permanent' ? 'permanent' : 'days',
    perUserLimit: num(row.perUserLimit),
  }
}

/**
 * 商品表单本地校验：规则与后端 `ValidateProduct` 对齐——名称必填；storage 商品容量字节须为正；
 * 按天（`days`）商品有效期天数须为正；永久（`permanent`）商品有效期天数强制为 0。
 * 返回空串表示可提交；否则返回对应通用错误文案键。
 */
function productInvalidReason(draft: AdminPaymentProduct): MessageKey | '' {
  if (draft.name.trim() === '') return 'admin.error.empty'
  if (draft.kind === 'storage') {
    if (draft.storageBytes <= 0) return 'admin.error.invalid'
    if (draft.durationMode === 'days' && draft.storageDays <= 0) return 'admin.error.invalid'
  }
  return ''
}

export function PaymentProductsPane(props: { ports: AdminPorts }) {
  const t = useT()
  const config = configById('payment-products')
  const [rows, setRows] = useState<AdminRow[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [status, setStatus] = useState<'loading' | 'ready' | 'unavailable'>('loading')
  const [reloadKey, setReloadKey] = useState(0)
  const [draft, setDraft] = useState<AdminPaymentProduct>(EMPTY_PRODUCT)
  const [active, setActive] = useState(true)
  const [submitting, setSubmitting] = useState(false)
  const [toast, setToast] = useState<Toast>(null)

  useEffect(() => {
    let alive = true
    setStatus('loading')
    void (async () => {
      try {
        const result = await props.ports.listPaymentProducts({
          page,
          pageSize: PRODUCT_PAGE_SIZE,
        })
        if (!alive) return
        if (result === null) {
          setRows([])
          setTotal(0)
          setStatus('unavailable')
          return
        }
        setRows(result.rows)
        setTotal(result.total)
        setStatus('ready')
      } catch {
        if (!alive) return
        setRows([])
        setTotal(0)
        setStatus('unavailable')
      }
    })()
    return () => {
      alive = false
    }
  }, [props.ports, page, reloadKey])

  const columns = config?.columns ?? []
  const toolbarActions = config?.actions ?? []
  const rowActions = config?.rowActions ?? []
  const totalPages = Math.max(1, Math.ceil(total / PRODUCT_PAGE_SIZE))

  const reload = () => setReloadKey((key) => key + 1)

  const patch = <K extends keyof AdminPaymentProduct>(key: K, value: AdminPaymentProduct[K]) =>
    setDraft((current) => ({ ...current, [key]: value }))

  const permanent = draft.durationMode === 'permanent'
  const invalidReason = productInvalidReason(draft)

  const onDurationModeChange = (next: string) => {
    const mode: 'days' | 'permanent' = next === 'permanent' ? 'permanent' : 'days'
    setDraft((current) => ({
      ...current,
      durationMode: mode,
      storageDays: mode === 'permanent' ? 0 : current.storageDays,
    }))
  }

  const resetDraft = () => {
    setDraft(EMPTY_PRODUCT)
    setActive(true)
    setToast(null)
  }

  const submit = async () => {
    if (invalidReason !== '') return
    setSubmitting(true)
    setToast(null)
    try {
      const result =
        draft.id.trim() === ''
          ? await props.ports.createPaymentProduct(draft)
          : await props.ports.updatePaymentProduct(draft.id.trim(), draft)
      setToast(
        result.ok
          ? {
              tone: 'info',
              text: t(
                draft.id.trim() === ''
                  ? 'admin.dialog.paymentProduct.created'
                  : 'admin.dialog.paymentProduct.updated',
              ),
            }
          : {
              tone: 'danger',
              text: t('admin.dialog.paymentProduct.failed', {
                detail: failureText(result, 'admin.dialog.paymentProduct.failed'),
              }),
            },
      )
      if (result.ok) reload()
    } catch (err) {
      setToast({
        tone: 'danger',
        text: t('admin.dialog.paymentProduct.failed', {
          detail: err instanceof Error ? err.message : String(err),
        }),
      })
    } finally {
      setSubmitting(false)
    }
  }

  const toggleActive = async () => {
    const id = draft.id.trim()
    if (id === '') return
    setSubmitting(true)
    setToast(null)
    try {
      const result = await props.ports.activatePaymentProduct(id, active)
      setToast(
        result.ok
          ? { tone: 'info', text: t('admin.dialog.paymentProduct.activated') }
          : {
              tone: 'danger',
              text: t('admin.dialog.paymentProduct.failed', {
                detail: failureText(result, 'admin.dialog.paymentProduct.failed'),
              }),
            },
      )
      if (result.ok) reload()
    } catch (err) {
      setToast({
        tone: 'danger',
        text: t('admin.dialog.paymentProduct.failed', {
          detail: err instanceof Error ? err.message : String(err),
        }),
      })
    } finally {
      setSubmitting(false)
    }
  }

  const handleRowAction = async (intent: string | undefined, row: AdminRow) => {
    if (intent === 'updatePaymentProduct') {
      setDraft(draftFromRow(row))
      setToast(null)
      return
    }
    if (intent === 'activatePaymentProduct') {
      const id = String(row.id ?? '').trim()
      if (id === '') return
      setSubmitting(true)
      setToast(null)
      try {
        const result = await props.ports.activatePaymentProduct(id, row.active !== true)
        setToast(
          result.ok
            ? { tone: 'info', text: t('admin.dialog.paymentProduct.activated') }
            : {
                tone: 'danger',
                text: t('admin.dialog.paymentProduct.failed', {
                  detail: failureText(result, 'admin.dialog.paymentProduct.failed'),
                }),
              },
        )
        if (result.ok) reload()
      } catch (err) {
        setToast({
          tone: 'danger',
          text: t('admin.dialog.paymentProduct.failed', {
            detail: err instanceof Error ? err.message : String(err),
          }),
        })
      } finally {
        setSubmitting(false)
      }
    }
  }

  return (
    <div className="flex flex-col gap-4">
      {toolbarActions.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2">
          {toolbarActions.map((action) => (
            <Button
              key={action.key}
              variant={action.variant ?? 'outline'}
              size="sm"
              disabled={status !== 'ready' || action.disabled === true}
              onClick={
                action.intent === 'createPaymentProduct' ? resetDraft : undefined
              }
            >
              {t(action.labelKey as MessageKey)}
            </Button>
          ))}
        </div>
      ) : null}

      {toast ? <Notice tone={toast.tone}>{toast.text}</Notice> : null}
      {invalidReason !== '' ? <Notice tone="warning">{t(invalidReason)}</Notice> : null}
      {status === 'unavailable' ? (
        <Notice tone="warning">{t('admin.dialog.paymentChannel.unavailable')}</Notice>
      ) : null}

      {rows.length === 0 ? (
        <EmptyState
          variant="prominent"
          title={t('admin.common.emptyTitle')}
          description={t('admin.common.emptyHint')}
        />
      ) : (
        <div className="overflow-x-auto rounded-md border border-line bg-surface">
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                {columns.map((column) => (
                  <th
                    key={column.key}
                    className="px-3 py-2 text-left text-caption font-semibold text-muted"
                  >
                    {t(column.labelKey as MessageKey)}
                  </th>
                ))}
                {rowActions.length > 0 ? (
                  <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
                    {t('admin.column.actions')}
                  </th>
                ) : null}
              </tr>
            </thead>
            <tbody>
              {rows.map((row, rowIndex) => (
                <tr
                  key={String(row.id ?? rowIndex)}
                  className="h-11 border-b border-line last:border-b-0 hover:bg-raised"
                >
                  {columns.map((column) => {
                    const value = row[column.key] ?? null
                    const text = value === null ? '' : String(value)
                    return (
                      <td key={column.key} className="max-w-64 truncate px-3 py-2 text-fg">
                        {column.toneKey === 'badge' ? <StatusBadge status={text} /> : text}
                      </td>
                    )
                  })}
                  {rowActions.length > 0 ? (
                    <td className="px-3 py-2">
                      <div className="flex justify-end gap-1.5">
                        {rowActions.map((action) => (
                          <Button
                            key={action.key}
                            variant={action.variant ?? 'outline'}
                            size="sm"
                            disabled={status !== 'ready' || submitting}
                            onClick={() => void handleRowAction(action.intent, row)}
                          >
                            {t(action.labelKey as MessageKey)}
                          </Button>
                        ))}
                      </div>
                    </td>
                  ) : null}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {status === 'ready' ? (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="text-caption text-muted">
            {t('admin.pagination.summary', {
              page: String(page),
              pages: String(totalPages),
              total: String(total),
            })}
          </p>
          <div className="flex items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={submitting || page <= 1}
              onClick={() => setPage((current) => Math.max(1, current - 1))}
            >
              {t('admin.pagination.prev')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={submitting || page >= totalPages}
              onClick={() => setPage((current) => Math.min(totalPages, current + 1))}
            >
              {t('admin.pagination.next')}
            </Button>
          </div>
        </div>
      ) : null}

      <hr className="border-line" />

      <div className="grid gap-4 sm:grid-cols-2">
        <FieldRow label={t('admin.column.id')} htmlFor="payment-product-id">
          <Input
            id="payment-product-id"
            value={draft.id}
            disabled={submitting}
            placeholder={t('admin.dialog.paymentProduct.createTitle')}
            onChange={(event) => patch('id', event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('admin.dialog.paymentProduct.name')} htmlFor="payment-product-name">
          <Input
            id="payment-product-name"
            value={draft.name}
            disabled={submitting}
            onChange={(event) => patch('name', event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('admin.dialog.paymentProduct.kind')} htmlFor="payment-product-kind">
          <Select
            value={draft.kind}
            disabled={submitting}
            options={[
              { value: 'credits', label: 'credits' },
              { value: 'storage', label: 'storage' },
            ]}
            onValueChange={(next) => patch('kind', next)}
            aria-label={t('admin.dialog.paymentProduct.kind')}
          />
        </FieldRow>
        <FieldRow
          label={t('admin.dialog.paymentProduct.durationMode' as MessageKey)}
          htmlFor="payment-product-duration-mode"
        >
          <Select
            value={draft.durationMode}
            disabled={submitting}
            options={[
              { value: 'days', label: 'days' },
              { value: 'permanent', label: 'permanent' },
            ]}
            onValueChange={onDurationModeChange}
            aria-label={t('admin.dialog.paymentProduct.durationMode' as MessageKey)}
          />
        </FieldRow>
        <FieldRow label={t('admin.dialog.paymentProduct.currency')} htmlFor="payment-product-currency">
          <Input
            id="payment-product-currency"
            value={draft.currency}
            disabled={submitting}
            onChange={(event) => patch('currency', event.target.value)}
          />
        </FieldRow>
        <FieldRow
          label={t('admin.dialog.paymentProduct.microcredits')}
          htmlFor="payment-product-microcredits"
        >
          <InputNumber
            value={Number(draft.microcredits) || 0}
            min={0}
            disabled={submitting}
            onChange={(next) => patch('microcredits', next ?? 0)}
          />
        </FieldRow>
        <FieldRow
          label={t('admin.dialog.paymentProduct.priceCents')}
          htmlFor="payment-product-price-cents"
        >
          <InputNumber
            value={draft.priceCents}
            min={0}
            disabled={submitting}
            onChange={(next) => patch('priceCents', next ?? 0)}
          />
        </FieldRow>
        <FieldRow label={t('admin.dialog.paymentProduct.stock')} htmlFor="payment-product-stock">
          <InputNumber
            value={draft.stock}
            min={0}
            disabled={submitting}
            onChange={(next) => patch('stock', next ?? 0)}
          />
        </FieldRow>
        <FieldRow
          label={t('admin.dialog.paymentProduct.storageBytes')}
          htmlFor="payment-product-storage-bytes"
        >
          <InputNumber
            value={draft.storageBytes}
            min={0}
            disabled={submitting}
            onChange={(next) => patch('storageBytes', next ?? 0)}
          />
        </FieldRow>
        <FieldRow
          label={t('admin.dialog.paymentProduct.storageDays')}
          htmlFor="payment-product-storage-days"
        >
          <InputNumber
            value={draft.storageDays}
            min={0}
            disabled={submitting || permanent}
            onChange={(next) => patch('storageDays', next ?? 0)}
          />
        </FieldRow>
        <FieldRow
          label={t('admin.dialog.paymentProduct.perUserLimit')}
          htmlFor="payment-product-per-user-limit"
        >
          <InputNumber
            value={draft.perUserLimit}
            min={0}
            disabled={submitting}
            onChange={(next) => patch('perUserLimit', next ?? 0)}
          />
        </FieldRow>
        <FieldRow label={t('admin.dialog.paymentProduct.active')} htmlFor="payment-product-active">
          <div className="flex h-9 items-center">
            <Switch
              id="payment-product-active"
              checked={draft.active}
              disabled={submitting}
              onCheckedChange={(next) => {
                patch('active', next)
                setActive(next)
              }}
            />
          </div>
        </FieldRow>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="default"
          size="sm"
          disabled={submitting || invalidReason !== ''}
          onClick={() => void submit()}
        >
          {t(draft.id.trim() === '' ? 'admin.action.createPaymentProduct' : 'admin.common.save')}
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={submitting || draft.id.trim() === ''}
          onClick={() => void toggleActive()}
        >
          {t('admin.action.activate')}
        </Button>
      </div>
    </div>
  )
}

// ── 货币 / 汇率设置 ─────────────────────────────────────────────────────────

export function PaymentSettingsPane(props: { ports: AdminPorts }) {
  const t = useT()
  const [settings, setSettings] = useState<AdminPaymentSettings | null>(null)
  const [status, setStatus] = useState<'loading' | 'ready' | 'unavailable'>('loading')
  const [reloadKey, setReloadKey] = useState(0)
  const [saving, setSaving] = useState(false)
  const [toast, setToast] = useState<Toast>(null)

  useEffect(() => {
    let alive = true
    setStatus('loading')
    void (async () => {
      try {
        const result = await props.ports.getPaymentSettings()
        if (!alive) return
        setSettings(result)
        setStatus(result === null ? 'unavailable' : 'ready')
      } catch {
        if (alive) {
          setSettings(null)
          setStatus('unavailable')
        }
      }
    })()
    return () => {
      alive = false
    }
  }, [props.ports, reloadKey])

  const patchSetting = (
    key: string,
    next: string | number,
    current: AdminPaymentSettings | null,
  ): AdminPaymentSettings | null => {
    if (current === null) return current
    if (key === 'defaultCurrency') return { ...current, defaultCurrency: String(next) }
    if (key === 'usdCnyRateMicros') return { ...current, usdCnyRateMicros: Number(next) || 0 }
    return current
  }

  const handleSave = async () => {
    if (settings === null || saving) return
    setSaving(true)
    setToast(null)
    try {
      const result = await props.ports.updatePaymentSettings({
        defaultCurrency: settings.defaultCurrency,
        usdCnyRateMicros: settings.usdCnyRateMicros,
      })
      setToast(
        result.ok
          ? { tone: 'info', text: t('admin.paymentSettings.saved') }
          : { tone: 'danger', text: result.message || t('admin.form.saveFailed') },
      )
      if (result.ok) setReloadKey((key) => key + 1)
    } catch (err) {
      setToast({
        tone: 'danger',
        text: err instanceof Error ? err.message : String(err),
      })
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="flex flex-col gap-4">
      {status === 'unavailable' ? (
        <Notice tone="warning">{t('admin.dialog.paymentChannel.unavailable')}</Notice>
      ) : null}
      {toast ? <Notice tone={toast.tone}>{toast.text}</Notice> : null}
      <div className="grid gap-4 sm:grid-cols-2">
        {(configById('payment-settings')?.fields ?? []).map((field) => (
          <FieldRow
            key={field.key}
            label={t(field.labelKey as MessageKey)}
            hint={field.hintKey ? t(field.hintKey as MessageKey) : undefined}
            htmlFor={`payment-settings-${field.key}`}
          >
            {field.kind === 'number' ? (
              <InputNumber
                value={field.key === 'usdCnyRateMicros' ? (settings?.usdCnyRateMicros ?? null) : null}
                min={field.min}
                disabled={status !== 'ready' || saving}
                onChange={(next) =>
                  setSettings((current) => patchSetting(field.key, next ?? 0, current))
                }
              />
            ) : (
              <Input
                id={`payment-settings-${field.key}`}
                value={field.key === 'defaultCurrency' ? (settings?.defaultCurrency ?? '') : ''}
                disabled={status !== 'ready' || saving}
                onChange={(event) =>
                  setSettings((current) => patchSetting(field.key, event.target.value, current))
                }
              />
            )}
          </FieldRow>
        ))}
      </div>
      <div>
        <Button
          variant="default"
          size="sm"
          disabled={status !== 'ready' || saving}
          onClick={() => void handleSave()}
        >
          {t('admin.action.updatePaymentSettings')}
        </Button>
      </div>
    </div>
  )
}
