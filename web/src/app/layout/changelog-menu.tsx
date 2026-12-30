import { ScrollText } from 'lucide-react'
import { useT } from '@/i18n/react'
import {
  publicChangelogReleases,
  type AppearanceUpdateBlock,
  type AppearanceUpdateRelease,
} from '@/capabilities/policysettings'
import { Button } from '@/shared/ui/button'
import { Dropdown } from '@/shared/ui/dropdown'
import { usePublicAppearance } from '../providers/public-settings-provider'

/**
 * 公开端版本更新公告入口：只读消费站点外观 `updates` 投影。
 *
 * - 仅展示 `enabled=true` 且按 `releases` 数组顺序排列的发布；文本 / 图片 / 视频块可展示；
 * - 无已读 / 未读状态、无本地已读存储、不置顶、不按级别排序；
 * - 关闭或空公告时不渲染入口（fail-closed 隐藏）。
 */

function BlockView({ block }: { block: AppearanceUpdateBlock }) {
  if (block.type === 'text') {
    return <p className="text-ui text-fg">{block.text}</p>
  }
  if (block.type === 'image' && block.mediaUrl !== '') {
    return (
      <figure className="flex flex-col gap-1">
        <img src={block.mediaUrl} alt={block.caption} className="max-w-40 rounded-md" loading="lazy" />
        {block.caption ? <figcaption className="text-caption text-muted">{block.caption}</figcaption> : null}
      </figure>
    )
  }
  if (block.type === 'video' && block.mediaUrl !== '') {
    return (
      <figure className="flex flex-col gap-1">
        <video src={block.mediaUrl} controls className="max-w-40 rounded-md" />
        {block.caption ? <figcaption className="text-caption text-muted">{block.caption}</figcaption> : null}
      </figure>
    )
  }
  return null
}

function ReleaseView({ release }: { release: AppearanceUpdateRelease }) {
  return (
    <div className="flex flex-col gap-1.5 border-line-subtle border-t px-3 py-2 first:border-t-0">
      <div className="flex flex-wrap items-baseline gap-2">
        <span className="text-label font-semibold text-fg">{release.version}</span>
        {release.title ? <span className="text-ui text-muted">{release.title}</span> : null}
        {release.date ? <span className="ml-auto text-caption text-faint">{release.date}</span> : null}
      </div>
      <div className="flex flex-col gap-2">
        {release.blocks.map((block) => (
          <BlockView key={block.id} block={block} />
        ))}
      </div>
    </div>
  )
}

export function ChangelogMenu() {
  const t = useT()
  const appearance = usePublicAppearance()
  const releases = publicChangelogReleases(appearance)
  if (releases.length === 0) return null

  return (
    <Dropdown
      align="end"
      trigger={
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('app.changelog.title')}
          title={t('app.changelog.title')}
        >
          <ScrollText aria-hidden className="size-4" />
        </Button>
      }
      className="max-w-80"
    >
      <div className="max-h-80 overflow-y-auto py-1">
        {releases.map((release) => (
          <ReleaseView key={release.id} release={release} />
        ))}
      </div>
    </Dropdown>
  )
}
