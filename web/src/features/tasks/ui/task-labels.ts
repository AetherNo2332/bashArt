import type { MessageKey } from '@/i18n/index'
import type { TaskKind, TaskStatus } from '../model/types'

/**
 * 枚举值 → i18n key 静态映射（本域唯一一份，按枚举分区）。
 * 组件用 `t(TASK_LABEL_KEYS.<分区>[value])` 取值；key 字面量集中在这里，禁止在 JSX 里拼模板 key。
 */
export const TASK_LABEL_KEYS: {
  status: Record<TaskStatus, MessageKey>
  kind: Record<TaskKind, MessageKey>
} = {
  status: {
    queued: 'tasks.status.queued',
    running: 'tasks.status.running',
    succeeded: 'tasks.status.succeeded',
    failed: 'tasks.status.failed',
    cancelled: 'tasks.status.cancelled',
  },
  kind: {
    image: 'tasks.kind.image',
    video: 'tasks.kind.video',
    text: 'tasks.kind.text',
    audio: 'tasks.kind.audio',
    script: 'tasks.kind.script',
    drawing: 'tasks.kind.drawing',
    frame: 'tasks.kind.frame',
  },
}
