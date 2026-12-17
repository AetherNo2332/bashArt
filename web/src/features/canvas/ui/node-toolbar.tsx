import type { JSX } from 'react'
import {
  BookmarkPlus,
  ClipboardCopy,
  Copy,
  Download,
  Ellipsis,
  Eye,
  Info,
  Lock,
  LockOpen,
  RefreshCw,
  Settings2,
  Sparkles,
  Trash2,
  type LucideIcon,
} from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import { cn } from '@/shared/ui/cn'
import { useCanvasClipboard } from '../hooks/use-canvas-clipboard'
import { useViewportCommitted } from '../hooks/use-viewport-committed'
import { findDeclaration, isContainerType } from '../model/field-declarations'
import { nodeRect } from '../model/geometry'
import { descriptorFor, labelKeyFor } from '../model/registry'
import { useCanvasStore } from '../model/store'
import type { CanvasNode, FieldValue } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'

/**
 * 节点工具条（单选非容器浮出）。
 *
 * 触发口径（对齐老 use-canvas-render-model.ts:238-240）：
 * - 仅单选且当前节点非 frame/submap 容器；多选 / 拖拽中 / 输入聚焦时不渲染；
 * - 悬停不浮出工具条（老项目悬停只驱动 rail / 焦点保持）。
 *
 * 几何：锚节点包围盒上方 30 屏幕像素、水平居中；工具条 `data-canvas-no-zoom`，
 * 逆缩放保持屏显尺寸；本波不做上下翻转（翻转只属于多选工具条，本波不做）。
 * 本组件只做呈现与既有命令接线；命令构造 / 提交仍归 commands hook（装配层注入）。
 */

/** 工具条距节点顶边的屏幕像素偏移。来源：老 use-canvas-node-toolbar-position.ts:49。 */
export const TOOLBAR_OFFSET_TOP_PX = 30

/**
 * 紧凑档屏宽阈值（节点屏宽 = 世界宽 × scale）。
 * 阈值为本波骨架取值，待工具注册体系（D-B04）落地后按实测排布校准。
 */
export const TOOLBAR_COMPACT_SCREEN_WIDTH = 360
export const TOOLBAR_NARROW_SCREEN_WIDTH = 240

type ToolbarLevel = 0 | 1 | 2

/** 0 = 全量带文字；1 = 图标-only；2 = 次级动作收进"更多"。 */
export function toolbarLevelFor(screenWidth: number): ToolbarLevel {
  if (screenWidth < TOOLBAR_NARROW_SCREEN_WIDTH) return 2
  if (screenWidth < TOOLBAR_COMPACT_SCREEN_WIDTH) return 1
  return 0
}

/** 水平居中后按容器左右边界夹取（屏心被压到半边宽以内时贴边）。 */
export function clampToolbarCenter(center: number, toolbarWidth: number, containerWidth: number): number {
  const half = toolbarWidth / 2
  const min = Math.min(half, containerWidth - half)
  return Math.min(Math.max(center, min), Math.max(containerWidth - half, half))
}

/** 浮出谓词（纯函数，便于窄测试）。 */
export function shouldShowNodeToolbar(input: {
  selection: readonly string[]
  node: CanvasNode
  dragging: boolean
  editableFocus: boolean
}): boolean {
  if (input.selection.length !== 1) return false
  if (input.selection[0] !== input.node.id) return false
  if (isContainerType(input.node.type)) return false
  if (input.dragging) return false
  if (input.editableFocus) return false
  return true
}

function activeElementInEditable(): boolean {
  if (typeof document === 'undefined') return false
  const element = document.activeElement
  return element instanceof HTMLElement && element.closest('input, textarea, [contenteditable="true"]') !== null
}

function stringField(node: CanvasNode, path: string): string {
  const value = node.fields[path]
  return typeof value === 'string' ? value : ''
}

export interface NodeToolbarActions {
  onOpenPanel(nodeId: string): void
  onCommitField(nodeId: string, path: string, value: FieldValue): void
  /** 装配层下传删除命令；未下传时本按钮不渲染（命令已存在，接线待集成者收口）。 */
  onDelete?(nodeId: string): void
  /** 装配层下传创建副本命令；未下传时本按钮不渲染。 */
  onDuplicate?(nodeId: string): void
  /** 装配层下传视口居中；未下传时本按钮不渲染。 */
  onView?(nodeId: string): void
}

interface ToolbarPrimaryButton {
  key: string
  icon: LucideIcon
  label: string | undefined
  danger?: boolean
  active?: boolean
  onClick: () => void
}

interface ToolbarMoreItem {
  key: string
  icon: LucideIcon
  label: string | undefined
  title: string
  disabled: boolean
}

export function NodeToolbar(props: {
  node: CanvasNode
  controller: ViewportController
  dragging: boolean
  actions: NodeToolbarActions
}): JSX.Element | null {
  const t = useT()
  const selection = useCanvasStore((state) => state.selection)
  const clipboard = useCanvasClipboard()
  const { node, controller, dragging, actions } = props
  const rect = nodeRect(node)
  // 紧凑档位只订阅「档位标量」：缩放提交不跨阈值时不重渲染工具条（更不牵动节点）。
  const level: ToolbarLevel = useViewportCommitted(controller, (pose) =>
    toolbarLevelFor(rect.width * pose.scale),
  )

  if (
    !shouldShowNodeToolbar({
      selection,
      node,
      dragging,
      editableFocus: activeElementInEditable(),
    })
  ) {
    return null
  }

  const locked = node.fields['locked'] === true
  const content = stringField(node, 'content')
  const prompt = stringField(node, 'prompt')
  const media = findDeclaration(node.type, 'prompt') !== undefined

  const canCopyText = descriptorFor(node.type)?.editableContent === true && content.trim() !== ''
  const canCopyPrompt = media && prompt.trim() !== ''

  const primary: ToolbarPrimaryButton[] = []

  if (actions.onView) {
    primary.push({
      key: 'view',
      icon: Eye,
      label: undefined,
      onClick: () => actions.onView?.(node.id),
    })
  }

  primary.push({
    key: 'settings',
    icon: Settings2,
    label: t('canvas.nodePanel.title'),
    onClick: () => actions.onOpenPanel(node.id),
  })

  primary.push({
    key: 'lock',
    icon: locked ? Lock : LockOpen,
    label: t('canvas.field.locked'),
    active: locked,
    onClick: () => actions.onCommitField(node.id, 'locked', !locked),
  })

  if (actions.onDuplicate) {
    primary.push({
      key: 'duplicate',
      icon: Copy,
      label: t('canvas.menu.duplicate'),
      onClick: () => actions.onDuplicate?.(node.id),
    })
  }

  if (canCopyPrompt) {
    primary.push({
      key: 'copyPrompt',
      icon: ClipboardCopy,
      label: undefined,
      onClick: () => void clipboard.copyText(prompt),
    })
  }

  if (canCopyText) {
    primary.push({
      key: 'copyText',
      icon: ClipboardCopy,
      label: t('canvas.menu.copyText'),
      onClick: () => void clipboard.copyText(content),
    })
  }

  if (actions.onDelete) {
    primary.push({
      key: 'delete',
      icon: Trash2,
      label: t('canvas.menu.delete'),
      danger: true,
      onClick: () => actions.onDelete?.(node.id),
    })
  }

  // 缺口按钮：依赖未接能力，本轮 disabled + title 说明原因。
  const moreItems: ToolbarMoreItem[] = []

  if (media) {
    // D-B01 生成提交待接任务服务（G-01）：重试链路不可用。
    moreItems.push({
      key: 'retry',
      icon: RefreshCw,
      label: t('canvas.node.error.retry'),
      title: t('canvas.nodePanel.gap.generation'),
      disabled: true,
    })
  }

  // D-B01 文本生图 / 提交生成：任务服务未接。
  moreItems.push({
    key: 'generate',
    icon: Sparkles,
    label: t('canvas.nodePanel.generate'),
    title: t('canvas.nodePanel.gap.generation'),
    disabled: true,
  })

  if (media) {
    // D-B03 素材架 / 下载 URL：资产服务未接（G-05）。
    moreItems.push({
      key: 'download',
      icon: Download,
      label: undefined,
      title: t('canvas.panel.gap.assets'),
      disabled: true,
    })
  }

  // D-B03 加入素材：资产服务未接。
  moreItems.push({
    key: 'saveAsset',
    icon: BookmarkPlus,
    label: undefined,
    title: t('canvas.panel.gap.assets'),
    disabled: true,
  })

  const labeled = level === 0

  // D-DS-02：高度走 `--toolbar-h`（44px，老 `canvas-node-toolbar.tsx` 的取值），不再复用 32px dock 档。
  return (
    <div
      role="toolbar"
      data-canvas-no-zoom
      // `w-max`：绝对定位在节点壳 `left-1/2` 时仅剩半节点宽可用，shrink-to-fit 会按
      // 内块可用宽压缩容器盒，而按钮 `shrink-0` 不收缩 → 内容穿出胶囊背景；显式 max-content 定宽。
      className="surface-float absolute left-1/2 z-node-toolbar flex h-toolbar w-max items-center gap-0.5 whitespace-nowrap rounded-[var(--r-2xl)] px-2"
      style={{
        // 逆缩放与屏显偏移走视口表面写入的 --canvas-inv-scale（手势期由帧任务更新，不重渲染本条）。
        bottom: `calc(100% + ${TOOLBAR_OFFSET_TOP_PX}px * var(--canvas-inv-scale, 1))`,
        transform: 'translate(-50%, -100%) scale(var(--canvas-inv-scale, 1))',
        transformOrigin: 'bottom center',
      }}
    >
      <Dropdown
        side="top"
        align="center"
        trigger={
          <Button variant="ghost" size="icon">
            <Info size={14} aria-hidden />
          </Button>
        }
      >
        <NodeToolbarInfoBody node={node} />
      </Dropdown>

      {primary.map((button) => (
        <ToolbarActionButton
          key={button.key}
          icon={button.icon}
          label={labeled ? button.label : undefined}
          danger={button.danger}
          active={button.active}
          onClick={button.onClick}
        />
      ))}

      {moreItems.length > 0 ? (
        <Dropdown
          side="top"
          align="end"
          trigger={
            <Button variant="ghost" size="icon">
              <Ellipsis size={14} aria-hidden />
            </Button>
          }
        >
          {moreItems.map((item) => (
            <DropdownItem key={item.key} disabled title={item.title}>
              <item.icon size={14} aria-hidden className="shrink-0 text-node-muted" />
              <span>{item.label ?? item.title}</span>
            </DropdownItem>
          ))}
        </Dropdown>
      ) : null}
    </div>
  )
}

function ToolbarActionButton(props: {
  icon: LucideIcon
  label: string | undefined
  danger?: boolean
  active?: boolean
  onClick: () => void
}): JSX.Element {
  const Icon = props.icon
  const labeled = props.label !== undefined
  return (
    <Button
      variant={props.active ? 'subtle' : 'ghost'}
      size={labeled ? 'sm' : 'icon'}
      title={props.label}
      onClick={props.onClick}
      className={cn(props.danger && 'text-danger')}
    >
      <Icon size={14} aria-hidden />
      {labeled ? <span>{props.label}</span> : null}
    </Button>
  )
}

// 信息弹层内容（类型 + 尺寸）单独收敛，避免按钮行内拼展示。
function NodeToolbarInfoBody(props: { node: CanvasNode }): JSX.Element {
  const t = useT()
  const rect = nodeRect(props.node)
  return (
    <>
      <DropdownItem disabled>{t(labelKeyFor(props.node.type))}</DropdownItem>
      <DropdownItem disabled>{`${Math.round(rect.width)} × ${Math.round(rect.height)}`}</DropdownItem>
    </>
  )
}
