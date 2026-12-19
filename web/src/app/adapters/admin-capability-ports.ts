import type { AffiliateAdminPort } from '@/capabilities/affiliate'
import type { AdminResource, AdminResourceFilter, AssetAdminPort } from '@/capabilities/assets'
import type { ChannelAdminPort, ChannelAdminError } from '@/capabilities/channeladmin'
import type {
  AdminChannelDTO,
  AdminChannelModelDTO,
  UpstreamCandidateDTO,
} from '@/capabilities/channeladmin'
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
  AdminWriteResult,
  ProbeRow,
  UpstreamCandidateRow,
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

/** 后台渠道行 → AdminRow；列键与注册表声明一一对应（name / protocol / status / time）。 */
function channelToRow(item: AdminChannelDTO): AdminRow {
  return {
    id: item.id,
    name: item.name,
    protocol: item.api_format || item.base_url,
    status: item.enabled,
    time: item.updated_at,
  }
}

/** 渠道模型快照行 → AdminRow；列键与注册表声明一一对应（name / scope / status / time）。 */
function channelModelToRow(item: AdminChannelModelDTO): AdminRow {
  return {
    id: item.channel_model_id,
    channelId: item.channel_id,
    name: item.display_name || item.model_key,
    protocol: item.protocol,
    scope: item.capability,
    status: item.enabled,
    time: item.updated_at,
  }
}

/** 上游候选 DTO → admin 行。 */
function candidateToRow(item: UpstreamCandidateDTO): UpstreamCandidateRow {
  return {
    modelKey: item.model_key,
    displayName: item.display_name,
    capability: item.capability,
    protocol: item.protocol,
  }
}

/** admin 行 → 上游候选 DTO。 */
function rowToCandidate(row: UpstreamCandidateRow): UpstreamCandidateDTO {
  return {
    model_key: row.modelKey,
    display_name: row.displayName,
    capability: row.capability,
    protocol: row.protocol,
  }
}

/** 分类化适配器错误 → 写操作结果；不解析字符串判断成败。 */
function writeResultFromError(err: unknown): AdminWriteResult {
  const e = err as Partial<ChannelAdminError>
  return {
    ok: false,
    kind: typeof e.kind === 'string' ? e.kind : 'unknown',
    message: typeof e.message === 'string' ? e.message : '',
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

export function createAdminCapabilityPorts(
  policySettings: PolicySettingsAdminPort,
  assetsAdmin: AssetAdminPort,
  affiliate: Pick<AffiliateAdminPort, 'commissions'>,
  channelAdmin: ChannelAdminPort,
  fallback: AdminPorts,
): AdminPorts {
  return {
    ...fallback,

    async listChannels(): Promise<AdminListPage<AdminRow>> {
      const items = await channelAdmin.listChannels()
      return { rows: items.map(channelToRow), total: items.length, page: 1 }
    },

    async listModels(): Promise<AdminListPage<AdminRow>> {
      const items = await channelAdmin.listChannelModels()
      return { rows: items.map(channelModelToRow), total: items.length, page: 1 }
    },

    async toggleChannelModel(id: string, enabled: boolean): Promise<AdminWriteResult> {
      try {
        const model = await channelAdmin.toggleChannelModel(id, enabled)
        return { ok: true, key: model.channel_model_id, revision: 0 }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async reorderChannels(ids: string[]): Promise<AdminWriteResult> {
      try {
        await channelAdmin.reorderChannels(ids)
        return { ok: true, key: '', revision: 0 }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async reorderChannelModels(channelId: string, ids: string[]): Promise<AdminWriteResult> {
      try {
        await channelAdmin.reorderChannelModels(channelId, ids)
        return { ok: true, key: '', revision: 0 }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async fetchUpstreamModels(channelId: string): Promise<UpstreamCandidateRow[] | null> {
      try {
        const items = await channelAdmin.fetchUpstreamModels(channelId)
        return items.map(candidateToRow)
      } catch {
        return null
      }
    },

    async importUpstreamModels(
      channelId: string,
      candidates: UpstreamCandidateRow[],
    ): Promise<AdminWriteResult> {
      try {
        await channelAdmin.importUpstreamModels(channelId, candidates.map(rowToCandidate))
        return { ok: true, key: '', revision: 0 }
      } catch (err) {
        return writeResultFromError(err)
      }
    },

    async probeChannelModel(id: string): Promise<ProbeRow | null> {
      try {
        const result = await channelAdmin.probeChannelModel(id)
        return { ok: result.ok, detail: result.detail }
      } catch (err) {
        const e = err as Partial<ChannelAdminError>
        // 未接通（503/unavailable）如实返回 null；其余失败保留原因，不造假成功。
        if (e.kind === 'unavailable') return null
        return { ok: false, detail: typeof e.message === 'string' ? e.message : '' }
      }
    },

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
  }
}