import { Tag, type TagTone } from '@/shared/ui/tag'

/**
 * 状态徽章：机器状态串映射到语义色阶。文案取服务端原值；
 * 配色只走 tag 语义 token，不写色值字面量。
 */

const SUCCESS = new Set(['success', 'active', 'enabled', 'online', 'approved', 'paid', 'ready'])
const WARNING = new Set(['warning', 'pending', 'review', 'queued', 'partial', 'uploading'])
const DANGER = new Set(['danger', 'error', 'failed', 'disabled', 'offline', 'rejected', 'archived', 'blocked'])
const INFO = new Set(['info', 'processing', 'running'])

export function statusTone(status: string | null | undefined): TagTone {
  const normalized = (status ?? '').toLowerCase()
  if (SUCCESS.has(normalized)) return 'success'
  if (WARNING.has(normalized)) return 'warning'
  if (DANGER.has(normalized)) return 'danger'
  if (INFO.has(normalized)) return 'info'
  return 'default'
}

export function StatusBadge({ status }: { status: string | null | undefined }) {
  const text = status ?? ''
  return <Tag tone={statusTone(status)}>{text}</Tag>
}
