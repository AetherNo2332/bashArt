import type { MessageKey } from '@/i18n/index'
import type { TaskFailureKind } from './errors'
import type { MediaSyncMode, TaskKind, TaskStatus, TaskStatusFilter } from './types'

/**
 * 枚举值 → i18n key 静态映射（本域唯一一份，按枚举分区）。
 * 组件用 `t(TASK_LABEL_KEYS.<分区>[value])` 取值；key 字面量集中在这里，禁止在 JSX 里拼模板 key。
 */
export const TASK_LABEL_KEYS: {
  status: Record<TaskStatus, MessageKey>
  statusFilter: Record<TaskStatusFilter, MessageKey>
  kind: Record<TaskKind, MessageKey>
  failure: Record<TaskFailureKind, MessageKey>
} = {
  status: {
    queued: 'tasks.status.queued',
    running: 'tasks.status.running',
    succeeded: 'tasks.status.succeeded',
    failed: 'tasks.status.failed',
    cancelled: 'tasks.status.cancelled',
  },
  statusFilter: {
    all: 'tasks.status.all',
    active: 'tasks.status.active',
    succeeded: 'tasks.status.succeeded',
    failed: 'tasks.status.failed',
    cancelled: 'tasks.status.cancelled',
  },
  kind: {
    image: 'tasks.kind.image',
    video: 'tasks.kind.video',
    text: 'tasks.kind.text',
    audio: 'tasks.kind.audio',
    agent: 'tasks.kind.agent',
    agent_model_step: 'tasks.kind.agent_model_step',
    other: 'tasks.kind.other',
  },
  failure: {
    unauthenticated: 'tasks.error.unauthenticated',
    forbidden: 'tasks.error.forbidden',
    not_found: 'tasks.error.not_found',
    conflict: 'tasks.error.conflict',
    invalid: 'tasks.error.invalid',
    method: 'tasks.error.method',
    unavailable: 'tasks.error.unavailable',
    aborted: 'tasks.error.aborted',
    network: 'tasks.error.network',
    unknown: 'tasks.error.unknown',
  },
}

/** 媒体同步模式 → 文案键（同步弹窗逐模式渲染时取）。 */
export const MODE_LABEL_KEY: Record<MediaSyncMode, MessageKey> = {
  project: 'tasks.sync.mode.project',
  canvas: 'tasks.sync.mode.canvas',
  single: 'tasks.sync.mode.single',
}

/** 详情弹窗页签（视图只按页签取文案，不自拼 key）。 */
export type DetailTab = 'gallery' | 'prompt' | 'logs' | 'facts' | 'rawResult'

/** 详情页签 → 文案键。 */
export const TAB_LABEL_KEY: Record<DetailTab, MessageKey> = {
  gallery: 'tasks.detail.gallery',
  prompt: 'tasks.detail.prompt',
  logs: 'tasks.detail.logs',
  facts: 'tasks.detail.facts',
  rawResult: 'tasks.detail.rawResult',
}
