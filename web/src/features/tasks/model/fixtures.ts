import type { TaskItem, TaskStatus } from './types'

/** 测试用任务工厂：覆盖任意字段，缺省值为可展示的占位任务。 */
export function makeTask(overrides: Partial<TaskItem> & { status?: TaskStatus } = {}): TaskItem {
  const { status = 'queued', ...rest } = overrides
  return {
    id: `task-${status}`,
    title: `Task ${status}`,
    status,
    kind: 'image',
    modelId: 'model-a',
    modelName: 'Model A',
    canvasId: 'canvas-1',
    canvasName: 'Canvas 1',
    progress: null,
    error: null,
    credits: null,
    prompt: '',
    media: [],
    logs: [],
    parameters: {},
    rawResult: '',
    sync: { mode: null, localOnly: false, available: false },
    createdAt: 1_700_000_000_000,
    updatedAt: 1_700_000_000_000,
    ...rest,
  }
}
