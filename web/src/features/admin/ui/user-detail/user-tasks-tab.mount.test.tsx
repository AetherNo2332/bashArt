import { beforeAll, describe, expect, test } from 'bun:test'
import { mountElement, setupMountEnv } from './mount-env.test'
import { createElement } from 'react'
import { t } from '@/i18n'
import type { AdminPorts } from '../../model/ports'
import type { AdminUserTaskPageView } from '../../model/types'
import { UserTasksTab } from './user-tasks-tab'

beforeAll(setupMountEnv)

function makePorts(overrides: Partial<AdminPorts>): AdminPorts {
  return { getUserTasks: async () => null, ...overrides } as AdminPorts
}

function taskPage(page: number, items: AdminUserTaskPageView['items'] = []): AdminUserTaskPageView {
  return { items, total: 40, page, pageSize: 20 }
}

describe('UserTasksTab：任务列表与不可用空态', () => {
  test('展示任务表并传真实分页参数', async () => {
    const queries: Array<{ status?: string; page?: number; pageSize?: number }> = []
    const view = await mountElement(
      createElement(UserTasksTab, {
        userId: 'u1',
        ports: makePorts({
          getUserTasks: async (_userId, query) => {
            queries.push(query ?? {})
            return taskPage(query?.page ?? 1, [
              {
                id: 'task-1',
                type: 'image',
                capability: 'text_to_image',
                status: 'succeeded',
                stage: 'done',
                progress: 100,
                model: 'demo-model',
                error: '',
                createdAt: '2026-12-01T00:00:00Z',
                updatedAt: '2026-12-01T00:01:00Z',
              },
            ])
          },
        }),
      }),
    )
    try {
      expect(view.text()).toContain('text_to_image')
      expect(view.text()).toContain('succeeded')
      expect(view.text()).toContain('demo-model')
      expect(queries[0]).toEqual({ status: undefined, page: 1, pageSize: 20 })
      await view.click(view.buttonByText(t('admin.pagination.next'))!)
      expect(queries.at(-1)).toEqual({ status: undefined, page: 2, pageSize: 20 })
    } finally {
      await view.cleanup()
    }
  })

  test('端口返回 null 时展示明确不可用空态', async () => {
    const view = await mountElement(createElement(UserTasksTab, { userId: 'u1', ports: makePorts({}) }))
    try {
      expect(view.text()).toContain(t('admin.users.tasks.empty'))
      expect(view.text()).toContain(t('admin.users.tasks.unavailable'))
      expect(view.text()).not.toContain('succeeded')
    } finally {
      await view.cleanup()
    }
  })

  test('状态筛选经端口 query 透传', async () => {
    const queries: Array<{ status?: string; page?: number; pageSize?: number }> = []
    const view = await mountElement(
      createElement(UserTasksTab, {
        userId: 'u1',
        ports: makePorts({
          getUserTasks: async (_userId, query) => {
            queries.push(query ?? {})
            return taskPage(1, [])
          },
        }),
      }),
    )
    try {
      await view.click(view.buttonByText(t('admin.users.tasks.status.failed'))!)
      expect(queries.at(-1)).toEqual({ status: 'failed', page: 1, pageSize: 20 })
    } finally {
      await view.cleanup()
    }
  })
})
