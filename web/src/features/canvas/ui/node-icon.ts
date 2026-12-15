import {
  FileQuestion,
  FileText,
  Frame,
  Image as ImageIcon,
  LayoutGrid,
  Music,
  PenTool,
  Type,
  Video,
  type LucideIcon,
} from 'lucide-react'
import type { NodeIconName } from '../model/registry'

/**
 * 节点类型 → lucide 图标映射（全应用唯一一份）。
 *
 * registry 只给语义名（`NodeIconName`），图标选择收敛在这里：
 * 标题栏、空态、添加菜单、右键菜单共用本函数，禁止再各写一份映射表。
 */
const NODE_ICONS: Record<NodeIconName, LucideIcon> = {
  text: Type,
  image: ImageIcon,
  video: Video,
  audio: Music,
  draw: PenTool,
  frame: Frame,
  submap: LayoutGrid,
  unknown: FileQuestion,
}

export function nodeIcon(name: NodeIconName): LucideIcon {
  return NODE_ICONS[name] ?? NODE_ICONS.unknown
}