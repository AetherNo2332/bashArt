import type { AffiliateAdminPort } from '@/capabilities/affiliate'
import type { AdminResource, AdminResourceFilter, AssetAdminPort } from '@/capabilities/assets'
import type { CallLogQuery, CallLogRecord } from '@/capabilities/channeladmin'
import type {
  PolicySettingsAdminPort,
  PolicySettingsError,
} from '@/capabilities/policysettings'
import type {
  AdminDeleteSummary,
  AdminListPage,
  AdminPorts,
  AdminRow,
  AdminStorageResourceQuery,
  AnalyticsLogQuery,
  AnalyticsLogStats,
  AdminWriteResult,
} from '@/features/admin'

/**
 * 能力包 → admin 域端口翻译（装配层薄转发）。
 *
 * 只做 DTO ↔ 域形状映射，不重写后端规则：不判权限、不校验取值形状、不造默认值。
 * 本轮接通：
 * - `getPolicySetting` / `savePolicySetting` ← `/admin/settings`（storage.system）；
 * - `listStorageResources` / `deleteStorageResources` ← `/assets/admin/resources`；
 * - `listAffiliateCommissions` ← `/affiliate/admin/commissions`。
 * 其余能力轴沿用 fallback（未接通回退，不伪造成功）。
 */

/** 后端设置值 `{bucket, endpoint?, cdn_base_url?}` → 表单草稿行。 */
function settingToRow(setting: {
  value: unknown
  revision: number
}): AdminRow {
  const raw =
    typeof setting.value === 'object' && setting.value !== null && !Array.isArray(setting.value)
      ? (setting.value as Record<string, unknown>)
      : {}
  return {
    bucket: typeof raw.bucket === 'string' ? raw.bucket : '',
    endpoint: typeof raw.endpoint === 'string' ? raw.endpoint : '',
    cdnBaseUrl: typeof raw.cdn_base_url === 'string' ? raw.cdn_base_url : '',
    revision: setting.revision,
  }
}

/** 表单草稿行 → 后端设置值；空可选字段不下发，bucket 由表单校验必填。 */
function rowToSettingValue(draft: AdminRow): Record<string, string> {
  const value: Record<string, string> = {}
  const bucket = typeof draft.bucket === 'string' ? draft.bucket.trim() : ''
  const endpoint = typeof draft.endpoint === 'string' ? draft.endpoint.trim() : ''
  const cdnBaseUrl = typeof draft.cdnBaseUrl === 'string' ? draft.cdnBaseUrl.trim() : ''
  if (bucket) value.bucket = bucket
  if (endpoint) value.endpoint = endpoint
  if (cdnBaseUrl) value.cdn_base_url = cdnBaseUrl
  return value
}

/** 管理面资源行 → AdminRow；列键与注册表声明一一对应。 */
function resourceToRow(item: AdminResource): AdminRow {
  return {
    id: item.ID,
    user: item.UserID,
    kind: item.Kind,
    storageLocation: item.StorageLocation,
    size: item.StoredBytes,
    time: item.CreatedAt,
  }
}

function toFilter(query?: AdminStorageResourceQuery): AdminResourceFilter | undefined {
  if (!query) return undefined
  return {
    user_id: query.userId,
    keyword: query.keyword,
    kind: query.kind,
    location: query.location,
    page: query.page,
    page_size: query.pageSize,
  }
}

function toFiniteNumber(value: number | string): number {
  const parsed = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(parsed) ? parsed : 0
}

/** 域筛选查询 → 能力包查询；空值省略不下发。 */
function toCallLogQuery(query: AnalyticsLogQuery): CallLogQuery {
  return {
    page: query.page,
    status: query.status ?? undefined,
    model: query.model ?? undefined,
    user_id: query.user ?? undefined,
  }
}

/** 后端调用日志记录 → AdminRow；列键与注册表声明一一对应。 */
function callLogToRow(record: CallLogRecord): AdminRow {
  return {
    id: record.id,
    time: record.created_at,
    model: record.model,
    user: record.user_id,
    channel: record.channel_id,
    protocol: record.protocol,
    status: record.status,
    kind: record.operation,
    httpStatus: record.http_status,
    latencyMs: record.latency_ms,
    taskId: record.task_id,
    providerRequestId: record.provider_request_id,
    method: record.method,
    endpointPath: record.endpoint_path,
    errorSummary: record.error_summary,
  }
}

export function createAdminCapabilityPorts(
  policySettings: PolicySettingsAdminPort,
  assetsAdmin: AssetAdminPort,
  affiliate: Pick<AffiliateAdminPort, 'commissions'>,
  channelAdmin: Pick<
    import('@/capabilities/channeladmin').ChannelAdminAdapter,
    'listLogs' | 'logDetail' | 'logStats' | 'exportLogsCsv'
  >,
  fallback: AdminPorts,
): AdminPorts {
  return {
    ...fallback,

    async getPolicySetting(scope: string): Promise<AdminRow | null> {
      const setting = await policySettings.get(scope)
      return setting === null ? null : settingToRow(setting)
    },

    async savePolicySetting(
      scope: string,
      draft: AdminRow,
      expectedRevision?: number,
    ): Promise<AdminWriteResult> {
      try {
        const stored = await policySettings.set(scope, rowToSettingValue(draft), expectedRevision)
        return { ok: true, key: stored.key, revision: stored.revision }
      } catch (err) {
        const classified = err as Partial<PolicySettingsError>
        return {
          ok: false,
          kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
          message: typeof classified.message === 'string' ? classified.message : '',
        }
      }
    },

    async listStorageResources(query?: AdminStorageResourceQuery) {
      const page = await assetsAdmin.listResources(toFilter(query))
      return { rows: page.items.map(resourceToRow), total: page.total, page: page.page }
    },

    async deleteStorageResources(ids: string[]): Promise<AdminDeleteSummary> {
      const result = await assetsAdmin.deleteResources(ids)
      return {
        deleted: result.Deleted,
        failed: result.Failed,
        referenced: result.Referenced,
      }
    },

    async listAffiliateCommissions(): Promise<AdminListPage<AdminRow> | null> {
      const result = await affiliate.commissions({ page: 1, page_size: 20 })
      const commissions = result.commissions ?? []
      const rows: AdminRow[] = commissions.map((record) => ({
        user: `${record.referrer_user_id} → ${record.referred_user_id}`,
        kind: record.reference_key,
        amount: toFiniteNumber(record.amount_microcredits),
        time: record.created_at,
      }))
      return { rows, total: result.total, page: result.page }
    },

    async listAnalyticsLogs(query: AnalyticsLogQuery): Promise<AdminListPage<AdminRow> | null> {
      const page = await channelAdmin.listLogs(toCallLogQuery(query))
      return { rows: page.items.map(callLogToRow), total: page.total, page: page.page }
    },

    async getCallLogDetail(id: string): Promise<AdminRow | null> {
      const record = await channelAdmin.logDetail(id)
      return callLogToRow(record)
    },

    async getCallLogStats(query: AnalyticsLogQuery): Promise<AnalyticsLogStats | null> {
      const stats = await channelAdmin.logStats(toCallLogQuery(query))
      return {
        total: stats.total,
        succeeded: stats.succeeded,
        failed: stats.failed,
        avgLatencyMs: stats.avg_latency_ms,
      }
    },

    async exportCallLogsCsv(query: AnalyticsLogQuery, signal?: AbortSignal): Promise<Blob | null> {
      try {
        return await channelAdmin.exportLogsCsv(toCallLogQuery(query), signal)
      } catch {
        // 分类化失败（含 forbidden / 网络 / abort）归一为不可用，不吞成假文件。
        return null
      }
    },
  }
}