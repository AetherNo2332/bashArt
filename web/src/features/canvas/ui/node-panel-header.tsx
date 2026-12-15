import type { JSX, PointerEvent as ReactPointerEvent } from 'react'
import { X } from 'lucide-react'
import { useT } from '@/i18n/react'
import { iconFor, labelKeyFor } from '../model/registry'
import type { NodeType } from '../model/types'
import { nodeIcon } from './node-icon'

/**
 * 面板头部（对齐老 composer header：模式图标 + 标题 + 关闭）。
 *
 * 版式照 `.canvas-node-composer-header`：`min-height: 28px`（= `--space-7`）、`gap: --space-1`、
 * **没有下边框**——分隔靠间距，不靠自造 `border-b`（老 composer 只有垂直的 header-divider，
 * 那是工具链里的细分隔线，本轮不画）。
 *
 * - 模式图标取注册表语义图标（`nodeIcon`），不在面板里写第二份图标映射；
 *   图标底照老 `.canvas-node-composer-mode-icon`：20px 见方、圆角 8px、5–6% 前景色底；
 * - 标题 = 节点类型名（声明/注册表派生），`--fs-caption` / 600；节点标题编辑态待 D-B05；
 * - **头部是拖动句柄**（老 composer header 的 `cursor-grab` + `active:cursor-grabbing`）：
 *   按住标题区拖节点，`onPointerDown` 由装配层接到节点拖拽手势；
 * - 头部动作链（字号 / 风格 / 九宫格 / 特效 / 运镜 / 预设 / 润色 / 放大）
 *   未接，归 D-B03 / D-B05 债务，本轮只保留关闭按钮。
 */
export function NodePanelHeader(props: {
  type: NodeType
  onClose(): void
  /** 头部按下 → 拖动绑定节点；未下传时头部只是标题。 */
  onPointerDown?(event: ReactPointerEvent<HTMLElement>): void
}): JSX.Element {
  const t = useT()
  const Icon = nodeIcon(iconFor(props.type))

  return (
    <header
      className="flex min-h-[var(--space-7)] shrink-0 cursor-grab select-none items-center gap-1 active:cursor-grabbing"
      onPointerDown={(event) => {
        // 头部按钮（关闭）自己消化指针，不启动节点拖动。
        if ((event.target as HTMLElement).closest('button')) return
        props.onPointerDown?.(event)
      }}
    >
      <span className="flex size-5 shrink-0 items-center justify-center rounded-[var(--r-md)] bg-line-subtle text-muted">
        <Icon size={12} aria-hidden />
      </span>
      <div className="min-w-0 flex-1">
        <div className="truncate text-caption font-semibold text-fg">
          {t(labelKeyFor(props.type))}
        </div>
      </div>
      <button
        type="button"
        aria-label={t('canvas.nodePanel.close')}
        title={t('canvas.nodePanel.close')}
        onClick={props.onClose}
        className="flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-[var(--r-md)] text-muted hover:bg-line-subtle hover:text-fg"
      >
        <X size={15} aria-hidden />
      </button>
    </header>
  )
}