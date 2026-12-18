import type { JSX, PointerEvent as ReactPointerEvent } from 'react'
import {
  Aperture,
  Camera,
  Grid3x3,
  LayoutTemplate,
  Maximize2,
  Palette,
  PenLine,
  Sparkles,
  Type,
  X,
  type LucideIcon,
} from 'lucide-react'
import { useT } from '@/i18n/react'
import { descriptorFor, iconFor, labelKeyFor } from '../model/registry'
import type { NodeType } from '../model/types'
import { nodeIcon } from './node-icon'

/**
 * 面板头部（对齐老 composer header：模式图标 + 标题 + 参考计数 + 动作链 + 关闭）。
 *
 * 版式照 `.canvas-node-composer-header`：`min-height: 28px`（= `--space-7`）、`gap: --space-1`、
 * **没有下边框**——分隔靠间距，不靠自造 `border-b`。
 *
 * - 模式图标取注册表语义图标（`nodeIcon`）：20px 见方、8px 圆角；标题 = 类型名
 *   `text-caption` / 600 / `line-height:1`（老 `--fs-caption` / 600）；
 * - 头部是拖动句柄（老 `cursor-grab` + `active:cursor-grabbing`），关闭按钮自己消化指针；
 * - **动作链只做外观占位**：按类型显示字号/风格/九宫格/特效/运镜/预设/润色/放大，
 *   尺寸（28px / 8px 圆角）、图标、分隔线、低对比参考计数胶囊照老项目画，全部 `disabled`
 *   且不挂 onClick（G-B03/G-B05：不接工具命令、润色、放大 Modal、@提及）。不实现功能。
 */
type HeaderTool = 'style' | 'nineGrid' | 'effect' | 'motion' | 'preset'

const TOOL_ICON: Record<HeaderTool, LucideIcon> = {
  style: Palette,
  nineGrid: Grid3x3,
  effect: Aperture,
  motion: Camera,
  preset: Sparkles,
}

const TOOL_MARKER: Record<HeaderTool, string> = {
  style: 'style',
  nineGrid: 'nine-grid',
  effect: 'effect',
  motion: 'motion',
  preset: 'preset',
}

/** 老 composer 按 mode 显示工具：image/draw=风格+九宫格，video=特效+运镜，其余=预设。 */
function toolsForType(type: NodeType): readonly HeaderTool[] {
  switch (type) {
    case 'image':
    case 'draw':
      return ['style', 'nineGrid']
    case 'video':
      return ['effect', 'motion']
    default:
      return ['preset']
  }
}

/** 老 `.canvas-node-composer-header-action.is-icon`：28px / 8px 圆角 / 图标占位，disabled 只占位。 */
function HeaderAction({ icon: Icon, marker }: { icon: LucideIcon; marker: string }): JSX.Element {
  return (
    <button
      type="button"
      disabled
      aria-hidden="true"
      tabIndex={-1}
      data-header-action={marker}
      className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[var(--r-md)] text-fg"
    >
      <Icon size={15} aria-hidden />
    </button>
  )
}

/** 老 `.canvas-node-composer-header-action.is-labeled`：带文字的占位命令（如「提示词模板」）。 */
function HeaderLabeledAction(props: {
  icon: LucideIcon
  marker: string
  label: string
  title: string
}): JSX.Element {
  const Icon = props.icon
  return (
    <button
      type="button"
      disabled
      data-header-action={props.marker}
      title={props.title}
      className="flex h-7 shrink-0 items-center justify-center gap-1 rounded-[var(--r-md)] px-2 text-label font-medium text-fg"
    >
      <Icon size={15} aria-hidden />
      <span>{props.label}</span>
    </button>
  )
}

export function NodePanelHeader(props: {
  type: NodeType
  onClose(): void
  /** 头部按下 → 拖动绑定节点；未下传时头部只是标题。 */
  onPointerDown?(event: ReactPointerEvent<HTMLElement>): void
}): JSX.Element {
  const t = useT()
  const Icon = nodeIcon(iconFor(props.type))
  const tools = toolsForType(props.type)
  // 可编辑内容节点（文本节点）单击走老「文本生成」composer 头部：标题带「生成」、
  // 只留「提示词模板」+ 字号，不显示 0 参考计数 / 润色 / 放大。
  const isComposerText = descriptorFor(props.type)?.editableContent === true

  return (
    <header
      className="flex min-h-[var(--space-7)] shrink-0 cursor-grab select-none items-center gap-1 active:cursor-grabbing"
      onPointerDown={(event) => {
        // 头部按钮（关闭）自己消化指针，不启动节点拖动。
        if ((event.target as HTMLElement).closest('button')) return
        props.onPointerDown?.(event)
      }}
    >
      <div className="flex min-w-0 items-center gap-2">
        <span className="flex size-5 shrink-0 items-center justify-center rounded-[var(--r-md)] bg-line-subtle text-fg">
          <Icon size={12} aria-hidden />
        </span>
        <span className="truncate text-caption font-semibold leading-none text-fg">
          {isComposerText
            ? t('canvas.nodePanel.text.composerTitle', { label: t(labelKeyFor(props.type)) })
            : t(labelKeyFor(props.type))}
        </span>
        {/* 老 `.canvas-node-composer-reference-heading`：低对比胶囊；空态恒 0，不接素材。 */}
        {isComposerText ? null : (
          <span
            aria-hidden
            data-reference-count
            className="inline-flex h-5 shrink-0 items-center rounded-full bg-line-subtle px-2 text-label font-medium tabular-nums text-muted"
          >
            0
          </span>
        )}
      </div>
      <div className="ml-auto flex min-w-0 shrink-0 flex-wrap items-center justify-end gap-1">
        {isComposerText ? (
          <>
            <HeaderLabeledAction
              icon={LayoutTemplate}
              marker="preset"
              label={t('canvas.nodePanel.text.preset')}
              title={t('canvas.nodePanel.gap.preset')}
            />
            <span aria-hidden className="mx-1 h-4 w-px shrink-0 bg-line-subtle" />
            <HeaderAction icon={Type} marker="font-size" />
          </>
        ) : (
          <>
            <HeaderAction icon={Type} marker="font-size" />
            {tools.map((tool) => (
              <HeaderAction key={tool} icon={TOOL_ICON[tool]} marker={TOOL_MARKER[tool]} />
            ))}
            <HeaderAction icon={PenLine} marker="polish" />
            <span aria-hidden className="mx-1 h-4 w-px shrink-0 bg-line-subtle" />
            <HeaderAction icon={Maximize2} marker="expand" />
          </>
        )}
        <button
          type="button"
          aria-label={t('canvas.nodePanel.close')}
          title={t('canvas.nodePanel.close')}
          onClick={props.onClose}
          className="flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-[var(--r-md)] text-muted hover:bg-line-subtle hover:text-fg"
        >
          <X size={15} aria-hidden />
        </button>
      </div>
    </header>
  )
}
