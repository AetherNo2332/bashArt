import {
  Box,
  File,
  FileText,
  Image as ImageIcon,
  Music,
  User,
  Video,
  type LucideIcon,
} from 'lucide-react'
import type { AssetKind } from '../model/types'

/** 素材类型 → 图标映射（本域唯一一份，卡片 / 抽屉 / 空态共用）。 */
const KIND_ICONS: Record<AssetKind, LucideIcon> = {
  text: FileText,
  image: ImageIcon,
  video: Video,
  audio: Music,
  model: Box,
  entity: User,
  file: File,
}

export function assetIcon(kind: AssetKind): LucideIcon {
  return KIND_ICONS[kind] ?? FileText
}
