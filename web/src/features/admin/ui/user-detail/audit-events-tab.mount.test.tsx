import { beforeAll, describe, expect, test } from 'bun:test'
import { mountElement, setupMountEnv } from './mount-env.test'
import { createElement } from 'react'
import { t } from '@/i18n'
import type { AdminPorts } from '../../model/ports'
import type { AdminUserAuditPageView } from '../../model/types'
import { AuditEventsTab } from './audit-events-tab'

beforeAll(setupMountEnv)

function makePorts(overrides: Partial<AdminPorts>): AdminPorts {
  return { getUserAuditEvents: async () => null, ...overrides } as AdminPorts
}

function auditPage(page: number, entries: AdminUserAuditPageView['entries'] = []): AdminUserAuditPageView {
  return { entries, total: 40 }
}

describe('AuditEventsTab：审计事件与不可用空态', () => {
  test('展示审计行并传真实分页参数', async () => {
    const queries: Array<{ page?: number; pageSize?: number }> = []
    const view = await mountElement(
      createElement(AuditEventsTab, {
        userId: 'u1',
        ports: makePorts({
          getUserAuditEvents: async (_userId, query) => {
            queries.push(query ?? {})
            return auditPage(query?.page ?? 1, [
              {
                id: 'a1',
                actorUserId: 'admin-1',
                action: 'user.disable',
                targetType: 'user',
                targetId: 'u1',
                summary: 'disabled user',
                reason: 'policy',
                createdAt: '2026-12-01T00:00:00Z',
              },
            ])
          },
        }),
      }),
    )
    try {
      expect(view.text()).toContain('admin-1')
      expect(view.text()).toContain('user.disable')
      expect(view.text()).toContain('user:u1')
      expect(queries[0]).toEqual({ page: 1, pageSize: 20 })
      await view.click(view.buttonByText(t('admin.pagination.next'))!)
      expect(queries.at(-1)).toEqual({ page: 2, pageSize: 20 })
    } finally {
      await view.cleanup()
    }
  })

  test('端口返回 null 时展示明确不可用空态', async () => {
    const view = await mountElement(createElement(AuditEventsTab, { userId: 'u1', ports: makePorts({}) }))
    try {
      expect(view.text()).toContain(t('admin.users.audit.empty'))
      expect(view.text()).toContain(t('admin.users.audit.unavailable'))
      expect(view.text()).not.toContain('user.disable')
    } finally {
      await view.cleanup()
    }
  })
})
