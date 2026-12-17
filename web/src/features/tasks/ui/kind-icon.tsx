import {
  AudioLines,
  FileText,
  Frame,
  Image,
  PenTool,
  ScrollText,
  Video,
  type LucideIcon,
} from 'lucide-react'
import type { TaskKind } from '../model/types'

const KIND_ICON: Record<TaskKind, LucideIcon> = {
  image: Image,
  video: Video,
  text: FileText,
  audio: AudioLines,
  script: ScrollText,
  drawing: PenTool,
  frame: Frame,
}

/** 类型图标：按任务类型派生，不在视图里按 kind 拼文案。 */
export function KindIcon({ kind, className }: { kind: TaskKind; className?: string }) {
  const Icon = KIND_ICON[kind]
  return <Icon className={className} aria-hidden />
}
