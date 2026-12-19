import type { AffiliateAdminPort } from '@/capabilities/affiliate'
import type { AdminResource, AdminResourceFilter, AssetAdminPort } from '@/capabilities/assets'
import type { AuditLogPort } from '@/capabilities/audit'
import type { GroupDirectoryPort, UserGroup } from '@/capabilities/logicalmodel'
import type { AdminDirectoryPort, AdminUserDetailWire } from '@/capabilities/identity'
import type {
  PolicySettingsAdminPort,
  PolicySettingsError,
} from '@/capabilities/policysettings'
import type {
  AdminActionResult,
  AdminBulkDisableResult,
  AdminDeleteSummary,
  AdminListPage,
  AdminLoginLogQuery,
  AdminPorts,
  AdminRow,
  AdminStorageResourceQuery,
  AdminUserDetailView,
  AdminUserDraft,
  AdminUserQuery,
  AdminUserUpdateDraft,
  AdminWriteResult,
} from '@/features/admin'

/**
 * 能力包 → admin 域端口翻译（装配层薄转发）。
 *
 * 只做 DTO ↔ 域形状映射，不重写后端规则：不判权限、不校验取值形状、不造默认值。
 * 本轮接通：
 * - `listUsers` ← identity 管理目录 `/admin/users`；
 * - `listUserGroups` ← logicalmodel `/admin/user-groups`；
 * - `listLoginLogs` ← audit 台账 `/admin/audit`（登录 / 登出 / 注册 / OAuth 事件复用）；
 * - `getPolicySetting` / `savePolicySetting` ← `/admin/settings`（访问设置多键投影 + storage.system）；
 * - `listStorageResources` / `deleteStorageResources` ← `/assets/admin/resources`；
 * - `listAffiliateCommissions` ← `/affiliate/admin/commissions`。
 * 其余能力轴沿用 fallback（未接通回退，不伪造成功）。
 */

// ── 访问设置多键投影 ──────────────────────────────────────────────────────────

/** 后端设置值解析为普通对象；非对象 / 数组 / null 退化为空对象。 */
function valueObject(value: unknown): Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {}
}

function asString(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

function asBoolean(value: unknown): boolean {
  return value === true || value === '1'
}

/** 访问设置读取：跨多个 policysettings 键投影成一张表单草稿行。 */
async function readAccess(policySettings: PolicySettingsAdminPort): Promise<AdminRow> {
  const [
    registration,
    requireEmail,
    requireVerification,
    loginMode,
    agreementTitle,
    agreementContent,
    linuxdoEnabled,
    linuxdoConfig,
    domains,
  ] = await Promise.all([
    policySettings.get('sms_email_registration'),
    policySettings.get('require_email_on_register'),
    policySettings.get('require_verification_on_register'),
    policySettings.get('login_mode'),
    policySettings.get('agreement_title'),
    policySettings.get('agreement_content'),
    policySettings.get('linuxdo_enabled'),
    policySettings.get('linuxdo_oauth'),
    policySettings.get('email_domain_whitelist'),
  ])
  const cfg = valueObject(linuxdoConfig?.value)
  const domainList = Array.isArray(domains?.value) ? domains.value : []
  return {
    registrationEnabled: asBoolean(registration?.value),
    requireEmail: asBoolean(requireEmail?.value),
    requireVerification: asBoolean(requireVerification?.value),
    loginMode: asString(loginMode?.value) || 'modal',
    agreementTitle: asString(agreementTitle?.value),
    agreementContent: asString(agreementContent?.value),
    linuxdoEnabled: asBoolean(linuxdoEnabled?.value),
    linuxdoClientId: asString(cfg.client_id),
    linuxdoAuthorizationUrl: asString(cfg.authorization_url),
    linuxdoTokenUrl: asString(cfg.token_url),
    linuxdoUserInfoUrl: asString(cfg.user_info_url),
    linuxdoRedirectUrl: asString(cfg.redirect_url),
    linuxdoScopes: asString(cfg.scopes),
    linuxdoSubjectField: asString(cfg.subject_field),
    linuxdoUsernameField: asString(cfg.username_field),
    linuxdoDisplayNameField: asString(cfg.display_name_field),
    linuxdoEmailField: asString(cfg.email_field),
    linuxdoAvatarField: asString(cfg.avatar_field),
    allowedDomains: domainList.map(asString).filter(Boolean).join(', '),
  }
}

/** 访问设置保存：草稿行拆回标量键与 Linux.do 连接对象；空可选字段不下发。 */
async function saveAccess(policySettings: PolicySettingsAdminPort, draft: AdminRow): Promise<AdminWriteResult> {
  const linuxdoConfig: Record<string, string> = {}
  const linuxdoFields: ReadonlyArray<[string, string]> = [
    ['client_id', 'linuxdoClientId'],
    ['authorization_url', 'linuxdoAuthorizationUrl'],
    ['token_url', 'linuxdoTokenUrl'],
    ['user_info_url', 'linuxdoUserInfoUrl'],
    ['redirect_url', 'linuxdoRedirectUrl'],
    ['scopes', 'linuxdoScopes'],
    ['subject_field', 'linuxdoSubjectField'],
    ['username_field', 'linuxdoUsernameField'],
    ['display_name_field', 'linuxdoDisplayNameField'],
    ['email_field', 'linuxdoEmailField'],
    ['avatar_field', 'linuxdoAvatarField'],
  ]
  for (const [field, rowKey] of linuxdoFields) {
    const value = asString(draft[rowKey]).trim()
    if (value) linuxdoConfig[field] = value
  }

  const domainWhitelist = asString(draft.allowedDomains)
    .split(',')
    .map((part) => part.trim())
    .filter(Boolean)

  try {
    await policySettings.set('sms_email_registration', asBoolean(draft.registrationEnabled))
    await policySettings.set('require_email_on_register', asBoolean(draft.requireEmail))
    await policySettings.set('require_verification_on_register', asBoolean(draft.requireVerification))
    await policySettings.set('login_mode', asString(draft.loginMode) || 'modal')
    await policySettings.set('agreement_title', asString(draft.agreementTitle))
    await policySettings.set('agreement_content', asString(draft.agreementContent))
    await policySettings.set('linuxdo_enabled', asBoolean(draft.linuxdoEnabled))
    await policySettings.set('linuxdo_oauth', linuxdoConfig)
    await policySettings.set('email_domain_whitelist', domainWhitelist)
    return { ok: true, key: 'access', revision: 0 }
  } catch (err) {
    const classified = err as Partial<PolicySettingsError>
    return {
      ok: false,
      kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
      message: typeof classified.message === 'string' ? classified.message : '',
    }
  }
}

// ── 其它设置单键投影（storage.system 既有形状）─────────────────────────────────

/** 后端设置值 `{bucket, endpoint?, cdn_base_url?}` → 表单草稿行。 */
function settingToRow(setting: { value: unknown; revision: number }): AdminRow {
  const raw = valueObject(setting.value)
  return {
    bucket: asString(raw.bucket),
    endpoint: asString(raw.endpoint),
    cdnBaseUrl: asString(raw.cdn_base_url),
    revision: setting.revision,
  }
}

/** 表单草稿行 → 后端设置值；空可选字段不下发，bucket 由表单校验必填。 */
function rowToSettingValue(draft: AdminRow): Record<string, string> {
  const value: Record<string, string> = {}
  const bucket = asString(draft.bucket).trim()
  const endpoint = asString(draft.endpoint).trim()
  const cdnBaseUrl = asString(draft.cdnBaseUrl).trim()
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

/** identity 目录行 → AdminRow；列键与注册表声明一一对应。 */
function userToRow(item: {
  userId: string
  username: string
  email: string
  displayName: string
  role: string
  status: string
  userGroup: string
  lastLoginAt?: string
  createdAt: string
}): AdminRow {
  return {
    id: item.userId,
    name: item.displayName || item.username,
    role: item.role,
    status: item.status,
    group: item.userGroup,
    email: item.email,
    time: item.lastLoginAt || item.createdAt,
  }
}

/** 分组目录行 → AdminRow；列键与注册表声明一一对应。 */
function groupToRow(group: UserGroup): AdminRow {
  return {
    id: group.id,
    name: group.name,
    code: group.code,
    rate: group.ratioBasisPoints,
    currency: group.pointsPerUsd > 0 ? 'USD' : 'CNY',
  }
}

/** 台账条目 → AdminRow；登录方式 / 结果取自 metadata。 */
function auditToRow(entry: {
  id: string
  actorUserId: string
  action: string
  summary: string
  result: string
  method: string
  createdAt: string
}): AdminRow {
  return {
    id: entry.id,
    user: entry.actorUserId || entry.summary,
    status: entry.result,
    device: entry.method,
    kind: entry.action,
    time: entry.createdAt,
  }
}

const DEFAULT_PAGE_SIZE = 20

/** 能力包分类化错误归一为域动作结果；不吞成假成功。 */
function classifiedAction(err: unknown): AdminActionResult {
  const classified = err as Partial<{ kind: string; message: string }>
  return {
    ok: false,
    kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
    message: typeof classified.message === 'string' ? classified.message : '',
  }
}

/** 详情 wire → 域投影；绑定提供方 / 用户名 / 头像透传，不补默认值。 */
function detailFromWire(wire: AdminUserDetailWire): AdminUserDetailView {
  return {
    userId: wire.user_id,
    username: wire.username,
    email: wire.email,
    displayName: wire.display_name,
    role: wire.role,
    status: wire.status,
    userGroup: wire.user_group,
    isPromoter: wire.is_promoter,
    emailVerified: wire.email_verified,
    phone: wire.phone,
    createdAt: wire.created_at,
    lastLoginAt: wire.last_login_at ?? '',
    identities: (wire.identities ?? []).map((binding) => ({
      provider: binding.provider,
      subject: binding.subject,
      providerUsername: binding.provider_username ?? '',
      avatarUrl: binding.avatar_url ?? '',
    })),
  }
}

export function createAdminCapabilityPorts(
  policySettings: PolicySettingsAdminPort,
  identityAdmin: Pick<
    AdminDirectoryPort,
    | 'listUsers'
    | 'getUserDetail'
    | 'createUser'
    | 'updateUser'
    | 'disableUser'
    | 'bulkDisableUsers'
  >,
  audit: Pick<AuditLogPort, 'list'>,
  groups: Pick<GroupDirectoryPort, 'listGroups'>,
  assetsAdmin: AssetAdminPort,
  affiliate: Pick<AffiliateAdminPort, 'commissions'>,
  fallback: AdminPorts,
): AdminPorts {
  return {
    ...fallback,

    async listUsers(query?: AdminUserQuery): Promise<AdminListPage<AdminRow> | null> {
      const page = await identityAdmin.listUsers(query)
      return {
        rows: page.items.map((item) =>
          userToRow({
            userId: item.user_id,
            username: item.username,
            email: item.email,
            displayName: item.display_name,
            role: item.role,
            status: item.status,
            userGroup: item.user_group,
            lastLoginAt: item.last_login_at,
            createdAt: item.created_at,
          }),
        ),
        total: page.total,
        page: page.page,
      }
    },

    async getUserDetail(userId: string): Promise<AdminUserDetailView | null> {
      const wire = await identityAdmin.getUserDetail(userId)
      return detailFromWire(wire)
    },

    async createUser(req: AdminUserDraft): Promise<AdminActionResult> {
      try {
        await identityAdmin.createUser({
          username: req.username.trim(),
          email: req.email.trim(),
          phone: req.phone.trim(),
          password: req.password,
          display_name: req.displayName.trim(),
          role: req.role,
          user_group: req.userGroup.trim(),
          is_promoter: req.isPromoter,
        })
        return { ok: true }
      } catch (err) {
        return classifiedAction(err)
      }
    },

    async updateUser(userId: string, req: AdminUserUpdateDraft): Promise<AdminActionResult> {
      try {
        await identityAdmin.updateUser(userId, {
          display_name: req.displayName.trim(),
          role: req.role,
          status: req.status,
          user_group: req.userGroup.trim(),
          is_promoter: req.isPromoter,
        })
        return { ok: true }
      } catch (err) {
        return classifiedAction(err)
      }
    },

    async disableUser(userId: string): Promise<AdminActionResult> {
      try {
        await identityAdmin.disableUser(userId)
        return { ok: true }
      } catch (err) {
        return classifiedAction(err)
      }
    },

    async bulkDisableUsers(userIds: string[]): Promise<AdminBulkDisableResult> {
      const result = await identityAdmin.bulkDisableUsers(userIds)
      return { disabled: result.disabled, skipped: result.skipped }
    },

    async listUserGroups(): Promise<AdminListPage<AdminRow> | null> {
      const list = await groups.listGroups()
      return { rows: list.map(groupToRow), total: list.length, page: 1 }
    },

    async listLoginLogs(query?: AdminLoginLogQuery): Promise<AdminListPage<AdminRow> | null> {
      const pageSize = query?.pageSize ?? DEFAULT_PAGE_SIZE
      const page = query?.page ?? 1
      const result = await audit.list({
        actorUserId: query?.actorUserId,
        action: query?.action,
        result: query?.result,
        ip: query?.ip,
        from: query?.from,
        to: query?.to,
        limit: pageSize,
        offset: (page - 1) * pageSize,
      })
      return {
        rows: result.entries.map(auditToRow),
        total: result.total,
        page,
      }
    },

    async getPolicySetting(scope: string): Promise<AdminRow | null> {
      if (scope === 'access') return readAccess(policySettings)
      const setting = await policySettings.get(scope)
      return setting === null ? null : settingToRow(setting)
    },

    async savePolicySetting(
      scope: string,
      draft: AdminRow,
      expectedRevision?: number,
    ): Promise<AdminWriteResult> {
      if (scope === 'access') return saveAccess(policySettings, draft)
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
