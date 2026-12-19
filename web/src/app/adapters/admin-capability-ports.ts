import type { AffiliateAdminPort } from '@/capabilities/affiliate'
import type {
  AdminResource,
  AdminResourceFilter,
  AdminStorageProbe,
  AdminStorageStats,
  AssetAdminPort,
} from '@/capabilities/assets'
import type {
  ChannelAdminPort,
  ChannelAdminError,
  CallLogAdminReadPort,
  CallLogQuery,
  CallLogRecord,
  AdminChannelDTO,
  AdminChannelModelDTO,
  UpstreamCandidateDTO,
} from '@/capabilities/channeladmin'
import type { MailAdminPort, MailError } from '@/capabilities/mail'
import type {
  PolicySetting,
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
  AnalyticsLogQuery,
  AnalyticsLogStats,
  AdminWriteResult,
  ProbeRow,
  UpstreamCandidateRow,
} from '@/features/admin'

/**
 * 能力包 → admin 域端口翻译（装配层薄转发）。
 *
 * 只做 DTO ↔ 域形状映射，不重写后端规则：不判权限、不校验取值形状、不造默认值。
 * 本轮接通：
 * - `getPolicySetting` / `savePolicySetting` ← `/admin/settings`（storage.system /
 *   allow_user_s3 与 policy-runtime 复合键：feature_availability / drawing_engine /
 *   response_interception / libtv / runtime_policy）；
 * - `listStorageResources` / `deleteStorageResources` ← `/assets/admin/resources`；
 * - `listAffiliateCommissions` ← `/affiliate/admin/commissions`；
 * - `getEmailConfig` / `saveEmailConfig` / `sendTestEmail` / `listEmailLogs` ← mail 能力包。
 * 其余能力轴沿用 fallback（未接通回退，不伪造成功）。
 */

/** 一个 policyKey 的行 ↔ wire 值翻译器；适配器只做形状搬运，不写后端规则。 */
interface PolicyMapper {
  toRow(setting: PolicySetting): AdminRow
  toValue(draft: AdminRow): Record<string, unknown>
}

function recordOf(value: unknown): Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {}
}

function stripRevision(draft: AdminRow): Record<string, unknown> {
  const value: Record<string, unknown> = {}
  for (const [key, entry] of Object.entries(draft)) {
    if (key === 'revision') continue
    value[key] = entry
  }
  return value
}

/** 扁平布尔 / 字符串复合键：wire 字段与草稿行同名，逐键搬运。 */
const PASSTHROUGH_MAPPER: PolicyMapper = {
  toRow: (setting) => ({ ...recordOf(setting.value), revision: setting.revision }),
  toValue: (draft) => stripRevision(draft),
}

/** storage.system `{bucket, endpoint?, cdn_base_url?}` ↔ 表单草稿行。 */
const STORAGE_MAPPER: PolicyMapper = {
  toRow: (setting) => {
    const raw = recordOf(setting.value)
    return {
      bucket: typeof raw.bucket === 'string' ? raw.bucket : '',
      endpoint: typeof raw.endpoint === 'string' ? raw.endpoint : '',
      cdnBaseUrl: typeof raw.cdn_base_url === 'string' ? raw.cdn_base_url : '',
      revision: setting.revision,
    }
  },
  toValue: (draft) => {
    const value: Record<string, string> = {}
    const bucket = typeof draft.bucket === 'string' ? draft.bucket.trim() : ''
    const endpoint = typeof draft.endpoint === 'string' ? draft.endpoint.trim() : ''
    const cdnBaseUrl = typeof draft.cdnBaseUrl === 'string' ? draft.cdnBaseUrl.trim() : ''
    if (bucket) value.bucket = bucket
    if (endpoint) value.endpoint = endpoint
    if (cdnBaseUrl) value.cdn_base_url = cdnBaseUrl
    return value
  },
}

/** `allow_user_s3` 内置键在 policysettings 中是标量 bool，与 `storage.system` 对象形状分开。 */
const ALLOW_USER_S3_MAPPER: PolicyMapper = {
  toRow: (setting) => ({ allowUserS3: setting.value === true, revision: setting.revision }),
  toValue: (draft) => ({ allowUserS3: draft.allowUserS3 === true }),
}

function parseRuleList(text: unknown): unknown[] {
  if (typeof text !== 'string' || text.trim() === '') return []
  try {
    const parsed: unknown = JSON.parse(text)
    return Array.isArray(parsed) ? parsed : []
  } catch {
    return []
  }
}

/** response_interception：开关 + 规则数组；规则在表单里以 JSON 文本编辑。 */
const INTERCEPTION_MAPPER: PolicyMapper = {
  toRow: (setting) => {
    const raw = recordOf(setting.value)
    const rules = Array.isArray(raw.rules) ? raw.rules : []
    return {
      interceptEnabled: raw.enabled === true,
      rules: JSON.stringify(rules),
      revision: setting.revision,
    }
  },
  toValue: (draft) => ({
    enabled: draft.interceptEnabled === true,
    rules: parseRuleList(draft.rules),
  }),
}

/** runtime_policy：整份复合对象在表单里以 JSON 文本编辑。 */
const RUNTIME_POLICY_MAPPER: PolicyMapper = {
  toRow: (setting) => ({
    policy: JSON.stringify(recordOf(setting.value)),
    revision: setting.revision,
  }),
  toValue: (draft) => {
    if (typeof draft.policy !== 'string' || draft.policy.trim() === '') return {}
    try {
      return recordOf(JSON.parse(draft.policy))
    } catch {
      return {}
    }
  },
}

function mapperFor(scope: string): PolicyMapper {
  switch (scope) {
    case 'storage.system':
      return STORAGE_MAPPER
    case 'allow_user_s3':
      return ALLOW_USER_S3_MAPPER
    case 'response_interception':
      return INTERCEPTION_MAPPER
    case 'runtime_policy':
      return RUNTIME_POLICY_MAPPER
    default:
      return PASSTHROUGH_MAPPER
  }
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

function toFiniteNumber(value: number | string | boolean | null | undefined): number {
  const parsed = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(parsed) ? parsed : 0
}

/** mail 分类错误归一为写操作失败结果；不伪造成功回执。 */
function mailWriteFailure(err: unknown): AdminWriteResult {
  const classified = err as Partial<MailError>
  return {
    ok: false,
    kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
    message: typeof classified.message === 'string' ? classified.message : '',
  }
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
  mail: Pick<MailAdminPort, 'getConfig' | 'saveConfig' | 'sendTestEmail' | 'listLogs'>,
  channelAdmin: ChannelAdminPort & Pick<CallLogAdminReadPort, 'listLogs' | 'logDetail' | 'logStats' | 'exportLogsCsv'>,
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
      return setting === null ? null : mapperFor(scope).toRow(setting)
    },

    async savePolicySetting(
      scope: string,
      draft: AdminRow,
      expectedRevision?: number,
    ): Promise<AdminWriteResult> {
      try {
        const stored = await policySettings.set(scope, mapperFor(scope).toValue(draft), expectedRevision)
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

    async getEmailConfig(): Promise<AdminRow | null> {
      const config = await mail.getConfig()
      if (config === null) return null
      return {
        enabled: config.enabled,
        host: config.host,
        port: config.port,
        username: config.username,
        encryption: config.encryption,
        fromEmail: config.fromEmail,
        fromName: config.fromName,
        hasPassword: config.hasPassword,
        updatedBy: config.updatedBy,
        createdAt: config.createdAt,
        updatedAt: config.updatedAt,
      }
    },

    async saveEmailConfig(draft: AdminRow): Promise<AdminWriteResult> {
      try {
        await mail.saveConfig({
          enabled: draft.enabled === true,
          host: String(draft.host ?? ''),
          port: toFiniteNumber(draft.port),
          username: String(draft.username ?? ''),
          password: String(draft.password ?? ''),
          encryption: String(draft.encryption ?? ''),
          fromEmail: String(draft.fromEmail ?? ''),
          fromName: String(draft.fromName ?? ''),
        })
        return { ok: true, key: 'email', revision: 0 }
      } catch (err) {
        return mailWriteFailure(err)
      }
    },

    async sendTestEmail(recipient: string, signal?: AbortSignal): Promise<AdminWriteResult> {
      try {
        await mail.sendTestEmail(recipient, signal)
        return { ok: true, key: 'test', revision: 0 }
      } catch (err) {
        return mailWriteFailure(err)
      }
    },

    async listEmailLogs(): Promise<AdminListPage<AdminRow> | null> {
      const page = await mail.listLogs({ page: 1, pageSize: 20 })
      const rows: AdminRow[] = page.logs.map((log) => ({
        id: log.id,
        recipient: log.toAddress,
        kind: log.purpose,
        status: log.status,
        subject: log.subject,
        time: log.createdAt,
        error: log.error,
      }))
      return { rows, total: page.total, page: page.page }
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
