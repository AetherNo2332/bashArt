import type { MessageKey } from '@/i18n'
import type { FieldRecord, KnownNodeType, NodeType } from './types'

/**
 * 节点类型注册表（域内单一清单）。
 *
 * 组件不写 `if (type === 'text')`：图标、标签、默认/最小尺寸、比例锁、创建字段都从这里读。
 * 尺寸取值见 recon §5.2 / §5.3：text 340×240、媒体 720×405，最小 220×160 / 媒体 420×236。
 */

export type NodeIconName =
  | 'text'
  | 'image'
  | 'video'
  | 'audio'
  | 'draw'
  | 'frame'
  | 'submap'
  | 'unknown'

export interface NodeTypeDescriptor {
  type: KnownNodeType
  labelKey: MessageKey
  icon: NodeIconName
  defaultWidth: number
  defaultHeight: number
  minWidth: number
  minHeight: number
  /** 缩放手柄的比例锁：`always` 恒锁、`toggle` 可关、`never` 自由。 */
  keepAspectRatio: 'always' | 'toggle' | 'never'
  /** 新建时的内容字段（设定字段由字段声明的默认值补齐）。 */
  createFields: FieldRecord
  /** 是否可在属性面板直接编辑文本内容。 */
  editableContent: boolean
  /** 容器外壳变体（仅容器类型声明；UI 按它选外壳，不按节点类型字面量分派）。 */
  containerChrome?: 'frame' | 'submap'
  /** 选中时的层级类（默认 z-node-active；视频节点用 z-node-toolbar）。 */
  selectedShellZ?: 'z-node-toolbar' | 'z-node-active'
  /** 该节点类型可选择的模型能力轴（对齐 logicalmodel capability）；仅媒体生成节点有。 */
  modelCapability?: 'image' | 'video' | 'audio'
}

export const DEFAULT_MIN_SIZE = { width: 220, height: 160 } as const
export const MEDIA_MIN_SIZE = { width: 420, height: 236 } as const

export const NODE_TYPE_REGISTRY: Partial<Record<NodeType, NodeTypeDescriptor>> = {
  text: {
    type: 'text',
    labelKey: 'canvas.node.text',
    icon: 'text',
    defaultWidth: 340,
    defaultHeight: 240,
    minWidth: DEFAULT_MIN_SIZE.width,
    minHeight: DEFAULT_MIN_SIZE.height,
    keepAspectRatio: 'never',
    createFields: { content: '' },
    editableContent: true,
  },
  draw: {
    type: 'draw',
    labelKey: 'canvas.node.draw',
    icon: 'draw',
    defaultWidth: 440,
    defaultHeight: 300,
    minWidth: DEFAULT_MIN_SIZE.width,
    minHeight: DEFAULT_MIN_SIZE.height,
    keepAspectRatio: 'never',
    createFields: { drawing: '' },
    editableContent: false,
  },
  image: {
    type: 'image',
    labelKey: 'canvas.node.image',
    icon: 'image',
    defaultWidth: 720,
    defaultHeight: 405,
    minWidth: MEDIA_MIN_SIZE.width,
    minHeight: MEDIA_MIN_SIZE.height,
    keepAspectRatio: 'toggle',
    createFields: { prompt: '', count: 1 },
    editableContent: false,
    modelCapability: 'image',
  },
  video: {
    type: 'video',
    labelKey: 'canvas.node.video',
    icon: 'video',
    defaultWidth: 720,
    defaultHeight: 405,
    minWidth: MEDIA_MIN_SIZE.width,
    minHeight: MEDIA_MIN_SIZE.height,
    keepAspectRatio: 'always',
    createFields: { prompt: '', count: 1 },
    editableContent: false,
    selectedShellZ: 'z-node-toolbar',
    modelCapability: 'video',
  },
  audio: {
    type: 'audio',
    labelKey: 'canvas.node.audio',
    icon: 'audio',
    defaultWidth: 360,
    defaultHeight: 140,
    minWidth: 240,
    minHeight: 120,
    keepAspectRatio: 'never',
    createFields: { prompt: '', count: 1 },
    editableContent: false,
    modelCapability: 'audio',
  },
  frame: {
    type: 'frame',
    labelKey: 'canvas.node.frame',
    icon: 'frame',
    defaultWidth: 760,
    defaultHeight: 520,
    minWidth: DEFAULT_MIN_SIZE.width,
    minHeight: DEFAULT_MIN_SIZE.height,
    keepAspectRatio: 'never',
    createFields: { title: '' },
    editableContent: false,
    containerChrome: 'frame',
  },
  submap: {
    type: 'submap',
    labelKey: 'canvas.node.submap',
    icon: 'submap',
    defaultWidth: 920,
    defaultHeight: 360,
    minWidth: 640,
    minHeight: 260,
    keepAspectRatio: 'never',
    createFields: {},
    editableContent: false,
    containerChrome: 'submap',
  },
}

/** 添加菜单里出现的类型与顺序（没注册的就不出现，不造假类型）。 */
export const CREATABLE_NODE_TYPES: readonly KnownNodeType[] = [
  'text',
  'image',
  'video',
  'audio',
  'draw',
  'frame',
  'submap',
]

export function descriptorFor(type: NodeType): NodeTypeDescriptor | undefined {
  return NODE_TYPE_REGISTRY[type]
}

/** 未注册类型（`unknown`）的兜底尺寸：节点壳与浮动面板共用一个来源，别处不再写 320×168。 */
export const UNKNOWN_NODE_SIZE = { width: 320, height: 168 } as const

/** 该类型的默认尺寸（声明登记的默认宽高；未注册类型走兜底）。 */
export function defaultSizeFor(type: NodeType): { width: number; height: number } {
  const descriptor = descriptorFor(type)
  return descriptor
    ? { width: descriptor.defaultWidth, height: descriptor.defaultHeight }
    : UNKNOWN_NODE_SIZE
}

export function iconFor(type: NodeType): NodeIconName {
  return descriptorFor(type)?.icon ?? 'unknown'
}

export function labelKeyFor(type: NodeType): MessageKey {
  return descriptorFor(type)?.labelKey ?? 'canvas.node.unknown'
}

export function isCreatable(type: NodeType): type is KnownNodeType {
  return descriptorFor(type) !== undefined
}
