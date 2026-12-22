import type { MessageKey } from '@/i18n'
import type { CanvasNode, NodeType } from './types'

/**
 * 节点状态轴（模型层声明）。
 *
 * 这条轴只回答三件事：节点现在处于什么状态（判定）、这个状态叫什么（文案键）、
 * 这个状态长什么样（角标形态 / 图标语义名 / 动效类名）。
 * 判定与声明都在本文件，ui/ 只消费渲染，全局动效真源在 styles.css。
 */

/** 运行态 → 状态分类；无运行态、类型已知时返回 null（走内容体渲染）。 */
export type NodeStatusKind = 'loading' | 'error' | 'moderation' | 'offline' | 'empty' | 'unknown'

/**
 * 判定节点当前处于哪个状态。
 *
 * 优先级即顺序：运行态 status → 审核 / 离线标记 → 未知类型；都没有时返回 null
 * （内容体按空态渲染，节点不挂角标）。
 */
export function inferNodeStatusKind(node: CanvasNode): NodeStatusKind | null {
  const status = typeof node.runtime['status'] === 'string' ? node.runtime['status'] : ''
  if (status === 'loading' || status === 'running') return 'loading'
  if (status === 'error') return 'error'
  if (node.runtime['moderation'] != null) return 'moderation'
  if (node.runtime['offline'] != null) return 'offline'
  if (node.type === 'unknown') return 'unknown'
  return null
}

/** 空态占位文案（按节点类型）；空态这条轴的唯一定义处。 */
const EMPTY_LABEL_KEYS: Partial<Record<NodeType, MessageKey>> = {
  text: 'canvas.node.empty.text',
  image: 'canvas.node.empty.image',
  video: 'canvas.node.empty.video',
  audio: 'canvas.node.empty.audio',
  draw: 'canvas.node.empty.draw',
  frame: 'canvas.node.empty.frame',
  submap: 'canvas.node.empty.submap',
}

/**
 * 空态占位文案键（节点体内空态那一行说明）。
 *
 * 与 registry 的 `labelKeyFor` 是两条不同的消费语义：那条是"类型显示名"
 * （添加菜单 / 标题栏 / 面板头），这条是"空态占位说明"（节点体内）。
 * key 空间同为 NodeType，但文案键互不相同、也推不出对方，所以不是同一张表的第二份，
 * 而是各自一条轴：类型显示名归 registry，空态占位归本文件。
 */
export function emptyLabelKeyFor(type: NodeType): MessageKey {
  if (type === 'unknown') return 'canvas.node.unknown'
  return EMPTY_LABEL_KEYS[type] ?? 'canvas.node.empty.text'
}

/** 角标种类（状态角标的展示语义）。 */
export type NodeBadgeKind = 'loading' | 'error' | 'success' | 'locked'

/** 角标图标语义名；model 不持有 React 组件，具体图标由 ui/ 解析。 */
export type NodeBadgeIconName = 'alert-circle' | 'check' | 'lock'

/**
 * 角标形态声明：每个状态角标说什么、长什么样。
 *
 * 配色只走语义 token（Tailwind 语义工具类，非调色板类），文案只复用既有 i18n key。
 */
export const BADGE_CONFIG: Readonly<
  Record<NodeBadgeKind, { className: string; labelKey: MessageKey; shape: 'dot' | 'icon'; icon?: NodeBadgeIconName }>
> = {
  loading: {
    className: 'bg-info-soft text-info',
    labelKey: 'canvas.node.loading',
    shape: 'dot',
  },
  error: {
    className: 'bg-danger-soft text-danger',
    labelKey: 'canvas.node.error',
    shape: 'icon',
    icon: 'alert-circle',
  },
  success: {
    className: 'bg-success text-inverse',
    labelKey: 'canvas.node.media.ready',
    shape: 'icon',
    icon: 'check',
  },
  locked: {
    className: 'bg-line-subtle text-node-label',
    labelKey: 'canvas.node.locked',
    shape: 'icon',
    icon: 'lock',
  },
}

/**
 * 角标动效类名；动效真源在 styles.css（keyframes bc-status-pulse / bc-done-chip）。
 *
 * loading 的脉冲画在圆点上，success 的入场 / 退场画在整枚 chip 上（渲染分工见 ui/）。
 */
export const BADGE_MOTION: Readonly<Record<'loading' | 'success', { className: string }>> = {
  loading: {
    className: 'bc-node-badge-pulse',
  },
  success: {
    className: 'bc-node-badge-done',
  },
}
