import { useCallback, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import { Segmented } from '@/shared/ui/segmented'
import type { AdminPorts } from '../../model/ports'
import type { AdminUserCreditAccountView } from '../../model/types'
import { useUserSubpanel } from './use-user-subpanel'

const LEDGER_PAGE_SIZE = 20

/**
 * 用户积分流水子页签：经 AdminPorts 读取积分账户与分页账本。
 * 账户或账本端口返回 null 时展示明确不可用空态，不伪造余额或流水行。
 */
export function CreditLedgerTab(props: {
  userId: string
  ports: AdminPorts
}) {
  const t = useT()
  const { userId, ports } = props
  const [entryType, setEntryType] = useState('')
  const [page, setPage] = useState(1)

  const accountLoad = useCallback(() => ports.getUserCreditAccounts([userId]), [ports, userId])
  const ledgerLoad = useCallback(
    () =>
      ports.getUserLedger(userId, {
        entryType: entryType || undefined,
        page,
        pageSize: LEDGER_PAGE_SIZE,
      }),
    [ports, userId, entryType, page],
  )

  const accountState = useUserSubpanel<AdminUserCreditAccountView[]>(accountLoad)
  const ledgerState = useUserSubpanel(ledgerLoad)
  const account: AdminUserCreditAccountView | null = accountState.data?.[0] ?? null
  const ledger = ledgerState.data
  const totalPages = Math.max(1, Math.ceil(Math.max(0, ledger?.total ?? 0) / LEDGER_PAGE_SIZE))

  const changeEntryType = (next: string) => {
    setEntryType(next)
    setPage(1)
  }

  return (
    <div className="flex flex-col gap-3">
      <section className="flex flex-col gap-2">
        <h3 className="text-ui font-medium text-fg">{t('admin.users.credit.accountTitle')}</h3>
        {accountState.status === 'loading' ? <p className="text-caption text-muted">{t('admin.common.loading')}</p> : null}
        {accountState.status === 'failed' ? (
          <div className="flex flex-col gap-2">
            <Notice tone="danger">{t('admin.users.credit.accountUnavailable')}</Notice>
            <Button variant="outline" size="sm" onClick={accountState.reload}>
              {t('admin.users.retry')}
            </Button>
          </div>
        ) : null}
        {accountState.status === 'ready' && account !== null ? (
          <dl className="flex flex-col gap-2">
            <div className="flex items-start justify-between gap-4">
              <dt className="text-caption text-muted">{t('admin.users.credit.available')}</dt>
              <dd className="text-ui text-fg">{account.availableMicrocredits}</dd>
            </div>
            <div className="flex items-start justify-between gap-4">
              <dt className="text-caption text-muted">{t('admin.users.credit.reserved')}</dt>
              <dd className="text-ui text-fg">{account.reservedMicrocredits}</dd>
            </div>
          </dl>
        ) : null}
        {accountState.status === 'ready' && account === null ? (
          <Notice tone="warning">{t('admin.users.credit.accountUnavailable')}</Notice>
        ) : null}
      </section>

      <section className="flex flex-col gap-2">
        <h3 className="text-ui font-medium text-fg">{t('admin.users.credit.ledgerTitle')}</h3>
        <Segmented
          aria-label={t('admin.users.credit.filter.entryType')}
          value={entryType}
          onValueChange={changeEntryType}
          options={[
            { value: '', label: t('admin.users.credit.entryType.all') },
            { value: 'income', label: t('admin.users.credit.entryType.income') },
            { value: 'expense', label: t('admin.users.credit.entryType.expense') },
          ]}
        />

        {ledgerState.status === 'loading' ? <p className="text-caption text-muted">{t('admin.common.loading')}</p> : null}
        {ledgerState.status === 'failed' ? (
          <div className="flex flex-col gap-2">
            <Notice tone="danger">{t('admin.users.credit.loadFailed')}</Notice>
            <Button variant="outline" size="sm" onClick={ledgerState.reload}>
              {t('admin.users.retry')}
            </Button>
          </div>
        ) : null}
        {ledgerState.status === 'unavailable' ? (
          <EmptyState variant="muted" title={t('admin.users.credit.empty')} description={t('admin.users.credit.unavailable')} />
        ) : null}
        {ledgerState.status === 'ready' && ledger !== null && ledger.entries.length === 0 ? (
          <EmptyState variant="muted" title={t('admin.users.credit.empty')} description={t('admin.common.emptyHint')} />
        ) : null}
        {ledgerState.status === 'ready' && ledger !== null && ledger.entries.length > 0 ? (
          <div className="overflow-x-auto rounded-md border border-line bg-surface">
            <table className="w-full border-collapse text-caption">
              <thead>
                <tr className="border-b border-line bg-raised">
                  <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.createdAt')}</th>
                  <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.entryType')}</th>
                  <th className="px-2 py-2 text-right font-semibold text-muted">{t('admin.column.amountMicrocredits')}</th>
                  <th className="px-2 py-2 text-right font-semibold text-muted">{t('admin.column.availableAfter')}</th>
                  <th className="px-2 py-2 text-right font-semibold text-muted">{t('admin.column.reservedAfter')}</th>
                  <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.memo')}</th>
                </tr>
              </thead>
              <tbody>
                {ledger.entries.map((entry) => (
                  <tr key={entry.id} className="border-b border-line last:border-b-0">
                    <td className="px-2 py-2 text-fg">{entry.createdAt}</td>
                    <td className="px-2 py-2 text-fg">{entry.entryType}</td>
                    <td className="px-2 py-2 text-right text-fg">{entry.amountMicrocredits}</td>
                    <td className="px-2 py-2 text-right text-fg">{entry.availableAfterMicrocredits}</td>
                    <td className="px-2 py-2 text-right text-fg">{entry.reservedAfterMicrocredits}</td>
                    <td className="px-2 py-2 text-fg">{entry.memo}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : null}

        {ledgerState.status === 'ready' && ledger !== null && ledger.total > 0 ? (
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-caption text-muted">
              {t('admin.pagination.summary', {
                page: String(ledger.page || page),
                pages: String(totalPages),
                total: String(ledger.total),
              })}
            </p>
            <div className="flex items-center gap-2">
              <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => setPage((current) => current - 1)}>
                {t('admin.pagination.prev')}
              </Button>
              <Button
                variant="outline"
                size="sm"
                disabled={page >= totalPages}
                onClick={() => setPage((current) => current + 1)}
              >
                {t('admin.pagination.next')}
              </Button>
            </div>
          </div>
        ) : null}
      </section>
    </div>
  )
}
