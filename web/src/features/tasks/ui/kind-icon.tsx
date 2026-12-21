import {
  AudioLines,
  Bot,
  File,
  FileText,
  Image,
  Video,
  Workflow,
  type LucideIcon,
} from 'lucide-react'
import type { TaskKind } from '../model/types'

const KIND_ICON: Record<TaskKind, LucideIcon> = {
  image: Image,
  video: Video,
  text: FileText,
  audio: AudioLines,
  agent: Bot,
  agent_model_step: Workflow,
  other: File,
}

/** 类型图标：按任务类型派生，不在视图里按 kind 拼文案。 */
export function KindIcon({ kind, className }: { kind: TaskKind; className?: string }) {
  const Icon = KIND_ICON[kind] ?? File
  return <Icon className={className} aria-hidden />
}
