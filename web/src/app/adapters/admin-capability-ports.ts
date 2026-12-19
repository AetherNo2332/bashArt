import type { AffiliateAdminPort } from '@/capabilities/affiliate'
import type {
  AdminResource,
  AdminResourceFilter,
  AdminStorageProbe,
  AdminStorageStats,
  AssetAdminPort,
} from '@/capabilities/assets'
import type {
  PolicySettingsAdminPort,
  PolicySettingsError,
} from '@/capabilities/policysettings'
import type {
  AdminDeleteSummary,
  AdminListPage,
  AdminPorts,
  AdminRow,
  AdminStorageProbe as AdminProbeSummary,
  AdminStorageResourceQuery,
  AdminStorageResourceStats,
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

/** `allow_user_s3` 内置键在 policysettings 中是标量 bool，与 `storage.system` 对象形状分开。 */
const allowUserS3Key = 'allow_user_s3'

/** 后端设置值 → 表单草稿行；`storage.system` 取对象字段，`allow_user_s3` 取标量 bool。 */
function settingToRow(scope: string, setting: { value: unknown; revision: number }): AdminRow {
  if (scope === allowUserS3Key) {
    return { allowUserS3: setting.value === true, revision: setting.revision }
  }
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

/** 表单草稿行 → 后端设置值；`storage.system` 空可选字段不下发，`allow_user_s3` 下发标量 bool。 */
function rowToSettingValue(scope: string, draft: AdminRow): unknown {
  if (scope === allowUserS3Key) {
    return draft.allowUserS3 === true
  }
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

/** 资产能力包统计 DTO → 后台域统计摘要。 */
function statsToSummary(stats: AdminStorageStats): AdminStorageResourceStats {
  const toStat = (stat: { Key: string; Resources: number; StoredBytes: number }) => ({
    key: stat.Key,
    resources: stat.Resources,
    storedBytes: stat.StoredBytes,
  })
  return {
    totalResources: stats.TotalResources,
    totalStoredBytes: stats.TotalStoredBytes,
    byKind: (stats.ByKind ?? []).map(toStat),
    byLocation: (stats.ByLocation ?? []).map(toStat),
    pendingOffload: stats.PendingOffload,
    failedDeletion: stats.FailedDeletion,
  }
}

/** 探测 DTO → 后台域结论；后端故障由调用方归一为 null。 */
function probeToSummary(probe: AdminStorageProbe): AdminProbeSummary {
  return {
    ok: probe.OK,
    message: probe.Message,
    testedAt: probe.TestedAt,
    digest: probe.Digest,
    bytes: probe.Bytes,
  }
}

function toFiniteNumber(value: number | string): number {
  const parsed = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(parsed) ? parsed : 0
}

export function createAdminCapabilityPorts(
  policySettings: PolicySettingsAdminPort,
  assetsAdmin: AssetAdminPort,
  affiliate: Pick<AffiliateAdminPort, 'commissions'>,
  fallback: AdminPorts,
): AdminPorts {
  return {
    ...fallback,

    async getPolicySetting(scope: string): Promise<AdminRow | null> {
      const setting = await policySettings.get(scope)
      return setting === null ? null : settingToRow(scope, setting)
    },

    async savePolicySetting(
      scope: string,
      draft: AdminRow,
      expectedRevision?: number,
    ): Promise<AdminWriteResult> {
      try {
        const stored = await policySettings.set(scope, rowToSettingValue(scope, draft), expectedRevision)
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

    async testStorageConnection(): Promise<AdminProbeSummary | null> {
      try {
        const probe = await assetsAdmin.testPlatformStorage()
        return probeToSummary(probe)
      } catch {
        return null
      }
    },

    async storageStats(): Promise<AdminStorageResourceStats | null> {
      try {
        return statsToSummary(await assetsAdmin.storageStats())
      } catch {
        return null
      }
    },

    async readStorageResourceFile(id: string): Promise<Blob | null> {
      try {
        return await assetsAdmin.readResourceFile(id)
      } catch {
        return null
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
  }
}