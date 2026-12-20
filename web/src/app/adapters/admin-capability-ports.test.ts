import { describe, expect, test } from 'bun:test'
import type {
  AdminPorts,
  AdminRow,
  AdminUserGroupDraft,
} from '@/features/admin'
import type {
  GroupDirectoryAdminPort,
  UserGroup,
  UserGroupWriteInput,
} from '@/capabilities/logicalmodel'
import type {
  PolicySettingsAdminPort,
  PolicySettingsError,
} from '@/capabilities/policysettings'
import { createAdminCapabilityPorts } from './admin-capability-ports'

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
    modelOverridesJson: '',
    createdAt: '',
    updatedAt: '',
  }
}

/** 内存分组目录假端口：记录 create / update / delete 调用，可按需抛分类错误。 */
function fakeGroups() {
  const calls: Array<{ method: string; id?: string; input?: UserGroupWriteInput }> = []
  const port: GroupDirectoryAdminPort = {
    async listGroups() {
      return []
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
  }
  return { port, calls }
}

function makePorts(policy: PolicySettingsAdminPort, groups: GroupDirectoryAdminPort) {
  const fallback = {} as AdminPorts
  return createAdminCapabilityPorts(
    policy,
    {} as never,
    {} as never,
    groups,
    {} as never,
    {} as never,
    {} as never,
    {} as never,
    {} as never,
    fallback,
  )
}

const ACCESS_DRAFT: AdminRow = {
  registrationEnabled: true,
  requireEmail: false,
  requireVerification: true,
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
  allowedDomains: 'a.com, b.com',
}

const GROUP_DRAFT: AdminUserGroupDraft = {
  code: 'vip',
  name: 'VIP 分组',
  description: '高价用户分组',
  ratioBasisPoints: 12000,
  pointsPerUsd: 2,
  pointsPerCny: 200,
  allChannels: false,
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
      ['email_domain_whitelist', { value: ['a.com'], revision: 2 }],
    ])
    const { port } = fakePolicySettings(store)
    const groups = fakeGroups()
    const ports = makePorts(port, groups.port)

    const row = await ports.getPolicySetting('access')
    expect(row).not.toBeNull()
    expect(row?.registrationEnabled).toBe(true)
    expect(row?.linuxdoClientAuthMethod).toBe('client_secret_post')
    expect(row?.linuxdoClientId).toBe('cid')
    const revisionByKey = row?.revisionByKey as Record<string, number>
    expect(revisionByKey).toEqual({
      sms_email_registration: 3,
      linuxdo_oauth: 7,
      email_domain_whitelist: 2,
    })
  })

  test('保存逐键带读到的真实 revision；成功回执取各键存储 revision 最大值', async () => {
    const store = new Map<string, StoredRow>([
      ['sms_email_registration', { value: false, revision: 3 }],
      ['linuxdo_oauth', { value: {}, revision: 7 }],
      ['email_domain_whitelist', { value: [], revision: 2 }],
    ])
    const { port, setCalls } = fakePolicySettings(store)
    const groups = fakeGroups()
    const ports = makePorts(port, groups.port)

    const baseline: Record<string, number> = {
      sms_email_registration: 3,
      require_email_on_register: 3,
      require_verification_on_register: 3,
      login_mode: 3,
      agreement_title: 3,
      agreement_content: 3,
      linuxdo_enabled: 3,
      linuxdo_oauth: 7,
      email_domain_whitelist: 2,
    }
    const result = await ports.savePolicySetting('access', ACCESS_DRAFT, baseline)

    expect(result.ok).toBe(true)
    for (const call of setCalls) {
      expect(call.expectedRevision).toBe(baseline[call.key])
    }
    if (result.ok) expect(result.revision).toBeGreaterThan(0)
  })

  test('乐观锁冲突分类为 conflict 并标明失败键，不假成功', async () => {
    const store = new Map<string, StoredRow>([
      ['sms_email_registration', { value: false, revision: 3 }],
      ['linuxdo_oauth', { value: {}, revision: 7 }],
      ['email_domain_whitelist', { value: [], revision: 2 }],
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

  test('空 / 默认键：缺行键不参与 CAS，布尔 / 空域名按默认投影', async () => {
    const store = new Map<string, StoredRow>()
    const { port } = fakePolicySettings(store)
    const groups = fakeGroups()
    const ports = makePorts(port, groups.port)

    const emptyDraft: AdminRow = {
      registrationEnabled: false,
      requireEmail: false,
      requireVerification: false,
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
      allowedDomains: '',
    }
    const result = await ports.savePolicySetting('access', emptyDraft, undefined)
    expect(result.ok).toBe(true)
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
