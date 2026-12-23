import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { Notice } from '@/shared/ui/notice'
import { Tag, type TagTone } from '@/shared/ui/tag'
import type { AdminChannelModelHealth } from '@/features/admin'
import type { AdminPorts } from '../model/ports'

/**
 * 模型级健康摘要：进入渠道配置页时经 `AdminPorts.listChannelModelHealth` 读一次后端读时聚合结果，
 * 逐渠道模型展示近 24 小时成功率、请求 / 成功 / 失败、P95 延迟、近期结果与最后失败时间；
 * 不轮询、不在前端重算健康（G37）。读取失败时如实显示不可用，不渲染假数字。
 */

const CELL = 'px-3 py-2 text-left text-caption font-semibold text-muted'

/** 成功率语义色阶：≥0.95 成功、≥0.9 警戒、其余危险；纯函数，不取译文。 */
function rateTone(rate: number): TagTone {
  if (rate >= 0.95) return 'success'
  if (rate >= 0.9) return 'warning'
  return 'danger'
}

export function ChannelModelHealthSummary(props: { ports: AdminPorts }) {
  const t = useT()
  const ports = props.ports
  const [health, setHealth] = useState<AdminChannelModelHealth[] | null>(null)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    let alive = true
    setLoading(true)
    void ports
      .listChannelModelHealth()
      .then((result) => {
        if (alive) setHealth(result)
      })
      .catch(() => {
        if (alive) setHealth(null)
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [ports])

  return (
    <section
      aria-label={t('admin.modelHealth.title')}
      className="flex flex-col gap-2 rounded-md border border-line bg-surface p-3"
    >
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 className="text-ui font-semibold text-fg">{t('admin.modelHealth.title')}</h2>
        <span className="text-caption text-muted">{t('admin.modelHealth.description')}</span>
      </div>

      {loading ? (
        <p className="text-caption text-muted">{t('admin.modelHealth.loading')}</p>
      ) : health === null ? (
        <Notice tone="warning">{t('admin.modelHealth.unavailable')}</Notice>
      ) : health.length === 0 ? (
        <p className="text-caption text-muted">{t('admin.modelHealth.empty')}</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                <th className={CELL}>{t('admin.modelHealth.channelModel')}</th>
                <th className={CELL}>{t('admin.modelHealth.successRate')}</th>
                <th className={CELL}>{t('admin.modelHealth.requests24h')}</th>
                <th className={CELL}>{t('admin.modelHealth.p95')}</th>
                <th className={CELL}>{t('admin.modelHealth.recentResults')}</th>
                <th className={CELL}>{t('admin.modelHealth.lastFailure')}</th>
              </tr>
            </thead>
            <tbody>
              {health.map((item) => (
                <tr
                  key={`${item.channelId}:${item.modelKey}`}
                  className="h-10 border-b border-line last:border-b-0"
                >
                  <td className="max-w-64 truncate px-3 py-2 text-fg">
                    {item.channelName || item.channelId} · {item.modelKey}
                  </td>
                  <td className="px-3 py-2 text-fg">
                    {item.successRate24h === null ? t('admin.modelHealth.none') : (
                      <Tag tone={rateTone(item.successRate24h)}>
                        {(item.successRate24h * 100).toFixed(1)}%
                      </Tag>
                    )}
                  </td>
                  <td className="px-3 py-2 text-fg">
                    <span className="tabular-nums">{item.requests24h}</span>
                    <span className="ml-2 text-caption text-muted">
                      {t('admin.modelHealth.succeeded24h')} {item.succeeded24h} ·{' '}
                      {t('admin.modelHealth.failed24h')} {item.failed24h}
                    </span>
                  </td>
                  <td className="px-3 py-2 text-fg tabular-nums">{item.p95LatencyMs24h}ms</td>
                  <td className="px-3 py-2 text-fg">
                    {item.recentResults.length === 0 ? t('admin.modelHealth.none') : (
                      <span className="inline-flex items-center gap-1">
                        {item.recentResults.map((ok, index) => (
                          <span
                            key={index}
                            aria-hidden="true"
                            className={cn(
                              'inline-block size-1.5 rounded-full',
                              ok ? 'bg-success' : 'bg-danger',
                            )}
                          />
                        ))}
                      </span>
                    )}
                  </td>
                  <td className="px-3 py-2 text-fg">
                    {item.lastFailedAt || t('admin.modelHealth.none')}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
