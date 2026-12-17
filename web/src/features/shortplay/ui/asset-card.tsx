import { Box, Image as ImageIcon, Lock, Unlock, User, type LucideIcon } from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { Tag } from '@/shared/ui/tag'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n/index'
import type { AssetJobStatus, AssetKind, AssetSummary } from '../model/types'
import { jobStatusTone } from '../model/rules'

const KIND_ICONS: Record<AssetKind, LucideIcon> = {
  character: User,
  prop: Box,
  scene: ImageIcon,
}

const STATUS_KEYS: Record<AssetJobStatus, MessageKey> = {
  queued: 'shortplay.detail.asset.status.queued',
  running: 'shortplay.detail.asset.status.running',
  succeeded: 'shortplay.detail.asset.status.succeeded',
  cancelled: 'shortplay.detail.asset.status.cancelled',
  failed: 'shortplay.detail.asset.status.failed',
}

/** 资产卡片：分组图标 / 标题 / 状态 / 出图出音 / 重试 / 锁定。 */
export interface AssetCardProps {
  asset: AssetSummary
  available: boolean
  onRequestImage: (assetId: string) => void
  onRequestAudio: (assetId: string) => void
  onRetry: (assetId: string) => void
  onToggleLock: (assetId: string, locked: boolean) => void
}

export function AssetCard({
  asset,
  available,
  onRequestImage,
  onRequestAudio,
  onRetry,
  onToggleLock,
}: AssetCardProps) {
  const t = useT()
  const KindIcon = KIND_ICONS[asset.kind]
  const locked = asset.locked

  return (
    <article className="flex flex-col gap-2 rounded-lg border border-line-subtle bg-surface p-3">
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <span className="flex size-9 shrink-0 items-center justify-center rounded-md bg-sunken text-muted">
            <KindIcon className="size-4" aria-hidden />
          </span>
          <span className="truncate text-ui font-medium text-fg">{asset.label}</span>
        </div>
        <Tag tone={jobStatusTone(asset.status)}>{t(STATUS_KEYS[asset.status])}</Tag>
      </div>
      <div className="flex h-20 items-center justify-center rounded-md border border-dashed border-line-subtle bg-sunken">
        <KindIcon className="size-6 text-faint" aria-hidden />
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="outline"
          size="sm"
          disabled={!available || locked}
          onClick={() => onRequestImage(asset.id)}
        >
          {t('shortplay.detail.asset.requestImage')}
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={!available || locked}
          onClick={() => onRequestAudio(asset.id)}
        >
          {t('shortplay.detail.asset.requestAudio')}
        </Button>
        {asset.status === 'failed' ? (
          <Button variant="subtle" size="sm" disabled={!available} onClick={() => onRetry(asset.id)}>
            {t('shortplay.detail.asset.retry')}
          </Button>
        ) : null}
        <Button
          variant="ghost"
          size="sm"
          disabled={!available}
          onClick={() => onToggleLock(asset.id, !locked)}
        >
          {locked ? <Lock className="size-4" aria-hidden /> : <Unlock className="size-4" aria-hidden />}
          {locked ? t('shortplay.detail.asset.unlock') : t('shortplay.detail.asset.lock')}
        </Button>
      </div>
    </article>
  )
}
