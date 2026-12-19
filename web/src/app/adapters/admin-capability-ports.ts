import type { AffiliateAdminPort } from '@/capabilities/affiliate'
import type { AdminResource, AdminResourceFilter, AssetAdminPort } from '@/capabilities/assets'
import type {
  MailAdminPort,
  MailError,
} from '@/capabilities/mail'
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
} from '@/features/admin'

/**
 * 能力包 → admin 域端口翻译（装配层薄转发）。
 *
 * 只做 DTO ↔ 域形状映射，不重写后端规则：不判权限、不校验取值形状、不造默认值。
 * 本轮接通：
 * - `getPolicySetting` / `savePolicySetting` ← `/admin/settings`（storage.system）；
 * - `listStorageResources` / `deleteStorageResources` ← `/assets/admin/resources`；
 * - `listAffiliateCommissions` ← `/affiliate/admin/commissions`；
 * - `getEmailConfig` / `saveEmailConfig` / `sendTestEmail` / `listEmailLogs` ← mail 能力包。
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

export function createAdminCapabilityPorts(
  policySettings: PolicySettingsAdminPort,
  assetsAdmin: AssetAdminPort,
  affiliate: Pick<AffiliateAdminPort, 'commissions'>,
  mail: Pick<MailAdminPort, 'getConfig' | 'saveConfig' | 'sendTestEmail' | 'listLogs'>,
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