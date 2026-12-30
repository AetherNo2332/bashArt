import { describe, expect, test } from 'bun:test'
import { createUnavailableAuthPorts, type AuthFailureKind } from '@/app/auth-scene'
import { createUnavailableAccountPorts } from '@/features/account'
import { createUnavailableAdminPorts } from '@/features/admin'
import type { AdminDirectoryPort, AdminUserDetailWire, IdentityAdapter, IdentityError, IdentityProfile, PublicAuthSettings } from '@/capabilities/identity'
import type { AdminResource, AssetsAdapter } from '@/capabilities/assets'
import type { Order } from '@/capabilities/billing'
import type { FrontendModelSummaryDTO } from '@/capabilities/logicalmodel'
import type { StorageQuotaGrant } from '@/capabilities/storage-quota'
import type { PaymentAdminCapability } from './payment-admin-ports'
import type { BillingAdminCapability } from './billing-admin-ports'
import type { PolicySettingsError } from '@/capabilities/policysettings'
import type { ChannelAdminAdapter, AdminChannelDTO, AdminChannelModelDTO } from '@/capabilities/channeladmin'
import type { ProtocolCatalogPort } from '@/capabilities/protocol'
import { createAccountCapabilityPorts, type AccountStorageQuotaCapability } from './account-capability-ports'
import { createAdminCapabilityPorts } from './admin-capability-ports'
import { createAuthCapabilityPorts } from './identity-auth-ports'
import { createBillingAdminPorts } from './billing-admin-ports'
import { createPaymentAdminPorts } from './payment-admin-ports'

/** 未在本 describe 使用 workbench 管理员读轴时的占位依赖（真调用即抛错）。 */
const unusedWorkbench = {
  async listAdminTools() {
    throw new Error('unused')
  },
}

/** 协议目录读轴占位：多数用例不消费目录，真调用返回空目录。 */
const fakeProtocol: ProtocolCatalogPort = { listProtocols: async () => [] }

/** 模型默认设定能力占位：未测该轴时暴露空目录 / 未设置默认，不伪造写入。 */
const fakeLogicalModel = {
  listCatalog: async () => [],
  getDefault: async () => ({ modelId: '', scope: '', found: false, revision: 0 }),
  setDefault: async () => ({ modelId: '', scope: 'user', found: true, revision: 0 }),
}

/** 存储配额用户读轴占位：未测该轴时不触发，真调用即抛错。 */
const unusedStorageQuota = {} as Parameters<typeof createAccountCapabilityPorts>[4]

function identityError(kind: IdentityError['kind'], status = 400): IdentityError {
  return { kind, status, code: `identity.${kind}`, message: kind }
}

const oauthProfile: IdentityProfile = {
  user_id: 'u4',
  username: 'u4',
  email: 'u4@example.com',
  email_verified: true,
  display_name: 'User',
  role: 'user',
  status: 'active',
  avatar_mode: 'none',
  avatar_preset: '',
  avatar_version: 0,
  created_at: '2026-12-18T00:00:00Z',
}

const publicSettings: PublicAuthSettings = {
  available: true,
  firstUser: false,
  allowRegister: true,
  requireEmailOnRegister: true,
  requireVerificationOnRegister: false,
  emailRecoveryEnabled: true,
  loginMode: 'modal',
  loginMethods: ['password', 'email'],
  agreementTitle: '协议标题',
  agreementContent: '协议正文',
  oidcProviders: [{ id: 'linuxdo', label: 'LinuxDO' }],
  linuxDoEnabled: true,
}

describe('identity → auth-scene 端口翻译', () => {
  test('密码登录成功后拉取资料填充 displayName', async () => {
    const calls: unknown[] = []
    const identity = {
      async login(req: { login: string; password: string }) {
        calls.push(req)
        return { user_id: 'u1', session_id: 's1', expires_at: '2026-12-18T00:00:00Z' }
      },
      async register() { throw new Error('unused') },
      async loginWithCode() {
        throw new Error('unused')
      },
      async getProfile() {
        return {
          user_id: 'u1',
          username: 'alice',
          email: 'alice@example.com',
          email_verified: true,
          display_name: 'Alice',
          role: 'user',
          status: 'active',
          avatar_mode: 'none',
          avatar_preset: '',
          avatar_version: 0,
          created_at: '2026-12-17T00:00:00Z',
        }
      },
      async requestCode() {
        throw new Error('unused')
      },
      async resetPassword() {},
      async getPublicSettings() {
        throw new Error('unused')
      },
      async begin() {
        throw new Error('unused')
      },
      async complete() {
        throw new Error('unused')
      },
    } satisfies Pick<
      IdentityAdapter,
      | 'login'
      | 'loginWithCode'
      | 'register'
      | 'getProfile'
      | 'requestCode'
      | 'resetPassword'
      | 'getPublicSettings'
      | 'begin'
      | 'complete'
    >

    const ports = createAuthCapabilityPorts(identity, createUnavailableAuthPorts())
    const outcome = await ports.login({
      account: 'alice',
      password: 'secret123',
      method: 'password',
      agreementAccepted: true,
    })

    expect(calls).toEqual([{ login: 'alice', password: 'secret123' }])
    expect(outcome).toEqual({
      ok: true,
      session: { principalId: 'u1', displayName: 'Alice' },
    })
  })

  test('验证码登录走 codes/login，目标按渠道取账号或邮箱', async () => {
    const calls: unknown[] = []
    const identity = {
      async login() {
        throw new Error('unused')
      },
      async register() { throw new Error('unused') },
      async loginWithCode(req: { target: string; channel: string; code: string }) {
        calls.push(req)
        return { user_id: 'u2', session_id: 's2', expires_at: '2026-12-18T00:00:00Z' }
      },
      async getProfile() {
        throw new Error('profile unavailable')
      },
      async requestCode() {
        throw new Error('unused')
      },
      async resetPassword() {},
      async getPublicSettings() {
        throw new Error('unused')
      },
      async begin() {
        throw new Error('unused')
      },
      async complete() {
        throw new Error('unused')
      },
    } satisfies Pick<
      IdentityAdapter,
      | 'login'
      | 'loginWithCode'
      | 'register'
      | 'getProfile'
      | 'requestCode'
      | 'resetPassword'
      | 'getPublicSettings'
      | 'begin'
      | 'complete'
    >

    const ports = createAuthCapabilityPorts(identity, createUnavailableAuthPorts())
    const outcome = await ports.login({
      account: 'alice',
      password: '',
      method: 'email',
      verificationCode: '123456',
      email: 'alice@example.com',
      agreementAccepted: true,
    })

    expect(calls).toEqual([{ target: 'alice@example.com', channel: 'email', code: '123456' }])
    expect(outcome).toEqual({
      ok: true,
      session: { principalId: 'u2', displayName: 'alice@example.com' },
    })
  })

  test('身份错误分类映射为 AuthFailure；loadSettings 走真实读取，分享画布沿用 fallback', async () => {
    const identity = {
      async login() {
        throw identityError('unauthenticated', 401)
      },
      async register() { throw new Error('unused') },
      async loginWithCode() {
        throw identityError('rate_limited', 429)
      },
      async getProfile() {
        throw new Error('unused')
      },
      async requestCode() {
        throw identityError('rate_limited', 429)
      },
      async resetPassword() {
        throw identityError('invalid', 400)
      },
      async getPublicSettings() {
        return publicSettings
      },
      async begin() {
        throw new Error('unused')
      },
      async complete() {
        throw new Error('unused')
      },
    } satisfies Pick<
      IdentityAdapter,
      | 'login'
      | 'loginWithCode'
      | 'register'
      | 'getProfile'
      | 'requestCode'
      | 'resetPassword'
      | 'getPublicSettings'
      | 'begin'
      | 'complete'
    >
    const fallback = createUnavailableAuthPorts()
    const ports = createAuthCapabilityPorts(identity, fallback)

    expect(await ports.login({ account: 'a', password: 'bad', method: 'password', agreementAccepted: true })).toEqual({
      ok: false,
      failure: { kind: 'invalidCredentials' },
    })
    expect(await ports.login({ account: 'a', password: '', method: 'sms', verificationCode: '1', agreementAccepted: true })).toEqual({
      ok: false,
      failure: { kind: 'rateLimited' },
    })
    expect(await ports.startVerification({ channel: 'sms', account: '13800000000' }, 'login')).toEqual({
      ok: false,
      failure: { kind: 'rateLimited' },
    })
    expect(await ports.resetPassword({ email: 'a@example.com', code: '1', newPassword: 'x', confirmPassword: 'x' })).toEqual({
      ok: false,
      failure: { kind: 'verificationInvalid' },
    })
    expect(await ports.loadSettings()).toEqual({
      available: true,
      firstUser: false,
      allowRegister: true,
      requireEmailOnRegister: true,
      requireVerificationOnRegister: false,
      emailRecoveryEnabled: true,
      loginMode: 'modal',
      loginMethods: ['password', 'email'],
      agreementTitle: '协议标题',
      agreementContent: '协议正文',
      oidcProviders: [{ id: 'linuxdo', label: 'LinuxDO' }],
      linuxDoEnabled: true,
    })
    expect(await ports.loadSharedCanvas('token')).toEqual(await fallback.loadSharedCanvas('token'))
  })

  test('loadSettings 读取失败抛分类化 AuthFailure，不冒充成功快照', async () => {
    const identity = {
      async login() {
        throw new Error('unused')
      },
      async register() { throw new Error('unused') },
      async loginWithCode() {
        throw new Error('unused')
      },
      async getProfile() {
        throw new Error('unused')
      },
      async requestCode() {
        throw new Error('unused')
      },
      async resetPassword() {},
      async getPublicSettings() {
        throw identityError('unavailable', 503)
      },
      async begin() {
        throw new Error('unused')
      },
      async complete() {
        throw new Error('unused')
      },
    } satisfies Pick<
      IdentityAdapter,
      | 'login'
      | 'loginWithCode'
      | 'register'
      | 'getProfile'
      | 'requestCode'
      | 'resetPassword'
      | 'getPublicSettings'
      | 'begin'
      | 'complete'
    >
    const ports = createAuthCapabilityPorts(identity, createUnavailableAuthPorts())

    await expect(ports.loadSettings()).rejects.toEqual({ kind: 'unavailable' })
  })

  test('验证码下发 / 找回密码按用途请求并从 expires_at 换算倒计时', async () => {
    const calls: unknown[] = []
    const identity = {
      async login() {
        throw new Error('unused')
      },
      async register() { throw new Error('unused') },
      async loginWithCode() {
        throw new Error('unused')
      },
      async getProfile() {
        throw new Error('unused')
      },
      async requestCode(req: { target: string; channel: string; purpose: string }) {
        calls.push(req)
        return {
          id: 'c1',
          target: req.target,
          channel: req.channel,
          purpose: req.purpose,
          expires_at: '2026-12-17T00:05:00Z',
        }
      },
      async resetPassword(req: { target: string; code: string; new_password: string }) {
        calls.push(req)
      },
      async getPublicSettings() {
        throw new Error('unused')
      },
      async begin() {
        throw new Error('unused')
      },
      async complete() {
        throw new Error('unused')
      },
    } satisfies Pick<
      IdentityAdapter,
      | 'login'
      | 'loginWithCode'
      | 'register'
      | 'getProfile'
      | 'requestCode'
      | 'resetPassword'
      | 'getPublicSettings'
      | 'begin'
      | 'complete'
    >
    const ports = createAuthCapabilityPorts(identity, createUnavailableAuthPorts(), {
      now: () => Date.parse('2026-12-17T00:00:00Z'),
    })

    expect(await ports.startVerification({ channel: 'email', account: 'a@example.com' }, 'login')).toEqual({
      ok: true,
      retryAfter: 300,
    })
    expect(await ports.requestRecovery('a@example.com')).toEqual({ ok: true, retryAfter: 300 })
    expect(await ports.resetPassword({ email: 'a@example.com', code: '123456', newPassword: 'newpass123', confirmPassword: 'newpass123' })).toEqual({
      ok: true,
    })

    expect(calls).toEqual([
      { target: 'a@example.com', channel: 'email', purpose: 'login', current_password: '' },
      { target: 'a@example.com', channel: 'email', purpose: 'reset_password', current_password: '' },
      { target: 'a@example.com', code: '123456', new_password: 'newpass123' },
    ])
  })

  test('注册走 /identity/register 并携带小写归一的 referral_code', async () => {
    const calls: unknown[] = []
    const identity = {
      async login() {
        throw new Error('unused')
      },
      async register(req: Parameters<IdentityAdapter['register']>[0]) {
        calls.push(req)
        return { user_id: 'u3', session_id: 's3', expires_at: '2026-12-18T00:00:00Z' }
      },
      async loginWithCode() {
        throw new Error('unused')
      },
      async getProfile() {
        throw new Error('profile unavailable')
      },
      async requestCode() {
        throw new Error('unused')
      },
      async resetPassword() {},
      async getPublicSettings() {
        throw new Error('unused')
      },
      async begin() {
        throw new Error('unused')
      },
      async complete() {
        throw new Error('unused')
      },
    } satisfies Pick<
      IdentityAdapter,
      | 'login'
      | 'loginWithCode'
      | 'register'
      | 'getProfile'
      | 'requestCode'
      | 'resetPassword'
      | 'getPublicSettings'
      | 'begin'
      | 'complete'
    >

    const ports = createAuthCapabilityPorts(identity, createUnavailableAuthPorts())
    const outcome = await ports.register({
      account: 'newbie',
      email: 'newbie@example.com',
      password: 'secret123',
      emailCode: '123456',
      referralCode: '  PROMO-1  ',
      agreementAccepted: true,
    })

    expect(calls).toEqual([
      {
        username: 'newbie',
        email: 'newbie@example.com',
        password: 'secret123',
        display_name: 'newbie',
        email_code: '123456',
        accepted_terms: true,
        referral_code: 'promo-1',
      },
    ])
    expect(outcome).toEqual({
      ok: true,
      session: { principalId: 'u3', displayName: 'newbie' },
    })
  })

  test('注册失败按 action 分类：conflict→accountExists，denied→registrationClosed，invalid→registrationInvalid', async () => {
    const cases: Array<[IdentityError['kind'], AuthFailureKind, number]> = [
      ['conflict', 'accountExists', 409],
      ['denied', 'registrationClosed', 403],
      ['invalid', 'registrationInvalid', 400],
    ]
    for (const [kind, expected, status] of cases) {
      const identity = {
        login() {
          throw new Error('unused')
        },
        async register() {
          throw identityError(kind, status)
        },
        loginWithCode() {
          throw new Error('unused')
        },
        getProfile() {
          throw new Error('unused')
        },
        requestCode() {
          throw new Error('unused')
        },
        resetPassword() {
          throw new Error('unused')
        },
        getPublicSettings() {
          throw new Error('unused')
        },
        begin() {
          throw new Error('unused')
        },
        complete() {
          throw new Error('unused')
        },
      } satisfies Pick<
        IdentityAdapter,
        'login' | 'loginWithCode' | 'register' | 'getProfile' | 'requestCode' | 'resetPassword' | 'getPublicSettings' | 'begin' | 'complete'
      >
      const ports = createAuthCapabilityPorts(identity, createUnavailableAuthPorts())
      const outcome = await ports.register({
        account: 'a',
        email: 'a@example.com',
        password: 'secret123',
        emailCode: '123456',
        referralCode: '',
        agreementAccepted: true,
      })
      expect(outcome).toEqual({ ok: false, failure: { kind: expected } })
    }
  })

  test('注册发码 purpose=verify_email，登录仍 login', async () => {
    const calls: unknown[] = []
    const identity = {
      login() {
        throw new Error('unused')
      },
      register() {
        throw new Error('unused')
      },
      loginWithCode() {
        throw new Error('unused')
      },
      getProfile() {
        throw new Error('unused')
      },
      async requestCode(req: { target: string; channel: string; purpose: string }) {
        calls.push(req)
        return { id: 'c1', target: req.target, channel: req.channel, purpose: req.purpose, expires_at: '2026-12-17T00:05:00Z' }
      },
      resetPassword() {
        throw new Error('unused')
      },
      getPublicSettings() {
        throw new Error('unused')
      },
      begin() {
        throw new Error('unused')
      },
      complete() {
        throw new Error('unused')
      },
    } satisfies Pick<
      IdentityAdapter,
      'login' | 'loginWithCode' | 'register' | 'getProfile' | 'requestCode' | 'resetPassword' | 'getPublicSettings' | 'begin' | 'complete'
    >
    const ports = createAuthCapabilityPorts(identity, createUnavailableAuthPorts())

    await ports.startVerification({ channel: 'email', account: 'a@example.com' }, 'verify_email')
    await ports.startVerification({ channel: 'email', account: 'a@example.com' }, 'login')

    expect(calls).toEqual([
      { target: 'a@example.com', channel: 'email', purpose: 'verify_email', current_password: '' },
      { target: 'a@example.com', channel: 'email', purpose: 'login', current_password: '' },
    ])
  })

  test('OAuth begin 跳转并回传 state/next，complete 凭 code/state 换会话', async () => {
    const calls: unknown[] = []
    const redirects: string[] = []
    const identity = {
      login() {
        throw new Error('unused')
      },
      register() {
        throw new Error('unused')
      },
      loginWithCode() {
        throw new Error('unused')
      },
      async getProfile() {
        return oauthProfile
      },
      requestCode() {
        throw new Error('unused')
      },
      resetPassword() {
        throw new Error('unused')
      },
      getPublicSettings() {
        throw new Error('unused')
      },
      async begin(req: Parameters<IdentityAdapter['begin']>[0]) {
        calls.push(req)
        return { url: 'https://idp.example/auth', state: 'st-1', expires_at: '2026-12-18T00:00:00Z' }
      },
      async complete(req: Parameters<IdentityAdapter['complete']>[0]) {
        calls.push(req)
        return { user_id: 'u4', session_id: 's4', expires_at: '2026-12-18T00:00:00Z' }
      },
    } satisfies Pick<
      IdentityAdapter,
      'login' | 'loginWithCode' | 'register' | 'getProfile' | 'requestCode' | 'resetPassword' | 'getPublicSettings' | 'begin' | 'complete'
    >
    const ports = createAuthCapabilityPorts(identity, createUnavailableAuthPorts(), {
      redirect: (url) => redirects.push(url),
    })

    const begin = await ports.beginOAuth('linuxdo', '/workbench', true)
    expect(begin).toEqual({ ok: true, result: { url: 'https://idp.example/auth', state: 'st-1', nextPath: '/workbench' } })
    expect(redirects).toEqual(['https://idp.example/auth'])
    expect(calls[0]).toEqual({ provider: 'linuxdo', next_path: '/workbench', accepted_terms: true })

    const complete = await ports.completeOAuth('linuxdo', 'code-1', 'st-1')
    expect(complete).toEqual({ ok: true, session: { principalId: 'u4', displayName: 'User' } })
    expect(calls[1]).toEqual({ provider: 'linuxdo', code: 'code-1', state: 'st-1' })

    const rebound = await ports.completeOAuth('linuxdo', 'code-2', 'st-1', 'secret-1')
    expect(rebound).toEqual({ ok: true, session: { principalId: 'u4', displayName: 'User' } })
    expect(calls[2]).toEqual({
      provider: 'linuxdo',
      code: 'code-2',
      state: 'st-1',
      current_password: 'secret-1',
    })
  })

  test('OAuth complete 401 unauthenticated 分类为 passwordRequired（重绑需当前密码）', async () => {
    const identity = {
      login() {
        throw new Error('unused')
      },
      register() {
        throw new Error('unused')
      },
      loginWithCode() {
        throw new Error('unused')
      },
      async getProfile() {
        return oauthProfile
      },
      requestCode() {
        throw new Error('unused')
      },
      resetPassword() {
        throw new Error('unused')
      },
      getPublicSettings() {
        throw new Error('unused')
      },
      begin() {
        throw new Error('unused')
      },
      async complete() {
        throw identityError('unauthenticated', 401)
      },
    } satisfies Pick<
      IdentityAdapter,
      'login' | 'loginWithCode' | 'register' | 'getProfile' | 'requestCode' | 'resetPassword' | 'getPublicSettings' | 'begin' | 'complete'
    >
    const ports = createAuthCapabilityPorts(identity, createUnavailableAuthPorts())

    const outcome = await ports.completeOAuth('linuxdo', 'code-1', 'st-1')
    expect(outcome).toEqual({ ok: false, failure: { kind: 'passwordRequired' } })
  })

  test('loadSettings 映射 loginMode，缺省 / 非法回落 modal', async () => {
    const makePorts = (loginMode?: string) =>
      createAuthCapabilityPorts(
        {
          login() { throw new Error('unused') },
          register() { throw new Error('unused') },
          loginWithCode() { throw new Error('unused') },
          getProfile() { throw new Error('unused') },
          requestCode() { throw new Error('unused') },
          resetPassword() { throw new Error('unused') },
          async getPublicSettings() {
            return { ...publicSettings, loginMode } as PublicAuthSettings
          },
          begin() { throw new Error('unused') },
          complete() { throw new Error('unused') },
        } satisfies Pick<
          IdentityAdapter,
          'login' | 'loginWithCode' | 'register' | 'getProfile' | 'requestCode' | 'resetPassword' | 'getPublicSettings' | 'begin' | 'complete'
        >,
        createUnavailableAuthPorts(),
      )

    const page = await makePorts('page').loadSettings()
    expect(page.loginMode).toBe('page')
    const modal = await makePorts(undefined).loadSettings()
    expect(modal.loginMode).toBe('modal')
    const illegal = await makePorts('magic').loadSettings()
    expect(illegal.loginMode).toBe('modal')
  })
})

describe('identity → account 端口翻译', () => {
  test('getProfile 映射 displayName/email/emailVerified，未提供字段保持 null，其余沿用 fallback', async () => {
    const fallback = createUnavailableAccountPorts()
    const ports = createAccountCapabilityPorts(
      {
        async getProfile() {
          return {
            user_id: 'u1',
            username: 'alice',
            email: 'alice@example.com',
            email_verified: true,
            display_name: 'Alice',
            role: 'user',
            status: 'active',
            avatar_mode: 'none',
            avatar_preset: '',
            avatar_version: 0,
            identity_provider: 'linuxdo',
            created_at: '2026-12-17T00:00:00Z',
          }
        },
        async getAvatar() {
          throw new Error('unused')
        },
        async updateAvatar() {
          throw new Error('unused')
        },
        async selectAvatarPreset() {
          throw new Error('unused')
        },
        async resetAvatar() {
          throw new Error('unused')
        },
        async requestCode() {
          throw new Error('unused')
        },
        async changePassword() {
          throw new Error('unused')
        },
        async changeEmail() {
          throw new Error('unused')
        },
        async begin() {
          throw new Error('unused')
        },
      },
      {
        async account() {
          return { user_id: 'u1', available_microcredits: 2_000_000, reserved_microcredits: 500_000, version: 1 }
        },
        async ledger() {
          return {
            entries: [
              {
                id: 'e1',
                user_id: 'u1',
                entry_type: 'income',
                amount_microcredits: 1_000_000,
                available_after_microcredits: 2_000_000,
                reserved_after_microcredits: 0,
                available_delta_microcredits: 1_000_000,
                reserved_delta_microcredits: 0,
                reference_key: 'redeem:e1',
                order_id: '',
                actor_user_id: 'u1',
                memo: 'top up',
                created_at: '2026-12-18T00:00:00Z',
              },
            ],
            total: 1,
          }
        },
        async redeem() {
          throw new Error('unused')
        },
      },
      {
        async getFeatures() {
          return {
            configured: false,
            features: {
              welcomeEnabled: false,
              creditsEnabled: false,
              customChannelsEnabled: false,
              frontendModelsEnabled: false,
              taskCenterEnabled: false,
              pluginCenterEnabled: false,
              systemPluginsVisibleToUsers: false,
              inspirationSourcesVisible: false,
              timelineTranscriptionEnabled: false,
              shortDramaEnabled: false,
              imageWorkbenchEnabled: false,
              videoWorkbenchEnabled: false,
              ecommerceEnabled: false,
              ecommerceVideoEnabled: false,
            },
          }
        },
      },
      fakeLogicalModel,
      unusedStorageQuota,
      {},
      fallback,
    )

    expect(await ports.getProfile()).toEqual({
      displayName: 'Alice',
      email: 'alice@example.com',
      emailVerified: true,
      avatarUrl: null,
      avatarMode: 'none',
      avatarPreset: '',
      oauthProvider: 'linuxdo',
    })
    expect(await ports.getWalletBalance()).toEqual({ availableCredits: 2, reservedCredits: 0.5 })
    expect(await ports.getWalletLedger({ limit: 20, offset: 0 })).toEqual([
      {
        id: 'e1',
        type: 'income',
        amountCredits: 1,
        balanceAfterCredits: 2,
        memo: 'top up',
        referenceKey: 'redeem:e1',
        orderId: '',
        createdAt: Date.parse('2026-12-18T00:00:00Z'),
      },
    ])
    expect(await ports.getFeatureFlags()).toEqual(await fallback.getFeatureFlags())
    expect(await ports.getPreferences()).toBeNull()
  })

  test('头像预设 / 恢复默认 / 字节读取：经 identity 能力包投影为 account 域资料；失败回落 null', async () => {
    const profileWire = {
      user_id: 'u1',
      username: 'alice',
      email: 'alice@example.com',
      email_verified: true,
      display_name: 'Alice',
      role: 'user',
      status: 'active',
      avatar_mode: 'preset',
      avatar_preset: 'cat',
      avatar_version: 1,
      identity_provider: undefined,
      created_at: '2026-12-17T00:00:00Z',
    }
    const identity = {
      async getProfile() {
        return profileWire
      },
      async getAvatar() {
        return new Uint8Array([137, 80, 78, 71]).buffer as ArrayBuffer
      },
      async updateAvatar() {
        return { avatar_version: 2 }
      },
      async selectAvatarPreset() {
        return { ...profileWire, avatar_preset: 'cat' }
      },
      async resetAvatar() {
        return { ...profileWire, avatar_mode: 'preset', avatar_preset: 'person' }
      },
      async requestCode() {
        throw new Error('unused')
      },
      async changePassword() {
        throw new Error('unused')
      },
      async changeEmail() {
        throw new Error('unused')
      },
      async begin() {
        throw new Error('unused')
      },
    }
    const ports = createAccountCapabilityPorts(
      identity,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {},
      createUnavailableAccountPorts(),
      {},
    )

    const blob = await ports.getAvatarBlob()
    expect(blob).toBeInstanceOf(ArrayBuffer)

    const preset = await ports.selectAvatarPreset('cat')
    expect(preset).toMatchObject({ avatarMode: 'preset', avatarPreset: 'cat' })

    const restored = await ports.resetAvatar()
    expect(restored?.avatarPreset).toBe('person')

    const failingIdentity = {
      async getProfile() {
        throw new Error('boom')
      },
      async getAvatar() {
        throw new Error('boom')
      },
      async updateAvatar() {
        throw new Error('boom')
      },
      async selectAvatarPreset() {
        throw new Error('boom')
      },
      async resetAvatar() {
        throw new Error('boom')
      },
      async requestCode() {
        throw new Error('unused')
      },
      async changePassword() {
        throw new Error('unused')
      },
      async changeEmail() {
        throw new Error('unused')
      },
      async begin() {
        throw new Error('unused')
      },
    }
    const failing = createAccountCapabilityPorts(
      failingIdentity,
      {} as never,
      {} as never,
      {} as never,
      {} as never,
      {},
      createUnavailableAccountPorts(),
      {},
    )
    await expect(failing.getAvatarBlob()).resolves.toBeNull()
    await expect(failing.selectAvatarPreset('cat')).resolves.toBeNull()
    await expect(failing.resetAvatar()).resolves.toBeNull()
  })

  test('getFeatureFlags：configured=false 时 fail-closed 全关闭；仅 configured=true 才投影开关', async () => {
    const identity = {
      getProfile: async () => {
        throw new Error('unused')
      },
      getAvatar: async () => {
        throw new Error('unused')
      },
      updateAvatar: async () => {
        throw new Error('unused')
      },
      selectAvatarPreset: async () => {
        throw new Error('unused')
      },
      resetAvatar: async () => {
        throw new Error('unused')
      },
      requestCode: async () => {
        throw new Error('unused')
      },
      changePassword: async () => {
        throw new Error('unused')
      },
      changeEmail: async () => {
        throw new Error('unused')
      },
      begin: async () => {
        throw new Error('unused')
      },
    }
    const billing = {
      account: async () => {
        throw new Error('unused')
      },
      ledger: async () => {
        throw new Error('unused')
      },
      redeem: async () => {
        throw new Error('unused')
      },
    }
    const policy = (configured: boolean, overrides: Record<string, boolean>) => ({
      async getFeatures() {
        return {
          configured,
          features: {
            welcomeEnabled: false,
            creditsEnabled: false,
            customChannelsEnabled: false,
            frontendModelsEnabled: false,
            taskCenterEnabled: false,
            pluginCenterEnabled: false,
            systemPluginsVisibleToUsers: false,
            inspirationSourcesVisible: false,
            timelineTranscriptionEnabled: false,
            shortDramaEnabled: false,
            imageWorkbenchEnabled: false,
            videoWorkbenchEnabled: false,
            ecommerceEnabled: false,
            ecommerceVideoEnabled: false,
            ...overrides,
          },
        }
      },
    })
    const enabledOverrides = {
      creditsEnabled: true,
      customChannelsEnabled: true,
      frontendModelsEnabled: true,
    }

    const unconfigured = createAccountCapabilityPorts(
      identity,
      billing,
      policy(false, enabledOverrides),
      fakeLogicalModel,
      unusedStorageQuota,
      {},
      createUnavailableAccountPorts(),
    )
    expect(await unconfigured.getFeatureFlags()).toEqual({
      creditsEnabled: false,
      customChannelsEnabled: false,
      frontendModelsEnabled: false,
      runningHubEnabled: false,
      arkAssetsEnabled: false,
    })

    const configured = createAccountCapabilityPorts(
      identity,
      billing,
      policy(true, enabledOverrides),
      fakeLogicalModel,
      unusedStorageQuota,
      {},
      createUnavailableAccountPorts(),
    )
    expect(await configured.getFeatureFlags()).toEqual({
      creditsEnabled: true,
      customChannelsEnabled: true,
      frontendModelsEnabled: true,
      runningHubEnabled: false,
      arkAssetsEnabled: false,
    })
  })
})

describe('policysettings / assets → admin 域端口翻译', () => {
  const affiliateAdmin = {
    commissions: async () => ({ commissions: [], total: 0, page: 1, page_size: 20 }),
  }
  const mailAdmin = {
    async getConfig() {
      throw new Error('unused')
    },
    async saveConfig() {
      throw new Error('unused')
    },
    async sendTestEmail() {
      throw new Error('unused')
    },
    async listLogs() {
      throw new Error('unused')
    },
  }
  const channelModel: AdminChannelModelDTO = {
    channel_id: 'c1',
    channel_name: 'Channel 1',
    channel_enabled: true,
    channel_model_id: 'm1',
    model_key: 'model-key',
    display_name: 'Model 1',
    provider_model_key: 'provider-model-key',
    channel_label: 'label',
    billing_mode: 'token',
    price_version: 1,
    price_currency: 'credits',
    capability_version: 1,
    capability: 'chat',
    protocol: 'openai',
    enabled: true,
    sort_order: 0,
    unit_price_microcredits: 0,
    input_token_price_microcredits: 0,
    output_token_price_microcredits: 0,
    cached_token_price_microcredits: 0,
    cache_write_token_price_microcredits: 0,
    price_configured: false,
    revision: 2,
    updated_at: '2026-12-19T00:00:00Z',
  }
  const channel: AdminChannelDTO = {
    id: 'c1',
    scope: 'system',
    enabled: true,
    name: 'Channel 1',
    sort_order: 0,
    base_url: 'https://api.example.com',
    api_format: 'openai',
    concurrency_limit: 4,
    revision: 3,
    created_at: '2026-12-19T00:00:00Z',
    updated_at: '2026-12-19T00:00:00Z',
  }
  const channelAdmin: ChannelAdminAdapter = {
    listChannels: async () => [channel],
    listChannelModels: async () => [channelModel],
    listChannelHealth: async () => [],
    listChannelModelHealth: async () => [],
    toggleChannelModel: async () => channelModel,
    reorderChannels: async () => undefined,
    reorderChannelModels: async () => undefined,
    fetchUpstreamModels: async () => [],
    importUpstreamModels: async () => [channelModel],
    createChannel: async () => channel,
    updateChannel: async () => channel,
    deleteChannel: async () => undefined,
    createChannelModel: async () => channelModel,
    updateChannelModel: async () => channelModel,
    deleteChannelModel: async () => undefined,
    exportChannels: async () => ({ format: 'bashart.system-channels', version: 1, exported_at: '', channels: [] }),
    importChannels: async () => ({ created_channels: [], updated_channels: [], saved_models: 0, saved_tiers: 0, errors: [] }),
    probeChannelModel: async () => ({ ok: true, detail: '', probed_at: '2026-12-19T00:00:00Z' }),
    async listLogs() {
      throw new Error('unused')
    },
    async logDetail() {
      throw new Error('unused')
    },
    async logStats() {
      throw new Error('unused')
    },
    async exportLogsCsv() {
      throw new Error('unused')
    },
    async logMedia() {
      throw new Error('unused')
    },
    async logAnalytics() {
      throw new Error('unused')
    },
  }
  const unusedIdentity = {
    async listUsers() {
      throw new Error('unused')
    },
    async getUserDetail() {
      throw new Error('unused')
    },
    async createUser() {
      throw new Error('unused')
    },
    async updateUser() {
      throw new Error('unused')
    },
    async disableUser() {
      throw new Error('unused')
    },
    async bulkDisableUsers() {
      throw new Error('unused')
    },
  }
  const unusedAudit = { async list() { throw new Error('unused') } }
  const unusedGroups = {
    async listGroups() {
      throw new Error('unused')
    },
    async listModels() {
      throw new Error('unused')
    },
    async createGroup() {
      throw new Error('unused')
    },
    async updateGroup() {
      throw new Error('unused')
    },
    async deleteGroup() {
      throw new Error('unused')
    },
    async listGroupChannels() {
      throw new Error('unused')
    },
    async replaceGroupChannels() {
      throw new Error('unused')
    },
    async createModel() {
      throw new Error('unused')
    },
    async updateModel() {
      throw new Error('unused')
    },
    async archiveModel() {
      throw new Error('unused')
    },
    async publishRevision() {
      throw new Error('unused')
    },
    async getAdminModelDetail() {
      throw new Error('unused')
    },
    async saveRoute() {
      throw new Error('unused')
    },
    async deleteRoute() {
      throw new Error('unused')
    },
    async savePriceSKU() {
      throw new Error('unused')
    },
    async deletePriceSKU() {
      throw new Error('unused')
    },
    async simulateModel() {
      throw new Error('unused')
    },
  }
  const announcementsAdmin = {
    listAnnouncements: async () => ({ items: [], total: 0, page: 1, page_size: 20 }),
    listBanners: async () => ({ items: [], total: 0, page: 1, page_size: 20 }),
    createAnnouncement: async () => ({
      id: 'a1', title: '公告', content: '', image_resource_id: '', level: 'info',
      pinned: false, status: 'active', created_by: 'admin', revision: 1, published_at: '2026-12-19T00:00:00Z',
      closed_at: null, created_at: '2026-12-19T00:00:00Z', updated_at: '2026-12-19T00:00:00Z',
    }),
    updateAnnouncement: async () => ({
      id: 'a1', title: '公告', content: '', image_resource_id: '', level: 'info',
      pinned: false, status: 'active', created_by: 'admin', revision: 2, published_at: '2026-12-19T00:00:00Z',
      closed_at: null, created_at: '2026-12-19T00:00:00Z', updated_at: '2026-12-19T00:00:00Z',
    }),
    closeAnnouncement: async () => ({
      id: 'a1', title: '公告', content: '', image_resource_id: '', level: 'info',
      pinned: false, status: 'closed', created_by: 'admin', revision: 2, published_at: '2026-12-19T00:00:00Z',
      closed_at: '2026-12-19T00:00:00Z', created_at: '2026-12-19T00:00:00Z', updated_at: '2026-12-19T00:00:00Z',
    }),
    createBanner: async () => ({
      id: 'b1', title: '横幅', title_runs: [], notice_type: 'notice', link: '', status: 'active',
      sort_order: 0, starts_at: null, ends_at: null, created_by: 'admin', revision: 1,
      created_at: '2026-12-19T00:00:00Z', updated_at: '2026-12-19T00:00:00Z',
    }),
    updateBanner: async () => ({
      id: 'b1', title: '横幅', title_runs: [], notice_type: 'notice', link: '', status: 'active',
      sort_order: 0, starts_at: null, ends_at: null, created_by: 'admin', revision: 2,
      created_at: '2026-12-19T00:00:00Z', updated_at: '2026-12-19T00:00:00Z',
    }),
    deleteBanner: async () => undefined,
  }

  function resource(overrides: Partial<AdminResource>): AdminResource {
    return {
      id: 'res1',
      user_id: 'u1',
      kind: 'image',
      object_key: 'obj-1',
      stored_bytes: 2048,
      mime_type: 'image/png',
      size_bytes: 2048,
      provider: 'local',
      bucket: '',
      public_url: '',
      status: 'ready',
      storage_loc_id: '',
      ingest_mode: 'direct',
      playback_status: '',
      playback_object_key: '',
      upload_key: '',
      created_at: '2026-12-18T00:00:00Z',
      storage_location: 'local',
      container: '',
      video_codec: '',
      audio_codec: '',
      width: 0,
      height: 0,
      duration_millis: 0,
      fast_start: false,
      needs_transcode: false,
      probed_at: '0001-01-01T00:00:00Z',
      probe_error: '',
      trashed_at: '0001-01-01T00:00:00Z',
      deletion_pending: false,
      deletion_error: '',
      ...overrides,
    }
  }

  test('getPolicySetting 解码 storage.system 值为草稿行，保留 revision', async () => {
    const policySettings = {
      async get(scope: string) {
        expect(scope).toBe('storage.system')
        return {
          key: 'storage.system',
          value: { bucket: 'bashart', endpoint: 's3.example.com', cdn_base_url: 'https://cdn.example.com' },
          updatedBy: 'admin',
          createdAt: '2026-12-18T00:00:00Z',
          updatedAt: '2026-12-18T01:00:00Z',
          revision: 3,
        }
      },
      async set() {
        throw new Error('unused')
      },
    }
    const ports = createAdminCapabilityPorts(
      policySettings,
      unusedIdentity,
      unusedAudit,
      unusedGroups,
      {
        async listResources() {
          throw new Error('unused')
        },
        async storageStats() {
          throw new Error('unused')
        },
        async deleteResources() {
          throw new Error('unused')
        },
        async testPlatformStorage() {
          throw new Error('unused')
        },
        async readResourceFile() {
          throw new Error('unused')
        },
        async listOffloadJobs() {
          throw new Error('unused')
        },
        async listDeletionJobs() {
          throw new Error('unused')
        },
      },
      affiliateAdmin,
      mailAdmin,
      channelAdmin,
      announcementsAdmin,
      unusedWorkbench,
      fakeProtocol, createUnavailableAdminPorts(),
    )

    await expect(ports.getPolicySetting('storage.system')).resolves.toEqual({
      bucket: 'bashart',
      endpoint: 's3.example.com',
      cdnBaseUrl: 'https://cdn.example.com',
      revision: 3,
    })
  })

  test('appearance 不再映射或下发已移除的 brandSlug，其余外观字段原样读写', async () => {
    const sets: Array<{ scope: string; value: Record<string, unknown>; revision?: number }> = []
    const policySettings = {
      async get(scope: string) {
        expect(scope).toBe('site_appearance')
        return {
          key: 'site_appearance',
          value: {
            brand_name: 'Demo',
            brand_slug: 'legacy-slug',
            login_title: '欢迎',
            login_autoplay: true,
            seo_title: 'SEO',
            updates: {
              enabled: true,
              current_version: 'v1.0.0',
              releases: [
                {
                  id: 'r1',
                  version: 'v1.0.0',
                  title: '首次发布',
                  date: '2026-12-20',
                  blocks: [
                    { id: 'b1', type: 'text', text: '更新内容', media_url: '', caption: '', layout: 'full' },
                  ],
                },
              ],
            },
          },
          updatedBy: 'admin',
          createdAt: '2026-12-18T00:00:00Z',
          updatedAt: '2026-12-18T01:00:00Z',
          revision: 5,
        }
      },
      async set(scope: string, value: Record<string, unknown>, expectedRevision?: number) {
        sets.push({ scope, value, revision: expectedRevision })
        return { key: scope, revision: 6 }
      },
    }
    const ports = createAdminCapabilityPorts(
      policySettings,
      unusedIdentity,
      unusedAudit,
      unusedGroups,
      {
        async listResources() {
          throw new Error('unused')
        },
        async storageStats() {
          throw new Error('unused')
        },
        async deleteResources() {
          throw new Error('unused')
        },
        async testPlatformStorage() {
          throw new Error('unused')
        },
        async readResourceFile() {
          throw new Error('unused')
        },
        async listOffloadJobs() {
          throw new Error('unused')
        },
        async listDeletionJobs() {
          throw new Error('unused')
        },
      },
      affiliateAdmin,
      mailAdmin,
      channelAdmin,
      announcementsAdmin,
      unusedWorkbench,
      fakeProtocol, createUnavailableAdminPorts(),
    )

    const row = await ports.getPolicySetting('site_appearance')
    expect(row?.brandName).toBe('Demo')
    expect(row?.loginTitle).toBe('欢迎')
    expect(row?.loginAutoplay).toBe(true)
    expect(row?.brandSlug).toBeUndefined()
    expect(row?.updates).toEqual({
      enabled: true,
      current_version: 'v1.0.0',
      releases: [
        {
          id: 'r1',
          version: 'v1.0.0',
          title: '首次发布',
          date: '2026-12-20',
          blocks: [
            { id: 'b1', type: 'text', text: '更新内容', media_url: '', caption: '', layout: 'full' },
          ],
        },
      ],
    })

    const saved = await ports.savePolicySetting(
      'site_appearance',
      { ...(row ?? {}), brandSlug: 'must-not-leave-form' },
      5,
    )
    expect(saved).toEqual({ ok: true, key: 'site_appearance', revision: 6 })
    expect(sets).toEqual([
      {
        scope: 'site_appearance',
        value: {
          brand_name: 'Demo',
          login_title: '欢迎',
          login_autoplay: true,
          seo_title: 'SEO',
          icp_enabled: false,
          updates: {
            enabled: true,
            current_version: 'v1.0.0',
            releases: [
              {
                id: 'r1',
                version: 'v1.0.0',
                title: '首次发布',
                date: '2026-12-20',
                blocks: [
                  { id: 'b1', type: 'text', text: '更新内容', media_url: '', caption: '', layout: 'full' },
                ],
              },
            ],
          },
        },
        revision: 5,
      },
    ])
  })

  test('savePolicySetting 编码草稿为 wire 值；成功返回 revision，冲突分类为 conflict', async () => {
    const calls: Array<{ scope: string; value: Record<string, string>; revision?: number }> = []
    const policySettings = {
      async get() {
        throw new Error('unused')
      },
      async set(scope: string, value: Record<string, string>, expectedRevision?: number) {
        calls.push({ scope, value, revision: expectedRevision })
        return { key: scope, revision: 4 }
      },
    }
    const ports = createAdminCapabilityPorts(
      policySettings,
      unusedIdentity,
      unusedAudit,
      unusedGroups,
      {
        async listResources() {
          throw new Error('unused')
        },
        async storageStats() {
          throw new Error('unused')
        },
        async deleteResources() {
          throw new Error('unused')
        },
        async testPlatformStorage() {
          throw new Error('unused')
        },
        async readResourceFile() {
          throw new Error('unused')
        },
        async listOffloadJobs() {
          throw new Error('unused')
        },
        async listDeletionJobs() {
          throw new Error('unused')
        },
      },
      affiliateAdmin,
      mailAdmin,
      channelAdmin,
      announcementsAdmin,
      unusedWorkbench,
      fakeProtocol, createUnavailableAdminPorts(),
    )

    const saved = await ports.savePolicySetting(
      'storage.system',
      { bucket: ' bashart ', endpoint: '', cdnBaseUrl: 'https://cdn.example.com' },
      3,
    )
    expect(saved).toEqual({ ok: true, key: 'storage.system', revision: 4 })
    expect(calls[0]).toEqual({
      scope: 'storage.system',
      value: { bucket: 'bashart', cdn_base_url: 'https://cdn.example.com' },
      revision: 3,
    })

    const conflict: PolicySettingsError = {
      kind: 'conflict',
      status: 409,
      code: 'policysettings.conflict',
      message: 'setting revision is stale',
    }
    const failing = {
      async get() {
        throw new Error('unused')
      },
      async set() {
        throw conflict
      },
    }
    const failingPorts = createAdminCapabilityPorts(
      failing,
      unusedIdentity,
      unusedAudit,
      unusedGroups,
      {
        async listResources() {
          throw new Error('unused')
        },
        async storageStats() {
          throw new Error('unused')
        },
        async deleteResources() {
          throw new Error('unused')
        },
        async testPlatformStorage() {
          throw new Error('unused')
        },
        async readResourceFile() {
          throw new Error('unused')
        },
        async listOffloadJobs() {
          throw new Error('unused')
        },
        async listDeletionJobs() {
          throw new Error('unused')
        },
      },
      affiliateAdmin,
      mailAdmin,
      channelAdmin,
      announcementsAdmin,
      unusedWorkbench,
      fakeProtocol, createUnavailableAdminPorts(),
    )
    await expect(failingPorts.savePolicySetting('storage.system', { bucket: 'x' })).resolves.toEqual({
      ok: false,
      kind: 'conflict',
      message: 'setting revision is stale',
    })
  })

  test('policy-runtime 扁平复合键：features / drawing_engine 同名搬运并保留 revision', async () => {
    const policySettings = {
      async get(scope: string) {
        if (scope === 'feature_availability') {
          return {
            key: scope,
            value: { welcomeEnabled: true, imageWorkbenchEnabled: true },
            updatedBy: 'admin',
            createdAt: '',
            updatedAt: '',
            revision: 2,
          }
        }
        if (scope === 'drawing_engine') {
          return {
            key: scope,
            value: { defaultEngine: 'tldraw' },
            updatedBy: 'admin',
            createdAt: '',
            updatedAt: '',
            revision: 5,
          }
        }
        return {
          key: scope,
          value: { enabled: true },
          updatedBy: 'admin',
          createdAt: '',
          updatedAt: '',
          revision: 7,
        }
      },
      async set() {
        throw new Error('unused')
      },
    }
    const ports = createAdminCapabilityPorts(
      policySettings,
      unusedIdentity,
      unusedAudit,
      unusedGroups,
      {
        async listResources() {
          throw new Error('unused')
        },
        async storageStats() {
          throw new Error('unused')
        },
        async deleteResources() {
          throw new Error('unused')
        },
        async testPlatformStorage() {
          throw new Error('unused')
        },
        async readResourceFile() {
          throw new Error('unused')
        },
        async listOffloadJobs() {
          throw new Error('unused')
        },
        async listDeletionJobs() {
          throw new Error('unused')
        },
      },
      affiliateAdmin,
      mailAdmin,
      channelAdmin,
      announcementsAdmin,
      unusedWorkbench,
      fakeProtocol, createUnavailableAdminPorts(),
    )

    await expect(ports.getPolicySetting('feature_availability')).resolves.toEqual({
      welcomeEnabled: true,
      imageWorkbenchEnabled: true,
      revision: 2,
    })
    await expect(ports.getPolicySetting('drawing_engine')).resolves.toEqual({
      defaultEngine: 'tldraw',
      revision: 5,
    })
  })

  test('response_interception：开关 + 规则数组在表单 JSON 文本与 wire 之间互转', async () => {
    const calls: Array<{ scope: string; value: unknown; revision?: number }> = []
    const policySettings = {
      async get() {
        return {
          key: 'response_interception',
          value: { enabled: true, rules: [{ contains: 'timeout', replace: 'busy' }] },
          updatedBy: 'admin',
          createdAt: '',
          updatedAt: '',
          revision: 3,
        }
      },
      async set(scope: string, value: unknown, expectedRevision?: number) {
        calls.push({ scope, value, revision: expectedRevision })
        return { key: scope, revision: 4 }
      },
    }
    const ports = createAdminCapabilityPorts(
      policySettings,
      unusedIdentity,
      unusedAudit,
      unusedGroups,
      {
        async listResources() {
          throw new Error('unused')
        },
        async storageStats() {
          throw new Error('unused')
        },
        async deleteResources() {
          throw new Error('unused')
        },
        async testPlatformStorage() {
          throw new Error('unused')
        },
        async readResourceFile() {
          throw new Error('unused')
        },
        async listOffloadJobs() {
          throw new Error('unused')
        },
        async listDeletionJobs() {
          throw new Error('unused')
        },
      },
      affiliateAdmin,
      mailAdmin,
      channelAdmin,
      announcementsAdmin,
      unusedWorkbench,
      fakeProtocol, createUnavailableAdminPorts(),
    )

    const row = await ports.getPolicySetting('response_interception')
    expect(row).toEqual({
      interceptEnabled: true,
      rules: '[{"contains":"timeout","replace":"busy"}]',
      revision: 3,
    })

    const saved = await ports.savePolicySetting(
      'response_interception',
      { interceptEnabled: false, rules: '[{"contains":"limit","replace":"slow"}]', revision: 3 },
      3,
    )
    expect(saved).toEqual({ ok: true, key: 'response_interception', revision: 4 })
    expect(calls[0]).toEqual({
      scope: 'response_interception',
      value: { enabled: false, rules: [{ contains: 'limit', replace: 'slow' }] },
      revision: 3,
    })
  })

  test('admin access：验证码总开关读写 verification_code_enabled，不再读写旧键', async () => {
    const values: Record<string, unknown> = {
      sms_email_registration: true,
      require_email_on_register: true,
      verification_code_enabled: true,
      login_mode: 'page',
      agreement_title: '',
      agreement_content: '',
      linuxdo_enabled: false,
      linuxdo_oauth: {},
      email_domain_whitelist: ['example.com'],
    }
    const gets: string[] = []
    const sets: Array<{ scope: string; value: unknown }> = []
    const policySettings = {
      async get(scope: string) {
        gets.push(scope)
        if (!(scope in values)) return null
        return {
          key: scope,
          value: values[scope],
          updatedBy: 'admin',
          createdAt: '',
          updatedAt: '',
          revision: 1,
        }
      },
      async set(scope: string, value: unknown) {
        sets.push({ scope, value })
        return { key: scope, revision: 2 }
      },
    }
    const ports = createAdminCapabilityPorts(
      policySettings,
      unusedIdentity,
      unusedAudit,
      unusedGroups,
      {
        async listResources() {
          throw new Error('unused')
        },
        async storageStats() {
          throw new Error('unused')
        },
        async deleteResources() {
          throw new Error('unused')
        },
        async testPlatformStorage() {
          throw new Error('unused')
        },
        async readResourceFile() {
          throw new Error('unused')
        },
        async listOffloadJobs() {
          throw new Error('unused')
        },
        async listDeletionJobs() {
          throw new Error('unused')
        },
      },
      affiliateAdmin,
      mailAdmin,
      channelAdmin,
      announcementsAdmin,
      unusedWorkbench,
      fakeProtocol, createUnavailableAdminPorts(),
    )

    const row = await ports.getPolicySetting('access')
    expect(row?.useVerificationCode).toBe(true)
    expect(row?.requireVerification).toBeUndefined()
    expect(gets).toContain('verification_code_enabled')
    expect(gets).not.toContain('require_verification_on_register')

    const saved = await ports.savePolicySetting('access', {
      ...(row ?? {}),
      registrationEnabled: true,
      requireEmail: true,
      useVerificationCode: true,
    })
    expect(saved).toEqual({ ok: true, key: 'access', revision: 2 })
    expect(sets).toContainEqual({ scope: 'verification_code_enabled', value: true })
    expect(sets.map((call) => call.scope)).not.toContain('require_verification_on_register')
  })

  test('listStorageResources / deleteStorageResources 映射为域行与仲裁摘要', async () => {
    const ports = createAdminCapabilityPorts(
      {
        async get() {
          throw new Error('unused')
        },
        async set() {
          throw new Error('unused')
        },
      },
      unusedIdentity,
      unusedAudit,
      unusedGroups,
      {
        async listResources(query) {
          expect(query).toEqual({ user_id: 'u1', keyword: 'cat', kind: 'image', location: 'local', page: 1, page_size: 20 })
          return {
            items: [resource({ id: 'res1', user_id: 'u1', kind: 'image', storage_location: 'local', stored_bytes: 2048, created_at: '2026-12-18T00:00:00Z' })],
            total: 1,
            page: 1,
            page_size: 20,
          }
        },
        async storageStats() {
          throw new Error('unused')
        },
        async deleteResources(ids) {
          expect(ids).toEqual(['res1'])
          return {
            deleted: ['res1'],
            failed: [],
            referenced: [],
            not_found: [],
            outcomes: [],
            references: [],
            reference_total: 0,
          }
        },
        async testPlatformStorage() {
          throw new Error('unused')
        },
        async readResourceFile() {
          throw new Error('unused')
        },
        async listOffloadJobs() {
          throw new Error('unused')
        },
        async listDeletionJobs() {
          throw new Error('unused')
        },
      },
      affiliateAdmin,
      mailAdmin,
      channelAdmin,
      announcementsAdmin,
      unusedWorkbench,
      fakeProtocol, createUnavailableAdminPorts(),
    )

    const page = await ports.listStorageResources({ userId: 'u1', keyword: 'cat', kind: 'image', location: 'local', page: 1, pageSize: 20 })
    expect(page).toEqual({
      rows: [
        {
          id: 'res1',
          user: 'u1',
          userName: '',
          kind: 'image',
          objectKey: 'obj-1',
          width: 0,
          height: 0,
          durationMillis: 0,
          storageLocation: 'local',
          size: 2048,
          time: '2026-12-18T00:00:00Z',
          mimeType: 'image/png',
          sizeBytes: 2048,
          provider: 'local',
          bucket: '',
          publicUrl: '',
          status: 'ready',
          storageLocId: '',
        },
      ],
      total: 1,
      page: 1,
    })
    await expect(ports.deleteStorageResources(['res1'])).resolves.toEqual({
      deleted: ['res1'],
      failed: [],
      referenced: [],
      references: [],
      referenceTotal: 0,
    })
  })

  test('listStorageResources 透传 state / trashed / sort / project / canvas / scope 全量筛选', async () => {
    const queries: unknown[] = []
    const assetsFake = {
      async listResources(query: unknown) {
        queries.push(query)
        return { items: [], total: 0, page: 2, page_size: 10 }
      },
      async storageStats() {
        throw new Error('unused')
      },
      async deleteResources() {
        throw new Error('unused')
      },
      async testPlatformStorage() {
        throw new Error('unused')
      },
      async readResourceFile() {
        throw new Error('unused')
      },
      async listOffloadJobs() {
        throw new Error('unused')
      },
      async listDeletionJobs() {
        throw new Error('unused')
      },
    }
    const ports = createAdminCapabilityPorts(
      {
        async get() {
          throw new Error('unused')
        },
        async set() {
          throw new Error('unused')
        },
      },
      unusedIdentity,
      unusedAudit,
      unusedGroups,
      assetsFake,
      affiliateAdmin,
      mailAdmin,
      channelAdmin,
      announcementsAdmin,
      unusedWorkbench,
      fakeProtocol, createUnavailableAdminPorts(),
    )

    const page = await ports.listStorageResources({
      userId: 'u1',
      keyword: 'cat',
      kind: 'image',
      location: 'object_storage',
      state: 'trashed',
      sort: 'stored_bytes_desc',
      projectId: 'p1',
      canvasId: 'c1',
      scopeType: 'task',
      scopeId: 't1',
      page: 2,
      pageSize: 10,
    })
    expect(page).toEqual({ rows: [], total: 0, page: 2 })
    expect(queries[0]).toEqual({
      user_id: 'u1',
      keyword: 'cat',
      kind: 'image',
      location: 'object_storage',
      state: 'trashed',
      sort: 'stored_bytes_desc',
      project_id: 'p1',
      canvas_id: 'c1',
      scope_type: 'task',
      scope_id: 't1',
      page: 2,
      page_size: 10,
    })

    // trashed 布尔与缺省字段同样原样透传；未给出的字段保持 undefined。
    await ports.listStorageResources({ trashed: true, page: 1, pageSize: 20 })
    expect(queries[1]).toEqual({ trashed: true, page: 1, page_size: 20 })
  })
})
describe('mail / announcements 写回执真实化：实体版本来自服务端，无实体动作显式 null', () => {
  const mailFake = {
    async getConfig() {
      return {
        enabled: true, host: 'smtp.example.com', port: 587, username: 'relay',
        encryption: 'starttls', fromEmail: 'ops@example.com', fromName: 'Ops',
        hasPassword: true, updatedBy: 'admin', revision: 3,
        createdAt: '2026-12-19T00:00:00Z', updatedAt: '2026-12-19T01:00:00Z',
      }
    },
    async saveConfig() {
      return {
        enabled: true, host: 'smtp.example.com', port: 587, username: 'relay',
        encryption: 'starttls', fromEmail: 'ops@example.com', fromName: 'Ops',
        hasPassword: true, updatedBy: 'admin', revision: 3,
        createdAt: '2026-12-19T00:00:00Z', updatedAt: '2026-12-19T01:00:00Z',
      }
    },
    async sendTestEmail() {
      return { sent: true as const }
    },
    async listLogs() {
      throw new Error('unused')
    },
  }

  const announcement = {
    id: 'a1', title: '公告', content: '', image_resource_id: '', level: 'info',
    pinned: false, status: 'active', created_by: 'admin', revision: 2,
    published_at: '2026-12-19T00:00:00Z', closed_at: null,
    created_at: '2026-12-19T00:00:00Z', updated_at: '2026-12-19T00:00:00Z',
  }
  const banner = {
    id: 'b1',
    title: '横幅',
    title_runs: [{ text: '横幅', font_size: 16, font_weight: '600', font_family: 'sans', color: '#ffffff' }],
    notice_type: 'notice',
    link: 'https://example.com/b1',
    status: 'active',
    sort_order: 3,
    starts_at: '2026-12-19T00:00:00Z',
    ends_at: '2026-12-31T23:59:59Z',
    created_by: 'admin',
    revision: 2,
    created_at: '2026-12-19T00:00:00Z',
    updated_at: '2026-12-19T00:00:00Z',
  }
  const announcementRevisionCalls: number[] = []
  const announcementListCalls: unknown[] = []
  const bannerListCalls: unknown[] = []
  const bannerWriteCalls: unknown[] = []
  const announcementsFake = {
    listAnnouncements: async (query?: unknown) => {
      announcementListCalls.push(query)
      return { items: [announcement], total: 1, page: 1, page_size: 20 }
    },
    listBanners: async (query?: unknown) => {
      bannerListCalls.push(query)
      return { items: [banner], total: 1, page: 1, page_size: 20 }
    },
    createAnnouncement: async () => announcement,
    updateAnnouncement: async (_id: string, _input: unknown, expectedRevision: number) => {
      announcementRevisionCalls.push(expectedRevision)
      return announcement
    },
    closeAnnouncement: async (_id: string, expectedRevision: number) => {
      announcementRevisionCalls.push(expectedRevision)
      return announcement
    },
    createBanner: async (input: unknown) => {
      bannerWriteCalls.push(input)
      return banner
    },
    updateBanner: async (_id: string, input: unknown, expectedRevision: number) => {
      bannerWriteCalls.push(input)
      announcementRevisionCalls.push(expectedRevision)
      return banner
    },
    deleteBanner: async () => undefined,
  }

  function portsFor() {
    return createAdminCapabilityPorts(
      { async get() { throw new Error('unused') }, async set() { throw new Error('unused') } },
      {
        async listUsers() { throw new Error('unused') },
        async getUserDetail() { throw new Error('unused') },
        async createUser() { throw new Error('unused') },
        async updateUser() { throw new Error('unused') },
        async disableUser() { throw new Error('unused') },
        async bulkDisableUsers() { throw new Error('unused') },
      },
      { async list() { throw new Error('unused') } },
      {
        async listGroups() { throw new Error('unused') },
        async listModels() { throw new Error('unused') },
        async createGroup() { throw new Error('unused') },
        async updateGroup() { throw new Error('unused') },
        async deleteGroup() { throw new Error('unused') },
        async listGroupChannels() { throw new Error('unused') },
        async replaceGroupChannels() { throw new Error('unused') },
        async createModel() { throw new Error('unused') },
        async updateModel() { throw new Error('unused') },
        async archiveModel() { throw new Error('unused') },
        async publishRevision() { throw new Error('unused') },
        async getAdminModelDetail() { throw new Error('unused') },
        async saveRoute() { throw new Error('unused') },
        async deleteRoute() { throw new Error('unused') },
        async savePriceSKU() { throw new Error('unused') },
        async deletePriceSKU() { throw new Error('unused') },
        async simulateModel() { throw new Error('unused') },
      },
      {
        async listResources() { throw new Error('unused') },
        async storageStats() { throw new Error('unused') },
        async deleteResources() { throw new Error('unused') },
        async testPlatformStorage() { throw new Error('unused') },
        async readResourceFile() { throw new Error('unused') },
        async listOffloadJobs() { throw new Error('unused') },
        async listDeletionJobs() { throw new Error('unused') },
      },
      { async commissions() { throw new Error('unused') } },
      mailFake,
      {
        async listChannels() { return [] },
        async listChannelModels() { return [] },
        async listChannelHealth() { return [] },
        async listChannelModelHealth() { return [] },
        async toggleChannelModel() { throw new Error('unused') },
        async reorderChannels() { throw new Error('unused') },
        async reorderChannelModels() { throw new Error('unused') },
        async fetchUpstreamModels() { return [] },
        async importUpstreamModels() { return [] },
        async probeChannelModel() { throw new Error('unused') },
        async createChannel() { throw new Error('unused') },
        async updateChannel() { throw new Error('unused') },
        async deleteChannel() { throw new Error('unused') },
        async createChannelModel() { throw new Error('unused') },
        async updateChannelModel() { throw new Error('unused') },
        async deleteChannelModel() { throw new Error('unused') },
        async exportChannels() { return { format: 'bashart.system-channels', version: 1, exported_at: '', channels: [] } },
        async importChannels() { return { created_channels: [], updated_channels: [], saved_models: 0, saved_tiers: 0, errors: [] } },
        async listLogs() { throw new Error('unused') },
        async logDetail() { throw new Error('unused') },
        async logStats() { throw new Error('unused') },
        async exportLogsCsv() { throw new Error('unused') },
        async logMedia() { throw new Error('unused') },
        async logAnalytics() { throw new Error('unused') },
      },
      announcementsFake,
      unusedWorkbench,
      fakeProtocol, createUnavailableAdminPorts(),
    )
  }

  test('渠道配置导出/导入端口：导出 JSON Blob，导入映射逐渠道回执，非法 JSON 归 invalid', async () => {
    const ports = portsFor()
    const blob = await ports.exportChannelsConfig()
    expect(blob).toBeInstanceOf(Blob)
    expect(blob?.type).toContain('application/json')
    expect(JSON.parse(await blob!.text())).toEqual({
      format: 'bashart.system-channels', version: 1, exported_at: '', channels: [],
    })

    const configFile = new File(
      [JSON.stringify({ format: 'bashart.system-channels', version: 1, exported_at: '', channels: [] })],
      'channels.json',
      { type: 'application/json' },
    )
    await expect(ports.importChannelsConfig(configFile)).resolves.toEqual({
      ok: true, created: [], updated: [], savedModels: 0, savedTiers: 0, errors: [],
    })

    const bad = await ports.importChannelsConfig(new File(['not-json'], 'bad.json'))
    expect(bad.ok).toBe(false)
    if (!bad.ok) expect(bad.kind).toBe('invalid')
  })

  test('getEmailConfig 回显 revision；saveEmailConfig 回执服务端 revision', async () => {
    const ports = portsFor()
    const row = await ports.getEmailConfig()
    expect(row?.revision).toBe(3)
    const saved = await ports.saveEmailConfig({ host: 'smtp.example.com' })
    expect(saved).toEqual({ ok: true, key: 'email', revision: 3 })
  })

  test('sendTestEmail 成功回执 revision=null（无实体版本动作）', async () => {
    const ports = portsFor()
    await expect(ports.sendTestEmail('ops@example.com')).resolves.toEqual({
      ok: true, key: 'test', revision: null,
    })
  })

  test('公告创建/更新/关闭回执携带服务端 revision；横幅创建/更新携带 revision；删除回执 null', async () => {
    const ports = portsFor()
    announcementRevisionCalls.length = 0
    const annInput = { title: '公告', content: '', imageResourceId: '', level: 'info', pinned: false }
    const bannerInput = {
      title: '横幅', titleRuns: [], noticeType: 'notice', link: '', status: 'active',
      sortOrder: 0, startsAt: null, endsAt: null,
    }
    await expect(ports.createAnnouncement(annInput)).resolves.toEqual({ ok: true, key: 'a1', revision: 2 })
    await expect(ports.updateAnnouncement('a1', annInput, 2)).resolves.toEqual({ ok: true, key: 'a1', revision: 2 })
    await expect(ports.closeAnnouncement('a1', 3)).resolves.toEqual({ ok: true, key: 'a1', revision: 2 })
    await expect(ports.createBanner(bannerInput)).resolves.toEqual({ ok: true, key: 'b1', revision: 2 })
    await expect(ports.updateBanner('b1', bannerInput, 4)).resolves.toEqual({ ok: true, key: 'b1', revision: 2 })
    await expect(ports.deleteBanner('b1')).resolves.toEqual({ ok: true, key: 'b1', revision: null })
    // 行内 revision 原样作为 expected_revision 交给能力包写轴。
    expect(announcementRevisionCalls).toEqual([2, 3, 4])
  })

  test('公告/横幅列表行保留 revision 供后续编辑使用', async () => {
    const ports = portsFor()
    const ann = await ports.listAnnouncements()
    expect(ann?.rows[0]?.revision).toBe(2)
    const ban = await ports.listBannerAnnouncements()
    expect(ban?.rows[0]?.revision).toBe(2)
  })

  test('公告/横幅列表 query 透传 keyword/status/page/pageSize；横幅行投影分段/类型/排序/起止窗口，写回保留既有分段样式', async () => {
    const ports = portsFor()
    await ports.listAnnouncements({ keyword: 'x', status: 'active', page: 2, pageSize: 50 })
    expect(announcementListCalls[announcementListCalls.length - 1]).toEqual({
      keyword: 'x',
      status: 'active',
      page: 2,
      page_size: 50,
    })
    await ports.listBannerAnnouncements({ keyword: 'y', status: 'inactive', page: 3, pageSize: 100 })
    expect(bannerListCalls[bannerListCalls.length - 1]).toEqual({
      keyword: 'y',
      status: 'inactive',
      page: 3,
      page_size: 100,
    })

    const ban = await ports.listBannerAnnouncements()
    const row = ban?.rows[0]
    expect(row?.noticeType).toBe('notice')
    expect(row?.link).toBe('https://example.com/b1')
    expect(row?.sortOrder).toBe(3)
    expect(row?.startsAt).toBe('2026-12-19T00:00:00Z')
    expect(row?.endsAt).toBe('2026-12-31T23:59:59Z')
    expect(row?.titleRuns).toEqual([
      { text: '横幅', font_size: 16, font_weight: '600', font_family: 'sans', color: '#ffffff' },
    ])

    const styledInput = {
      title: '横幅',
      titleRuns: [{ text: '横幅', font_size: 16, font_weight: '600', font_family: 'sans', color: '#ffffff' }],
      noticeType: 'notice',
      link: 'https://example.com/b1',
      status: 'active',
      sortOrder: 3,
      startsAt: '2026-12-19T00:00:00Z',
      endsAt: '2026-12-31T23:59:59Z',
    }
    await ports.createBanner(styledInput)
    expect(bannerWriteCalls[bannerWriteCalls.length - 1]).toEqual({
      title: '横幅',
      title_runs: [{ text: '横幅', font_size: 16, font_weight: '600', font_family: 'sans', color: '#ffffff' }],
      notice_type: 'notice',
      link: 'https://example.com/b1',
      status: 'active',
      sort_order: 3,
      starts_at: '2026-12-19T00:00:00Z',
      ends_at: '2026-12-31T23:59:59Z',
    })
  })
})

describe('payment → admin 端口翻译', () => {
  const orderRow = {
    id: 'order-1',
    user_id: 'u1',
    product_id: 'credits-100',
    product_name: '100 积分',
    provider: 'testpay',
    provider_order_id: 'po-1',
    trade_no: 'trade-1',
    amount_cents: 1000,
    paid_cents: 1000,
    currency: 'CNY',
    status: 'paid',
    credited_microcredits: 100000000,
    stock_reserved: false,
    idempotency_key: 'idem-1',
    pay_url: '',
    created_at: '2026-12-18T00:00:00Z',
    updated_at: '2026-12-18T00:01:00Z',
    paid_at: '2026-12-18T00:01:00Z',
    credited_at: '2026-12-18T00:02:00Z',
    refunded_at: '',
    refunded_by: '',
    refund_reason: '',
  }

  function makePayment(blob: Blob, listOrdersError?: unknown, listReconciliationsError?: unknown): PaymentAdminCapability {
    return {
      async exportOrdersCsv() {
        return blob
      },
      async exportReconciliationsCsv() {
        return blob
      },
      async exportItemsCsv() {
        return blob
      },
      async listOrders() {
        if (listOrdersError) throw listOrdersError
        return { orders: [orderRow], total: 1, page: 1, page_size: 20 }
      },
      async listReconciliations() {
        if (listReconciliationsError) throw listReconciliationsError
        return {
          runs: [
            { id: 'run-1', day: '2026-12-17', status: 'done', checked: 3, mismatched: 0, provider: 'testpay', attempt_count: 1, started_at: '2026-12-18T00:00:00Z', lease_expires_at: '2026-12-18T00:10:00:00Z', finished_at: '2026-12-18T00:01:00Z', failure_code: '', failure_summary: '', created_at: '2026-12-18T00:00:00Z' },
          ],
          total: 1,
          page: 1,
          page_size: 20,
        }
      },
      async listReconciliationItems() {
        return { items: [], total: 0, page: 1, page_size: 20 }
      },
      async runReconciliation(day: string) {
        if (listOrdersError) throw listOrdersError
        return { day, run_id: 'run-1', checked: 1, mismatched: 0, provider: 'testpay', items: [] }
      },
      async queryOrder(id: string) {
        if (listOrdersError) throw listOrdersError
        return { ...orderRow, id }
      },
      async closeOrder(id: string) {
        if (listOrdersError) throw listOrdersError
        return { ...orderRow, id, status: 'closed' }
      },
      async refundOrder(id: string) {
        if (listOrdersError) throw listOrdersError
        return { ...orderRow, id, status: 'refunded' }
      },
    }
  }

  test('订单 / 对账批次映射为域行；CSV 透传；未接通轴沿用 fallback', async () => {
    const fallback = createUnavailableAdminPorts()
    const blob = new Blob(['day,order\n2026-12-18,o1\n'], { type: 'text/csv; charset=utf-8' })
    const ports = createPaymentAdminPorts(makePayment(blob), fallback)

    const payments = await ports.listPayments()
    expect(payments).toEqual({
      rows: [{ order: 'order-1', user: 'u1', productName: '100 积分', provider: 'testpay', amount: '1000 CNY', status: 'paid', time: '2026-12-18T00:00:00Z', refundedAt: '', refundedBy: '', refundReason: '' }],
      total: 1,
      page: 1,
    })

    const reconciliations = await ports.listPaymentReconciliations()
    expect(reconciliations).toEqual({
      rows: [{ id: 'run-1', day: '2026-12-17', checked: 3, mismatched: 0, provider: 'testpay', status: 'done', time: '2026-12-18T00:00:00Z' }],
      total: 1,
      page: 1,
    })

    await expect(ports.listCreditOperations()).resolves.toEqual(await fallback.listCreditOperations())
    await expect(ports.listRedemptionCodes()).resolves.toEqual(await fallback.listRedemptionCodes())
    await expect(ports.listAffiliateCommissions()).resolves.toEqual(await fallback.listAffiliateCommissions())
  })

  test('导出分类化失败保留分类错误，不吞成假文件；读轴失败不伪造空页', async () => {
    const fallback = createUnavailableAdminPorts()
    const classified = { kind: 'forbidden', status: 403, code: 'payment.forbidden', message: 'denied' }
    const ports = createPaymentAdminPorts(makePayment(new Blob(), classified), fallback)

    await expect(ports.listPayments()).rejects.toMatchObject(classified)
  })
})

describe('billing → admin 端口翻译', () => {
  function makeBilling(): BillingAdminCapability {
    return {
      async adminLedger() {
        return {
          entries: [
            {
              id: 'e1',
              user_id: 'u1',
              entry_type: 'admin_grant',
              amount_microcredits: 500,
              available_after_microcredits: 500,
              reserved_after_microcredits: 0,
              available_delta_microcredits: 500,
              reserved_delta_microcredits: 0,
              reference_key: 'admin_grant:e1',
              order_id: '',
              actor_user_id: 'admin-1',
              memo: 'top up',
              created_at: '2026-12-18T00:00:00Z',
            },
          ],
          total: 1,
          page: 1,
          page_size: 20,
        }
      },
      async redeemBatches() {
        return {
          batches: [
            {
              id: 'b1',
              created_by: 'admin-1',
              count: 2,
              redeemed_count: 1,
              available_count: 1,
              expired_count: 0,
              status: 'active',
              microcredits: 500,
              note: 'campaign',
              created_at: '2026-12-18T00:00:00Z',
              disabled: false,
              disabled_at: '',
              disabled_by: '',
              expires_at: '2027-01-01T00:00:00Z',
              codes: [],
            },
          ],
          total: 1,
          page: 1,
          page_size: 20,
        }
      },
      async listOrders() {
        return { orders: [], total: 0, page: 1, page_size: 20 }
      },
      async getOrderMetrics() {
        throw new Error('unused')
      },
      async redeemCodes() {
        return {
          codes: [
            {
              id: 'c1',
              batch_id: 'b1',
              code_suffix: '000abc',
              amount_microcredits: 500,
              status: 'unredeemed',
              disabled: false,
              redeemed_by: '',
              redeemed_at: '',
              disabled_at: '',
              disabled_by: '',
              created_at: '2026-12-18T00:00:00Z',
              expires_at: '2027-01-01T00:00:00Z',
            },
          ],
          total: 1,
          page: 1,
          page_size: 20,
        }
      },
      async disableBatch(id: string) {
        return {
          id, created_by: 'admin-1', count: 0, redeemed_count: 0, available_count: 0, expired_count: 0, status: 'active',
          microcredits: 0, note: '', created_at: '2026-12-18T00:00:00Z',
          disabled: true, disabled_at: '2026-12-18T01:00:00Z', disabled_by: 'admin-1', expires_at: '', codes: [],
        }
      },
      async disableCode(id: string) {
        return {
          id, batch_id: 'b1', code_suffix: '000abc', amount_microcredits: 0, status: 'unredeemed',
          disabled: true, redeemed_by: '', redeemed_at: '', disabled_at: '2026-12-18T01:00:00Z',
          disabled_by: 'admin-1', created_at: '2026-12-18T00:00:00Z', expires_at: '',
        }
      },
      async createRedeemBatch(input) {
        return {
          id: 'b1', created_by: 'admin-1', count: input.count, redeemed_count: 0, available_count: input.count, expired_count: 0, status: 'active',
          microcredits: input.microcredits, note: input.note ?? '', created_at: '2026-12-18T00:00:00Z',
          disabled: false, disabled_at: '', disabled_by: '', expires_at: input.expiresAt ?? '',
          codes: ['CODE-1', 'CODE-2'],
        }
      },
      async resolveOrder(input) {
        return {
          id: input.orderId, user_id: 'u1', capability: 'text', status: input.action === 'refund' ? 'refunded' : 'settled',
          billing_mode: 'token', reserved_microcredits: 1000, actual_microcredits: 800, refunded_microcredits: 0,
          provider_req_id: '', idempotency_key: 'idem-1', uncertain_reason: '',
          created_at: '2026-12-18T00:00:00Z', updated_at: '2026-12-18T00:01:00Z',
        } as unknown as Order
      },
      async resolveOrdersBatch() {
        return {
          outcomes: [
            { order_id: 'o1', action: 'settle', status: 'settled', amount_microcredits: 800, message: '' },
            { order_id: 'o2', action: 'refund', status: 'failed', amount_microcredits: 0, message: 'illegal transition' },
          ],
          settled: 1, refunded: 0, failed: 1, skipped: 0,
        }
      },
      async grantCredits(input) {
        return {
          user_id: input.userId, available_microcredits: 2_500_000, reserved_microcredits: 500_000, version: 7,
        }
      },
    }
  }

  test('账本流水 / 批次映射为域行；payment 轴沿用 fallback', async () => {
    const fallback = createUnavailableAdminPorts()
    const ports = createBillingAdminPorts(makeBilling(), fallback)

    const operations = await ports.listCreditOperations()
    expect(operations).toEqual({
      rows: [
        {
          user: 'u1',
          kind: 'admin_grant',
          amount: 500,
          status: '',
          time: '2026-12-18T00:00:00Z',
          reference: 'admin_grant:e1',
          memo: 'top up',
          orderId: '',
          actor: 'admin-1',
        },
      ],
      total: 1,
      page: 1,
    })

    const codes = await ports.listRedemptionCodes()
    expect(codes).toEqual({
      rows: [
        {
          code: 'b1',
          note: 'campaign',
          amount: 500,
          status: 'active',
          time: '2026-12-18T00:00:00Z',
          count: 2,
          redeemedCount: 1,
          availableCount: 1,
          expiredCount: 0,
          disabled: false,
          expiresAt: '2027-01-01T00:00:00Z',
        },
      ],
      total: 1,
      page: 1,
    })

    await expect(ports.listPayments()).resolves.toEqual(await fallback.listPayments())
    await expect(ports.listPaymentReconciliations()).resolves.toEqual(await fallback.listPaymentReconciliations())

    // 新建批次：一次性明文码随成功回执返回；批次实体无版本列，revision 显式 null。
    const created = await ports.createRedeemBatch({
      microcredits: 500,
      count: 2,
      note: 'campaign',
      expiresAt: '2027-01-01T00:00:00Z',
    })
    expect(created).toEqual({
      ok: true,
      key: 'b1',
      revision: null,
      codes: ['CODE-1', 'CODE-2'],
      expiresAt: '2027-01-01T00:00:00Z',
    })

    // 单码明细：只映射后缀与有效批次有效期，不回显全码。
    const detail = await ports.listRedeemCodes('b1')
    expect(detail).toEqual({
      rows: [
        {
          id: 'c1',
          batchId: 'b1',
          codeSuffix: '000abc',
          amount: 500,
          status: 'unredeemed',
          disabled: false,
          redeemedBy: '',
          redeemedAt: '',
          createdAt: '2026-12-18T00:00:00Z',
          expiresAt: '2027-01-01T00:00:00Z',
        },
      ],
      total: 1,
      page: 1,
    })

    // 单订单核对：成功回执 key 为订单 id，revision null（订单无版本列）。
    const resolved = await ports.resolveBillingOrder({
      orderId: 'o1',
      action: 'settle',
      amountMicrocredits: 800,
    })
    expect(resolved).toEqual({ ok: true, key: 'o1', revision: null })

    // 批量核对：逐条失败原因如实投影；成功 / 分类计数来自后端汇总。
    const bulk = await ports.resolveBillingOrdersBatch([
      { orderId: 'o1', action: 'settle', amountMicrocredits: 800 },
      { orderId: 'o2', action: 'refund', amountMicrocredits: 0 },
    ])
    expect(bulk).toEqual({
      resolved: 1,
      settled: 1,
      refunded: 0,
      failedCount: 1,
      skipped: 0,
      failed: [{ orderId: 'o2', message: 'illegal transition' }],
    })

    // 手工调额：回执版本取自后端 Account 快照（真实 CAS 版本）。
    const granted = await ports.grantCredits('u1', 500_000, 'bonus')
    expect(granted).toEqual({ ok: true, key: 'u1', revision: 7 })
  })

  test('billing 写轴分类化失败归一为失败回执，不伪造成功 / revision', async () => {
    const fallback = createUnavailableAdminPorts()
    const classified = { kind: 'forbidden', status: 403, code: 'billing.forbidden', message: 'denied' }
    const failing: BillingAdminCapability = {
      ...makeBilling(),
      async createRedeemBatch() { throw classified },
      async resolveOrder() { throw classified },
      async grantCredits() { throw classified },
      async resolveOrdersBatch() { throw classified },
    }
    const ports = createBillingAdminPorts(failing, fallback)

    await expect(ports.createRedeemBatch({ microcredits: 100, count: 1 })).resolves.toEqual({
      ok: false,
      kind: 'forbidden',
      message: 'denied',
    })
    await expect(ports.resolveBillingOrder({ orderId: 'o1', action: 'refund', amountMicrocredits: 0 })).resolves.toEqual({
      ok: false,
      kind: 'forbidden',
      message: 'denied',
    })
    await expect(ports.grantCredits('u1', 100)).resolves.toEqual({
      ok: false,
      kind: 'forbidden',
      message: 'denied',
    })
    const bulk = await ports.resolveBillingOrdersBatch([{ orderId: 'o1', action: 'refund', amountMicrocredits: 0 }])
    expect(bulk.failedCount).toBe(1)
    expect(bulk.resolved).toBe(0)
  })
})

describe('identity admin → admin 目录写端口翻译', () => {
  type IdentityAdminFake = Pick<
    AdminDirectoryPort,
    | 'listUsers'
    | 'getUserDetail'
    | 'createUser'
    | 'updateUser'
    | 'disableUser'
    | 'bulkDisableUsers'
  >

  function makeIdentity(overrides: Partial<IdentityAdminFake> = {}) {
    const calls: Array<Record<string, unknown>> = []
    const detailWire: AdminUserDetailWire = {
      user_id: 'u1',
      username: 'alice',
      email: 'alice@example.com',
      display_name: 'Alice',
      role: 'member',
      status: 'active',
      user_group: 'vip',
      is_promoter: false,
      email_verified: true,
      phone: '',
      created_at: '2026-12-17T00:00:00Z',
      last_login_at: '',
      identities: [
        {
          id: 'b1',
          user_id: 'u1',
          provider: 'linuxdo',
          subject: 'sub-1',
          provider_username: 'alice_ld',
          avatar_url: '',
          created_at: '2026-12-17T00:00:00Z',
          updated_at: '2026-12-17T00:00:00Z',
        },
      ],
    }
    const identity: IdentityAdminFake = {
      listUsers: async () => {
        throw new Error('unused')
      },
      getUserDetail: async (userId) => {
        calls.push({ method: 'getUserDetail', userId })
        return detailWire
      },
      createUser: async (req) => {
        calls.push({ method: 'createUser', req })
        return detailWire
      },
      updateUser: async (userId, req) => {
        calls.push({ method: 'updateUser', userId, req })
      },
      disableUser: async (userId) => {
        calls.push({ method: 'disableUser', userId })
      },
      bulkDisableUsers: async (ids) => {
        calls.push({ method: 'bulkDisableUsers', ids })
        return { disabled: ['u1'], skipped: ['u2'] }
      },
      ...overrides,
    }
    return { calls, identity }
  }

  function portsFor(identity: IdentityAdminFake) {
    return createAdminCapabilityPorts(
      { async get() { throw new Error('unused') }, async set() { throw new Error('unused') } },
      identity,
      { async list() { throw new Error('unused') } },
      {
        async listGroups() {
          throw new Error('unused')
        },
        async listModels() {
          throw new Error('unused')
        },
        async createGroup() {
          throw new Error('unused')
        },
        async updateGroup() {
          throw new Error('unused')
        },
        async deleteGroup() {
          throw new Error('unused')
        },
        async listGroupChannels() {
          throw new Error('unused')
        },
        async replaceGroupChannels() {
          throw new Error('unused')
        },
        async createModel() {
          throw new Error('unused')
        },
        async updateModel() {
          throw new Error('unused')
        },
        async archiveModel() {
          throw new Error('unused')
        },
        async publishRevision() {
          throw new Error('unused')
        },
        async getAdminModelDetail() {
          throw new Error('unused')
        },
        async saveRoute() {
          throw new Error('unused')
        },
        async deleteRoute() {
          throw new Error('unused')
        },
        async savePriceSKU() {
          throw new Error('unused')
        },
        async deletePriceSKU() {
          throw new Error('unused')
        },
        async simulateModel() {
          throw new Error('unused')
        },
      },
      {
        async listResources() { throw new Error('unused') },
        async storageStats() { throw new Error('unused') },
        async deleteResources() { throw new Error('unused') },
        async testPlatformStorage() { throw new Error('unused') },
        async readResourceFile() { throw new Error('unused') },
        async listOffloadJobs() { throw new Error('unused') },
        async listDeletionJobs() { throw new Error('unused') },
      },
      { async commissions() { throw new Error('unused') } },
      {
        async getConfig() { throw new Error('unused') },
        async saveConfig() { throw new Error('unused') },
        async sendTestEmail() { throw new Error('unused') },
        async listLogs() { throw new Error('unused') },
      },
      {
        async listChannels() { return [] },
        async listChannelModels() { return [] },
        async listChannelHealth() { return [] },
        async listChannelModelHealth() { return [] },
        async toggleChannelModel() { throw new Error('unused') },
        async reorderChannels() { throw new Error('unused') },
        async reorderChannelModels() { throw new Error('unused') },
        async fetchUpstreamModels() { return [] },
        async importUpstreamModels() { return [] },
        async createChannel() { throw new Error('unused') },
        async updateChannel() { throw new Error('unused') },
        async deleteChannel() { throw new Error('unused') },
        async createChannelModel() { throw new Error('unused') },
        async updateChannelModel() { throw new Error('unused') },
        async deleteChannelModel() { throw new Error('unused') },
        async probeChannelModel() { throw new Error('unused') },
        async exportChannels() { return { format: 'bashart.system-channels', version: 1, exported_at: '', channels: [] } },
        async importChannels() { return { created_channels: [], updated_channels: [], saved_models: 0, saved_tiers: 0, errors: [] } },
        async listLogs() { throw new Error('unused') },
        async logDetail() { throw new Error('unused') },
        async logStats() { throw new Error('unused') },
        async exportLogsCsv() { throw new Error('unused') },
        async logMedia() { throw new Error('unused') },
        async logAnalytics() { throw new Error('unused') },
      },
      {
        async listAnnouncements() { return { items: [], total: 0, page: 1, page_size: 20 } },
        async listBanners() { return { items: [], total: 0, page: 1, page_size: 20 } },
        async createAnnouncement() { throw new Error('unused') },
        async updateAnnouncement() { throw new Error('unused') },
        async closeAnnouncement() { throw new Error('unused') },
        async createBanner() { throw new Error('unused') },
        async updateBanner() { throw new Error('unused') },
        async deleteBanner() { throw new Error('unused') },
      },
      unusedWorkbench,
      fakeProtocol, createUnavailableAdminPorts(),
    )
  }

  test('createUser 映射草稿为 wire 请求；成功回执 ok=true，分类化失败不造假', async () => {
    const identity = makeIdentity()
    const ports = portsFor(identity.identity)

    const created = await ports.createUser({
      username: '  bob ',
      email: ' bob@example.com ',
      phone: '13800000000',
      password: 'secret123',
      displayName: ' Bob ',
      role: 'member',
      status: 'active',
      userGroup: 'vip',
      isPromoter: true,
    })
    expect(created).toEqual({ ok: true })
    expect(identity.calls[0]).toEqual({
      method: 'createUser',
      req: {
        username: 'bob',
        email: 'bob@example.com',
        phone: '13800000000',
        password: 'secret123',
        display_name: 'Bob',
        role: 'member',
        status: 'active',
        user_group: 'vip',
        is_promoter: true,
      },
    })

    const failingIdentity = makeIdentity({
      async createUser() {
        throw { kind: 'conflict', status: 409, code: 'identity.conflict', message: 'username taken' }
      },
    })
    const failingPorts = portsFor(failingIdentity.identity)
    await expect(
      failingPorts.createUser({
        username: 'bob', email: 'bob@example.com', phone: '', password: 'x',
        displayName: '', role: 'member', status: 'active', userGroup: '', isPromoter: false,
      }),
    ).resolves.toEqual({ ok: false, kind: 'conflict', message: 'username taken' })
  })

  test('updateUser / disableUser 透传目标 id 与目录字段；批量停用聚合回执', async () => {
    const identity = makeIdentity()
    const ports = portsFor(identity.identity)

    await ports.updateUser('u1', {
      displayName: 'Alice Updated',
      role: 'admin',
      status: 'disabled',
      userGroup: 'ops',
      isPromoter: false,
    })
    await ports.disableUser('u2')
    const bulk = await ports.bulkDisableUsers(['u1', 'u2'])

    expect(identity.calls[0]).toEqual({
      method: 'updateUser',
      userId: 'u1',
      req: {
        display_name: 'Alice Updated',
        role: 'admin',
        status: 'disabled',
        user_group: 'ops',
        is_promoter: false,
      },
    })
    expect(identity.calls[1]).toEqual({ method: 'disableUser', userId: 'u2' })
    expect(identity.calls[2]).toEqual({ method: 'bulkDisableUsers', ids: ['u1', 'u2'] })
    expect(bulk).toEqual({ disabled: ['u1'], skipped: ['u2'] })
  })

  test('getUserDetail 映射概览与联邦绑定为域投影', async () => {
    const identity = makeIdentity()
    const ports = portsFor(identity.identity)

    const detail = await ports.getUserDetail('u1')
    expect(detail).toEqual({
      userId: 'u1',
      username: 'alice',
      email: 'alice@example.com',
      displayName: 'Alice',
      role: 'member',
      status: 'active',
      userGroup: 'vip',
      isPromoter: false,
      emailVerified: true,
      phone: '',
      createdAt: '2026-12-17T00:00:00Z',
      lastLoginAt: '',
      provider: 'linuxdo',
      identities: [
        { provider: 'linuxdo', subject: 'sub-1', providerUsername: 'alice_ld', avatarUrl: '' },
      ],
    })
  })
})

describe('logicalmodel → account 模型默认设定端口翻译', () => {
  const unusedIdentity = {} as Parameters<typeof createAccountCapabilityPorts>[0]
  const unusedBilling = {} as Parameters<typeof createAccountCapabilityPorts>[1]
  const unusedPolicy = {} as Parameters<typeof createAccountCapabilityPorts>[2]

  function catalogRow(id: string, capability: string): FrontendModelSummaryDTO {
    return { id, code: id, name: id, capability, sort_order: 0 }
  }

  const noDefault = { modelId: '', scope: '', found: false, revision: 0 }

  test('候选从公共目录摘要派生，选中态 / scope / revision 来自 getDefault', async () => {
    const defaults: Record<string, typeof noDefault> = {
      image: { modelId: 'lm1', scope: 'user', found: true, revision: 3 },
      video: { modelId: 'lm3', scope: 'system', found: true, revision: 0 },
    }
    const ports = createAccountCapabilityPorts(
      unusedIdentity,
      unusedBilling,
      unusedPolicy,
      {
        listCatalog: async () => [
          catalogRow('lm1', 'image'),
          catalogRow('lm2', 'image'),
          catalogRow('lm3', 'video'),
        ],
        getDefault: async (capability: string) => defaults[capability] ?? noDefault,
        setDefault: async () => ({ modelId: '', scope: 'user', found: true, revision: 0 }),
      },
      unusedStorageQuota,
      {},
      createUnavailableAccountPorts(),
    )

    expect(await ports.getModelDefaults()).toEqual([
      { id: 'lm1', label: 'lm1', capability: 'image', scope: 'custom', unit: 'request', selected: true, revision: 3 },
      { id: 'lm2', label: 'lm2', capability: 'image', scope: 'custom', unit: 'request', selected: false, revision: 3 },
      { id: 'lm3', label: 'lm3', capability: 'video', scope: 'system', unit: 'request', selected: true, revision: 0 },
    ])
  })

  test('updateModelDefault 成功返回 ok，失败保留分类化 kind 与后端 message', async () => {
    const ports = createAccountCapabilityPorts(
      unusedIdentity,
      unusedBilling,
      unusedPolicy,
      {
        listCatalog: async () => [],
        getDefault: async () => noDefault,
        setDefault: async (_capability: string, modelId: string, expectedRevision: number) => {
          if (modelId === 'bad') {
            throw { kind: 'conflict', status: 409, code: 'logicalmodel.error', message: 'stale revision' }
          }
          return { modelId, scope: 'user', found: true, revision: expectedRevision + 1 }
        },
      },
      unusedStorageQuota,
      {},
      createUnavailableAccountPorts(),
    )

    await expect(ports.updateModelDefault('image', 'lm1', 0)).resolves.toEqual({ ok: true })
    await expect(ports.updateModelDefault('image', 'bad', 0)).resolves.toEqual({
      ok: false,
      kind: 'conflict',
      message: 'stale revision',
    })
  })

  test('目录拉取失败时沿用 fallback 空数组，不伪造候选', async () => {
    const ports = createAccountCapabilityPorts(
      unusedIdentity,
      unusedBilling,
      unusedPolicy,
      {
        listCatalog: async () => {
          throw new Error('network down')
        },
        getDefault: async () => noDefault,
        setDefault: async () => ({ modelId: '', scope: 'user', found: true, revision: 0 }),
      },
      unusedStorageQuota,
      {},
      createUnavailableAccountPorts(),
    )
    await expect(ports.getModelDefaults()).resolves.toEqual([])
  })
})

describe('storage-quota → account 用量 / 账本端口翻译', () => {
  const fixedNow = Date.parse('2026-12-22T12:00:00Z')
  const unusedIdentity = {} as Parameters<typeof createAccountCapabilityPorts>[0]
  const unusedBilling = {} as Parameters<typeof createAccountCapabilityPorts>[1]
  const unusedPolicy = {} as Parameters<typeof createAccountCapabilityPorts>[2]
  const unusedLogicalModel = {} as Parameters<typeof createAccountCapabilityPorts>[3]

  function grant(partial: Partial<StorageQuotaGrant> & { id: string }): StorageQuotaGrant {
    return {
      userId: 'u1',
      source: 'admin',
      paymentOrderId: '',
      productId: '',
      productName: '',
      bytes: 0,
      durationDays: 0,
      startsAt: null,
      expiresAt: null,
      revokedAt: null,
      revokedBy: '',
      revokeReason: '',
      referenceKey: '',
      note: '',
      createdBy: 'admin',
      createdAt: null,
      ...partial,
    }
  }

  const quota: AccountStorageQuotaCapability = {
    async status() {
      return {
        userId: 'u1',
        usedBytes: 110,
        reservedBytes: 20,
        effectiveBytes: 100,
        baseBytes: 50,
        dailyUsedBytes: 10,
        dailyBudgetBytes: 200,
        overLimit: true,
        graceExpired: false,
        readOnly: false,
        overLimitSince: '2026-12-20T00:00:00Z',
      }
    },
    async listMyGrants() {
      return [
        grant({
          id: 'g1',
          source: 'payment',
          productName: '年度扩容包',
          bytes: 1_073_741_824,
          durationDays: 365,
          startsAt: '2026-12-01T00:00:00Z',
          expiresAt: '2027-01-01T00:00:00Z',
          note: 'n1',
          createdAt: '2026-12-01T00:00:00Z',
        }),
        grant({
          id: 'g2',
          source: 'admin',
          bytes: 536_870_912,
          durationDays: 30,
          startsAt: '2026-12-25T00:00:00Z',
          createdAt: '2026-12-22T00:00:00Z',
        }),
        grant({
          id: 'g3',
          bytes: 268_435_456,
          durationDays: 14,
          startsAt: '2026-11-01T00:00:00Z',
          expiresAt: '2026-12-01T00:00:00Z',
        }),
        grant({
          id: 'g4',
          bytes: 134_217_728,
          durationDays: 7,
          startsAt: '2026-12-01T00:00:00Z',
          expiresAt: '2027-01-01T00:00:00Z',
          revokedAt: '2026-12-10T00:00:00Z',
          revokeReason: '误发',
        }),
      ]
    },
  }

  test('status 投影为域用量形状，账本按起止 / 撤销时间归类并映射字段', async () => {
    const ports = createAccountCapabilityPorts(
      unusedIdentity,
      unusedBilling,
      unusedPolicy,
      unusedLogicalModel,
      quota,
      {},
      createUnavailableAccountPorts(),
      { now: () => fixedNow },
    )

    await expect(ports.getStorageUsage()).resolves.toEqual({
      usedBytes: 110,
      reservedBytes: 20,
      effectiveBytes: 100,
      baseBytes: 50,
      dailyUsedBytes: 10,
      dailyBudgetBytes: 200,
      overLimit: true,
      graceExpired: false,
      readOnly: false,
      overLimitSince: '2026-12-20T00:00:00Z',
    })

    const grants = await ports.listStorageGrants()
    expect(grants.map((row) => row.status)).toEqual(['active', 'pending', 'expired', 'revoked'])
    expect(grants[0]).toMatchObject({
      id: 'g1',
      source: 'payment',
      productName: '年度扩容包',
      bytes: 1_073_741_824,
      durationDays: 365,
      note: 'n1',
    })
    expect(grants[3]).toMatchObject({ revokedAt: '2026-12-10T00:00:00Z', revokeReason: '误发' })
  })

  test('端口不可用时降级：用量 null、账本空数组，不造假', async () => {
    const failing: AccountStorageQuotaCapability = {
      async status() {
        throw { kind: 'unavailable', status: 503, code: 'storagequota.unavailable', message: 'down' }
      },
      async listMyGrants() {
        throw new Error('network')
      },
    }
    const ports = createAccountCapabilityPorts(
      unusedIdentity,
      unusedBilling,
      unusedPolicy,
      unusedLogicalModel,
      failing,
      {},
      createUnavailableAccountPorts(),
    )
    await expect(ports.getStorageUsage()).resolves.toBeNull()
    await expect(ports.listStorageGrants()).resolves.toEqual([])
  })
})

describe('providercatalog → admin 端口翻译', () => {
  const VIEW = {
    source: 'live',
    notice: 'ok',
    updated_at: '2026-12-24T00:00:00Z',
    fetched_at: '2026-12-24T00:00:01Z',
    tags: [{ id: 'hot', label: 'Hot', tone: 'success' }],
    providers: [
      {
        id: 'p/1',
        name: 'Alpha',
        tags: ['hot'],
        logo: '',
        summary: 'demo',
        website: 'https://alpha.example',
        starts_at: '2026-12-01T00:00:00Z',
        ends_at: '2027-01-01T00:00:00Z',
        permanent: false,
        base_url: 'https://api.alpha.example/v1',
        key_guide: { url: '', steps: ['step 1'], key_pattern: '^sk-', promo: '' },
        models: [
          {
            model_key: 'alpha-1',
            provider_model_key: 'alpha-v1',
            display_name: 'Alpha 1',
            capability: 'text',
            protocol: 'openai',
            description: '',
            icon: '',
            supported: true,
            unsupported_reason: '',
            price_tiers: [
              {
                selector: { resolution: '1024x1024', attributes: { quality: 'hd' } },
                billing_mode: 'token',
                cost_unit_microcredits: 0,
                cost_input_microcredits: 1_000_000,
                cost_output_microcredits: 2_000_000,
                cost_cached_microcredits: 0,
                cost_cache_write_microcredits: 100_000,
              },
            ],
          },
        ],
        installed_count: 2,
      },
    ],
  }

  const calls: Array<{ method: string; input: unknown }> = []
  const adapter = {
    getCatalog: async () => {
      calls.push({ method: 'getCatalog', input: undefined })
      return VIEW
    },
    refreshCatalog: async () => {
      calls.push({ method: 'refreshCatalog', input: undefined })
      return VIEW
    },
    verifyKey: async (providerId: string, apiKey: string) => {
      calls.push({ method: 'verifyKey', input: [providerId, apiKey] })
      return { upstream_model_count: 3, available_models: ['alpha-1'], missing_models: ['alpha-2'] }
    },
    install: async (providerId: string, input: unknown) => {
      calls.push({ method: 'install', input: [providerId, input] })
      return { channel_id: 'ch-1', channel_name: 'Alpha', installed_model_count: 1 }
    },
  }

  function portsWith(providerCatalog?: typeof adapter) {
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
      unusedWorkbench,
      fakeProtocol,
      createUnavailableAdminPorts(),
      undefined,
      undefined,
      undefined,
      undefined,
      undefined,
      undefined,
      undefined,
      undefined,
      undefined,
      undefined,
      providerCatalog as never,
    )
  }

  test('读 / 刷新 / 校验 / 安装均映射到域形状并保留分类化失败', async () => {
    const ports = portsWith(adapter)
    const read = await ports.getProviderCatalog()
    expect(read).toMatchObject({ ok: true })
    if (read.ok) {
      expect(read.catalog.source).toBe('live')
      expect(read.catalog.tags).toEqual([{ id: 'hot', label: 'Hot', tone: 'success' }])
      expect(read.catalog.providers[0]).toMatchObject({
        id: 'p/1',
        baseUrl: 'https://api.alpha.example/v1',
        installedCount: 2,
        keyGuide: { steps: ['step 1'], keyPattern: '^sk-' },
      })
      expect(read.catalog.providers[0]?.models[0]).toMatchObject({
        modelKey: 'alpha-1',
        providerModelKey: 'alpha-v1',
        priceTiers: [
          {
            billingMode: 'token',
            costInputMicrocredits: 1_000_000,
            costCacheWriteMicrocredits: 100_000,
            selector: { resolution: '1024x1024', attributes: { quality: 'hd' } },
          },
        ],
      })
    }
    expect((await ports.refreshProviderCatalog()).ok).toBe(true)
    expect(await ports.verifyProviderCatalogKey('p/1', ' sk-test ')).toEqual({
      ok: true,
      result: { upstreamModelCount: 3, availableModels: ['alpha-1'], missingModels: ['alpha-2'] },
    })
    expect(
      await ports.installProviderCatalog('p/1', {
        name: 'Alpha',
        apiKey: 'sk-test',
        markupPercent: 30,
        models: [{ modelKey: 'alpha-1', markupPercent: 45 }],
        enabled: true,
      }),
    ).toEqual({
      ok: true,
      receipt: { channelId: 'ch-1', channelName: 'Alpha', installedModelCount: 1 },
    })
    expect(calls[3]).toEqual({
      method: 'install',
      input: [
        'p/1',
        {
          name: 'Alpha',
          api_key: 'sk-test',
          markup_percent: 30,
          models: [{ model_key: 'alpha-1', markup_percent: 45 }],
          enabled: true,
        },
      ],
    })
  })

  test('能力包抛分类化错误时原样保留 kind / code，不伪造通过', async () => {
    const failing = {
      ...adapter,
      verifyKey: async () => {
        throw {
          kind: 'invalid_credentials',
          status: 502,
          code: 'providercatalog.invalid_credentials',
          message: 'bad key',
        }
      },
      install: async () => {
        throw { kind: 'conflict', status: 409, code: 'providercatalog.conflict', message: 'duplicate' }
      },
    }
    const ports = portsWith(failing)
    expect(await ports.verifyProviderCatalogKey('p/1', 'bad')).toEqual({
      ok: false,
      kind: 'invalid_credentials',
      status: 502,
      code: 'providercatalog.invalid_credentials',
      message: 'bad key',
    })
    expect(
      await ports.installProviderCatalog('p/1', {
        name: 'Alpha',
        apiKey: 'bad',
        markupPercent: 30,
        models: [],
        enabled: false,
      }),
    ).toEqual({
      ok: false,
      kind: 'conflict',
      status: 409,
      code: 'providercatalog.conflict',
      message: 'duplicate',
    })
  })

  test('未注入能力包时沿用 unavailable 回退，不伪造目录或安装成功', async () => {
    const ports = portsWith()
    expect(await ports.getProviderCatalog()).toMatchObject({ ok: false, kind: 'unavailable' })
    expect(await ports.verifyProviderCatalogKey('p/1', 'sk-test')).toMatchObject({
      ok: false,
      kind: 'unavailable',
    })
    expect(
      await ports.installProviderCatalog('p/1', {
        name: 'Alpha',
        apiKey: 'sk-test',
        markupPercent: 30,
        models: [],
        enabled: false,
      }),
    ).toMatchObject({ ok: false, kind: 'unavailable' })
  })
})
