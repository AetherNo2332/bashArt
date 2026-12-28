import { describe, expect, test } from 'bun:test'
import type {
  AdminPorts,
  AnalyticsLogQuery,
  UserPorts,
  UserGroupPorts,
  UserInspectionPorts,
  AffiliatePorts,
  AuditPorts,
  MailPorts,
  ProviderPorts,
  ProviderProbePorts,
  ModelCatalogPorts,
  PaymentOrderPorts,
  PaymentChannelPorts,
  BillingPorts,
  SkillToolPorts,
  PolicySettingPorts,
  AssetResourcePorts,
  AssetJobPorts,
  PlatformStoragePorts,
  StorageQuotaPorts,
  StorageQuotaPolicyPorts,
  TaskPolicyPorts,
  IdentityPolicyPorts,
  IdentityActivityPorts,
  AssetsPolicyPorts,
  ModelDefaultsPorts,
  AnnouncementPorts,
  AnalyticsPorts,
  SystemPerformancePorts,
  FeedbackAdminPorts,
  ProviderCatalogPorts,
  AdminRow,
  AdminListPage,
  AdminUserGroupDraft,
  CallLogUpstreamTaskDraft,
  CallLogUpstreamTaskFailureReason,
  CallLogUrlRecoveryDraft,
  LogicalModelDraft,
  LogicalPriceSKUDraft,
  LogicalRevisionDraft,
  LogicalRouteDraft,
} from '@/features/admin'
import type {
  AdminModelDTO,
  GroupDirectoryAdminPort,
  LogicalModelAdminDetailPort,
  LogicalModelAdminPort,
  LogicalModelAdminWritePort,
  AdminLogicalModelDetailDTO,
  LogicalModelSimulationPort,
  UserGroup,
  UserGroupWriteInput,
} from '@/capabilities/logicalmodel'
import { createPolicySettingsAdapter } from '@/capabilities/policysettings'
import type { AuditEntry } from '@/capabilities/audit'
import type {
  BillingAdminAccountsPort,
  BillingAdminReadPort,
  LedgerPage,
  WalletAccount,
} from '@/capabilities/billing'
import type { TaskAdminReadPort } from '@/capabilities/task/ports'
import type { TaskListPageDTO } from '@/capabilities/task/contracts'
import type {
  AdminChannelHealthDTO,
  AdminChannelModelDTO,
  AdminChannelModelHealthDTO,
  CallLogQuery,
  CallLogUrlRecoveryRequestDTO,
} from '@/capabilities/channeladmin'
import type { WorkbenchToolDTO } from '@/capabilities/workbench'
import type { FetchLike } from '@/foundation/http'
import type {
  PolicySettingsAdminPort,
  PolicySettingsError,
} from '@/capabilities/policysettings'
import type { MailAdminPort } from '@/capabilities/mail'
import type { ProtocolCatalogPort, ProtocolMetadataDTO } from '@/capabilities/protocol'
import { createUnavailableAdminPorts } from '@/features/admin'
import { createAdminCapabilityPorts } from './admin-capability-ports'

/** 未在本 describe 使用 workbench 管理员读轴时的占位依赖（真调用即抛错）。 */
const unusedWorkbench = {
  async listAdminTools() {
    throw new Error('unused')
  },
}

/** 协议目录读轴占位：多数用例不消费目录，真调用返回空目录。 */
const fakeProtocol: ProtocolCatalogPort = { listProtocols: async () => [] }

/** 只接 assets 管理面适配器的最小装配占位（其余轴未注入，真调用走 fallback）。 */
function makeAssetsPorts(
  assetsAdmin: Parameters<typeof createAdminCapabilityPorts>[4],
  fallback: AdminPorts,
): AdminPorts {
  return createAdminCapabilityPorts(
    {} as never,
    {} as never,
    {} as never,
    fakeGroups().port,
    assetsAdmin,
    {} as never,
    {} as never,
    {} as never,
    {} as never,
    unusedWorkbench,
    fakeProtocol,
    fallback,
  )
}

interface StoredRow {
  value: unknown
  revision: number
}

interface SetCall {
  key: string
  value: unknown
  expectedRevision?: number
}

/** 内存 policysettings 假端口：按读到的 revision 做 CAS，记录逐键 expectedRevision。 */
function fakePolicySettings(store: Map<string, StoredRow>) {
  const setCalls: SetCall[] = []
  const port: PolicySettingsAdminPort = {
    async get(key) {
      const row = store.get(key)
      return row === undefined
        ? null
        : { key, value: row.value, updatedBy: '', createdAt: '', updatedAt: '', revision: row.revision }
    },
    async set(key, value, expectedRevision) {
      const current = store.get(key)
      if (current && expectedRevision !== undefined && expectedRevision !== current.revision) {
        const err: PolicySettingsError = {
          kind: 'conflict',
          status: 409,
          code: 'policysettings.conflict',
          message: 'revision conflict',
        }
        throw err
      }
      const revision = (current?.revision ?? 0) + 1
      store.set(key, { value, revision })
      setCalls.push({ key, value, expectedRevision })
      return { key, revision }
    },
  }
  return { port, setCalls }
}

function groupFromInput(input: UserGroupWriteInput): UserGroup {
  return {
    id: 'g1',
    code: input.code,
    name: input.name,
    description: input.description,
    badgeLabel: input.badgeLabel,
    badgeStyle: input.badgeStyle,
    sortOrder: input.sortOrder,
    ratioBasisPoints: input.ratioBasisPoints,
    pointsPerUsd: input.pointsPerUsd,
    pointsPerCny: input.pointsPerCny,
    allChannels: input.allChannels,
    modelOverrides: input.modelOverrides,
    channelIds: [],
    isDefault: false,
    overrideCount: input.modelOverrides.length,
    userCount: 0,
    createdAt: '',
    updatedAt: '',
  }
}

type AdminGroupsPort = GroupDirectoryAdminPort &
  Pick<LogicalModelAdminPort, 'listModels'> &
  LogicalModelAdminWritePort &
  LogicalModelAdminDetailPort &
  LogicalModelSimulationPort

/** 内存分组目录假端口：记录 create / update / delete 与渠道授权调用，可按需抛分类错误。 */
function fakeGroups(models: AdminModelDTO[] = []) {
  const calls: Array<{ method: string; id?: string; input?: UserGroupWriteInput }> = []
  const channelCalls: Array<{ method: 'list' | 'replace'; id: string; channelIds?: string[] }> = []
  const writeCalls: Array<{ method: string; id?: string; input?: unknown }> = []
  const grants = new Map<string, string[]>()
  let detail: AdminLogicalModelDetailDTO = { model: {} } as AdminLogicalModelDetailDTO
  const port: AdminGroupsPort = {
    async listGroups() {
      return []
    },
    async listModels() {
      return models
    },
    async createGroup(input) {
      calls.push({ method: 'create', input })
      return groupFromInput(input)
    },
    async updateGroup(id, input) {
      calls.push({ method: 'update', id, input })
      return groupFromInput(input)
    },
    async deleteGroup(id) {
      calls.push({ method: 'delete', id })
    },
    async listGroupChannels(groupId) {
      channelCalls.push({ method: 'list', id: groupId })
      return [...(grants.get(groupId) ?? [])]
    },
    async replaceGroupChannels(groupId, channelIds) {
      channelCalls.push({ method: 'replace', id: groupId, channelIds: [...channelIds] })
      grants.set(groupId, [...channelIds])
    },
    async createModel(input) {
      writeCalls.push({ method: 'createModel', input })
      return { id: 'lm-created' } as Awaited<ReturnType<LogicalModelAdminWritePort['createModel']>>
    },
    async updateModel(id, input) {
      writeCalls.push({ method: 'updateModel', id, input })
      return { id } as Awaited<ReturnType<LogicalModelAdminWritePort['updateModel']>>
    },
    async archiveModel(id) {
      writeCalls.push({ method: 'archiveModel', id })
    },
    async publishRevision(modelId, input) {
      writeCalls.push({ method: 'publishRevision', id: modelId, input })
      return { id: 'rev-created' } as Awaited<ReturnType<LogicalModelAdminWritePort['publishRevision']>>
    },
    async saveRoute(input) {
      writeCalls.push({ method: 'saveRoute', input })
      return { id: 'route-created' } as Awaited<ReturnType<LogicalModelAdminWritePort['saveRoute']>>
    },
    async deleteRoute(id) {
      writeCalls.push({ method: 'deleteRoute', id })
    },
    async savePriceSKU(input) {
      writeCalls.push({ method: 'savePriceSKU', input })
      return { id: 'sku-created' } as Awaited<ReturnType<LogicalModelAdminWritePort['savePriceSKU']>>
    },
    async deletePriceSKU(id) {
      writeCalls.push({ method: 'deletePriceSKU', id })
    },
    async getAdminModelDetail(id) {
      writeCalls.push({ method: 'getAdminModelDetail', id })
      return detail
    },
    async simulateModel(modelId) {
      writeCalls.push({ method: 'simulateModel', id: modelId })
      return {
        model_id: modelId,
        capability: 'image',
        operation: 'text_to_image',
        product_match: true,
        candidates: [],
      } as Awaited<ReturnType<LogicalModelSimulationPort['simulateModel']>>
    },
  }
  return {
    port,
    calls,
    channelCalls,
    writeCalls,
    grants,
    setDetail(next: AdminLogicalModelDetailDTO) {
      detail = next
    },
  }
}

const LOGICAL_DRAFT: LogicalModelDraft = {
  code: 'gpt-x',
  name: 'GPT X',
  icon: 'sparkles',
  description: '旗舰对话模型',
  capability: 'chat',
  enabled: true,
  sortOrder: 3,
  pricePolicy: 'per_token',
  billingMode: 'per_call',
}

const REVISION_DRAFT: LogicalRevisionDraft = {
  capabilitySpec: { maxTokens: 8192 },
  defaultOptions: { temperature: 0.7 },
}

const ROUTE_DRAFT: LogicalRouteDraft = {
  logicalModelRevisionId: 'rev-4',
  channelModelId: 'cm-1',
  enabled: true,
  priority: 5,
  weight: 9,
}

const SKU_DRAFT: LogicalPriceSKUDraft = {
  logicalModelRevisionId: 'rev-4',
  code: 'base',
  name: '基础档',
  selectorKey: 'plan',
  selector: { plan: 'free' },
  billingMode: 'per_call',
  unitPriceMicrocredits: 100,
  inputTokenPriceMicrocredits: 200,
  outputTokenPriceMicrocredits: 300,
  cachedTokenPriceMicrocredits: 40,
  priority: 1,
  enabled: true,
}

function makePorts(
  policy: PolicySettingsAdminPort,
  groups: AdminGroupsPort,
  channelModels: AdminChannelModelDTO[] = [],
) {
  const fallback = {} as AdminPorts
  const channelAdmin = {
    listChannelModels: async () => channelModels,
  } as never
  return createAdminCapabilityPorts(
    policy,
    {} as never,
    {} as never,
    groups,
    {} as never,
    {} as never,
    {} as never,
    channelAdmin,
    {} as never,
    unusedWorkbench,
    fakeProtocol, fallback,
  )
}

const ACCESS_DRAFT: AdminRow = {
  registrationEnabled: true,
  requireEmail: false,
  useVerificationCode: true,
  loginMode: 'page',
  agreementTitle: '服务协议',
  agreementContent: '协议正文',
  linuxdoEnabled: true,
  linuxdoClientAuthMethod: 'client_secret_post',
  linuxdoClientId: 'cid',
  linuxdoAuthorizationUrl: 'https://auth.example.com/oauth/authorize',
  linuxdoTokenUrl: 'https://auth.example.com/oauth/token',
  linuxdoUserInfoUrl: 'https://auth.example.com/oauth/userinfo',
  linuxdoRedirectUrl: 'https://app.example.com/oauth/linuxdo',
  linuxdoScopes: 'read',
  linuxdoSubjectField: 'sub',
  linuxdoUsernameField: 'username',
  linuxdoDisplayNameField: 'displayname',
  linuxdoEmailField: 'email',
  linuxdoAvatarField: 'avatar',
}

const GROUP_DRAFT: AdminUserGroupDraft = {
  code: 'vip',
  name: 'VIP 分组',
  description: '高价用户分组',
  badgeLabel: 'VIP',
  badgeStyle: 'solid',
  sortOrder: 3,
  ratioBasisPoints: 12000,
  pointsPerUsd: 2,
  pointsPerCny: 200,
  allChannels: false,
  modelOverrides: [{ model_key: 'video-x', ratio_basis_points: 20000 }],
}

describe('admin 适配器：access 多键投影', () => {
  test('读轴保留每键真实 revision，Linux.do 嵌套字段回显到表单行', async () => {
    const store = new Map<string, StoredRow>([
      ['sms_email_registration', { value: true, revision: 3 }],
      [
        'linuxdo_oauth',
        {
          value: {
            client_auth_method: 'client_secret_post',
            client_id: 'cid',
            authorization_url: 'https://auth.example.com/oauth/authorize',
            token_url: 'https://auth.example.com/oauth/token',
            user_info_url: 'https://auth.example.com/oauth/userinfo',
            redirect_url: 'https://app.example.com/oauth/linuxdo',
            scopes: 'read',
            subject_field: 'sub',
            username_field: 'username',
            display_name_field: 'displayname',
            email_field: 'email',
            avatar_field: 'avatar',
          },
          revision: 7,
        },
      ],
    ])
    const { port } = fakePolicySettings(store)
    const groups = fakeGroups()
    const ports = makePorts(port, groups.port)

    const row = await ports.getPolicySetting('access')
    expect(row).not.toBeNull()
    expect(row?.registrationEnabled).toBe(true)
    expect(row?.linuxdoClientAuthMethod).toBe('client_secret_post')
    expect(row?.linuxdoClientId).toBe('cid')
    expect(row?.allowedDomains).toBeUndefined()
    const revisionByKey = row?.revisionByKey as Record<string, number>
    expect(revisionByKey).toEqual({
      sms_email_registration: 3,
      linuxdo_oauth: 7,
    })
  })

  test('保存逐键带读到的真实 revision；成功回执取各键存储 revision 最大值', async () => {
    const store = new Map<string, StoredRow>([
      ['sms_email_registration', { value: false, revision: 3 }],
      ['linuxdo_oauth', { value: {}, revision: 7 }],
    ])
    const { port, setCalls } = fakePolicySettings(store)
    const groups = fakeGroups()
    const ports = makePorts(port, groups.port)

    const baseline: Record<string, number> = {
      sms_email_registration: 3,
      require_email_on_register: 3,
      verification_code_enabled: 3,
      login_mode: 3,
      agreement_title: 3,
      agreement_content: 3,
      linuxdo_enabled: 3,
      linuxdo_oauth: 7,
    }
    const result = await ports.savePolicySetting('access', ACCESS_DRAFT, baseline)

    expect(result.ok).toBe(true)
    for (const call of setCalls) {
      expect(call.expectedRevision).toBe(baseline[call.key])
    }
    expect(setCalls.some((call) => call.key === 'email_domain_whitelist')).toBe(false)
    if (result.ok) expect(result.revision).toBeGreaterThan(0)
  })

  test('乐观锁冲突分类为 conflict 并标明失败键，不假成功', async () => {
    const store = new Map<string, StoredRow>([
      ['sms_email_registration', { value: false, revision: 3 }],
      ['linuxdo_oauth', { value: {}, revision: 7 }],
    ])
    const { port } = fakePolicySettings(store)
    const groups = fakeGroups()
    const ports = makePorts(port, groups.port)

    // 只给陈旧基线：linuxdo_oauth 的 expectedRevision 与当前存储 revision 不符。
    const result = await ports.savePolicySetting('access', ACCESS_DRAFT, { linuxdo_oauth: 1 })

    expect(result.ok).toBe(false)
    if (!result.ok) {
      expect(result.kind).toBe('conflict')
      expect(result.message).toContain('linuxdo_oauth')
    }
  })

  test('空 / 默认键：缺行键不参与 CAS，布尔按默认投影且不写域名白名单', async () => {
    const store = new Map<string, StoredRow>()
    const { port, setCalls } = fakePolicySettings(store)
    const groups = fakeGroups()
    const ports = makePorts(port, groups.port)

    const emptyDraft: AdminRow = {
      registrationEnabled: false,
      requireEmail: false,
      useVerificationCode: false,
      loginMode: 'modal',
      agreementTitle: '',
      agreementContent: '',
      linuxdoEnabled: false,
      linuxdoClientAuthMethod: '',
      linuxdoClientId: '',
      linuxdoAuthorizationUrl: '',
      linuxdoTokenUrl: '',
      linuxdoUserInfoUrl: '',
      linuxdoRedirectUrl: '',
      linuxdoScopes: '',
      linuxdoSubjectField: '',
      linuxdoUsernameField: '',
      linuxdoDisplayNameField: '',
      linuxdoEmailField: '',
      linuxdoAvatarField: '',
    }
    const result = await ports.savePolicySetting('access', emptyDraft, undefined)
    expect(result.ok).toBe(true)
    expect(setCalls.some((call) => call.key === 'email_domain_whitelist')).toBe(false)
  })

  test('读轴永不回显 secret：只投影 has_client_secret 布尔，草稿行不含密钥', async () => {
    const store = new Map<string, StoredRow>([
      [
        'linuxdo_oauth',
        {
          // 即便旧后端把 client_secret 混进 wire，前端也只读布尔、不把密钥放进草稿。
          value: {
            client_id: 'cid',
            client_secret: 'leaked-in-wire',
            has_client_secret: true,
          },
          revision: 7,
        },
      ],
    ])
    const { port } = fakePolicySettings(store)
    const ports = makePorts(port, fakeGroups().port)

    const row = await ports.getPolicySetting('access')
    expect(row?.linuxdoClientId).toBe('cid')
    expect(row?.linuxdoHasClientSecret).toBe(true)
    expect(row?.linuxdoClientSecret).toBeUndefined()
    expect(JSON.stringify(row)).not.toContain('leaked-in-wire')

    // 服务端未声明 has_client_secret 时按 false 投影，不猜成已配置。
    store.set('linuxdo_oauth', { value: { client_id: 'cid' }, revision: 7 })
    const rowWithoutFlag = await ports.getPolicySetting('access')
    expect(rowWithoutFlag?.linuxdoHasClientSecret).toBe(false)
  })

  test('保存留空 secret 不下发 client_secret；填写新值才发送；无任何 linuxdo 字段时不写 linuxdo_oauth', async () => {
    const stored = (): Map<string, StoredRow> =>
      new Map<string, StoredRow>([
        ['sms_email_registration', { value: true, revision: 3 }],
        [
          'linuxdo_oauth',
          {
            value: {
              client_auth_method: 'client_secret_post',
              client_id: 'cid',
              authorization_url: 'https://auth.example.com/oauth/authorize',
              token_url: 'https://auth.example.com/oauth/token',
              user_info_url: 'https://auth.example.com/oauth/userinfo',
              redirect_url: 'https://app.example.com/oauth/linuxdo',
              has_client_secret: true,
            },
            revision: 7,
          },
        ],
      ])
    const baseline = {
      sms_email_registration: 3,
      require_email_on_register: 3,
      verification_code_enabled: 3,
      login_mode: 3,
      agreement_title: 3,
      agreement_content: 3,
      linuxdo_enabled: 3,
      linuxdo_oauth: 7,
    }
    const linuxdoCall = (calls: SetCall[]) => calls.find((call) => call.key === 'linuxdo_oauth')

    // 1) 留空 = 保持不变：wire 对象里没有 client_secret，其余字段照常回写，expectedRevision 仍是 7。
    const kept = fakePolicySettings(stored())
    const keptPorts = makePorts(kept.port, fakeGroups().port)
    const keptResult = await keptPorts.savePolicySetting(
      'access',
      { ...ACCESS_DRAFT, linuxdoClientSecret: '' },
      baseline,
    )
    expect(keptResult.ok).toBe(true)
    const keptCall = linuxdoCall(kept.setCalls)
    expect(keptCall).toBeDefined()
    expect(keptCall?.expectedRevision).toBe(7)
    expect(keptCall?.value).toMatchObject({ client_id: 'cid', client_auth_method: 'client_secret_post' })
    expect(Object.prototype.hasOwnProperty.call(keptCall?.value, 'client_secret')).toBe(false)

    // 2) 只有空白的 secret 也视为未输入，不发 client_secret。
    const blank = fakePolicySettings(stored())
    const blankResult = await makePorts(blank.port, fakeGroups().port).savePolicySetting(
      'access',
      { ...ACCESS_DRAFT, linuxdoClientSecret: '   ' },
      baseline,
    )
    expect(blankResult.ok).toBe(true)
    expect(Object.prototype.hasOwnProperty.call(linuxdoCall(blank.setCalls)?.value, 'client_secret')).toBe(false)

    // 3) 用户输入了非空 secret：只在此时放进 linuxdo_oauth 的 wire 对象。
    const replaced = fakePolicySettings(stored())
    const replacedResult = await makePorts(replaced.port, fakeGroups().port).savePolicySetting(
      'access',
      { ...ACCESS_DRAFT, linuxdoClientSecret: ' new-secret ' },
      baseline,
    )
    expect(replacedResult.ok).toBe(true)
    expect(linuxdoCall(replaced.setCalls)?.value).toMatchObject({
      client_id: 'cid',
      client_secret: 'new-secret',
    })

    // 4) 草稿里没有任何 linuxdo 字段 / secret：不写 linuxdo_oauth（避免空对象被后端 Validate 拒绝）。
    const emptyLinuxdoDraft: AdminRow = {
      ...ACCESS_DRAFT,
      linuxdoClientAuthMethod: '',
      linuxdoClientId: '',
      linuxdoClientSecret: '',
      linuxdoAuthorizationUrl: '',
      linuxdoTokenUrl: '',
      linuxdoUserInfoUrl: '',
      linuxdoRedirectUrl: '',
      linuxdoScopes: '',
      linuxdoSubjectField: '',
      linuxdoUsernameField: '',
      linuxdoDisplayNameField: '',
      linuxdoEmailField: '',
      linuxdoAvatarField: '',
    }
    const omitted = fakePolicySettings(stored())
    const omittedResult = await makePorts(omitted.port, fakeGroups().port).savePolicySetting(
      'access',
      emptyLinuxdoDraft,
      baseline,
    )
    expect(omittedResult.ok).toBe(true)
    expect(linuxdoCall(omitted.setCalls)).toBeUndefined()
    // 其它键照常逐键 CAS 写入。
    expect(omitted.setCalls.some((call) => call.key === 'linuxdo_enabled')).toBe(true)
    expect(omitted.setCalls.some((call) => call.key === 'email_domain_whitelist')).toBe(false)
  })

  test('无 linuxdo 字段时其余键首写（无基线）也不带 linuxdo_oauth', async () => {
    const { port, setCalls } = fakePolicySettings(new Map())
    const ports = makePorts(port, fakeGroups().port)
    const result = await ports.savePolicySetting('access', {
      registrationEnabled: false,
      loginMode: 'modal',
    })
    expect(result.ok).toBe(true)
    expect(setCalls.some((call) => call.key === 'linuxdo_oauth')).toBe(false)
    expect(setCalls.some((call) => call.key === 'email_domain_whitelist')).toBe(false)
    expect(setCalls.find((call) => call.key === 'login_mode')?.expectedRevision).toBeUndefined()
  })
})

describe('admin 适配器：email_domain_whitelist 注册域名准入（mail）', () => {
  test('getPolicySetting 回显逗号分隔域名与真实 revision；缺行返回 null', async () => {
    const store = new Map<string, StoredRow>([
      ['email_domain_whitelist', { value: ['a.com', 'b.com', '', null], revision: 5 }],
    ])
    const ports = makePorts(fakePolicySettings(store).port, fakeGroups().port)

    await expect(ports.getPolicySetting('email_domain_whitelist')).resolves.toEqual({
      allowedDomains: 'a.com, b.com',
      revision: 5,
    })
    store.set('email_domain_whitelist', { value: 'not-an-array', revision: 6 })
    await expect(ports.getPolicySetting('email_domain_whitelist')).resolves.toEqual({
      allowedDomains: '',
      revision: 6,
    })
    store.delete('email_domain_whitelist')
    await expect(ports.getPolicySetting('email_domain_whitelist')).resolves.toBeNull()
  })

  test('savePolicySetting 拆分逗号草稿按 expectedRevision 做 CAS 写，回执真实 revision', async () => {
    const store = new Map<string, StoredRow>([
      ['email_domain_whitelist', { value: ['old.com'], revision: 3 }],
    ])
    const { port, setCalls } = fakePolicySettings(store)
    const ports = makePorts(port, fakeGroups().port)

    await expect(
      ports.savePolicySetting('email_domain_whitelist', { allowedDomains: 'a.com, b.com' }, 3),
    ).resolves.toEqual({ ok: true, key: 'email_domain_whitelist', revision: 4 })
    expect(setCalls).toEqual([
      {
        key: 'email_domain_whitelist',
        value: ['a.com', 'b.com'],
        expectedRevision: 3,
      },
    ])
    await expect(ports.getPolicySetting('email_domain_whitelist')).resolves.toEqual({
      allowedDomains: 'a.com, b.com',
      revision: 4,
    })
  })

  test('CAS 冲突分类为 conflict，不覆盖存储；留空草稿写空数组表示不限制', async () => {
    const store = new Map<string, StoredRow>([
      ['email_domain_whitelist', { value: ['a.com'], revision: 3 }],
    ])
    const { port, setCalls } = fakePolicySettings(store)
    const ports = makePorts(port, fakeGroups().port)

    await expect(
      ports.savePolicySetting('email_domain_whitelist', { allowedDomains: 'b.com' }, 2),
    ).resolves.toEqual({
      ok: false,
      kind: 'conflict',
      message: 'revision conflict',
    })
    expect(setCalls).toEqual([])
    expect(store.get('email_domain_whitelist')).toEqual({ value: ['a.com'], revision: 3 })

    await expect(
      ports.savePolicySetting('email_domain_whitelist', { allowedDomains: ' , ' }, 3),
    ).resolves.toEqual({ ok: true, key: 'email_domain_whitelist', revision: 4 })
    expect(store.get('email_domain_whitelist')).toEqual({ value: [], revision: 4 })
  })
})

describe('admin 适配器：用户分组写面', () => {
  test('新建 / 编辑 / 删除经分组目录端口闭环，wire 字段逐键翻译', async () => {
    const groups = fakeGroups()
    const { port } = fakePolicySettings(new Map())
    const ports = makePorts(port, groups.port)

    const created = await ports.createUserGroup(GROUP_DRAFT)
    expect(created.ok).toBe(true)
    expect(groups.calls[0]).toMatchObject({
      method: 'create',
      input: expect.objectContaining({ code: 'vip', name: 'VIP 分组', ratioBasisPoints: 12000 }),
    })

    const updated = await ports.updateUserGroup('g1', GROUP_DRAFT)
    expect(updated.ok).toBe(true)
    expect(groups.calls[1]).toMatchObject({ method: 'update', id: 'g1' })

    const deleted = await ports.deleteUserGroup('g1')
    expect(deleted.ok).toBe(true)
    expect(groups.calls[2]).toMatchObject({ method: 'delete', id: 'g1' })
  })

  test('分组端口分类化失败归一为动作失败，不假成功', async () => {
    const groups = fakeGroups()
    groups.port.createGroup = async () => {
      throw { kind: 'forbidden', status: 403, code: 'logicalmodel.forbidden', message: 'denied' }
    }
    const { port } = fakePolicySettings(new Map())
    const ports = makePorts(port, groups.port)

    const result = await ports.createUserGroup(GROUP_DRAFT)
    expect(result.ok).toBe(false)
    if (!result.ok) expect(result.kind).toBe('forbidden')
  })
})

describe('admin 适配器：allow_user_s3 标量布尔保存', () => {
  test('读轴回显标量 bool；保存 PUT body 是 true/false 而不是对象，并透传 expectedRevision', async () => {
    interface FetchCall {
      input: string
      init: RequestInit
    }
    const calls: FetchCall[] = []
    const fetchImpl = (async (input: string, init: RequestInit) => {
      calls.push({ input, init })
      if (init.method === 'GET') {
        return new Response(
          JSON.stringify({
            key: 'allow_user_s3',
            value: true,
            updated_by: 'admin',
            created_at: '2026-12-19T00:00:00Z',
            updated_at: '2026-12-19T00:00:00Z',
            revision: 7,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      return new Response(
        JSON.stringify({ status: 'stored', key: 'allow_user_s3', revision: 8 }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    }) as unknown as FetchLike
    const policy = createPolicySettingsAdapter({ fetchImpl })
    const ports = makePorts(policy, fakeGroups().port)

    const row = await ports.getPolicySetting('allow_user_s3')
    expect(row).toEqual({ allowUserS3: true, revision: 7 })

    const savedTrue = await ports.savePolicySetting('allow_user_s3', { allowUserS3: true }, 7)
    expect(savedTrue).toEqual({ ok: true, key: 'allow_user_s3', revision: 8 })
    const putTrue = calls.find((call) => call.init.method === 'PUT')
    expect(putTrue?.input).toBe('/admin/settings/allow_user_s3?expected_revision=7')
    expect(putTrue?.init.body).toBe('true')

    calls.length = 0
    const savedFalse = await ports.savePolicySetting('allow_user_s3', { allowUserS3: false }, 8)
    expect(savedFalse).toEqual({ ok: true, key: 'allow_user_s3', revision: 8 })
    const putFalse = calls.find((call) => call.init.method === 'PUT')
    expect(putFalse?.input).toBe('/admin/settings/allow_user_s3?expected_revision=8')
    expect(putFalse?.init.body).toBe('false')
  })
})

describe('admin 适配器：用户目录 isPromoter 投影', () => {
  test('listUsers 转发完整筛选并带出真实 isPromoter（编辑不再清空推广员）', async () => {
    const queries: unknown[] = []
    const identity = {
      async listUsers(query: unknown) {
        queries.push(query)
        return {
          items: [
            {
              user_id: 'u1',
              username: 'alice',
              email: 'alice@example.com',
              display_name: 'Alice',
              role: 'member',
              status: 'active',
              user_group: 'vip',
              is_promoter: true,
              email_verified: true,
              created_at: '2026-12-01T00:00:00Z',
              last_login_at: '2026-12-02T00:00:00Z',
            },
          ],
          total: 1,
          page: 2,
          page_size: 10,
        }
      },
    } as unknown as Parameters<typeof createAdminCapabilityPorts>[1]
    const withIdentity = createAdminCapabilityPorts(
      {} as never,
      identity,
      {} as never,
      fakeGroups().port,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      unusedWorkbench,
      fakeProtocol, {} as AdminPorts,
    )

    const page = await withIdentity.listUsers({
      search: 'ali',
      role: 'member',
      status: 'active',
      group: 'vip',
      page: 2,
      pageSize: 10,
    })
    expect(queries[0]).toEqual({
      search: 'ali',
      role: 'member',
      status: 'active',
      group: 'vip',
      page: 2,
      pageSize: 10,
    })
    expect(page?.rows[0]).toMatchObject({ id: 'u1', name: 'Alice', group: 'vip', isPromoter: true })
    expect(page?.total).toBe(1)
    expect(page?.page).toBe(2)
  })
})

describe('admin 适配器：用户分组真实字段回传与渠道授权', () => {
  test('listUserGroups 带出 badge / sort / modelOverrides；update 写轴不发送空默认', async () => {
    const groups = fakeGroups()
    groups.port.listGroups = async () => [
      {
        id: 'g1',
        code: 'vip',
        name: 'VIP 分组',
        description: '高价用户分组',
        badgeLabel: 'VIP',
        badgeStyle: 'solid',
        sortOrder: 3,
        ratioBasisPoints: 12000,
        pointsPerUsd: 2,
        pointsPerCny: 200,
        allChannels: false,
        modelOverrides: [{ model_key: 'video-x', ratio_basis_points: 20000 }],
        channelIds: [],
        isDefault: false,
        overrideCount: 1,
        userCount: 3,
        createdAt: '',
        updatedAt: '',
      },
    ]
    const ports = makePorts(fakePolicySettings(new Map()).port, groups.port)

    const page = await ports.listUserGroups()
    expect(page?.rows[0]).toMatchObject({
      id: 'g1',
      code: 'vip',
      badgeLabel: 'VIP',
      badgeStyle: 'solid',
      sortOrder: 3,
      allChannels: false,
      modelOverrides: [{ model_key: 'video-x', ratio_basis_points: 20000 }],
    })

    const updated = await ports.updateUserGroup('g1', GROUP_DRAFT)
    expect(updated.ok).toBe(true)
    const call = groups.calls.find((entry) => entry.method === 'update')
    expect(call?.input).toMatchObject({
      code: 'vip',
      badgeLabel: 'VIP',
      badgeStyle: 'solid',
      sortOrder: 3,
      modelOverrides: [{ model_key: 'video-x', ratio_basis_points: 20000 }],
      allChannels: false,
    })
  })

  test('渠道授权读写经分组端口；读取失败返回 null，替换失败分类返回动作失败', async () => {
    const groups = fakeGroups()
    groups.grants.set('g1', ['ch-1'])
    const ports = makePorts(fakePolicySettings(new Map()).port, groups.port)

    await expect(ports.listUserGroupChannels('g1')).resolves.toEqual(['ch-1'])
    const replaced = await ports.updateUserGroupChannels('g1', ['ch-2', 'ch-3'])
    expect(replaced.ok).toBe(true)
    expect(groups.channelCalls).toEqual([
      { method: 'list', id: 'g1' },
      { method: 'replace', id: 'g1', channelIds: ['ch-2', 'ch-3'] },
    ])
    await expect(ports.listUserGroupChannels('g1')).resolves.toEqual(['ch-2', 'ch-3'])

    groups.port.listGroupChannels = async () => {
      throw { kind: 'forbidden', status: 403, code: 'logicalmodel.forbidden', message: 'denied' }
    }
    await expect(ports.listUserGroupChannels('g1')).resolves.toBeNull()

    groups.port.replaceGroupChannels = async () => {
      throw { kind: 'forbidden', status: 403, code: 'logicalmodel.forbidden', message: 'denied' }
    }
    const failed = await ports.updateUserGroupChannels('g1', [])
    expect(failed).toEqual({ ok: false, kind: 'forbidden', message: 'denied' })
  })
})

describe('admin 适配器：login-logs 登录事件过滤与分页', () => {
  const entry = (
    id: string,
    action: string,
    createdAt: string,
    result: string,
    method: string,
    overrides: Partial<AuditEntry> = {},
  ): AuditEntry => ({
    id,
    actorUserId: 'u1',
    action,
    targetType: 'identity_session',
    targetId: '',
    summary: '',
    reason: '',
    requestId: '',
    traceId: '',
    snapshotUsername: '',
    snapshotDisplayName: '',
    snapshotAccount: '',
    metadata: {},
    createdAt,
    method,
    result,
    ip: '',
    userAgent: '',
    sessionRef: '',
    ...overrides,
  })

  const LOGIN_ACTIONS = [
    'identity.login_success',
    'identity.login_failure',
    'identity.oauth_login',
    'identity.logout',
    'identity.register',
  ] as const

  function fakeAudit(entries: AuditEntry[]) {
    const calls: Array<Record<string, unknown>> = []
    const port = {
      async list(query: { action?: string; limit?: number; offset?: number } = {}) {
        calls.push(query)
        // 模拟后端 audit 读轴：按 created_at DESC, id DESC 排序后再分页。
        const matching = entries
          .filter((item) => item.action === query.action)
          .slice()
          .sort(
            (left, right) =>
              Date.parse(right.createdAt) - Date.parse(left.createdAt) ||
              (right.id < left.id ? -1 : right.id > left.id ? 1 : 0),
          )
        const offset = query.offset ?? 0
        const limit = query.limit ?? 50
        return { entries: matching.slice(offset, offset + limit), total: matching.length }
      },
    } as unknown as Parameters<typeof createAdminCapabilityPorts>[2]
    return { port, calls }
  }

  const entries: AuditEntry[] = [
    entry('e1', 'identity.login_success', '2026-12-19T10:00:00Z', 'success', 'password'),
    entry('e2', 'identity.login_failure', '2026-12-19T10:01:00Z', 'failure', 'password'),
    entry('e3', 'identity.oauth_login', '2026-12-19T10:02:00Z', 'success', 'linuxdo'),
    entry('e4', 'identity.logout', '2026-12-19T10:03:00Z', 'success', 'session'),
    entry('e5', 'identity.register', '2026-12-19T10:04:00Z', 'success', 'password'),
    entry('e6', 'identity.login_success', '2026-12-19T10:05:00Z', 'success', 'password'),
    // 非登录治理事件：不能出现在 login-logs。
    entry('x1', 'user_group.update', '2026-12-19T10:06:00Z', 'success', 'session'),
    entry('x2', 'logical_model.update', '2026-12-19T10:07:00Z', 'success', 'session'),
  ]

  test('默认只查五个登录相关 action，合并按时间倒序并返回真实并集总数', async () => {
    const audit = fakeAudit(entries)
    const ports = createAdminCapabilityPorts(
      {} as never,
      {} as never,
      audit.port,
      fakeGroups().port,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      unusedWorkbench,
      fakeProtocol, {} as AdminPorts,
    )

    const page = await ports.listLoginLogs({ page: 1, pageSize: 2 })
    const queriedActions = audit.calls.map((call) => call.action).sort()
    expect(queriedActions).toEqual([...LOGIN_ACTIONS].sort())
    // 每个 action 都按 top-N 窗口读取（page*pageSize = 2），不是整页全量。
    for (const call of audit.calls) {
      expect(call.limit).toBe(2)
      expect(call.offset).toBe(0)
    }
    expect(page?.rows.map((row) => row.id)).toEqual(['e6', 'e5'])
    expect(page?.rows.some((row) => row.id === 'x1' || row.id === 'x2')).toBe(false)
    expect(page?.total).toBe(
      entries.filter((item) => (LOGIN_ACTIONS as readonly string[]).includes(item.action)).length,
    )
    expect(page?.page).toBe(1)
    // 行上的 kind/device/status 来自 audit 条目。
    expect(page?.rows[0]).toMatchObject({ kind: 'identity.login_success', status: 'success', device: 'password' })
  })

  test('条目上的 reason / IP / UA / 会话 / 追踪 / 快照三列原样透传到行；空串不造假', async () => {
    const rich = entry('r1', 'identity.login_success', '2026-12-19T10:31:00Z', 'success', 'password', {
      actorUserId: 'u-rich',
      summary: '',
      reason: 'password reset login',
      ip: '203.0.113.9',
      userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64)',
      sessionRef: 'sess-9f3c2',
      requestId: 'req-1001',
      traceId: 'trace-2002',
      snapshotUsername: 'alice',
      snapshotDisplayName: 'Alice Wang',
      snapshotAccount: 'alice@example.com',
    })
    const plain = entry('r2', 'identity.login_success', '2026-12-19T10:30:00Z', 'failure', 'password')
    const audit = fakeAudit([rich, plain])
    const ports = createAdminCapabilityPorts(
      {} as never,
      {} as never,
      audit.port,
      fakeGroups().port,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      unusedWorkbench,
      fakeProtocol, {} as AdminPorts,
    )

    const page = await ports.listLoginLogs({ action: 'identity.login_success' })
    expect(page?.rows).toHaveLength(2)
    // 非空投影字段完整透传。
    expect(page?.rows[0]).toMatchObject({
      id: 'r1',
      user: 'u-rich',
      status: 'success',
      device: 'password',
      kind: 'identity.login_success',
      reason: 'password reset login',
      ip: '203.0.113.9',
      userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64)',
      sessionRef: 'sess-9f3c2',
      requestId: 'req-1001',
      traceId: 'trace-2002',
      snapshotUsername: 'alice',
      snapshotDisplayName: 'Alice Wang',
      snapshotAccount: 'alice@example.com',
    })
    // 未记录字段保持空串，不填假值。
    expect(page?.rows[1]).toMatchObject({
      id: 'r2',
      reason: '',
      ip: '',
      userAgent: '',
      sessionRef: '',
      requestId: '',
      traceId: '',
      snapshotUsername: '',
      snapshotDisplayName: '',
      snapshotAccount: '',
    })
  })

  test('第二页合并切片正确；显式 action 时走单 action offset 分页', async () => {
    const audit = fakeAudit(entries)
    const ports = createAdminCapabilityPorts(
      {} as never,
      {} as never,
      audit.port,
      fakeGroups().port,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      unusedWorkbench,
      fakeProtocol, {} as AdminPorts,
    )

    const page2 = await ports.listLoginLogs({ page: 2, pageSize: 2 })
    expect(page2?.rows.map((row) => row.id)).toEqual(['e4', 'e3'])
    expect(page2?.total).toBe(6)
    for (const call of audit.calls) {
      expect(call.limit).toBe(4)
      expect(call.offset).toBe(0)
    }

    audit.calls.length = 0
    const onlyFailures = await ports.listLoginLogs({
      page: 2,
      pageSize: 1,
      action: 'identity.login_failure',
    })
    expect(audit.calls).toHaveLength(1)
    expect(audit.calls[0]).toEqual({
      action: 'identity.login_failure',
      limit: 1,
      offset: 1,
    })
    expect(onlyFailures?.total).toBe(1)
    expect(onlyFailures?.rows).toEqual([])
  })

  test('每 action 超过审计单页上限时按 offset 续读，不丢后续页', async () => {
    const many: AuditEntry[] = Array.from({ length: 130 }, (_, index) =>
      entry(
        `s-${String(130 - index).padStart(3, '0')}`,
        'identity.login_success',
        new Date(Date.UTC(2026, 11, 19, 0, 0, index)).toISOString(),
        'success',
        'password',
      ),
    )
    const audit = fakeAudit(many)
    const ports = createAdminCapabilityPorts(
      {} as never,
      {} as never,
      audit.port,
      fakeGroups().port,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      unusedWorkbench,
      fakeProtocol, {} as AdminPorts,
    )

    const page = await ports.listLoginLogs({ page: 6, pageSize: 20 })
    // 需要 120 条：先读 100，再按 offset=100 续读 20；其它 action 为空。
    const successCalls = audit.calls.filter((call) => call.action === 'identity.login_success')
    expect(successCalls).toEqual([
      expect.objectContaining({ limit: 100, offset: 0 }),
      expect.objectContaining({ limit: 20, offset: 100 }),
    ])
    expect(page?.rows).toHaveLength(20)
    expect(page?.rows[0]?.id).toBe('s-101')
    expect(page?.rows[19]?.id).toBe('s-120')
    expect(page?.total).toBe(130)
  })
})

describe('admin 适配器：调用日志筛选映射与导出', () => {
  function fakeChannel() {
    const listQueries: CallLogQuery[] = []
    const statsQueries: CallLogQuery[] = []
    const exportQueries: CallLogQuery[] = []
    const mediaCalls: string[] = []
    const analyticsQueries: (CallLogQuery | undefined)[] = []
    const mediaShouldFail = { value: false }
    const analyticsShouldFail = { value: false }
    const channelAdmin = {
      async listLogs(query: CallLogQuery) {
        listQueries.push(query)
        return {
          items: [
            {
              id: 'log-1',
              user_id: 'u1',
              trace_id: 't1',
              request_id: 'r1',
              channel_id: 'ch-1',
              task_id: 'task-1',
              provider_request_id: 'p1',
              capability: 'image',
              protocol: 'openai',
              model: 'm1',
              operation: 'text',
              method: 'POST',
              endpoint_path: '/v1/images',
              status: 'failed',
              http_status: 500,
              latency_ms: 120,
              error_summary: 'boom',
              created_at: '2026-12-19T10:00:00Z',
              media_resource_id: 'media-1',
              media_kind: 'image',
              media_name: 'poster.png',
            },
          ],
          total: 1,
          page: query.page ?? 1,
        }
      },
      async logStats(query: CallLogQuery) {
        statsQueries.push(query)
        return { total: 1, succeeded: 0, failed: 1, avg_latency_ms: 120 }
      },
      async exportLogsCsv(query: CallLogQuery) {
        exportQueries.push(query)
        return new Blob(['id\nlog-1'], { type: 'text/csv' })
      },
      async logDetail() {
        throw new Error('unused')
      },
      async logMedia(id: string) {
        mediaCalls.push(id)
        if (mediaShouldFail.value) throw new Error('boom')
        return new Blob(['media'], { type: 'image/png' })
      },
      async logAnalytics(query: CallLogQuery | undefined) {
        analyticsQueries.push(query)
        if (analyticsShouldFail.value) throw new Error('boom')
        return {
          from: '2026-11-22T00:00:00Z',
          to: '2026-12-22T00:00:00Z',
          kpi: {
            total: 10,
            succeeded: 8,
            failed: 2,
            success_rate: 0.8,
            avg_latency_ms: 120,
            p95_latency_ms: 320,
            unique_users: 3,
          },
          trend: [
            { day: '2026-12-21', requests: 4, succeeded: 3, failed: 1, success_rate: 0.75, avg_latency_ms: 110 },
          ],
          models: [
            { model: 'm1', capability: 'image', requests: 10, succeeded: 8, failed: 2, success_rate: 0.8, unique_users: 3, avg_latency_ms: 120, p50_latency_ms: 90, p95_latency_ms: 310 },
          ],
          users: [
            { user_id: 'u1', requests: 5, succeeded: 4, failed: 1, success_rate: 0.8, last_seen_at: '2026-12-21T10:00:00Z', top_models: ['m1'], user_display_name: 'Alice' },
          ],
          failures: [
            { model: 'm1', capability: 'image', error_summary: 'boom', error_type: 'upstream_error', count: 2, last_seen_at: '2026-12-21T10:00:00Z' },
          ],
        }
      },
    } as unknown as Parameters<typeof createAdminCapabilityPorts>[7]
    return { channelAdmin, listQueries, statsQueries, exportQueries, mediaCalls, analyticsQueries, mediaShouldFail, analyticsShouldFail }
  }

  const query = {
    page: 2,
    pageSize: 10,
    status: 'failed',
    model: 'm1',
    user: 'u1',
    channel: 'c1',
    capability: 'image',
    keyword: 'timeout',
    operation: 'text',
    from: '2026-12-19T00:00:00.000Z',
    to: '2026-12-19T23:59:59.000Z',
  }

  test('list / stats 将完整筛选透传为 CallLogQuery（含 from/to/keyword/page_size）', async () => {
    const fake = fakeChannel()
    const ports = createAdminCapabilityPorts(
      {} as never,
      {} as never,
      {} as never,
      fakeGroups().port,
      {} as never,
      {} as never,
      {} as never,
      fake.channelAdmin,
      {} as never,
      unusedWorkbench,
      fakeProtocol, {} as AdminPorts,
    )

    const page = await ports.listAnalyticsLogs(query)
    expect(fake.listQueries).toEqual([
      {
        page: 2,
        page_size: 10,
        status: 'failed',
        model: 'm1',
        user_id: 'u1',
        channel_id: 'c1',
        capability: 'image',
        keyword: 'timeout',
        operation: 'text',
        from: '2026-12-19T00:00:00.000Z',
        to: '2026-12-19T23:59:59.000Z',
      },
    ])
    expect(page?.rows[0]).toMatchObject({ id: 'log-1', model: 'm1', user: 'u1', status: 'failed', capability: 'image', traceId: 't1', requestId: 'r1' })
    expect(page?.total).toBe(1)
    expect(page?.page).toBe(2)

    const stats = await ports.getCallLogStats(query)
    expect(fake.statsQueries).toEqual(fake.listQueries)
    expect(stats).toEqual({ total: 1, succeeded: 0, failed: 1, avgLatencyMs: 120 })
  })

  test('export 透传当前筛选（不受当前页码限制，按后端单次上限 200 行导出）', async () => {
    const fake = fakeChannel()
    const ports = createAdminCapabilityPorts(
      {} as never,
      {} as never,
      {} as never,
      fakeGroups().port,
      {} as never,
      {} as never,
      {} as never,
      fake.channelAdmin,
      {} as never,
      unusedWorkbench,
      fakeProtocol, {} as AdminPorts,
    )

    const blob = await ports.exportCallLogsCsv(query)
    expect(blob).not.toBeNull()
    expect(fake.exportQueries).toEqual([
      {
        page: 1,
        page_size: 200,
        status: 'failed',
        model: 'm1',
        user_id: 'u1',
        channel_id: 'c1',
        capability: 'image',
        keyword: 'timeout',
        operation: 'text',
        from: '2026-12-19T00:00:00.000Z',
        to: '2026-12-19T23:59:59.000Z',
      },
    ])
  })

  test('readCallLogMedia 回传媒体 Blob；失败归一 null，日志行映射携带 media 字段', async () => {
    const fake = fakeChannel()
    const ports = createAdminCapabilityPorts(
      {} as never,
      {} as never,
      {} as never,
      fakeGroups().port,
      {} as never,
      {} as never,
      {} as never,
      fake.channelAdmin,
      {} as never,
      unusedWorkbench,
      fakeProtocol, {} as AdminPorts,
    )

    const blob = await ports.readCallLogMedia('log-1')
    expect(blob).toBeInstanceOf(Blob)
    expect(fake.mediaCalls).toEqual(['log-1'])

    const page = await ports.listAnalyticsLogs(query)
    expect(page?.rows[0]).toMatchObject({
      mediaResourceId: 'media-1',
      mediaKind: 'image',
      mediaName: 'poster.png',
    })

    fake.mediaShouldFail.value = true
    const failed = await ports.readCallLogMedia('log-1')
    expect(failed).toBeNull()
  })

  test('getAnalyticsOverview 映射分析聚合 DTO 为域投影；失败归一 null', async () => {
    const fake = fakeChannel()
    const ports = createAdminCapabilityPorts(
      {} as never,
      {} as never,
      {} as never,
      fakeGroups().port,
      {} as never,
      {} as never,
      {} as never,
      fake.channelAdmin,
      {} as never,
      unusedWorkbench,
      fakeProtocol, {} as AdminPorts,
    )

    const overview = await ports.getAnalyticsOverview()
    expect(overview).toEqual({
      from: '2026-11-22T00:00:00Z',
      to: '2026-12-22T00:00:00Z',
      kpi: {
        total: 10,
        succeeded: 8,
        failed: 2,
        successRate: 0.8,
        avgLatencyMs: 120,
        p95LatencyMs: 320,
        uniqueUsers: 3,
      },
      trend: [
        { day: '2026-12-21', requests: 4, succeeded: 3, failed: 1, successRate: 0.75, avgLatencyMs: 110 },
      ],
      models: [
        { model: 'm1', capability: 'image', requests: 10, succeeded: 8, failed: 2, successRate: 0.8, uniqueUsers: 3, avgLatencyMs: 120, p50LatencyMs: 90, p95LatencyMs: 310 },
      ],
      users: [
        { userId: 'u1', requests: 5, succeeded: 4, failed: 1, successRate: 0.8, lastSeenAt: '2026-12-21T10:00:00Z', topModels: ['m1'], userDisplayName: 'Alice' },
      ],
      failures: [
        { model: 'm1', capability: 'image', errorSummary: 'boom', errorType: 'upstream_error', count: 2, lastSeenAt: '2026-12-21T10:00:00Z' },
      ],
    })
    // 分析聚合缺省最近 30 天：不传任何筛选键（参数为 undefined）。
    expect(fake.analyticsQueries).toEqual([undefined])

    fake.analyticsShouldFail.value = true
    const nullOverview = await ports.getAnalyticsOverview()
    expect(nullOverview).toBeNull()
  })
})

describe('admin 适配器：URL 转存恢复映射', () => {
  const BOOM = { kind: 'forbidden', status: 403, code: 'channeladmin.forbidden', message: 'denied' }

  function fakeRecovery() {
    const urlCalls: Array<{ logId: string; body: CallLogUrlRecoveryRequestDTO }> = []
    const shouldFail = { value: false }
    const channelAdmin = {
      async recoverUrl(logId: string, body: CallLogUrlRecoveryRequestDTO) {
        urlCalls.push({ logId, body })
        if (shouldFail.value) throw BOOM
        return {
          log_id: 'log-1',
          task_id: 'task-1',
          order_id: 'order-1',
          status: 'replayed',
          replayed: true,
        }
      },
    } as unknown as Parameters<typeof createAdminCapabilityPorts>[7]
    return { channelAdmin, urlCalls, shouldFail }
  }

  function portsWith(fake: { channelAdmin: unknown }) {
    return createAdminCapabilityPorts(
      {} as never,
      {} as never,
      {} as never,
      fakeGroups().port,
      {} as never,
      {} as never,
      {} as never,
      fake.channelAdmin as never,
      {} as never,
      unusedWorkbench,
      fakeProtocol, {} as AdminPorts,
    )
  }

  test('recoverCallLogUrl 映射 wire 请求体与回执投影；可选字段省略不下发', async () => {
    const fake = fakeRecovery()
    const ports = portsWith(fake)
    const draft: CallLogUrlRecoveryDraft = {
      logId: 'log-1',
      url: 'https://cdn.example.com/media/poster.png',
      providerRequestId: 'p1',
      decision: 'restore_charge',
      amountMicrocredits: 120,
      reason: '上游媒体丢失，按 URL 转存',
      idempotencyKey: 'idem-1',
    }

    const receipt = await ports.recoverCallLogUrl(draft)
    expect(receipt).toEqual({
      logId: 'log-1',
      taskId: 'task-1',
      orderId: 'order-1',
      status: 'replayed',
      replayed: true,
    })
    expect(fake.urlCalls).toEqual([
      {
        logId: 'log-1',
        body: {
          url: 'https://cdn.example.com/media/poster.png',
          provider_request_id: 'p1',
          decision: 'restore_charge',
          amount_microcredits: 120,
          reason: '上游媒体丢失，按 URL 转存',
          idempotency_key: 'idem-1',
        },
      },
    ])
  })

  test('waive 不下发金额；空可选字段省略，回执投影缺省字段不伪造', async () => {
    const fake = fakeRecovery()
    const ports = portsWith(fake)
    const draft: CallLogUrlRecoveryDraft = {
      logId: 'log-2',
      url: 'https://cdn.example.com/media/clip.mp4',
      decision: 'waive',
      amountMicrocredits: 0,
      reason: '免款重排',
    }

    const receipt = await ports.recoverCallLogUrl(draft)
    expect(receipt).toEqual({
      logId: 'log-1',
      taskId: 'task-1',
      orderId: 'order-1',
      status: 'replayed',
      replayed: true,
    })
    expect(fake.urlCalls).toEqual([
      {
        logId: 'log-2',
        body: {
          url: 'https://cdn.example.com/media/clip.mp4',
          decision: 'waive',
          reason: '免款重排',
        },
      },
    ])
  })

  test('分类化失败 / 链路未接通归一 null，不伪造成功回执', async () => {
    const fake = fakeRecovery()
    const ports = portsWith(fake)
    const draft: CallLogUrlRecoveryDraft = {
      logId: 'log-1',
      url: 'https://cdn.example.com/media/poster.png',
      decision: 'waive',
      amountMicrocredits: 0,
      reason: '免款重排',
    }

    fake.shouldFail.value = true
    expect(await ports.recoverCallLogUrl(draft)).toBeNull()

    // 能力包未实现该方法：探测失败同样归一 null。
    const missing = portsWith({ channelAdmin: {} })
    expect(await missing.recoverCallLogUrl(draft)).toBeNull()
  })
})

describe('admin 适配器：邮件日志观测字段', () => {
  test('listEmailLogs 映射 stage / durationMs / smtpHost，并保留既有列', async () => {
    let receivedQuery: unknown
    const mail: MailAdminPort = {
      async getConfig() {
        return null
      },
      async saveConfig() {
        throw new Error('unused')
      },
      async sendTestEmail() {
        return { sent: true }
      },
      async listLogs(query) {
        receivedQuery = query
        return {
          logs: [
            {
              id: 'log-1',
              userId: 'u1',
              toAddress: 'alice@example.com',
              template: 'verify_email',
              purpose: 'verify_email',
              subject: 'your code',
              status: 'failed',
              error: 'smtp: 535',
              stage: 'auth',
              reason: 'smtp: 535',
              durationMs: 42,
              smtpHost: 'smtp.example.com',
              createdAt: '2026-12-19T10:00:00Z',
            },
          ],
          total: 1,
          page: 1,
          pageSize: 20,
          last24h: { failed: 1 },
        }
      },
    }
    const fallback = {} as AdminPorts
    const ports = createAdminCapabilityPorts(
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      mail,
      {} as never,
      {} as never,
      unusedWorkbench,
      fakeProtocol, fallback,
    )

    const page = await ports.listEmailLogs()
    expect(receivedQuery).toEqual({
      keyword: '',
      purpose: '',
      status: '',
      from: '',
      to: '',
      page: 1,
      pageSize: 20,
    })
    expect(page).toEqual({
      rows: [
        {
          id: 'log-1',
          recipient: 'alice@example.com',
          kind: 'verify_email',
          status: 'failed',
          subject: 'your code',
          reason: 'smtp: 535',
          time: '2026-12-19T10:00:00Z',
          error: 'smtp: 535',
          stage: 'auth',
          durationMs: 42,
          smtpHost: 'smtp.example.com',
        },
      ],
      total: 1,
      page: 1,
      pageSize: 20,
      stats: { failed: 1 },
    })
  })
})

describe('admin 适配器：auto_refund_enabled 标量设置', () => {
  test('读轴回显 bool 与真实 revision；保存下发标量 bool 并透传 expectedRevision', async () => {
    const store = new Map<string, StoredRow>([['auto_refund_enabled', { value: false, revision: 3 }]])
    const { port, setCalls } = fakePolicySettings(store)
    const ports = makePorts(port, {} as never)

    await expect(ports.getPolicySetting('auto_refund_enabled')).resolves.toEqual({
      autoRefundEnabled: false,
      revision: 3,
    })
    await expect(
      ports.savePolicySetting('auto_refund_enabled', { autoRefundEnabled: true }, 3),
    ).resolves.toEqual({ ok: true, key: 'auto_refund_enabled', revision: 4 })
    expect(setCalls).toEqual([{ key: 'auto_refund_enabled', value: true, expectedRevision: 3 }])
  })
})

describe('admin 适配器：推广返佣设置多键投影（affiliate.*）', () => {
  const SETTINGS: Array<[string, StoredRow]> = [
    ['affiliate.enabled', { value: true, revision: 2 }],
    ['affiliate.mode', { value: 'assigned', revision: 5 }],
    ['affiliate.rate_bps', { value: 1250, revision: 4 }],
  ]

  test('读轴逐键读取并保留真实 revision；表单行只含域字段与 revisionByKey', async () => {
    const { port } = fakePolicySettings(new Map(SETTINGS))
    const ports = makePorts(port, {} as never)

    await expect(ports.getPolicySetting('referral-settings')).resolves.toEqual({
      affiliateEnabled: true,
      affiliateMode: 'assigned',
      affiliateRateBps: 1250,
      revisionByKey: {
        'affiliate.enabled': 2,
        'affiliate.mode': 5,
        'affiliate.rate_bps': 4,
      },
    })
  })

  test('缺行按 fail-closed 展示（disabled / all / rate 留空），不伪造返佣比例', async () => {
    const { port } = fakePolicySettings(new Map())
    const ports = makePorts(port, {} as never)

    await expect(ports.getPolicySetting('referral-settings')).resolves.toEqual({
      affiliateEnabled: false,
      affiliateMode: 'all',
      affiliateRateBps: null,
      revisionByKey: {},
    })
  })

  test('保存逐键带读到的 expectedRevision 做 CAS；回执 revision 取各键最大值', async () => {
    const { port, setCalls } = fakePolicySettings(new Map(SETTINGS))
    const ports = makePorts(port, {} as never)

    const saved = await ports.savePolicySetting(
      'referral-settings',
      { affiliateEnabled: false, affiliateMode: 'all', affiliateRateBps: 2000 },
      { 'affiliate.enabled': 2, 'affiliate.mode': 5, 'affiliate.rate_bps': 4 },
    )
    expect(saved).toEqual({ ok: true, key: 'referral-settings', revision: 6 })
    expect(setCalls).toEqual([
      { key: 'affiliate.enabled', value: false, expectedRevision: 2 },
      { key: 'affiliate.mode', value: 'all', expectedRevision: 5 },
      { key: 'affiliate.rate_bps', value: 2000, expectedRevision: 4 },
    ])
  })

  test('任一键冲突即分类失败并标明键名，不伪造成功', async () => {
    const { port } = fakePolicySettings(new Map(SETTINGS))
    const ports = makePorts(port, {} as never)

    const saved = await ports.savePolicySetting(
      'referral-settings',
      { affiliateEnabled: true, affiliateMode: 'all', affiliateRateBps: 1250 },
      { 'affiliate.enabled': 2, 'affiliate.mode': 1, 'affiliate.rate_bps': 4 },
    )
    expect(saved).toEqual({
      ok: false,
      kind: 'conflict',
      message: 'affiliate.mode: revision conflict',
    })
  })

  test('费率缺失或非数值时本地拒绝，不发任何设置写入', async () => {
    const { port, setCalls } = fakePolicySettings(new Map(SETTINGS))
    const ports = makePorts(port, {} as never)

    const saved = await ports.savePolicySetting(
      'referral-settings',
      { affiliateEnabled: true, affiliateMode: 'all', affiliateRateBps: null },
      {},
    )
    expect(saved).toEqual({
      ok: false,
      kind: 'invalid',
      message: 'affiliate.rate_bps: must be a number',
    })
    expect(setCalls).toEqual([])
  })
})

describe('admin 适配器：渠道健康读轴', () => {
  const HEALTH_ROWS: AdminChannelHealthDTO[] = [
    {
      channel_id: 'c1',
      channel_name: 'Primary',
      enabled: true,
      calls_24h: 5,
      success_24h: 4,
      failure_24h: 1,
      calls_7d: 20,
      success_7d: 18,
      failure_7d: 2,
      last_failure_at: '2026-12-20T10:00:00Z',
      recent_failures: [
        {
          model_key: 'm1',
          failure_code: 'timeout',
          summary: 'upstream timeout',
          created_at: '2026-12-20T10:00:00Z',
        },
      ],
    },
    {
      channel_id: 'c2',
      channel_name: 'Idle',
      enabled: false,
      calls_24h: 0,
      success_24h: 0,
      failure_24h: 0,
      calls_7d: 0,
      success_7d: 0,
      failure_7d: 0,
      last_failure_at: '0001-01-01T00:00:00Z',
      recent_failures: [],
    },
  ]

  function healthPorts(list: () => Promise<AdminChannelHealthDTO[]>) {
    const channelAdmin = {
      listChannelHealth: list,
    } as unknown as Parameters<typeof createAdminCapabilityPorts>[7]
    return createAdminCapabilityPorts(
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      channelAdmin,
      {} as never,
      unusedWorkbench,
      fakeProtocol, {} as AdminPorts,
    )
  }

  test('listChannelHealth 映射读时聚合字段与近期失败；零值时间归一为空串', async () => {
    const ports = healthPorts(async () => HEALTH_ROWS)
    await expect(ports.listChannelHealth()).resolves.toEqual([
      {
        channelId: 'c1',
        channelName: 'Primary',
        enabled: true,
        calls24h: 5,
        success24h: 4,
        failure24h: 1,
        calls7d: 20,
        success7d: 18,
        failure7d: 2,
        lastFailureAt: '2026-12-20T10:00:00Z',
        recentFailures: [
          {
            modelKey: 'm1',
            failureCode: 'timeout',
            summary: 'upstream timeout',
            createdAt: '2026-12-20T10:00:00Z',
          },
        ],
      },
      {
        channelId: 'c2',
        channelName: 'Idle',
        enabled: false,
        calls24h: 0,
        success24h: 0,
        failure24h: 0,
        calls7d: 0,
        success7d: 0,
        failure7d: 0,
        lastFailureAt: '',
        recentFailures: [],
      },
    ])
  })

  test('健康读轴失败返回 null（由 UI 如实展示不可用），不造假健康数据', async () => {
    const ports = healthPorts(async () => {
      throw { kind: 'forbidden', status: 403, code: 'channeladmin.forbidden', message: 'denied' }
    })
    await expect(ports.listChannelHealth()).resolves.toBeNull()
  })
})

describe('admin 适配器：逐模型健康读轴', () => {
  const FULL_ROW: AdminChannelModelHealthDTO = {
    channel_id: 'c1',
    channel_name: 'Primary',
    model_key: 'gpt-4o',
    requests_24h: 10,
    succeeded_24h: 8,
    failed_24h: 2,
    success_rate_24h: 0.8,
    requests_7d: 70,
    succeeded_7d: 60,
    failed_7d: 10,
    success_rate_7d: 0.857,
    p95_latency_ms_24h: 1234,
    recent_results: [true, false, true],
    last_error_code: 'timeout',
    last_failed_at: '2026-12-20T10:00:00Z',
    last_called_at: '2026-12-21T08:00:00Z',
  }

  function modelHealthPorts(
    list: (channelId?: string) => Promise<AdminChannelModelHealthDTO[]>,
  ) {
    const calledWith: Array<string | undefined> = []
    const channelAdmin = {
      async listChannelModelHealth(channelId?: string) {
        calledWith.push(channelId)
        return list(channelId)
      },
    } as unknown as Parameters<typeof createAdminCapabilityPorts>[7]
    const ports = createAdminCapabilityPorts(
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      channelAdmin,
      {} as never,
      unusedWorkbench,
      fakeProtocol, {} as AdminPorts,
    )
    return { ports, calledWith }
  }

  test('listChannelModelHealth 翻译读时聚合字段并透传 channelId', async () => {
    const { ports, calledWith } = modelHealthPorts(async () => [FULL_ROW])
    await expect(ports.listChannelModelHealth('c1')).resolves.toEqual([
      {
        channelId: 'c1',
        channelName: 'Primary',
        modelKey: 'gpt-4o',
        requests24h: 10,
        succeeded24h: 8,
        failed24h: 2,
        successRate24h: 0.8,
        requests7d: 70,
        succeeded7d: 60,
        failed7d: 10,
        successRate7d: 0.857,
        p95LatencyMs24h: 1234,
        recentResults: [true, false, true],
        lastErrorCode: 'timeout',
        lastFailedAt: '2026-12-20T10:00:00Z',
        lastCalledAt: '2026-12-21T08:00:00Z',
      },
    ])
    expect(calledWith).toEqual(['c1'])
    // 不传 channelId：原样透传 undefined（读全部渠道）。
    await ports.listChannelModelHealth()
    expect(calledWith).toEqual(['c1', undefined])
  })

  test('optional 字段归一：成功率 null/undefined→null，recent_results→[]，可选字符串→空串', async () => {
    const sparse = {
      channel_id: 'c2',
      channel_name: 'Idle',
      model_key: 'm-idle',
      requests_24h: 0,
      succeeded_24h: 0,
      failed_24h: 0,
      success_rate_24h: null,
      requests_7d: 0,
      succeeded_7d: 0,
      failed_7d: 0,
      success_rate_7d: undefined,
      p95_latency_ms_24h: 0,
      // recent_results / last_error_code / last_failed_at / last_called_at 全部缺省。
    } as unknown as AdminChannelModelHealthDTO
    const { ports } = modelHealthPorts(async () => [sparse])
    const rows = await ports.listChannelModelHealth()
    expect(rows?.[0]).toEqual({
      channelId: 'c2',
      channelName: 'Idle',
      modelKey: 'm-idle',
      requests24h: 0,
      succeeded24h: 0,
      failed24h: 0,
      successRate24h: null,
      requests7d: 0,
      succeeded7d: 0,
      failed7d: 0,
      successRate7d: null,
      p95LatencyMs24h: 0,
      recentResults: [],
      lastErrorCode: '',
      lastFailedAt: '',
      lastCalledAt: '',
    })
  })

  test('健康读轴失败返回 null（由 UI 如实展示不可用），不造假健康数据', async () => {
    const { ports } = modelHealthPorts(async () => {
      throw { kind: 'forbidden', status: 403, code: 'channeladmin.forbidden', message: 'denied' }
    })
    await expect(ports.listChannelModelHealth()).resolves.toBeNull()
  })
})

describe('admin 适配器：workbench 管理员工具目录', () => {
  function tool(overrides: Partial<WorkbenchToolDTO>): WorkbenchToolDTO {
    return {
      id: 't1',
      kind: 'image',
      name: 'Tool',
      sort_order: 0,
      capability_json: '{}',
      enabled: true,
      version: 1,
      created_at: '2026-12-20T00:00:00Z',
      updated_at: '2026-12-20T00:00:00Z',
      ...overrides,
    }
  }

  function workbenchPorts(list: () => Promise<WorkbenchToolDTO[]>) {
    const workbench = { listAdminTools: list }
    return createAdminCapabilityPorts(
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      workbench,
      fakeProtocol, {} as AdminPorts,
    )
  }

  test('listWorkbenchTools 映射管理员全量目录（含 disabled）为 AdminRow', async () => {
    const ports = workbenchPorts(async () => [
      tool({ id: 't1', name: 'Image Cutout', kind: 'image', enabled: true }),
      tool({
        id: 't2',
        name: 'Video Cleanup',
        kind: 'video',
        enabled: false,
        updated_at: '2026-12-20T01:00:00Z',
      }),
    ])
    await expect(ports.listWorkbenchTools()).resolves.toEqual({
      rows: [
        { id: 't1', name: 'Image Cutout', kind: 'image', status: 'enabled', time: '2026-12-20T00:00:00Z' },
        { id: 't2', name: 'Video Cleanup', kind: 'video', status: 'disabled', time: '2026-12-20T01:00:00Z' },
      ],
      total: 2,
      page: 1,
    })
  })

  test('管理员目录 403 分类错误向上抛出（取数 hook 落 unavailable），不伪造空目录', async () => {
    const denied = { kind: 'denied', status: 403, code: 'workbench.denied', message: 'denied' }
    const ports = workbenchPorts(async () => {
      throw denied
    })
    await expect(ports.listWorkbenchTools()).rejects.toMatchObject(denied)
  })
})

describe('admin 适配器：逻辑模型目录只读投影', () => {
  const model = (overrides: Partial<AdminModelDTO> = {}): AdminModelDTO => ({
    id: 'lm-1',
    code: 'gpt-x',
    name: 'GPT X',
    capability: 'chat',
    enabled: true,
    sort_order: 0,
    revision_sequence: 7,
    active_revision_id: 'rev-7',
    unit_price_microcredits: 0,
    route_available: true,
    updated_at: '2026-12-20T10:00:00Z',
    ...overrides,
  })

  /** 渠道目录 stub：本轴列表不再读取渠道目录；计数器用于断言「未二次读详情 / 目录」。 */
  function portsWithChannelStub(groups: AdminGroupsPort, channelStub: { listChannelModels: () => unknown }) {
    const fallback = {} as AdminPorts
    return createAdminCapabilityPorts(
      fakePolicySettings(new Map()).port,
      {} as never,
      {} as never,
      groups,
      {} as never,
      {} as never,
      {} as never,
      channelStub as never,
      {} as never,
      unusedWorkbench,
      fakeProtocol,
      fallback,
    )
  }

  test('listLogicalModels 透传 wire 真实字段，不二次读渠道目录、不产出 protocolId', async () => {
    const groups = fakeGroups([
      model({
        id: 'lm-1',
        enabled: true,
        revision_sequence: 7,
        updated_at: '2026-12-20T10:00:00Z',
        route_available: false,
        icon: 'sparkles',
        description: '旗舰对话模型',
        sort_order: 2,
        unit_price_microcredits: 120,
        capability_spec: { operations: ['chat'] },
        routes: [{
          route_id: 'rt-1',
          channel_model_id: 'cm-1',
          channel_id: 'ch-1',
          enabled: true,
          priority: 3,
          weight: 9,
          channel_enabled: true,
          channel_model_enabled: true,
          capability_conflict: false,
          reason: '',
        }],
      }),
      model({ id: 'lm-2', enabled: false, revision_sequence: 3, route_available: false, updated_at: '2026-12-19T09:00:00Z' }),
      model({ id: 'lm-3', enabled: false, revision_sequence: 1, route_available: false, updated_at: '2026-12-18T09:00:00Z', active_revision_id: undefined, capability_spec: undefined }),
    ])
    let channelCalls = 0
    const ports = portsWithChannelStub(groups.port, { listChannelModels: async () => { channelCalls += 1; return [] } })

    await expect(ports.listLogicalModels()).resolves.toEqual({
      rows: [
        {
          id: 'lm-1',
          name: 'GPT X',
          code: 'gpt-x',
          capability: 'chat',
          status: 'enabled',
          icon: 'sparkles',
          description: '旗舰对话模型',
          sortOrder: 2,
          pricePolicy: '',
          billingMode: '',
          unitPriceMicrocredits: 120,
          activeRevisionId: 'rev-7',
          capabilitySpec: { operations: ['chat'] },
          routeAvailable: false,
          routeError: '',
          capabilitySourceError: '',
          routeViews: [{
            routeId: 'rt-1',
            channelModelId: 'cm-1',
            channelId: 'ch-1',
            enabled: true,
            priority: 3,
            weight: 9,
            channelEnabled: true,
            channelModelEnabled: true,
            capabilityConflict: false,
            reason: '',
          }],
          revision: 7,
          time: '2026-12-20T10:00:00Z',
        },
        {
          id: 'lm-2',
          name: 'GPT X',
          code: 'gpt-x',
          capability: 'chat',
          status: 'disabled',
          icon: '',
          description: '',
          sortOrder: 0,
          pricePolicy: '',
          billingMode: '',
          unitPriceMicrocredits: 0,
          activeRevisionId: 'rev-7',
          capabilitySpec: null,
          routeAvailable: false,
          routeError: '',
          capabilitySourceError: '',
          routeViews: [] as Record<string, unknown>[],
          revision: 3,
          time: '2026-12-19T09:00:00Z',
        },
        {
          id: 'lm-3',
          name: 'GPT X',
          code: 'gpt-x',
          capability: 'chat',
          status: 'disabled',
          icon: '',
          description: '',
          sortOrder: 0,
          pricePolicy: '',
          billingMode: '',
          unitPriceMicrocredits: 0,
          activeRevisionId: '',
          capabilitySpec: null,
          routeAvailable: false,
          routeError: '',
          capabilitySourceError: '',
          routeViews: [] as Record<string, unknown>[],
          revision: 1,
          time: '2026-12-18T09:00:00Z',
        },
      ],
      total: 3,
      page: 1,
    } as unknown as AdminListPage<AdminRow>)
    // 列表只走 groups.listModels：渠道目录 stub 未被调用，且不产出 protocolId。
    expect(channelCalls).toBe(0)
    expect(groups.calls).toEqual([])
    expect(groups.channelCalls).toEqual([])
  })

  test('listLogicalModels 不依赖渠道目录：渠道 stub 抛错时模型目录仍原样返回', async () => {
    const groups = fakeGroups([model({ id: 'lm-1' })])
    const ports = portsWithChannelStub(groups.port, { listChannelModels: async () => { throw { kind: 'unavailable', message: 'down' } } })

    const page = await ports.listLogicalModels()
    expect(page?.rows[0]).not.toHaveProperty('protocolId')
    expect(page?.total).toBe(1)
  })

  test('listLogicalModels 读取失败时异常向上抛出（由取数 hook 落 unavailable），不伪造空目录', async () => {
    const groups = fakeGroups()
    groups.port.listModels = async () => {
      throw { kind: 'forbidden', status: 403, code: 'logicalmodel.forbidden', message: 'denied' }
    }
    const ports = makePorts(fakePolicySettings(new Map()).port, groups.port)

    await expect(ports.listLogicalModels()).rejects.toMatchObject({ kind: 'forbidden' })
  })
})

describe('admin 适配器：逻辑模型写轴与详情读轴', () => {
  const DETAIL_DTO = {
    model: {
      id: 'lm-1',
      code: 'gpt-x',
      name: 'GPT X',
      capability: 'chat',
      enabled: true,
      sort_order: 2,
      revision_sequence: 4,
      active_revision_id: 'rev-4',
      unit_price_microcredits: 100,
      input_token_price_microcredits: 200,
      output_token_price_microcredits: 300,
      cached_token_price_microcredits: 40,
      cache_write_token_price_microcredits: 20,
      updated_at: '2026-12-20T10:00:00Z',
    },
    revision: {
      id: 'rev-4',
      version: 4,
      capability_spec: { maxTokens: 8192 },
      default_options: { temperature: 0.7 },
    },
    routes: [
      {
        route_id: 'route-1',
        channel_model_id: 'cm-1',
        channel_id: 'ch-1',
        enabled: true,
        priority: 5,
        weight: 9,
        channel_enabled: true,
        channel_model_enabled: true,
        capability_conflict: false,
        reason: '',
      },
    ],
    route_available: true,
    route_error: '',
    capability_source_error: '',
    price_skus: [
      {
        id: 'sku-1',
        code: 'base',
        name: '基础档',
        selector_key: 'plan',
        selector: { plan: 'free' },
        billing_mode: 'per_call',
        unit_price_microcredits: 100,
        input_token_price_microcredits: 200,
        output_token_price_microcredits: 300,
        cached_token_price_microcredits: 40,
        priority: 1,
        enabled: true,
      },
    ],
  } as unknown as AdminLogicalModelDetailDTO

  test('getLogicalModelDetail 把 snake_case 翻译为域形状（revision / routes / priceSkus）', async () => {
    const groups = fakeGroups()
    groups.setDetail(DETAIL_DTO)
    const ports = makePorts(fakePolicySettings(new Map()).port, groups.port)

    await expect(ports.getLogicalModelDetail('lm-1')).resolves.toEqual({
      model: {
        id: 'lm-1',
        code: 'gpt-x',
        name: 'GPT X',
        icon: '',
        description: '',
        capability: 'chat',
        enabled: true,
        sortOrder: 2,
        pricePolicy: '',
        billingMode: '',
        unitPriceMicrocredits: 100,
        inputTokenPriceMicrocredits: 200,
        outputTokenPriceMicrocredits: 300,
        cachedTokenPriceMicrocredits: 40,
        cacheWriteTokenPriceMicrocredits: 20,
        revisionSequence: 4,
        activeRevisionId: 'rev-4',
        updatedAt: '2026-12-20T10:00:00Z',
      },
      revision: {
        id: 'rev-4',
        version: 4,
        capabilitySpec: { maxTokens: 8192 },
        defaultOptions: { temperature: 0.7 },
      },
      routeAvailable: true,
      routeError: '',
      capabilitySourceError: '',
      routes: [
        {
          id: 'route-1',
          revisionId: 'rev-4',
          channelModelId: 'cm-1',
          channelId: 'ch-1',
          enabled: true,
          priority: 5,
          weight: 9,
          channelEnabled: true,
          channelModelEnabled: true,
          capabilityConflict: false,
          reason: '',
        },
      ],
      priceSkus: [
        {
          id: 'sku-1',
          code: 'base',
          name: '基础档',
          selectorKey: 'plan',
          selector: { plan: 'free' },
          billingMode: 'per_call',
          unitPrice: 100,
          inputPrice: 200,
          outputPrice: 300,
          cachedPrice: 40,
          priority: 1,
          enabled: true,
        },
      ],
    })
    expect(groups.writeCalls).toEqual([{ method: 'getAdminModelDetail', id: 'lm-1' }])
  })

  test('缺 revision / 缺集合时详情视图给 undefined / 空数组，不伪造内容', async () => {
    const groups = fakeGroups()
    groups.setDetail({
      model: {
        id: 'lm-2',
        code: 'bare',
        name: 'Bare',
        capability: 'text',
        enabled: false,
        sort_order: 0,
        revision_sequence: 0,
        active_revision_id: '',
        unit_price_microcredits: 0,
        input_token_price_microcredits: 0,
        output_token_price_microcredits: 0,
        cached_token_price_microcredits: 0,
        cache_write_token_price_microcredits: 0,
        updated_at: '2026-12-19T00:00:00Z',
      },
    } as unknown as AdminLogicalModelDetailDTO)
    const ports = makePorts(fakePolicySettings(new Map()).port, groups.port)

    const view = await ports.getLogicalModelDetail('lm-2')
    expect(view?.revision).toBeUndefined()
    expect(view?.routes).toEqual([])
    expect(view?.priceSkus).toEqual([])
  })

  test('详情读轴失败原样抛出（由取数 hook 落 unavailable），不伪造空详情', async () => {
    const groups = fakeGroups()
    groups.port.getAdminModelDetail = async () => {
      throw { kind: 'forbidden', status: 403, code: 'logicalmodel.forbidden', message: 'denied' }
    }
    const ports = makePorts(fakePolicySettings(new Map()).port, groups.port)
    await expect(ports.getLogicalModelDetail('lm-1')).rejects.toMatchObject({ kind: 'forbidden' })
  })

  test('写方法薄转发草稿并返回实体 id 回执；分类错误归一为 AdminWriteResult', async () => {
    const groups = fakeGroups()
    const ports = makePorts(fakePolicySettings(new Map()).port, groups.port)

    await expect(ports.createLogicalModel(LOGICAL_DRAFT)).resolves.toEqual({
      ok: true,
      key: 'lm-created',
      revision: null,
    })
    await expect(ports.updateLogicalModel('lm-1', LOGICAL_DRAFT)).resolves.toEqual({
      ok: true,
      key: 'lm-1',
      revision: null,
    })
    await expect(ports.archiveLogicalModel('lm-1')).resolves.toEqual({
      ok: true,
      key: 'lm-1',
      revision: null,
    })
    await expect(ports.publishLogicalRevision('lm-1', REVISION_DRAFT)).resolves.toEqual({
      ok: true,
      key: 'rev-created',
      revision: null,
    })
    await expect(ports.saveLogicalRoute(ROUTE_DRAFT)).resolves.toEqual({
      ok: true,
      key: 'route-created',
      revision: null,
    })
    await expect(ports.deleteLogicalRoute('route-1')).resolves.toEqual({
      ok: true,
      key: 'route-1',
      revision: null,
    })
    await expect(ports.saveLogicalPriceSKU(SKU_DRAFT)).resolves.toEqual({
      ok: true,
      key: 'sku-created',
      revision: null,
    })
    await expect(ports.deleteLogicalPriceSKU('sku-1')).resolves.toEqual({
      ok: true,
      key: 'sku-1',
      revision: null,
    })

    // 草稿原样转发，无字段遗漏 / 重排 / 默认值。
    expect(groups.writeCalls).toEqual([
      { method: 'createModel', input: LOGICAL_DRAFT },
      { method: 'updateModel', id: 'lm-1', input: LOGICAL_DRAFT },
      { method: 'archiveModel', id: 'lm-1' },
      { method: 'publishRevision', id: 'lm-1', input: REVISION_DRAFT },
      { method: 'saveRoute', input: ROUTE_DRAFT },
      { method: 'deleteRoute', id: 'route-1' },
      { method: 'savePriceSKU', input: SKU_DRAFT },
      { method: 'deletePriceSKU', id: 'sku-1' },
    ])

    groups.port.createModel = async () => {
      throw { kind: 'forbidden', status: 403, code: 'logicalmodel.forbidden', message: 'denied' }
    }
    await expect(ports.createLogicalModel(LOGICAL_DRAFT)).resolves.toEqual({
      ok: false,
      kind: 'forbidden',
      message: 'denied',
    })
  })
})

describe('admin 适配器：协议目录只读轴', () => {
  const row: ProtocolMetadataDTO = {
    id: 'acme.video.v1',
    version: '1',
    name: 'Acme Video',
    vendor: 'acme',
    categories: ['video'],
    scopes: ['admin.system-channel'],
    enabled: true,
    capabilities: { quality: { control: 'select', kind: 'quality', values: ['high'] } },
  }

  test('listProtocols 原样薄转发查询与目录行（含 capabilities），失败原样抛出', async () => {
    const queries: unknown[] = []
    const protocol: ProtocolCatalogPort = {
      async listProtocols(query) {
        queries.push(query)
        return [row]
      },
    }
    const ports = createAdminCapabilityPorts(
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      unusedWorkbench,
      protocol,
      {} as AdminPorts,
    )

    const query = { surface: 'admin.system-channel', capability: 'video' }
    await expect(ports.listProtocols(query)).resolves.toEqual([row])
    expect(queries).toEqual([query])

    const failure = { kind: 'unavailable', status: 503, code: 'protocol.unavailable', message: 'down' }
    const failing = createAdminCapabilityPorts(
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      unusedWorkbench,
      { listProtocols: async () => { throw failure } },
      {} as AdminPorts,
    )
    await expect(failing.listProtocols()).rejects.toEqual(failure)
  })
})

describe('admin 适配器：用户维度能力读轴投影与写轴透传', () => {
  const forbidden = { kind: 'forbidden', status: 403, code: 'billing.forbidden', message: 'denied' }

  interface Injections {
    billingAccounts?: BillingAdminAccountsPort
    taskAdmin?: TaskAdminReadPort
    billingCreditWrite?: Pick<AdminPorts, 'grantCredits' | 'disableRedemptionBatch' | 'disableRedemptionCode'>
    billingRead?: BillingAdminReadPort
    auditList?: (query: unknown) => Promise<{ entries: AuditEntry[]; total: number }>
  }

  function makeUserReadPorts(injections: Injections = {}) {
    const fallback = {
      async grantCredits() {
        return { ok: false, kind: 'unavailable', message: 'fallback' } as const
      },
      async disableRedemptionBatch() {
        return { ok: false, kind: 'unavailable', message: 'fallback' } as const
      },
      async disableRedemptionCode() {
        return { ok: false, kind: 'unavailable', message: 'fallback' } as const
      },
    } as unknown as AdminPorts
    const audit = {
      list: injections.auditList ?? (async () => ({ entries: [] as AuditEntry[], total: 0 })),
    } as unknown as Parameters<typeof createAdminCapabilityPorts>[2]
    const ports = createAdminCapabilityPorts(
      {} as never,
      {} as never,
      audit,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      { listChannelModels: async () => [] } as never,
      {} as never,
      unusedWorkbench,
      fakeProtocol,
      fallback,
      undefined,
      undefined,
      injections.billingAccounts,
      injections.taskAdmin,
      injections.billingCreditWrite,
      undefined,
      injections.billingRead,
    )
    return { ports, fallback }
  }

  test('getUserCreditAccounts 映射 wire 金额，跳过后端未给出的账户', async () => {
    const calls: string[][] = []
    const billingAccounts: BillingAdminAccountsPort = {
      async adminAccounts(userIds) {
        calls.push(userIds)
        return {
          u1: { user_id: 'u1', available_microcredits: '1200', reserved_microcredits: 30, version: 1 },
          u2: { user_id: 'u2', available_microcredits: 0, reserved_microcredits: '7', version: 2 },
        } as unknown as Record<string, WalletAccount>
      },
    }
    const { ports } = makeUserReadPorts({ billingAccounts })

    await expect(ports.getUserCreditAccounts(['u1', 'u2', 'u3'])).resolves.toEqual([
      { userId: 'u1', availableMicrocredits: 1200, reservedMicrocredits: 30 },
      { userId: 'u2', availableMicrocredits: 0, reservedMicrocredits: 7 },
    ])
    expect(calls).toEqual([['u1', 'u2', 'u3']])
  })

  test('getUserCreditAccounts 未注入 / 失败 / 403 返回 []，不伪造余额', async () => {
    await expect(makeUserReadPorts().ports.getUserCreditAccounts(['u1'])).resolves.toEqual([])
    const failing = makeUserReadPorts({
      billingAccounts: { adminAccounts: async () => { throw forbidden } },
    })
    await expect(failing.ports.getUserCreditAccounts(['u1'])).resolves.toEqual([])
  })

  test('getUserLedger 复用 billing 账本读轴并映射 snake_case wire', async () => {
    const queries: unknown[] = []
    const page = {
      entries: [
        {
          id: 'e1',
          user_id: 'u1',
          entry_type: 'admin_grant',
          amount_microcredits: '500',
          available_after_microcredits: '1200',
          reserved_after_microcredits: 0,
          memo: 'bonus',
          created_at: '2026-12-22T00:00:00Z',
        },
      ],
      total: 3,
      page: 2,
      page_size: 5,
    } as unknown as LedgerPage
    const billingRead: BillingAdminReadPort = {
      adminLedger: async (query) => {
        queries.push(query)
        return page
      },
      redeemBatches: async () => { throw new Error('unused') },
      redeemCodes: async () => { throw new Error('unused') },
    }
    const { ports } = makeUserReadPorts({ billingRead })

    await expect(
      ports.getUserLedger('u1', { entryType: 'admin_grant', page: 2, pageSize: 5 }),
    ).resolves.toEqual({
      entries: [
        {
          id: 'e1',
          userId: 'u1',
          entryType: 'admin_grant',
          amountMicrocredits: 500,
          availableAfterMicrocredits: 1200,
          reservedAfterMicrocredits: 0,
          memo: 'bonus',
          createdAt: '2026-12-22T00:00:00Z',
        },
      ],
      total: 3,
      page: 2,
      pageSize: 5,
    })
    expect(queries).toEqual([
      { user_id: 'u1', entry_type: 'admin_grant', page: 2, page_size: 5 },
    ])
  })

  test('getUserLedger 未注入 / 403 返回 null', async () => {
    await expect(makeUserReadPorts().ports.getUserLedger('u1')).resolves.toBeNull()
    const failing = makeUserReadPorts({
      billingRead: {
        adminLedger: async () => { throw forbidden },
        redeemBatches: async () => { throw new Error('unused') },
        redeemCodes: async () => { throw new Error('unused') },
      },
    })
    await expect(failing.ports.getUserLedger('u1')).resolves.toBeNull()
  })

  test('getUserTasks 调用 task 管理读轴并安全降级缺失字段', async () => {
    const calls: Array<{ userId: string; query?: unknown }> = []
    const taskAdmin: TaskAdminReadPort = {
      adminUserTasks: async (userId, query) => {
        calls.push({ userId, query })
        return {
          items: [
            {
              id: 't1',
              type: 'image',
              capability: 'image',
              status: 'failed',
              stage: 'done',
              progress: 40,
              created_at: '2026-12-22T00:00:00Z',
              updated_at: '2026-12-22T00:01:00Z',
            },
          ],
          total: 1,
          page: 1,
          page_size: 20,
        } as unknown as TaskListPageDTO
      },
    }
    const { ports } = makeUserReadPorts({ taskAdmin })

    await expect(
      ports.getUserTasks('u1', { status: 'failed', page: 1, pageSize: 20 }),
    ).resolves.toEqual({
      items: [
        {
          id: 't1',
          type: 'image',
          capability: 'image',
          status: 'failed',
          stage: 'done',
          progress: 40,
          model: '',
          error: '',
          createdAt: '2026-12-22T00:00:00Z',
          updatedAt: '2026-12-22T00:01:00Z',
        },
      ],
      total: 1,
      page: 1,
      pageSize: 20,
    })
    expect(calls).toEqual([
      { userId: 'u1', query: { status: 'failed', page: 1, page_size: 20 } },
    ])
  })

  test('getUserTasks 未注入 / 403 返回 null', async () => {
    await expect(makeUserReadPorts().ports.getUserTasks('u1')).resolves.toBeNull()
    const failing = makeUserReadPorts({
      taskAdmin: { adminUserTasks: async () => { throw forbidden } },
    })
    await expect(failing.ports.getUserTasks('u1')).resolves.toBeNull()
  })

  test('getUserAuditEvents 复用 audit.list 的 target 过滤与 limit/offset 分页', async () => {
    const queries: unknown[] = []
    const { ports } = makeUserReadPorts({
      auditList: async (query) => {
        queries.push(query)
        return {
          entries: [
            {
              id: 'a1',
              actorUserId: 'admin-1',
              action: 'admin.grant',
              targetType: 'user',
              targetId: 'u1',
              summary: 'granted',
              reason: 'support',
              createdAt: '2026-12-22T00:00:00Z',
            },
          ] as unknown as AuditEntry[],
          total: 7,
        }
      },
    })

    await expect(ports.getUserAuditEvents('u1', { page: 2, pageSize: 20 })).resolves.toEqual({
      entries: [
        {
          id: 'a1',
          actorUserId: 'admin-1',
          action: 'admin.grant',
          targetType: 'user',
          targetId: 'u1',
          summary: 'granted',
          reason: 'support',
          createdAt: '2026-12-22T00:00:00Z',
        },
      ],
      total: 7,
    })
    expect(queries).toEqual([
      { targetType: 'identity_user', targetId: 'u1', limit: 20, offset: 20 },
    ])
  })

  test('getUserAuditEvents 403 返回 null', async () => {
    const failing = makeUserReadPorts({
      auditList: async () => { throw forbidden },
    })
    await expect(failing.ports.getUserAuditEvents('u1')).resolves.toBeNull()
  })

  test('grantCredits 注入 billingPorts 时透传，未注入时保留 fallback', async () => {
    const calls: unknown[][] = []
    const injected: Pick<AdminPorts, 'grantCredits' | 'disableRedemptionBatch' | 'disableRedemptionCode'> = {
      async grantCredits(userId, amountMicrocredits, memo) {
        calls.push([userId, amountMicrocredits, memo])
        return { ok: true, key: userId, revision: 7 }
      },
      async disableRedemptionBatch(id) {
        return { ok: true, key: id, revision: null }
      },
      async disableRedemptionCode(id) {
        return { ok: true, key: id, revision: null }
      },
    }
    const { ports } = makeUserReadPorts({ billingCreditWrite: injected })

    await expect(ports.grantCredits('u1', 500_000, 'bonus')).resolves.toEqual({
      ok: true,
      key: 'u1',
      revision: 7,
    })
    expect(calls).toEqual([['u1', 500_000, 'bonus']])
    await expect(makeUserReadPorts().ports.grantCredits('u1', 1)).resolves.toEqual({
      ok: false,
      kind: 'unavailable',
      message: 'fallback',
    })
  })

  test('disableRedemptionBatch / disableRedemptionCode 注入 billingPorts 时透传 id 与备注，未注入时保留 fallback', async () => {
    const batchCalls: unknown[][] = []
    const codeCalls: unknown[][] = []
    const injected: Pick<AdminPorts, 'grantCredits' | 'disableRedemptionBatch' | 'disableRedemptionCode'> = {
      async grantCredits() {
        return { ok: true, key: 'u1', revision: 1 }
      },
      async disableRedemptionBatch(id, note) {
        batchCalls.push([id, note])
        return { ok: true, key: id, revision: null }
      },
      async disableRedemptionCode(id, note) {
        codeCalls.push([id, note])
        return { ok: true, key: id, revision: null }
      },
    }
    const { ports } = makeUserReadPorts({ billingCreditWrite: injected })

    await expect(ports.disableRedemptionBatch('b1', 'scam')).resolves.toEqual({
      ok: true,
      key: 'b1',
      revision: null,
    })
    await expect(ports.disableRedemptionCode('c1', 'fraud')).resolves.toEqual({
      ok: true,
      key: 'c1',
      revision: null,
    })
    expect(batchCalls).toEqual([['b1', 'scam']])
    expect(codeCalls).toEqual([['c1', 'fraud']])

    const unconnected = makeUserReadPorts().ports
    await expect(unconnected.disableRedemptionBatch('b1', 'x')).resolves.toEqual({
      ok: false,
      kind: 'unavailable',
      message: 'fallback',
    })
    await expect(unconnected.disableRedemptionCode('c1', 'x')).resolves.toEqual({
      ok: false,
      kind: 'unavailable',
      message: 'fallback',
    })
  })
})

describe('admin 适配器：assets.policy 策略轴（资产运行策略）', () => {
  const POLICY = {
    transferTimeoutSeconds: 120,
    accessUrlTtlSeconds: 14_400,
    providerAccessUrlTtlSeconds: 14_400,
    nonSeekableBufferMb: 64,
    errorBodyKb: 1,
    recycleBinRetentionDays: null,
  }

  test('注入策略方法时读轴透传快照、写轴回传新 revision；可空叶子 null 原样传参', async () => {
    const saved: Array<[unknown, number]> = []
    const reset: number[] = []
    const assetsAdmin = {
      async getPolicy() {
        return { policy: POLICY, revision: 4 }
      },
      async savePolicy(policy: unknown, expectedRevision: number) {
        saved.push([policy, expectedRevision])
        return { policy: { ...POLICY, transferTimeoutSeconds: 300 }, revision: 5 }
      },
      async resetPolicy(expectedRevision: number) {
        reset.push(expectedRevision)
        return { policy: POLICY, revision: 6 }
      },
    } as unknown as Parameters<typeof createAdminCapabilityPorts>[4]
    const ports = makeAssetsPorts(assetsAdmin, {} as AdminPorts)

    await expect(ports.getAssetsPolicy()).resolves.toEqual({ policy: POLICY, revision: 4 })
    await expect(
      ports.saveAssetsPolicy({ ...POLICY, transferTimeoutSeconds: 300 }, 4),
    ).resolves.toEqual({ ok: true, key: 'policy', revision: 5 })
    expect(saved).toEqual([[{ ...POLICY, transferTimeoutSeconds: 300 }, 4]])
    await expect(ports.resetAssetsPolicy(5)).resolves.toEqual({
      ok: true,
      key: 'policy',
      revision: 6,
    })
    expect(reset).toEqual([5])
  })

  test('未注入策略方法时沿用 fallback 的诚实不可用：读轴 null、写轴 unavailable', async () => {
    const ports = makeAssetsPorts(
      { listResources: async () => ({ items: [], total: 0, page: 1, page_size: 20 }) } as never,
      {
        ...createUnavailableAdminPorts(),
      } as AdminPorts,
    )

    await expect(ports.getAssetsPolicy()).resolves.toBeNull()
    await expect(ports.saveAssetsPolicy(POLICY, 1)).resolves.toEqual({
      ok: false,
      kind: 'unavailable',
      message: '',
    })
    await expect(ports.resetAssetsPolicy(1)).resolves.toMatchObject({ ok: false, kind: 'unavailable' })
  })

  test('读轴抛错时归一为 null（不造假默认策略）；写轴 409 冲突保留 conflict kind 与后端原因', async () => {
    const conflict = { kind: 'conflict', status: 409, code: 'assets.revision_conflict', message: 'policy revision conflict' }
    const assetsAdmin = {
      async getPolicy() {
        throw new Error('assets.unavailable')
      },
      async savePolicy() {
        throw conflict
      },
      async resetPolicy() {
        throw conflict
      },
    } as unknown as Parameters<typeof createAdminCapabilityPorts>[4]
    const ports = makeAssetsPorts(assetsAdmin, {} as AdminPorts)

    await expect(ports.getAssetsPolicy()).resolves.toBeNull()
    await expect(ports.saveAssetsPolicy(POLICY, 1)).resolves.toEqual({
      ok: false,
      kind: 'conflict',
      message: 'policy revision conflict',
    })
    await expect(ports.resetAssetsPolicy(1)).resolves.toEqual({
      ok: false,
      kind: 'conflict',
      message: 'policy revision conflict',
    })
  })
})

describe('admin 适配器：asset-resource 资源目录轴（行投影 / 查询 / 仲裁摘要 / 统计）', () => {
  const RESOURCE_WIRE = {
    id: 'res1',
    user_id: 'u1',
    kind: 'image',
    object_key: 'uploads/a.png',
    stored_bytes: 1024,
    ingest_mode: '',
    playback_status: '',
    playback_object_key: '',
    upload_key: '',
    created_at: '2026-12-18T00:00:00Z',
    storage_location: 'local',
    container: '',
    video_codec: '',
    audio_codec: '',
    width: 1280,
    height: 720,
    duration_millis: 0,
    fast_start: false,
    needs_transcode: false,
    probed_at: '',
    probe_error: '',
    trashed_at: '',
    deletion_pending: false,
    deletion_error: '',
    mime_type: 'image/png',
    size_bytes: 1024,
    provider: 'local',
    bucket: '',
    public_url: '',
    status: 'ready',
    storage_loc_id: '',
    user_name: 'Alice',
  }

  test('资源行投影带出对象键 / 归属人 / 宽高 / 时长（wire 既有字段，不另造字段清单）', async () => {
    const captured: unknown[] = []
    const assetsAdmin = {
      async listResources(filter: unknown) {
        captured.push(filter)
        return { items: [RESOURCE_WIRE], total: 1, page: 1, page_size: 20 }
      },
    } as never
    const ports = makeAssetsPorts(assetsAdmin, {} as AdminPorts)

    const page = await ports.listStorageResources()
    expect(page.rows[0]).toMatchObject({
      id: 'res1',
      user: 'u1',
      userName: 'Alice',
      objectKey: 'uploads/a.png',
      width: 1280,
      height: 720,
      durationMillis: 0,
      kind: 'image',
    })
  })

  test('用户文字查询 / 用户 ID 清单透传 wire 既有字段 user_query / user_ids', async () => {
    const captured: unknown[] = []
    const assetsAdmin = {
      async listResources(filter: unknown) {
        captured.push(filter)
        return { items: [], total: 0, page: 1, page_size: 20 }
      },
    } as never
    const ports = makeAssetsPorts(assetsAdmin, {} as AdminPorts)

    await ports.listStorageResources({ userQuery: 'alice', userIds: ['u1', 'u2'], page: 1, pageSize: 20 })
    expect(captured[0]).toMatchObject({ user_query: 'alice', user_ids: ['u1', 'u2'] })
  })

  test('删除仲裁 references 逐条映射 resource_id / kind / id / title（标题缺失留空）', async () => {
    const assetsAdmin = {
      async deleteResources() {
        return {
          deleted: ['res1'],
          failed: [],
          referenced: ['res2'],
          not_found: [],
          outcomes: [],
          references: [
            { resource_id: 'res2', kind: 'canvas', id: 'cv1', title: '海报' },
            { resource_id: 'res2', kind: 'task', id: 'tk1', title: '' },
          ],
          reference_total: 2,
        }
      },
    } as never
    const ports = makeAssetsPorts(assetsAdmin, {} as AdminPorts)

    const summary = await ports.deleteStorageResources(['res1', 'res2'])
    expect(summary.references).toEqual([
      { resourceId: 'res2', kind: 'canvas', id: 'cv1', title: '海报' },
      { resourceId: 'res2', kind: 'task', id: 'tk1', title: '' },
    ])
    expect(summary.referenceTotal).toBe(2)
  })

  test('统计分组与告警明细全量带出；deletion pendingBytes 维持 0 不造假', async () => {
    const statsWire = {
      total_resources: 3,
      total_stored_bytes: 4096,
      by_kind: [{ key: 'image', resources: 2, stored_bytes: 2048 }],
      by_location: [{ key: 'local', resources: 1, stored_bytes: 1024 }],
      by_provider: [{ key: 'oss', resources: 2, stored_bytes: 3072 }],
      ready_count: 3,
      logical_bytes: 4096,
      physical_bytes: 4096,
      local_bytes: 1024,
      remote_bytes: 3072,
      ready_resources: 3,
      uploading_resources: 0,
      blocked_resources: 0,
      offload: {
        pending: 2,
        failed: 1,
        pending_bytes: 512,
        oldest_pending: '2026-12-18T00:00:00Z',
        last_error_code: 'object_store_failed',
      },
      deletion: { pending: 1, failed: 0, oldest_pending: '2026-12-18T01:00:00Z', last_error_code: '' },
      pending_offload: 2,
      failed_deletion: 0,
    }
    const assetsAdmin = {
      async storageStats() {
        return statsWire
      },
    } as never
    const ports = makeAssetsPorts(assetsAdmin, {} as AdminPorts)

    const stats = await ports.storageStats()
    expect(stats?.byKind).toEqual([{ key: 'image', resources: 2, storedBytes: 2048 }])
    expect(stats?.byLocation).toEqual([{ key: 'local', resources: 1, storedBytes: 1024 }])
    expect(stats?.byProvider).toEqual([{ key: 'oss', resources: 2, storedBytes: 3072 }])
    expect(stats?.offload).toMatchObject({
      pending: 2,
      failed: 1,
      pendingBytes: 512,
      oldestPending: '2026-12-18T00:00:00Z',
      lastErrorCode: 'object_store_failed',
    })
    expect(stats?.deletion).toMatchObject({
      pending: 1,
      failed: 0,
      pendingBytes: 0,
      oldestPending: '2026-12-18T01:00:00Z',
      lastErrorCode: '',
    })
  })
})

describe('admin 适配器：model-defaults 轴（系统默认模型）', () => {
  function makeModelDefaultsPorts(
    modelDefaults: Parameters<typeof createAdminCapabilityPorts>[19],
    fallback: AdminPorts,
    models: AdminModelDTO[] = [],
  ): AdminPorts {
    return createAdminCapabilityPorts(
      {} as never,
      {} as never,
      {} as never,
      fakeGroups(models).port,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      unusedWorkbench,
      fakeProtocol,
      fallback,
      undefined,
      undefined,
      undefined,
      undefined,
      undefined,
      undefined,
      undefined,
      modelDefaults,
    )
  }

  test('注入能力包轴时读轴合并已存默认与模型候选，写轴透传槽位与 CAS 版本', async () => {
    const saved: Array<[string, string, number]> = []
    const modelDefaults = {
      async listSystemDefaults() {
        return [
          { modelId: 'lm-video', scope: 'system', scopeId: '', capability: 'video', revision: 2 },
        ]
      },
      async setSystemDefault(capability: string, modelId: string, expectedRevision: number) {
        saved.push([capability, modelId, expectedRevision])
        return {
          modelId,
          scope: 'system',
          scopeId: '',
          capability,
          revision: expectedRevision + 1,
        }
      },
    } as unknown as Parameters<typeof createAdminCapabilityPorts>[19]
    const ports = makeModelDefaultsPorts(modelDefaults, createUnavailableAdminPorts(), [
      {
        id: 'lm-image',
        code: 'img-a',
        name: 'Image A',
        capability: 'image',
        enabled: true,
        sort_order: 0,
        revision_sequence: 1,
        unit_price_microcredits: 0,
        route_available: true,
        updated_at: '2026-12-23T00:00:00Z',
      },
    ])

    const view = await ports.getModelDefaults()
    expect(view?.defaults).toEqual([
      { capability: 'video', modelId: 'lm-video', revision: 2 },
    ])
    expect(view?.options).toEqual([
      { id: 'lm-image', code: 'img-a', name: 'Image A', capability: 'image', enabled: true },
    ])

    await expect(ports.saveModelDefault('image', 'lm-image', 0)).resolves.toEqual({
      ok: true,
      key: 'image',
      revision: 1,
    })
    expect(saved).toEqual([['image', 'lm-image', 0]])
  })

  test('读轴失败归一为 null（不把“读不到”当成全部未设置）；写轴 409 保留 conflict', async () => {
    const conflict = { kind: 'conflict', status: 409, code: 'logicalmodel.error', message: 'revision conflict' }
    const modelDefaults = {
      async listSystemDefaults() {
        throw new Error('logicalmodel.unavailable')
      },
      async setSystemDefault() {
        throw conflict
      },
    } as unknown as Parameters<typeof createAdminCapabilityPorts>[19]
    const ports = makeModelDefaultsPorts(modelDefaults, createUnavailableAdminPorts())

    await expect(ports.getModelDefaults()).resolves.toBeNull()
    await expect(ports.saveModelDefault('image', 'lm-image', 1)).resolves.toEqual({
      ok: false,
      kind: 'conflict',
      message: 'revision conflict',
    })
  })

  test('未注入轴时沿用 fallback 的诚实不可用：读轴 null、写轴 unavailable', async () => {
    const ports = makeModelDefaultsPorts(undefined, createUnavailableAdminPorts())

    await expect(ports.getModelDefaults()).resolves.toBeNull()
    await expect(ports.saveModelDefault('image', 'lm-image', 0)).resolves.toEqual({
      ok: false,
      kind: 'unavailable',
      message: '',
    })
  })
})

describe('admin 适配器：按能力轴拆分后的端口面与失败语义', () => {
  /** 编译期断言：适配器返回值同时满足每条能力轴的窄接口（拆轴后没有轴掉队）。 */
  function assertAxisCoverage(ports: AdminPorts): number {
    const axes: [
      UserPorts,
      UserGroupPorts,
      UserInspectionPorts,
      AffiliatePorts,
      AuditPorts,
      MailPorts,
      ProviderPorts,
      ProviderProbePorts,
      ModelCatalogPorts,
      PaymentOrderPorts,
      PaymentChannelPorts,
      BillingPorts,
      SkillToolPorts,
      PolicySettingPorts,
      AssetResourcePorts,
      AssetJobPorts,
      PlatformStoragePorts,
      StorageQuotaPorts,
      StorageQuotaPolicyPorts,
      TaskPolicyPorts,
      IdentityPolicyPorts,
      IdentityActivityPorts,
      AssetsPolicyPorts,
      ModelDefaultsPorts,
      AnnouncementPorts,
      AnalyticsPorts,
      SystemPerformancePorts,
      FeedbackAdminPorts,
      ProviderCatalogPorts,
    ] = [
      ports, ports, ports, ports, ports, ports, ports, ports, ports, ports, ports,
      ports, ports, ports, ports, ports, ports, ports, ports, ports, ports, ports,
      ports, ports, ports, ports, ports, ports, ports,
    ]
    return axes.length
  }

  const BOOM = { kind: 'forbidden', status: 403, code: 'probe.forbidden', message: 'denied' }
  const throwing = async () => {
    throw BOOM
  }

  const LOG_QUERY: AnalyticsLogQuery = {
    page: 1,
    status: null,
    model: null,
    user: null,
    channel: null,
    capability: null,
    operation: null,
  }

  /** 只注入待测轴所需的能力包，其余轴留空（真调用即失败，不伪造成功）。 */
  function portsWith(
    parts: {
      policy?: unknown
      identity?: unknown
      audit?: unknown
      groups?: unknown
      assets?: unknown
      mail?: unknown
      channel?: unknown
      announcements?: unknown
      storageQuota?: unknown
      observability?: unknown
      feedback?: unknown
      providerCatalog?: unknown
    } = {},
  ) {
    return createAdminCapabilityPorts(
      (parts.policy ?? {}) as never,
      (parts.identity ?? {}) as never,
      (parts.audit ?? {}) as never,
      (parts.groups ?? {}) as never,
      (parts.assets ?? {}) as never,
      {} as never,
      (parts.mail ?? {}) as never,
      (parts.channel ?? {}) as never,
      (parts.announcements ?? {}) as never,
      unusedWorkbench,
      fakeProtocol,
      createUnavailableAdminPorts(),
      parts.storageQuota as never,
      undefined,
      undefined,
      undefined,
      undefined,
      undefined,
      undefined,
      undefined,
      parts.observability as never,
      parts.feedback as never,
      parts.providerCatalog as never,
    )
  }

  test('端口面：适配器与未接通回退暴露同一组端口方法，拆轴不增删能力', () => {
    const ports = portsWith()
    const fallback = createUnavailableAdminPorts()
    expect(Object.keys(ports).sort()).toEqual(Object.keys(fallback).sort())
    // 结构计数事实（非行为锁）：端口方法名集合以上一条断言为准；数量随轴增减同步更新。
    expect(Object.keys(ports).length).toBe(162)
    expect(assertAxisCoverage(ports)).toBe(29)
  })

  test('活跃指标轴：wire → 域投影；失败 / 未注入归一 null，不造假零值', async () => {
    const wire = {
      as_of: '2026-12-25',
      scope: 'login_active',
      window_days: 30,
      dau: { current: 3, previous: 2, delta: 1, rate_bps: 5000 },
      wau: { current: 12, previous: 10, delta: 2, rate_bps: 2000 },
      mau: { current: 30, previous: 30, delta: 0, rate_bps: null },
      trend: [{ day: '2026-12-25', active_users: 3, logins: 5 }],
    }
    const ports = portsWith({ identity: { async getActivityMetrics() { return wire } } })
    const result = await ports.getActivityMetrics()
    expect(result).toEqual({
      asOf: '2026-12-25',
      scope: 'login_active',
      windowDays: 30,
      dau: { current: 3, previous: 2, delta: 1, rateBps: 5000 },
      wau: { current: 12, previous: 10, delta: 2, rateBps: 2000 },
      mau: { current: 30, previous: 30, delta: 0, rateBps: null },
      trend: [{ day: '2026-12-25', activeUsers: 3, logins: 5 }],
    })

    const failing = portsWith({ identity: { async getActivityMetrics() { throw BOOM } } })
    await expect(failing.getActivityMetrics()).resolves.toBe(null)

    const none = portsWith()
    await expect(none.getActivityMetrics()).resolves.toBe(null)
  })

  describe('单条上游任务查询：判别联合与状态分类', () => {
    const draft: CallLogUpstreamTaskDraft = { logId: 'log-1' }
    const statusCases: Array<[number, CallLogUpstreamTaskFailureReason]> = [
      [400, 'invalid'],
      [403, 'forbidden'],
      [404, 'not_found'],
      [409, 'conflict'],
      [503, 'unavailable'],
    ]

    test.each(statusCases)('HTTP %d → reason %s', async (status, reason) => {
      const ports = portsWith({
        channel: {
          async queryUpstreamTask() {
            throw { kind: 'x', status, code: 'channeladmin.error', message: 'boom' }
          },
        },
      })
      const outcome = await ports.queryCallLogUpstreamTask(draft)
      expect(outcome.ok).toBe(false)
      if (!outcome.ok) expect(outcome.reason).toBe(reason)
    })

    test('未注入方法 → unavailable；未知状态 / 网络 → unknown', async () => {
      const missing = portsWith({ channel: {} })
      await expect(missing.queryCallLogUpstreamTask(draft)).resolves.toEqual({
        ok: false,
        reason: 'unavailable',
      })

      const unknown = portsWith({
        channel: {
          async queryUpstreamTask() {
            throw { kind: 'network', status: 0, code: '', message: 'net' }
          },
        },
      })
      await expect(unknown.queryCallLogUpstreamTask(draft)).resolves.toEqual({
        ok: false,
        reason: 'unknown',
      })
    })

    test('成功返回 { ok: true, task } 域投影', async () => {
      const ports = portsWith({
        channel: {
          async queryUpstreamTask() {
            return {
              task_id: 't1',
              order_id: 'o1',
              provider_request_id: 'p1',
              status: 'succeeded',
              provider_status: 'succeeded',
              recovered: true,
            }
          },
        },
      })
      const outcome = await ports.queryCallLogUpstreamTask(draft)
      expect(outcome.ok).toBe(true)
      if (outcome.ok) expect(outcome.task.taskId).toBe('t1')
    })
  })

  test('列表读轴失败直接抛错，不返回 null：邮件 / 公告 / 分组 / 登录日志 / 分析日志 / 渠道 / 资源目录', async () => {
    const ports = portsWith({
      mail: { listLogs: throwing },
      announcements: { listAnnouncements: throwing, listBanners: throwing },
      groups: { listGroups: throwing },
      audit: { list: throwing },
      channel: { listLogs: throwing, listChannels: throwing },
      assets: { listResources: throwing },
    })
    await expect(ports.listEmailLogs()).rejects.toEqual(BOOM)
    await expect(ports.listAnnouncements()).rejects.toEqual(BOOM)
    await expect(ports.listBannerAnnouncements()).rejects.toEqual(BOOM)
    await expect(ports.listUserGroups()).rejects.toEqual(BOOM)
    await expect(ports.listLoginLogs({ action: 'login' })).rejects.toEqual(BOOM)
    await expect(ports.listAnalyticsLogs(LOG_QUERY)).rejects.toEqual(BOOM)
    await expect(ports.listChannels()).rejects.toEqual(BOOM)
    await expect(ports.listStorageResources()).rejects.toEqual(BOOM)
  })

  test('列表读轴成功时给出真实分页，不返回 null 也不返回半成品', async () => {
    const ports = portsWith({
      mail: { listLogs: async () => ({ logs: [], total: 0, page: 1 }) },
    })
    await expect(ports.listEmailLogs()).resolves.toEqual({ rows: [], total: 0, page: 1 })
  })

  test('单实体 / 配置 / 统计读轴失败返回 null（未接通用 null 表达），不返回空页冒充事实', async () => {
    const ports = portsWith({
      policy: { getConfig: throwing },
      groups: { listGroupChannels: throwing },
      assets: {
        listOffloadJobs: throwing,
        listDeletionJobs: throwing,
        storageStats: throwing,
        readResourceFile: throwing,
      },
      storageQuota: { overview: throwing },
    })
    await expect(ports.listUserGroupChannels('g1')).resolves.toBeNull()
    await expect(ports.listOffloadJobs()).resolves.toBeNull()
    await expect(ports.listDeletionJobs()).resolves.toBeNull()
    await expect(ports.storageStats()).resolves.toBeNull()
    await expect(ports.readStorageResourceFile('r1')).resolves.toBeNull()
    await expect(ports.getUserStorageOverview('u1')).resolves.toBeNull()
    await expect(ports.getPlatformStorageConfig()).resolves.toBeNull()
  })

  test('用户存储概览投影透传后端状态事实与已购 / 到期字段，前端不重算规则', async () => {
    const overview = {
      userId: 'u1',
      usedBytes: 1024,
      reservedBytes: 256,
      effectiveBytes: 10_737_418_240,
      baseBytes: 21_474_836_480,
      overLimit: true,
      overLimitSince: '2026-12-23T08:00:00Z',
      graceExpired: false,
      readOnly: false,
      purchasedBytes: 5 * 1024 ** 3,
      nextExpiresAt: '2027-01-01T00:00:00Z',
      grants: [
        {
          id: 'g1',
          userId: 'u1',
          source: 'admin',
          paymentOrderId: '',
          productId: '',
          productName: '',
          bytes: 1024,
          durationDays: 30,
          startsAt: null,
          expiresAt: null,
          revokedAt: null,
          revokedBy: '',
          revokeReason: '',
          referenceKey: '',
          note: '',
          createdBy: '',
          createdAt: null,
        },
      ],
    }
    const ports = portsWith({ storageQuota: { overview: async () => overview } })
    const got = await ports.getUserStorageOverview('u1')
    expect(got).toMatchObject({
      userId: 'u1',
      usedBytes: 1024,
      reservedBytes: 256,
      effectiveBytes: 10_737_418_240,
      baseBytes: 21_474_836_480,
      overLimit: true,
      overLimitSince: '2026-12-23T08:00:00Z',
      graceExpired: false,
      readOnly: false,
      purchasedBytes: 5 * 1024 ** 3,
      nextExpiresAt: '2027-01-01T00:00:00Z',
    })
    expect(got?.grants).toHaveLength(1)
  })

  test('写轴失败归一为分类化回执（不假成功、不吞分类）', async () => {
    const ports = portsWith({ announcements: { createAnnouncement: throwing } })
    await expect(
      ports.createAnnouncement({ title: 't', content: 'c', imageResourceId: '', level: 'info', pinned: false }),
    ).resolves.toEqual({ ok: false, kind: 'forbidden', message: 'denied' })
  })

  test('未接通轴由回退给出诚实空态：不伪造技能 / 反馈数据', async () => {
    const fallback = createUnavailableAdminPorts()
    await expect(fallback.listSkills()).resolves.toEqual({ rows: [], total: 0, page: 1 })
    await expect(fallback.listAgentLessons()).resolves.toEqual({ rows: [], total: 0, page: 1 })
    // 反馈读轴未接通返回 null（不当作空收件箱）；处置写轴分类 unavailable。
    await expect(fallback.listFeedbacks({ page: 1, pageSize: 20, status: null, kind: null, keyword: null })).resolves.toBeNull()
    await expect(fallback.handleFeedback('fb-1', { status: 'resolved', note: '', reply: '' })).resolves.toEqual({
      ok: false,
      kind: 'unavailable',
      message: '',
    })
  })

  test('系统性能：完整快照 503 保留 wire code，进程子集仍可独立读取', async () => {
    const unavailable = { kind: 'unavailable', status: 503, code: 'observability.redis.unavailable', message: 'redis down' }
    const process = {
      collected_at: '2026-12-23T00:00:00Z',
      process: {
        uptime_seconds: 1,
        go_version: 'go1.26.0',
        os: 'linux',
        arch: 'amd64',
        num_cpu: 2,
        gomaxprocs: 2,
        goroutines: 7,
        heap_alloc_bytes: 1,
        heap_sys_bytes: 2,
        heap_objects: 1,
        sys_bytes: 3,
        gc_count: 0,
      },
      build: { version: 'v', revision: 'r', build_time: '', database_driver: 'postgres' },
    }
    const ports = portsWith({
      observability: {
        async getSnapshot() {
          throw unavailable
        },
        async getProcessSnapshot() {
          return process
        },
      },
    })

    await expect(ports.getSystemPerformance()).resolves.toEqual({
      ok: false,
      kind: 'unavailable',
      message: 'redis down',
      code: 'observability.redis.unavailable',
    })
    await expect(ports.getSystemPerformanceProcess()).resolves.toEqual(process)
  })

  test('反馈：读轴失败归一为 null（不当作空收件箱），处置失败保留分类 kind；admin keyword 映射为 wire q', async () => {
    const forbidden = { kind: 'forbidden', status: 403, code: 'feedback.forbidden', message: 'denied' }
    const calls: unknown[] = []
    const ports = portsWith({
      feedback: {
        async pageFeedbacks(query: unknown) {
          calls.push(query)
          throw new Error('feedback.unavailable')
        },
        async handleFeedback() {
          throw forbidden
        },
      },
    })

    await expect(ports.listFeedbacks({ page: 1, pageSize: 20, status: 'pending', kind: null, keyword: null })).resolves.toBeNull()
    expect(calls[0]).toEqual({ page: 1, page_size: 20, status: 'pending', kind: '', q: '' })
    await expect(ports.handleFeedback('fb-1', { status: 'closed', note: 'n', reply: '' })).resolves.toEqual({
      ok: false,
      kind: 'forbidden',
      message: 'denied',
    })
  })

  test('渠道工作区新增端口：DTO 翻译与分类化失败如实回传', async () => {
    const channelDto = {
      id: 'c2',
      scope: 'system',
      enabled: true,
      name: 'Copy',
      sort_order: 2,
      base_url: 'https://api.example.com',
      api_format: 'openai',
      concurrency_limit: 7,
      catalog_provider_id: 'cat-1',
      revision: 4,
      created_at: '2026-12-24T00:00:00Z',
      updated_at: '2026-12-24T00:00:00Z',
    }
    const tierDto = {
      id: 't1',
      channel_model_id: 'm1',
      selector_key: 'default',
      selector: { resolution: '720p' },
      resolution: '720p',
      unit_price_microcredits: 500,
      input_token_price_microcredits: 0,
      output_token_price_microcredits: 0,
      cached_token_price_microcredits: 0,
      cache_write_token_price_microcredits: 0,
      token_price_rules_enabled: false,
      price_configured: true,
      enabled: true,
      price_version: 1,
    }
    const modelDto = {
      channel_id: 'c1',
      channel_name: 'Primary',
      channel_enabled: true,
      channel_model_id: 'm1',
      model_key: 'mk',
      display_name: 'Model',
      capability: 'image',
      protocol: 'openai',
      unit_price_microcredits: 10,
      input_token_price_microcredits: 0,
      output_token_price_microcredits: 0,
      cached_token_price_microcredits: 0,
      price_configured: true,
      enabled: true,
      sort_order: 0,
      revision: 1,
      updated_at: '2026-12-24T00:00:00Z',
    }
    const ports = portsWith({
      channel: {
        listChannels: async () => [channelDto],
        updateChannel: async () => ({ ...channelDto, enabled: false }),
        listChannelModels: async () => [modelDto],
        duplicateChannel: async () => channelDto,
        updateConcurrencyLimit: async () => ({ ...channelDto, concurrency_limit: 12 }),
        listChannelModelsByChannel: async () => [modelDto],
        listPriceTiers: async () => [tierDto],
        savePriceTier: async () => tierDto,
        deletePriceTier: async () => ({ status: 'deleted' }),
        batchDeleteChannelModels: async () => ({ updated: 2 }),
        batchRepriceChannelModels: async () => ({ updated: 3 }),
        batchUpdateChannelModelProtocol: async () => ({ updated: 4 }),
      },
    })

    await expect(ports.duplicateChannel('c1')).resolves.toEqual({
      ok: true,
      key: 'c2',
      revision: 4,
    })
    await expect(ports.updateConcurrencyLimit('c2', 12)).resolves.toEqual({
      ok: true,
      key: 'c2',
      revision: 4,
    })
    await expect(ports.toggleChannel('c2', false)).resolves.toEqual({
      ok: true,
      key: 'c2',
      revision: 4,
    })
    const rows = await ports.listChannelModelsByChannel('c1')
    expect(rows[0]?.channelName).toBe('Primary')
    expect(rows[0]?.channelEnabled).toBe(true)
    const tiers = await ports.listPriceTiers('m1')
    expect(tiers[0]).toMatchObject({
      id: 't1',
      channelModelId: 'm1',
      selector: { resolution: '720p' },
      resolution: '720p',
      unitPriceMicrocredits: 500,
    })
    await expect(ports.savePriceTier(tiers[0]!)).resolves.toEqual({ ok: true })
    await expect(ports.deletePriceTier('t1')).resolves.toEqual({ ok: true })
    await expect(ports.batchDeleteChannelModels(['m1', 'm2'])).resolves.toEqual({
      ok: true,
      updated: 2,
    })
    await expect(
      ports.batchRepriceChannelModels(['m1'], { unitPriceMicrocredits: 99 }),
    ).resolves.toEqual({ ok: true, updated: 3 })
    await expect(ports.batchUpdateChannelModelProtocol(['m1'], 'openai')).resolves.toEqual({
      ok: true,
      updated: 4,
    })
  })

  test('渠道模型写合同补齐币种 / 目录模型标识 / 参考视频计费（能力规格版本为只读列不下发），并在快照投影中回读', async () => {
    const dtoCalls: Array<Record<string, unknown>> = []
    const modelDto = {
      channel_id: 'c1',
      channel_name: 'Primary',
      channel_enabled: true,
      channel_model_id: 'm9',
      model_key: 'mk2',
      display_name: 'Model 2',
      capability: 'video',
      protocol: 'seedance',
      unit_price_microcredits: 0,
      input_token_price_microcredits: 0,
      output_token_price_microcredits: 0,
      cached_token_price_microcredits: 0,
      cache_write_token_price_microcredits: 0,
      price_configured: false,
      enabled: true,
      sort_order: 2,
      revision: 5,
      price_version: 3,
      price_currency: 'credits',
      capability_version: 2,
      catalog_model_key: 'vendor/model-2',
      reference_video_billing: 'true',
      updated_at: '2026-12-24T00:00:00Z',
    }
    const ports = portsWith({
      channel: {
        createChannelModel: async (dto: Record<string, unknown>) => {
          dtoCalls.push(dto)
          return modelDto
        },
        updateChannelModel: async (_id: string, dto: Record<string, unknown>) => {
          dtoCalls.push(dto)
          return modelDto
        },
        listChannelModelsByChannel: async () => [modelDto],
      },
    })
    const input = {
      channelId: 'c1',
      modelKey: 'mk2',
      providerModelKey: 'up',
      displayName: 'Model 2',
      channelLabel: '',
      tags: [],
      description: '',
      sortOrder: 2,
      icon: '',
      capability: 'video',
      protocol: 'seedance',
      billingMode: 'per_second',
      unitPriceMicrocredits: 1000000,
      inputTokenPriceMicrocredits: 0,
      outputTokenPriceMicrocredits: 0,
      cachedTokenPriceMicrocredits: 0,
      cacheWriteTokenPriceMicrocredits: 0,
      priceConfigured: true,
      capabilityConfig: { version: 1 },
      enabled: true,
      priceCurrency: 'credits',
      capabilityVersion: 2,
      catalogModelKey: 'vendor/model-2',
      referenceVideoBilling: 'true',
    }
    await expect(ports.createChannelModel(input)).resolves.toMatchObject({ ok: true, revision: 5 })
    expect(dtoCalls[0]).toMatchObject({
      price_currency: 'credits',
      catalog_model_key: 'vendor/model-2',
      reference_video_billing: 'true',
    })
    expect(dtoCalls[0]).not.toHaveProperty('capability_version')
    await expect(ports.updateChannelModel('m9', input)).resolves.toMatchObject({ ok: true })
    expect(dtoCalls[1]).toMatchObject({
      price_currency: 'credits',
      catalog_model_key: 'vendor/model-2',
      reference_video_billing: 'true',
    })
    expect(dtoCalls[1]).not.toHaveProperty('capability_version')
    const rows = await ports.listChannelModelsByChannel('c1')
    expect(rows[0]).toMatchObject({
      priceVersion: 3,
      priceCurrency: 'credits',
      capabilityVersion: 2,
      catalogModelKey: 'vendor/model-2',
      referenceVideoBilling: 'true',
    })
  })

  test('渠道工作区新增端口失败保留分类化 kind，不伪造成功', async () => {
    const err = { kind: 'conflict', status: 409, code: 'channeladmin.error', message: 'in use' }
    const ports = portsWith({
      channel: {
        batchDeleteChannelModels: async () => {
          throw err
        },
        batchRepriceChannelModels: async () => {
          throw err
        },
        batchUpdateChannelModelProtocol: async () => {
          throw err
        },
        savePriceTier: async () => {
          throw err
        },
        duplicateChannel: async () => {
          throw err
        },
      },
    })

    await expect(ports.batchDeleteChannelModels(['m1'])).resolves.toEqual({
      ok: false,
      kind: 'conflict',
      message: 'in use',
    })
    await expect(ports.batchRepriceChannelModels(['m1'], {})).resolves.toEqual({
      ok: false,
      kind: 'conflict',
      message: 'in use',
    })
    await expect(ports.batchUpdateChannelModelProtocol(['m1'], 'x')).resolves.toEqual({
      ok: false,
      kind: 'conflict',
      message: 'in use',
    })
    await expect(ports.duplicateChannel('c1')).resolves.toEqual({
      ok: false,
      kind: 'conflict',
      message: 'in use',
    })
    const tier = {
      id: 't1',
      channelModelId: 'm1',
      selectorKey: '',
      selector: {},
      resolution: '',
      videoSeconds: 0,
      providerModelKey: '',
      billingMode: '',
      unitPriceMicrocredits: 0,
      inputTokenPriceMicrocredits: 0,
      outputTokenPriceMicrocredits: 0,
      cachedTokenPriceMicrocredits: 0,
      cacheWriteTokenPriceMicrocredits: 0,
      costUnitPriceMicrocredits: 0,
      costInputTokenPriceMicrocredits: 0,
      costOutputTokenPriceMicrocredits: 0,
      costCachedTokenPriceMicrocredits: 0,
      costCacheWriteTokenPriceMicrocredits: 0,
      costConfigured: false,
      tokenPriceRulesEnabled: false,
      tokenPriceRules: null,
      referenceVideoUnitPriceMicrocredits: 0,
      referenceVideoOutputTokenPriceMicrocredits: 0,
      priceConfigured: false,
      enabled: true,
      priceVersion: 0,
    }
    await expect(ports.savePriceTier(tier)).resolves.toEqual({
      ok: false,
      kind: 'conflict',
      message: 'in use',
    })
  })
})
