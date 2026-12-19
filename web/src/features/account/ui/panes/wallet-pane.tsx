import { useT } from '@/i18n/react'
import { Tag } from '@/shared/ui/tag'
import { formatMoney, formatRecordTime } from '../../model/format'
import { EmptyState } from '../controls/empty-state'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

/**
 * 钱包：本人余额（可用 / 预留）与近期流水。
 * 数据经 `getWalletBalance` / `getWalletLedger` 端口投影；未接通时落空态外壳，不造假余额。
 */
export function WalletPane({ data }: PaneProps) {
  const t = useT()
  const wallet = data.wallet
  const entries = data.walletEntries

  return (
    <div className="flex flex-col gap-4">
      <SettingsCard title={t('account.wallet.title')} description={t('account.wallet.description')}>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="flex flex-col gap-1 rounded-md border border-line-subtle bg-control-surface px-3 py-2">
            <span className="text-caption text-muted">{t('account.wallet.available')}</span>
            <span className="text-heading font-semibold text-fg">
              {wallet === null ? '—' : formatMoney(wallet.availableCredits)}
            </span>
          </div>
          <div className="flex flex-col gap-1 rounded-md border border-line-subtle bg-control-surface px-3 py-2">
            <span className="text-caption text-muted">{t('account.wallet.reserved')}</span>
            <span className="text-heading font-semibold text-fg">
              {wallet === null ? '—' : formatMoney(wallet.reservedCredits)}
            </span>
          </div>
        </div>
      </SettingsCard>

      <SettingsCard title={t('account.wallet.ledgerTitle')}>
        {entries.length === 0 ? (
          <EmptyState title={t('account.wallet.empty')} description={t('account.wallet.emptyHint')} />
        ) : (
          <ul className="flex flex-col gap-2">
            {entries.map((entry) => (
              <li
                key={entry.id}
                className="flex items-center gap-3 rounded-md border border-line-subtle bg-control-surface px-3 py-2"
              >
                <Tag tone="info">{entry.type || t('account.wallet.entryUnknown')}</Tag>
                <span className="min-w-0 flex-1 truncate text-ui text-fg">{entry.memo}</span>
                <span className="shrink-0 text-ui text-fg">
                  {entry.amountCredits >= 0 ? '+' : ''}
                  {formatMoney(entry.amountCredits)}
                </span>
                <span className="shrink-0 text-caption text-muted">
                  {formatRecordTime(entry.createdAt)}
                </span>
              </li>
            ))}
          </ul>
        )}
      </SettingsCard>
    </div>
  )
}
