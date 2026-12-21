import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Notice } from '@/shared/ui/notice'
import { Tag } from '@/shared/ui/tag'
import { statusTone } from './controls/status-badge'
import type { AdminPorts } from '../model/ports'
import type { AdminChannelHealth } from '../model/types'

/**
 * 渠道健康摘要：进入渠道配置页时经 `AdminPorts.listChannelHealth` 读一次后端读时聚合结果，
 * 展示近 24 小时 / 7 天的调用与失败计数；不轮询、不在前端重算健康（G37）。
 * 读取失败时如实显示不可用，不渲染假数字。
 */

const CELL = 'px-3 py-2 text-left text-caption font-semibold text-muted'

export function ChannelHealthSummary(props: { ports: AdminPorts }) {
  const t = useT()
  const ports = props.ports
  const [health, setHealth] = useState<AdminChannelHealth[] | null>(null)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    let alive = true
    setLoading(true)
    void ports
      .listChannelHealth()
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
      aria-label={t('admin.channelHealth.title')}
      className="flex flex-col gap-2 rounded-md border border-line bg-surface p-3"
    >
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 className="text-ui font-semibold text-fg">{t('admin.channelHealth.title')}</h2>
        <span className="text-caption text-muted">{t('admin.channelHealth.description')}</span>
      </div>

      {loading ? (
        <p className="text-caption text-muted">{t('admin.channelHealth.loading')}</p>
      ) : health === null ? (
        <Notice tone="warning">{t('admin.channelHealth.unavailable')}</Notice>
      ) : health.length === 0 ? (
        <p className="text-caption text-muted">{t('admin.channelHealth.empty')}</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                <th className={CELL}>{t('admin.channelHealth.channel')}</th>
                <th className={CELL}>{t('admin.channelHealth.status')}</th>
                <th className={CELL}>{t('admin.channelHealth.calls24h')}</th>
                <th className={CELL}>{t('admin.channelHealth.success24h')}</th>
                <th className={CELL}>{t('admin.channelHealth.failure24h')}</th>
                <th className={CELL}>{t('admin.channelHealth.calls7d')}</th>
                <th className={CELL}>{t('admin.channelHealth.failure7d')}</th>
                <th className={CELL}>{t('admin.channelHealth.lastFailure')}</th>
              </tr>
            </thead>
            <tbody>
              {health.map((item) => (
                <tr key={item.channelId} className="h-10 border-b border-line last:border-b-0">
                  <td className="max-w-64 truncate px-3 py-2 text-fg">
                    {item.channelName || item.channelId}
                  </td>
                  <td className="px-3 py-2 text-fg">
                    <Tag tone={statusTone(item.enabled ? 'enabled' : 'disabled')}>
                      {t(
                        (item.enabled
                          ? 'admin.channelHealth.enabled'
                          : 'admin.channelHealth.disabled') as MessageKey,
                      )}
                    </Tag>
                  </td>
                  <td className="px-3 py-2 text-fg">{item.calls24h}</td>
                  <td className="px-3 py-2 text-fg">{item.success24h}</td>
                  <td className="px-3 py-2 text-fg">{item.failure24h}</td>
                  <td className="px-3 py-2 text-fg">{item.calls7d}</td>
                  <td className="px-3 py-2 text-fg">{item.failure7d}</td>
                  <td className="px-3 py-2 text-fg">
                    {item.lastFailureAt || t('admin.channelHealth.none')}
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
