import { useEffect, useState } from 'react'
import type { StorageQuotaStatus } from '@/capabilities/storage-quota'
import { useT } from '@/i18n/react'
import { Tag } from '@/shared/ui/tag'
import { useIdentitySession } from '../providers/identity-session'

/**
 * 壳层只读配额状态读轴：只取本人配额状态快照；未接入 / 未登录由调用方落空态外壳。
 * 不提供购买 / 清理动作入口（购买链路递延 payment 槽）。
 */
export interface StorageQuotaMeterPort {
  getStatus(signal?: AbortSignal): Promise<StorageQuotaStatus>
}

type MeterState =
  | { status: 'loading' }
  | { status: 'ready'; quota: StorageQuotaStatus }
  | { status: 'unavailable' }

/** 配额占用百分比 0–100；额度未知返回 0。 */
function meterPercent(usedBytes: number, grantedBytes: number): number {
  if (!Number.isFinite(usedBytes) || !Number.isFinite(grantedBytes) || grantedBytes <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((usedBytes / grantedBytes) * 100)))
}

/** 字节可读格式；非法 / 空值占位 `—`。换算只在展示层。 */
function formatBytes(bytes: number | null | undefined): string {
  if (bytes === null || bytes === undefined || !Number.isFinite(bytes)) return '—'
  if (bytes < 1024) return `${bytes} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = bytes / 1024
  let index = 0
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024
    index += 1
  }
  return `${value.toFixed(1)} ${units[index]}`
}

/** 解析生产运行时适配器；测试可直接注入伪造端口。 */
function useRuntimePort(provided?: StorageQuotaMeterPort): StorageQuotaMeterPort | undefined {
  const [resolved, setResolved] = useState<StorageQuotaMeterPort | undefined>(provided)
  useEffect(() => {
    if (provided) {
      setResolved(provided)
      return
    }
    let alive = true
    void import('../adapters/storage-quota-runtime')
      .then((runtime) => {
        if (alive) {
          setResolved({
            getStatus: (signal) => runtime.appStorageQuotaAdapter.status(signal),
          })
        }
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [provided])
  return provided ?? resolved
}

/**
 * 挂载 / 会话就绪时读取一次配额状态；无轮询、无定时器。
 * 访客与加载期不发请求；读失败安静隐藏，不伪造用量与状态。
 */
function useStorageQuotaMeter(
  port: StorageQuotaMeterPort | undefined,
  enabled: boolean,
): MeterState {
  const [state, setState] = useState<MeterState>({ status: 'loading' })
  useEffect(() => {
    if (!enabled || !port) return
    let alive = true
    const controller = new AbortController()
    setState({ status: 'loading' })
    void port
      .getStatus(controller.signal)
      .then((quota) => {
        if (alive) setState({ status: 'ready', quota })
      })
      .catch(() => {
        if (alive) setState({ status: 'unavailable' })
      })
    return () => {
      alive = false
      controller.abort()
    }
  }, [port, enabled])
  return state
}

/**
 * 顶栏常驻只读容量条：用量 / 有效容量 + 超限 / 宽限过期 / 只读状态标签。
 * 纯展示，不含跳转与购买入口；状态词由后端配额读模型派生，前端不重算判定。
 */
export function StorageQuotaMeter({ port }: { port?: StorageQuotaMeterPort }) {
  const t = useT()
  const { isLoading, isAuthenticated } = useIdentitySession()
  const enabled = !isLoading && isAuthenticated
  const resolvedPort = useRuntimePort(port)
  const state = useStorageQuotaMeter(resolvedPort, enabled)

  if (!enabled || state.status !== 'ready') return null

  const quota = state.quota
  const known = quota.effectiveBytes > 0
  const percent = meterPercent(quota.usedBytes, quota.effectiveBytes)
  const usageArgs = { used: formatBytes(quota.usedBytes), granted: formatBytes(quota.effectiveBytes) }
  const statusText = quota.graceExpired
    ? t('app.storage.graceExpired')
    : quota.overLimit
      ? t('app.storage.overLimit')
      : quota.readOnly
        ? t('app.storage.readOnly')
        : null
  const tone = quota.graceExpired ? 'danger' : quota.overLimit ? 'warning' : 'info'

  return (
    <div className="flex shrink-0 items-center gap-2" role="group" aria-label={t('app.storage.meterUsage', usageArgs)}>
      {known ? (
        <div
          role="progressbar"
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={percent}
          aria-label={t('app.storage.meterUsage', usageArgs)}
          className="h-1 w-16 overflow-hidden rounded-full bg-control-surface sm:w-24"
        >
          <div
            className={quota.overLimit ? 'h-full rounded-full bg-danger' : 'h-full rounded-full bg-accent'}
            style={{ width: `${percent}%` }}
          />
        </div>
      ) : null}
      <span className="hidden text-caption text-muted md:inline">{t('app.storage.meterUsage', usageArgs)}</span>
      {statusText ? <Tag tone={tone}>{statusText}</Tag> : null}
    </div>
  )
}
