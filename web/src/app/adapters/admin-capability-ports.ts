import type { AuditAdapter } from '@/capabilities/audit'
import type { ChannelAdminAdapter } from '@/capabilities/channeladmin'
import type { LogicalModelAdapter } from '@/capabilities/logicalmodel'
import type { PolicySettingsAdapter } from '@/capabilities/policysettings'
import type { WorkbenchAdapter } from '@/capabilities/workbench'
import type { AdminListPage, AdminPorts, AdminRow } from '@/features/admin'

/**
 * admin 相关能力包 → AdminPorts 翻译（装配层）。
 *
 * 已接通真实后端轴：
 * - `listChannels` ← `GET /admin/channels?include_disabled=true`
 * - `listModels` ← `GET /api/models`
 * - `listWorkbenchTools` ← `GET /api/workbench/tools`
 * - `getPolicySetting(scope)` ← `GET /admin/settings/{scope}`
 * - `listAnalyticsLogs(query)` ← `GET /admin/audit`
 *
 * 其余尚无后端 HTTP 列表端点的项保持 `fallback`（不伪造假数据）。
 */

export interface AdminCapabilityDeps {
  channels: Pick<ChannelAdminAdapter, 'listChannels'>
  models: Pick<LogicalModelAdapter, 'listModels'>
  policy: Pick<PolicySettingsAdapter, 'get'>
  audit: Pick<AuditAdapter, 'list'>
  workbench: Pick<WorkbenchAdapter, 'listTools'>
}

function toPage(rows: AdminRow[], total = rows.length, page = 1): AdminListPage<AdminRow> {
  return { rows, total, page }
}

function toFlatRow(input: unknown): AdminRow {
  if (input === null || typeof input !== 'object') {
    return { value: input === undefined ? null : String(input) }
  }
  const row: AdminRow = {}
  for (const [key, value] of Object.entries(input as Record<string, unknown>)) {
    if (
      value === null ||
      typeof value === 'string' ||
      typeof value === 'number' ||
      typeof value === 'boolean'
    ) {
      row[key] = value
    } else if (value !== undefined) {
      row[key] = JSON.stringify(value)
    }
  }
  return row
}

export function createAdminCapabilityPorts(
  deps: AdminCapabilityDeps,
  fallback: AdminPorts,
): AdminPorts {
  return {
    ...fallback,
    async listChannels() {
      const channels = await deps.channels.listChannels(true)
      return toPage(channels.map((ch) => toFlatRow(ch)))
    },
    async listModels() {
      const models = await deps.models.listModels()
      return toPage(models.map((m) => toFlatRow(m)))
    },
    async listWorkbenchTools() {
      const tools = await deps.workbench.listTools()
      return toPage(tools.map((t) => toFlatRow(t)))
    },
    async getPolicySetting(scope) {
      try {
        const record = await deps.policy.get(scope)
        return {
          key: record.key,
          revision: record.revision,
          updated_by: record.updated_by,
          updated_at: record.updated_at,
          value:
            record.value !== null && typeof record.value === 'object'
              ? JSON.stringify(record.value)
              : (record.value as string | number | boolean | null),
        }
      } catch {
        return null
      }
    },
    async listAnalyticsLogs(query) {
      const pageSize = 50
      const page = Math.max(1, query.page || 1)
      const res = await deps.audit.list({
        limit: pageSize,
        offset: (page - 1) * pageSize,
        ...(query.user ? { actor_user_id: query.user } : {}),
        ...(query.status ? { action: query.status } : {}),
      })
      return toPage(
        res.entries.map((entry) => toFlatRow(entry)),
        res.total,
        page,
      )
    },
  }
}
