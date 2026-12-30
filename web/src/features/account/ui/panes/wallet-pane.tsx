import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Tag } from '@/shared/ui/tag'
import { formatMoney, formatRecordTime } from '../../model/format'
import { EmptyState } from '@/shared/ui/empty-state'
import type { WalletBalance, WalletLedgerEntry } from '../../model/types'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

/**
 * 钱包：本人余额（可用 / 预留）、自助兑换码核销表单与近期流水。
 * 数据经 `getWalletBalance` / `getWalletLedger` 端口投影；兑换成功后刷新这两条既有读轴，
 * 不另起兑换记录页、不预建历史字段；未接通时落空态外壳，不造假余额。
 */
export function WalletPane({ ports, data }: PaneProps) {
  const t = useT()
  const [wallet, setWallet] = useState<WalletBalance | null>(data.wallet)
  const [entries, setEntries] = useState<WalletLedgerEntry[]>(data.walletEntries)
  const [code, setCode] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [notice, setNotice] = useState<{ tone: 'info' | 'danger'; text: string } | null>(null)

  const refresh = async () => {
    const [balance, ledger] = await Promise.all([
      ports.getWalletBalance().catch(() => null),
      ports.getWalletLedger({ limit: 20, offset: 0 }).catch(() => []),
    ])
    setWallet(balance)
    setEntries(ledger)
  }

  const submit = async () => {
    const trimmed = code.trim()
    if (trimmed === '') {
      setNotice({ tone: 'danger', text: t('account.wallet.redeemEmpty') })
      return
    }
    setSubmitting(true)
    setNotice(null)
    const result = await ports.redeemWalletCode(trimmed)
    setSubmitting(false)
    if (result.ok) {
      setCode('')
      setNotice({ tone: 'info', text: t('account.wallet.redeemSuccess') })
      void refresh()
    } else {
      setNotice({ tone: 'danger', text: result.message || t('account.wallet.redeemFailed') })
    }
  }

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

      <SettingsCard title={t('account.wallet.redeemTitle')} description={t('account.wallet.redeemDescription')}>
        <div className="flex flex-col gap-3">
          <FieldRow label={t('account.wallet.redeemLabel')} htmlFor="wallet-redeem-code">
            <Input
              id="wallet-redeem-code"
              value={code}
              onChange={(event) => {
                setCode(event.target.value)
                setNotice(null)
              }}
              placeholder={t('account.wallet.redeemPlaceholder')}
              aria-label={t('account.wallet.redeemLabel')}
              autoComplete="off"
            />
          </FieldRow>

          {notice ? (
            <Notice tone={notice.tone} radius="lg">
              {notice.text}
            </Notice>
          ) : null}

          <div className="flex items-center justify-end gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={submitting || code.trim() === ''}
              onClick={() => void submit()}
            >
              {t('account.wallet.redeemSubmit')}
            </Button>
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
