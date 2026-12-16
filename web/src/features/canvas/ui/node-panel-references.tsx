import type { JSX } from 'react'
import { Link2 } from 'lucide-react'
import { useT } from '@/i18n/react'

/**
 * 参考素材骨架（老 composer 的 ConnectedReferenceShelf / ReferenceToolsPopover 落点）。
 *
 * 外观照老 `.canvas-node-reference-chip`：实心浅底（control-surface 用 `bg-line-subtle` 近似）、
 * 圆角 `--r-lg`、约 44px 行高、无描边；胶囊只是 disabled 空态骨架，不接素材。
 *
 * // D-B03 槽位 / 素材 / @mention / 上传入口：assets 引用归一与 mention 输入面未接（G-05），
 * 本轮只画 disabled 空态骨架；不复制老 mention token 镜像，不画素材架交互。
 */
export function NodePanelReferences(props: { acceptedKindCount: number }): JSX.Element | null {
  const t = useT()
  if (props.acceptedKindCount === 0) return null

  return (
    <div
      aria-disabled="true"
      className="flex min-h-[var(--space-12)] items-center gap-2 rounded-[var(--r-lg)] bg-line-subtle px-2"
    >
      <Link2 size={12} aria-hidden className="shrink-0 text-muted" />
      <span className="min-w-0 truncate text-caption text-faint">
        {t('canvas.panel.gap.assets')}
      </span>
    </div>
  )
}
