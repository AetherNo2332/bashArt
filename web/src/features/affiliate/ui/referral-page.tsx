import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import { createUnavailableAffiliatePorts } from '../api/unavailable'
import { useCopyText } from '../hooks/use-copy-text'
import { useReferral } from '../hooks/use-referral'
import { formatMoney, formatPercent, formatRecordTime } from '../model/format'
import type { AffiliatePorts } from '../model/ports'
import type { ReferralRecordKind } from '../model/types'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'

/**
 * 推广中心：推广链接 / 推广码复制、返佣比例、四项统计、奖励中心（注册赠送 / 每日签到）、
 * 邀请 / 返佣双 Tab 记录分页。入口不可见 / 403 由概览 `available=false` 表达，页面渲染不可用空态。
 */
export function ReferralPage({ ports }: { ports?: AffiliatePorts }) {
  const t = useT()
  const resolvedPorts = ports ?? createUnavailableAffiliatePorts()
  const {
    overview,
    records,
    total,
    kind,
    page,
    pageCount,
    switchKind,
    setPage,
    bonus,
    checkinPending,
    lastCheckin,
    checkinError,
    checkin,
  } = useReferral(resolvedPorts)
  const { copied, copy } = useCopyText()

  if (overview === null || !overview.available) {
    return (
      <div className="flex h-full items-center justify-center p-4">
        <EmptyState
          title={t('affiliate.referral.unavailable')}
          description={t('affiliate.referral.unavailableHint')}
        />
      </div>
    )
  }

  const stats = [
    { label: t('affiliate.referral.stat.registered'), value: formatMoney(overview.stats.registered) },
    { label: t('affiliate.referral.stat.paidUsers'), value: formatMoney(overview.stats.paidUsers) },
    { label: t('affiliate.referral.stat.recharge'), value: formatMoney(overview.stats.rechargeAmount) },
    { label: t('affiliate.referral.stat.commission'), value: formatMoney(overview.stats.commissionCredits) },
  ]

  const tabs: { value: ReferralRecordKind; label: string }[] = [
    { value: 'invite', label: t('affiliate.referral.tab.invite') },
    { value: 'commission', label: t('affiliate.referral.tab.commission') },
  ]

  const checkinMessage = lastCheckin
    ? lastCheckin.alreadyClaimed
      ? t('affiliate.referral.bonus.alreadyClaimed')
      : t('affiliate.referral.bonus.granted', { amount: formatMoney(lastCheckin.amountCredits) })
    : null

  return (
    <div className="flex h-full flex-col gap-4 overflow-y-auto p-4">
      <header className="flex flex-col gap-1">
        <h1 className="text-title font-medium tracking-[var(--ls-title)] text-fg">
          {t('affiliate.referral.title')}
        </h1>
        <p className="text-caption text-muted">{t('affiliate.referral.description')}</p>
      </header>

      <div className="grid gap-4 lg:grid-cols-2">
        <div className="flex flex-col gap-2 rounded-lg border border-line bg-surface p-4">
          <span className="text-ui text-fg">{t('affiliate.referral.link')}</span>
          <div className="flex items-center gap-2">
            <Input readOnly value={overview.link} aria-label={t('affiliate.referral.link')} />
            <Button variant="outline" size="sm" onClick={() => void copy(overview.link)}>
              {copied ? t('affiliate.referral.copied') : t('affiliate.referral.copy')}
            </Button>
          </div>
        </div>
        <div className="flex flex-col gap-2 rounded-lg border border-line bg-surface p-4">
          <span className="text-ui text-fg">{t('affiliate.referral.code')}</span>
          <div className="flex items-center gap-2">
            <Input readOnly value={overview.code} aria-label={t('affiliate.referral.code')} />
            <Button variant="outline" size="sm" onClick={() => void copy(overview.code)}>
              {copied ? t('affiliate.referral.copied') : t('affiliate.referral.copy')}
            </Button>
          </div>
        </div>
      </div>

      <Notice radius="lg" tone="info">
        {t('affiliate.referral.commissionRate', { rate: formatPercent(overview.commissionRate) })}
      </Notice>

      <div className="grid gap-4 lg:grid-cols-2">
        <div className="flex flex-col gap-2 rounded-lg border border-line bg-surface p-4">
          <span className="text-ui text-fg">{t('affiliate.referral.bonus.signup')}</span>
          <p className="text-caption text-muted">
            {bonus === null
              ? t('affiliate.referral.bonus.unavailable')
              : bonus.signupGranted
                ? t('affiliate.referral.bonus.signupGranted', {
                    amount: formatMoney(bonus.signupBonusCredits),
                  })
                : t('affiliate.referral.bonus.signupPending')}
          </p>
        </div>
        <div className="flex flex-col gap-2 rounded-lg border border-line bg-surface p-4">
          <div className="flex items-center justify-between gap-2">
            <span className="text-ui text-fg">{t('affiliate.referral.bonus.checkin')}</span>
            <Button
              variant="outline"
              size="sm"
              disabled={checkinPending || bonus?.checkinToday === true}
              onClick={() => void checkin()}
            >
              {bonus?.checkinToday === true
                ? t('affiliate.referral.bonus.checkinDone')
                : t('affiliate.referral.bonus.checkinAction')}
            </Button>
          </div>
          <p className="text-caption text-muted">
            {bonus === null
              ? t('affiliate.referral.bonus.unavailable')
              : t('affiliate.referral.bonus.checkinTodayCredits', {
                  amount: formatMoney(bonus.checkinBonusCredits),
                })}
          </p>
          {checkinError ? <Notice tone="danger" radius="lg">{checkinError}</Notice> : null}
          {checkinMessage ? <Notice tone="info" radius="lg">{checkinMessage}</Notice> : null}
        </div>
      </div>

      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        {stats.map((stat) => (
          <div key={stat.label} className="rounded-lg border border-line bg-surface px-4 py-3">
            <p className="text-caption text-muted">{stat.label}</p>
            <p className="mt-1 text-title font-semibold text-fg">{stat.value}</p>
          </div>
        ))}
      </div>

      <div className="flex flex-col gap-3 rounded-lg border border-line bg-surface p-4">
        <div className="flex items-center justify-between gap-2">
          <Segmented
            value={kind}
            options={tabs}
            onValueChange={switchKind}
            aria-label={t('affiliate.referral.tab.label')}
          />
          <span className="text-caption text-muted">
            {t('affiliate.referral.total', { total })}
          </span>
        </div>

        {records.length === 0 ? (
          <EmptyState title={t('affiliate.referral.recordsEmpty')} />
        ) : (
          <ul className="flex flex-col gap-2">
            {records.map((record) => (
              <li
                key={record.id}
                className="flex flex-col gap-1 rounded-md border border-line-subtle bg-control-surface px-3 py-2"
              >
                <div className="flex items-center gap-3">
                  <span className="min-w-0 flex-1 truncate text-ui text-fg">
                    {t('affiliate.referral.record.referred', { name: record.referredName })}
                  </span>
                  <span className="shrink-0 text-ui text-muted">{formatMoney(record.amount)}</span>
                  <span className="shrink-0 text-caption text-muted">
                    {formatRecordTime(record.createdAt)}
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-2 text-caption text-muted">
                  <span className="truncate">{record.description}</span>
                  {record.kind === 'commission' ? (
                    <>
                      <span>{t('affiliate.referral.record.recharge', { cents: formatMoney(record.rechargeCents) })}</span>
                      <span>{t('affiliate.referral.record.orderCredits', { credits: formatMoney(record.orderCredits) })}</span>
                      <span>{t('affiliate.referral.record.rate', { rate: formatPercent(record.rateBps / 100) })}</span>
                    </>
                  ) : null}
                </div>
              </li>
            ))}
          </ul>
        )}

        <div className="flex items-center justify-between">
          <Button
            variant="ghost"
            size="sm"
            disabled={page <= 1}
            onClick={() => setPage(page - 1)}
          >
            {t('affiliate.referral.page.prev')}
          </Button>
          <span className="text-caption text-muted">
            {t('affiliate.referral.pageIndicator', { page, count: pageCount })}
          </span>
          <Button
            variant="ghost"
            size="sm"
            disabled={page >= pageCount}
            onClick={() => setPage(page + 1)}
          >
            {t('affiliate.referral.page.next')}
          </Button>
        </div>
      </div>
    </div>
  )
}
