import { useCallback, useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { RADIX_PORTAL_SELECTOR, useDismissOnOutside } from '@/shared/hooks/use-dismiss-on-outside'
import type { AdminActionController } from '../hooks/use-admin-action'
import type { AdminPorts } from '../model/ports'
import type {
  AdminConfig,
  AdminListPage,
  AdminPaymentReconciliationItemQuery,
  AdminRow,
  ResultKind,
} from '../model/types'
import { RECONCILIATION_KIND_OPTIONS, reconciliationKindOption } from '../model/reconciliation-kind'
import { EmptyState } from '@/shared/ui/empty-state'
import { Tag } from '@/shared/ui/tag'
import { StatusBadge } from './controls/status-badge'

type SecondaryListPort = (
  id: string,
  query?: AdminPaymentReconciliationItemQuery,
) => Promise<AdminListPage<AdminRow> | null>

/** 抽屉本体 + Radix Select portal 浮层算作「内部」，点外部才收起。 */
const DRAWER_INSIDE = `[data-admin-detail-drawer], ${RADIX_PORTAL_SELECTOR}`

interface ConfirmState {
  kind: 'batch' | 'code'
  targetId: string
  note: string
}

/**
 * 行次级抽屉：主表一行打开，按 `config.detail` 经端口拉取次级列表（对账明细 / 批次内兑换码）。
 *
 * - 加载 / 空态 / 错误态显式区分；端口未接通时落不可用空态，不造假数据；
 * - 对账抽屉：结果下拉按词表派生选项，切换筛选重读明细；脚注导出当前批次明细 CSV；
 *   兑换码抽屉：头部禁用批次、行内禁用单码，二次确认弹窗原因可留空；写成功后由调用方重读父列表；
 * - 视图不直接访问 IO，读轴 / 写轴分别经 `ports` 与 `action` 注入；点浮层外部收起走统一 hook。
 */
export function DetailDrawer(props: {
  config: AdminConfig
  parentRow: AdminRow | null
  ports: AdminPorts
  action: Pick<AdminActionController, 'exportItems' | 'disableBatch' | 'disableCode'>
  onClose: () => void
  onChanged: () => void
}) {
  const { config, parentRow, ports, action, onClose, onChanged } = props
  const t = useT()
  const detail = config.detail
  const [rows, setRows] = useState<AdminRow[]>([])
  const [status, setStatus] = useState<'loading' | 'ready' | 'unavailable'>('loading')
  const [confirm, setConfirm] = useState<ConfirmState | null>(null)
  const [resultFilter, setResultFilter] = useState<ResultKind | undefined>(undefined)

  const load = useCallback(async () => {
    if (detail === undefined || parentRow === null) {
      setRows([])
      setStatus('unavailable')
      return
    }
    const parentId = String(parentRow[detail.rowIdKey] ?? '')
    if (!parentId) {
      setRows([])
      setStatus('unavailable')
      return
    }
    setStatus('loading')
    const method = ports[detail.port as keyof AdminPorts] as SecondaryListPort | undefined
    const query: AdminPaymentReconciliationItemQuery | undefined =
      resultFilter === undefined ? undefined : { result: resultFilter }
    let page: AdminListPage<AdminRow> | null = null
    try {
      page = method === undefined ? null : await method(parentId, query)
    } catch {
      page = null
    }
    setRows(page?.rows ?? [])
    setStatus(page === null ? 'unavailable' : 'ready')
  }, [detail, parentRow, ports, resultFilter])

  useEffect(() => {
    void load()
  }, [load])

  const dismissDrawer = useCallback(() => onClose(), [onClose])
  useDismissOnOutside({ active: confirm === null, inside: DRAWER_INSIDE, onDismiss: dismissDrawer })

  if (detail === undefined || parentRow === null) return null

  const parentId = String(parentRow[detail.rowIdKey] ?? '')
  const isReconciliation = config.id === 'payment-reconciliations'
  const isRedemption = config.id === 'redemption-codes'

  const resultFilterOptions = [
    { value: '', label: t('admin.filter.all') },
    ...RECONCILIATION_KIND_OPTIONS.map((option) => ({
      value: option.value,
      label: t(option.labelKey),
    })),
  ]

  const confirmBatch = () => setConfirm({ kind: 'batch', targetId: parentId, note: '' })

  const confirmCode = (row: AdminRow) =>
    setConfirm({ kind: 'code', targetId: String(row.id ?? ''), note: '' })

  /** 对账明细结果徽章：文案 / 色阶取自生成物派生词表；词表外取值原样展示。 */
  const renderReconciliationKind = (raw: string) => {
    const kind = reconciliationKindOption(raw)
    return kind === null ? raw : <Tag tone={kind.tone}>{t(kind.labelKey)}</Tag>
  }

  const handleConfirm = async () => {
    if (confirm === null) return
    const ok =
      confirm.kind === 'batch'
        ? await action.disableBatch(confirm.targetId, confirm.note)
        : await action.disableCode(confirm.targetId, confirm.note)
    setConfirm(null)
    if (!ok) return
    if (confirm.kind === 'batch') {
      onChanged()
      onClose()
    } else {
      void load()
    }
  }

  return (
    <div className="fixed inset-0 z-overlay" role="presentation">
      <aside
        data-admin-detail-drawer
        className="fixed right-0 top-0 z-modal flex h-full w-[min(var(--drawer-width,28rem),100vw)] flex-col border-l border-line bg-app shadow-xl"
        aria-label={t(detail.titleKey as MessageKey)}
      >
        <header className="flex items-center justify-between gap-2 border-b border-line-subtle px-4 py-3">
          <h2 className="min-w-0 flex-1 truncate text-heading font-semibold text-fg">
            {t(detail.titleKey as MessageKey)}
          </h2>
          {isRedemption ? (
            <Button variant="ghost" size="sm" disabled={!parentId} onClick={confirmBatch}>
              {t('admin.action.disableBatch')}
            </Button>
          ) : null}
          <Button variant="ghost" size="sm" onClick={onClose}>
            {t('admin.common.close')}
          </Button>
        </header>

        <div className="min-h-0 flex-1 overflow-y-auto p-4">
          {isReconciliation ? (
            <div className="mb-3 flex items-center gap-2">
              <Select
                aria-label={t('admin.reconciliation.result.filterLabel')}
                className="w-48"
                value={resultFilter ?? ''}
                disabled={status === 'loading'}
                options={resultFilterOptions}
                onValueChange={(next) =>
                  setResultFilter(next === '' ? undefined : (next as ResultKind))
                }
              />
            </div>
          ) : null}
          {status === 'loading' ? (
            <EmptyState variant="prominent" title={t('admin.common.loading')} />
          ) : status === 'unavailable' ? (
            <EmptyState variant="prominent"
              title={t('admin.detail.unavailable.title')}
              description={t('admin.detail.unavailable.hint')}
            />
          ) : rows.length === 0 ? (
            <EmptyState variant="prominent"
              title={t('admin.detail.empty.title')}
              description={t('admin.detail.empty.hint')}
            />
          ) : (
            <div className="overflow-x-auto rounded-md border border-line bg-surface">
              <table className="w-full border-collapse text-ui">
                <thead>
                  <tr className="border-b border-line bg-raised">
                    {detail.columns.map((column) => (
                      <th
                        key={column.key}
                        className="px-3 py-2 text-left text-caption font-semibold text-muted"
                      >
                        {t(column.labelKey as MessageKey)}
                      </th>
                    ))}
                    {isRedemption ? <th className="px-3 py-2 text-right text-caption"> </th> : null}
                  </tr>
                </thead>
                <tbody>
                  {rows.map((row, index) => (
                    <tr key={index} className="h-11 border-b border-line last:border-b-0 hover:bg-raised">
                      {detail.columns.map((column) => {
                        const value = row[column.key] ?? null
                        const text = value === null ? '' : String(value)
                        return (
                          <td key={column.key} className="max-w-64 truncate px-3 py-2 text-fg">
                            {isReconciliation && column.key === 'kind'
                              ? renderReconciliationKind(text)
                              : column.toneKey === 'badge'
                                ? <StatusBadge status={text} />
                                : text}
                          </td>
                        )
                      })}
                      {isRedemption ? (
                        <td className="px-3 py-2 text-right">
                          <Button
                            variant="ghost"
                            size="sm"
                            disabled={!String(row.id ?? '')}
                            onClick={() => confirmCode(row)}
                          >
                            {t('admin.action.disableCode')}
                          </Button>
                        </td>
                      ) : null}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>

        {isReconciliation ? (
          <footer className="flex justify-end gap-2 border-t border-line-subtle px-4 py-3">
            <Button variant="outline" size="sm" onClick={() => action.exportItems(parentId)}>
              {t('admin.action.exportItems')}
            </Button>
          </footer>
        ) : null}

        <ConfirmDialog
          open={confirm !== null}
          title={t('admin.redeem.confirm.title')}
          description={t('admin.redeem.confirm.body')}
          confirmLabel={t('admin.action.disable')}
          cancelLabel={t('admin.common.cancel')}
          danger
          onConfirm={() => void handleConfirm()}
          onCancel={() => setConfirm(null)}
        >
          <div className="px-4 pb-2">
            <Input
              value={confirm?.note ?? ''}
              onChange={(event) => setConfirm((current) => ({ ...current!, note: event.target.value }))}
              placeholder={t('admin.redeem.confirm.notePlaceholder')}
              aria-label={t('admin.redeem.confirm.notePlaceholder')}
            />
          </div>
        </ConfirmDialog>
      </aside>
    </div>
  )
}
