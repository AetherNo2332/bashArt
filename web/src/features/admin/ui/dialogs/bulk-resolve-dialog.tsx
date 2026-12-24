import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { FieldRow } from '@/shared/ui/field-row'
import { toFiniteNumber } from '@/foundation/normalize'
import type { BulkDialogState } from '../../hooks/use-admin-action'
import type { AdminRow, BillingResolveDraft } from '../../model/types'

/**
 * 批量核对订单弹窗。
 *
 * - 从当前已加载订单中勾选条目；动作（结算 / 退款）与备注统一填写；
 * - 每条订单金额由行数据推导：退款取整单剩余预授权（reserved − refunded），结算取实际金额；
 * - 提交后展示逐条成败汇总；失败原因如实列出，不掩盖部分失败。
 */
export function BulkResolveDialog(props: {
  state: BulkDialogState
  rows: AdminRow[]
  onSubmit: (items: BillingResolveDraft[]) => void
  onCancel: () => void
}) {
  const t = useT()
  const { state, rows } = props
  const [action, setAction] = useState<'settle' | 'refund'>(state.action)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [note, setNote] = useState('')
  const [error, setError] = useState<MessageKey | null>(null)

  const toggle = (orderId: string) => {
    setSelected((current) => {
      const next = new Set(current)
      if (next.has(orderId)) next.delete(orderId)
      else next.add(orderId)
      return next
    })
  }

  const deriveAmount = (row: AdminRow): number => {
    const reserved = toFiniteNumber(String(row.reserved ?? ''))
    const refunded = toFiniteNumber(String(row.refunded ?? ''))
    const actual = toFiniteNumber(String(row.amount ?? ''))
    // 与后端 refund/logic.go 一致：remainder = Reserved − Actual − Refunded。
    if (action === 'refund') return Math.max(0, reserved - actual - refunded)
    return actual
  }

  const handleConfirm = () => {
    const trimmedNote = note.trim()
    const items: BillingResolveDraft[] = rows
      .filter((row) => selected.has(String(row.order ?? '')))
      .map((row) => ({
        orderId: String(row.order ?? ''),
        action,
        amountMicrocredits: deriveAmount(row),
        note: trimmedNote,
      }))
    if (items.length === 0) {
      setError('admin.dialog.bulk.empty')
      return
    }
    if (trimmedNote === '') {
      // 批量核对逐条走 AdminResolve，后端要求 note 非空；前端先拦截。
      setError('admin.error.empty')
      return
    }
    setError(null)
    props.onSubmit(items)
  }

  const result = state.result
  const failed = result?.failed ?? []

  return (
    <ConfirmDialog
      open
      title={t('admin.dialog.bulk.title')}
      confirmLabel={t('admin.action.bulkResolve')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={handleConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-3 px-4 pb-2">
        <FieldRow label={t('admin.dialog.bulk.actionLabel')}>
          <Select
            value={action}
            onValueChange={(value) => setAction(value === 'refund' ? 'refund' : 'settle')}
            options={[
              { value: 'settle', label: t('admin.dialog.bulk.actionSettle') },
              { value: 'refund', label: t('admin.dialog.bulk.actionRefund') },
            ]}
          />
        </FieldRow>

        <FieldRow label={t('admin.dialog.bulk.rowsLabel')}>
          <div className="max-h-48 overflow-y-auto rounded-md border border-line bg-surface p-2">
            {rows.length === 0 ? (
              <p className="px-2 py-1 text-caption text-muted">{t('admin.dialog.bulk.empty')}</p>
            ) : (
              rows.map((row) => {
                const orderId = String(row.order ?? '')
                const checked = selected.has(orderId)
                return (
                  <label
                    key={orderId}
                    className="flex items-center gap-2 rounded px-2 py-1.5 text-ui text-fg hover:bg-raised"
                  >
                    <input
                      type="checkbox"
                      checked={checked}
                      onChange={() => toggle(orderId)}
                    />
                    <span className="min-w-0 flex-1 truncate font-mono text-caption">{orderId}</span>
                    <span className="text-caption text-muted">{String(row.user ?? '')}</span>
                  </label>
                )
              })
            )}
          </div>
        </FieldRow>

        <FieldRow label={t('admin.dialog.bulk.noteLabel')} htmlFor="bulk-note">
          <Input
            id="bulk-note"
            value={note}
            onChange={(event) => setNote(event.target.value)}
            placeholder={t('admin.dialog.bulk.notePlaceholder')}
          />
        </FieldRow>

        {error !== null ? <p className="text-caption text-danger">{t(error)}</p> : null}

        {result !== null ? (
          <div className="flex flex-col gap-2 rounded-md border border-line bg-surface p-3">
            <p className="text-ui text-fg">
              {t('admin.dialog.bulk.resultSummary', {
                resolved: result.resolved,
                settled: result.settled,
                refunded: result.refunded,
                failedCount: result.failedCount,
                skipped: result.skipped,
              })}
            </p>
            {failed.length > 0 ? (
              <ul className="max-h-32 overflow-y-auto">
                {failed.map((item) => (
                  <li key={item.orderId} className="truncate text-caption text-danger">
                    {item.orderId}: {item.message}
                  </li>
                ))}
              </ul>
            ) : null}
          </div>
        ) : null}

        {state.submitting ? (
          <p className="text-caption text-muted">{t('admin.dialog.submitting')}</p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}
