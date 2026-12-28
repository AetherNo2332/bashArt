import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createIdentityAdapter, type IdentityAdapter } from './adapter'
import type { IdentityError, IdentityErrorCode } from './contracts'

interface Call {
  input: string
  init: RequestInit
}

function fakeFetch(handler: (input: string, init: RequestInit) => Response) {
  const calls: Call[] = []
  const fetchImpl = (async (input: string, init: RequestInit) => {
    calls.push({ input, init })
    return handler(input, init)
  }) as unknown as FetchLike
  return { fetchImpl, calls }
}

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function makeAdapter(fetchImpl: FetchLike, baseUrl = ''): IdentityAdapter {
  return createIdentityAdapter({ baseUrl, fetchImpl })
}

const SESSION = { user_id: 'u1', session_id: 's1', expires_at: '2026-12-17T00:00:00Z' }

const PUBLIC_SETTINGS_WIRE = {
  available: true,
  first_user: true,
  allow_register: true,
  require_email_on_register: false,
  require_verification_on_register: true,
  email_recovery_enabled: true,
  login_methods: ['password', 'email', 'sms', 'dual'],
  login_mode: 'modal',
  agreement_title: '协议标题',
  agreement_content: '协议正文',
  oidc_providers: [
    { id: 'linuxdo', label: 'LinuxDO' },
    { id: 'github', label: 'GitHub' },
  ],
  linux_do_enabled: true,
}

describe('capabilities/identity adapter', () => {
  test('login 以 POST /identity/login 提交凭证，credentials include，解析会话回执', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, SESSION))
    const adapter = makeAdapter(fetchImpl)

    const session = await adapter.login({ login: 'alice', password: 'pw' })
    expect(session).toEqual(SESSION)

    const call = calls[0]
    expect(call?.input).toBe('/identity/login')
    expect(call?.init.method).toBe('POST')
    expect(call?.init.credentials).toBe('include')
    expect(call?.init.headers).toEqual({ 'Content-Type': 'application/json' })
    expect(call?.init.body).toBe(JSON.stringify({ login: 'alice', password: 'pw' }))
  })

  test('register 映射 201 会话回执', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(201, SESSION))
    const adapter = makeAdapter(fetchImpl)

    const session = await adapter.register({
      username: 'bob',
      email: 'bob@example.com',
      password: 'pw',
      display_name: 'Bob',
      email_code: '123456',
      accepted_terms: true,
    })
    expect(session).toEqual(SESSION)
    expect(calls[0]?.input).toBe('/identity/register')
  })

  test('logout 收到 204 即完成，不解析响应体', async () => {
    const { fetchImpl, calls } = fakeFetch(() => new Response(null, { status: 204 }))
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.logout()).resolves.toBeUndefined()
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.input).toBe('/identity/logout')
  })

  test('getProfile 解析 snake_case 资料投影', async () => {
    const profile = {
      user_id: 'u1',
      username: 'alice',
      email: 'alice@example.com',
      email_verified: true,
      display_name: 'Alice',
      role: 'user',
      status: 'active',
      avatar_mode: 'preset',
      avatar_preset: 'a1',
      avatar_version: 3,
      created_at: '2026-12-01T00:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, profile))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.getProfile()
    expect(got).toEqual(profile)
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.input).toBe('/identity/profile')
  })

  test('requestCode 返回 202 验证码挑战', async () => {
    const challenge = {
      id: 'c1',
      target: 'alice@example.com',
      channel: 'email',
      purpose: 'verify_email',
      expires_at: '2026-12-17T00:10:00Z',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(202, challenge))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.requestCode({
      target: 'alice@example.com',
      channel: 'email',
      purpose: 'verify_email',
      current_password: '',
    })
    expect(got).toEqual(challenge)
    expect(calls[0]?.input).toBe('/identity/codes')
  })

  test('OAuth begin / complete 对齐 wire 形状', async () => {
    const authUrl = { url: 'https://provider/authorize', state: 'st', expires_at: '2026-12-17T00:10:00Z' }
    const { fetchImpl, calls } = fakeFetch((input) =>
      input.endsWith('/complete') ? jsonResponse(200, SESSION) : jsonResponse(200, authUrl),
    )
    const adapter = makeAdapter(fetchImpl)

    const begin = await adapter.begin({ provider: 'linuxdo', next_path: '/', accepted_terms: true })
    expect(begin).toEqual(authUrl)

    const complete = await adapter.complete({ provider: 'linuxdo', code: 'code', state: 'st' })
    expect(complete).toEqual(SESSION)
    expect(calls[1]?.input).toBe('/identity/oauth/complete')
  })

  test('getAvatar 返回 PNG 字节；404 avatar_missing 分类为 avatar_missing', async () => {
    const png = new Uint8Array([137, 80, 78, 71])
    const ok = fakeFetch(() => new Response(png, { headers: { 'Content-Type': 'image/png' } }))
    const okAdapter = makeAdapter(ok.fetchImpl)
    const bytes = await okAdapter.getAvatar()
    expect(new Uint8Array(bytes)).toEqual(png)

    const missing = fakeFetch(() =>
      jsonResponse(404, { code: 'identity.avatar_missing', message: 'no avatar stored' }),
    )
    const missingAdapter = makeAdapter(missing.fetchImpl)
    await expect(missingAdapter.getAvatar()).rejects.toMatchObject({
      kind: 'avatar_missing',
      status: 404,
      code: 'identity.avatar_missing',
    } satisfies Partial<IdentityError>)
  })

  test('selectAvatarPreset / resetAvatar 走对应端点并返回资料投影', async () => {
    const profile = {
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
      created_at: '2026-12-01T00:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch((input) =>
      input.endsWith('/default') ? jsonResponse(200, { ...profile, avatar_preset: 'person' }) : jsonResponse(200, profile),
    )
    const adapter = makeAdapter(fetchImpl)

    const selected = await adapter.selectAvatarPreset('cat')
    expect(selected).toEqual(profile)
    expect(calls[0]?.input).toBe('/identity/avatar/preset')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.body).toBe(JSON.stringify({ preset: 'cat' }))

    const reset = await adapter.resetAvatar()
    expect(reset.avatar_preset).toBe('person')
    expect(calls[1]?.input).toBe('/identity/avatar/default')
    expect(calls[1]?.init.method).toBe('POST')
  })

  test('错误 code → 分类 kind 映射，保留 status 与原始 code', async () => {
    const cases: Array<[number, string, IdentityErrorCode]> = [
      [400, 'identity.invalid', 'invalid'],
      [401, 'identity.unauthenticated', 'unauthenticated'],
      [403, 'identity.denied', 'denied'],
      [409, 'identity.conflict', 'conflict'],
      [429, 'identity.rate_limited', 'rate_limited'],
      [503, 'identity.unavailable', 'unavailable'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.login({ login: 'x', password: 'y' })).rejects.toMatchObject({
        kind,
        status,
        code,
      })
    }
  })

  test('未知错误码归 unknown，原始 code 保留', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(500, { code: 'identity.error', message: 'boom' }),
    )
    const adapter = makeAdapter(fetchImpl)
    await expect(adapter.login({ login: 'x', password: 'y' })).rejects.toMatchObject({
      kind: 'unknown',
      status: 500,
      code: 'identity.error',
    })
  })

  test('AbortSignal 透传；baseUrl 拼接端点', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, SESSION))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    await adapter.login({ login: 'alice', password: 'pw' }, controller.signal)
    expect(calls[0]?.input).toBe('/api/identity/login')
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })

  test('改密 / 改邮箱 / 验证邮箱 / 重置密码走对应端点并返回分类结果', async () => {
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input === '/identity/password') return jsonResponse(200, SESSION)
      return new Response(null, { status: 204 })
    })
    const adapter = makeAdapter(fetchImpl)

    const session = await adapter.changePassword({ current_password: 'old', new_password: 'new' })
    expect(session).toEqual(SESSION)

    await adapter.changeEmail({ email: 'new@example.com', code: '123', current_password: 'old' })
    await adapter.verifyEmail({ code: '123' })
    await adapter.resetPassword({ target: 'alice@example.com', code: '123', new_password: 'new' })

    expect(calls.map((c) => c.input)).toEqual([
      '/identity/password',
      '/identity/email',
      '/identity/email/verify',
      '/identity/reset',
    ])
  })

  test('getPublicSettings 以 GET /identity/settings 读取并翻译 snake_case 全字段', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, PUBLIC_SETTINGS_WIRE))
    const adapter = makeAdapter(fetchImpl, '/api')

    expect(await adapter.getPublicSettings()).toEqual({
      available: true,
      firstUser: true,
      allowRegister: true,
      requireEmailOnRegister: false,
      requireVerificationOnRegister: true,
      emailRecoveryEnabled: true,
      loginMethods: ['password', 'email', 'sms', 'dual'],
      loginMode: 'modal',
      agreementTitle: '协议标题',
      agreementContent: '协议正文',
      oidcProviders: [
        { id: 'linuxdo', label: 'LinuxDO' },
        { id: 'github', label: 'GitHub' },
      ],
      linuxDoEnabled: true,
    })
    expect(calls[0]?.input).toBe('/api/identity/settings')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('getPublicSettings 过滤非法 login_methods，空集 / 缺失兜底 password', async () => {
    const mixed = fakeFetch(() =>
      jsonResponse(200, { ...PUBLIC_SETTINGS_WIRE, login_methods: ['password', 'wechat', 42, '', 'sms', null] }),
    )
    expect((await makeAdapter(mixed.fetchImpl).getPublicSettings()).loginMethods).toEqual([
      'password',
      'sms',
    ])

    const allInvalid = fakeFetch(() =>
      jsonResponse(200, { ...PUBLIC_SETTINGS_WIRE, login_methods: ['unknown'] }),
    )
    expect((await makeAdapter(allInvalid.fetchImpl).getPublicSettings()).loginMethods).toEqual(['password'])

    const missing = fakeFetch(() =>
      jsonResponse(200, { ...PUBLIC_SETTINGS_WIRE, login_methods: undefined }),
    )
    expect((await makeAdapter(missing.fetchImpl).getPublicSettings()).loginMethods).toEqual(['password'])
  })

  test('getPublicSettings 白名单校验 login_mode：page 透传，缺失 / 非法值回落 modal', async () => {
    const page = fakeFetch(() => jsonResponse(200, { ...PUBLIC_SETTINGS_WIRE, login_mode: 'page' }))
    expect((await makeAdapter(page.fetchImpl).getPublicSettings()).loginMode).toBe('page')

    const missing = fakeFetch(() =>
      jsonResponse(200, { ...PUBLIC_SETTINGS_WIRE, login_mode: undefined }),
    )
    expect((await makeAdapter(missing.fetchImpl).getPublicSettings()).loginMode).toBe('modal')

    for (const invalid of ['desktop', 'popup', 42, '', null, true]) {
      const bad = fakeFetch(() =>
        jsonResponse(200, { ...PUBLIC_SETTINGS_WIRE, login_mode: invalid }),
      )
      expect((await makeAdapter(bad.fetchImpl).getPublicSettings()).loginMode).toBe('modal')
    }
  })

  test('getPublicSettings 网络失败 / abort / HTTP 503 分类为 network / aborted / unavailable', async () => {
    const network = fakeFetch(() => {
      throw new Error('offline')
    })
    await expect(makeAdapter(network.fetchImpl).getPublicSettings()).rejects.toMatchObject({
      kind: 'network',
      status: 0,
      code: '',
    } satisfies Partial<IdentityError>)

    const aborted = fakeFetch(() => {
      const error = new Error('cancelled')
      error.name = 'AbortError'
      throw error
    })
    await expect(makeAdapter(aborted.fetchImpl).getPublicSettings()).rejects.toMatchObject({
      kind: 'aborted',
      status: 0,
      code: '',
    } satisfies Partial<IdentityError>)

    const http = fakeFetch(() =>
      jsonResponse(503, { code: 'identity.unavailable', message: 'down' }),
    )
    await expect(makeAdapter(http.fetchImpl).getPublicSettings()).rejects.toMatchObject({
      kind: 'unavailable',
      status: 503,
      code: 'identity.unavailable',
    } satisfies Partial<IdentityError>)
  })

  test('listUsers 按 promoter 布尔筛选下发 promoter 参数，未传 / 非布尔不下发', async () => {
    const page = {
      items: [], total: 0, page: 1, page_size: 20,
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, page))
    const adapter = makeAdapter(fetchImpl)

    await adapter.listUsers({ promoter: true })
    expect(calls[0]?.input).toBe('/admin/users?promoter=true')

    await adapter.listUsers({ promoter: false, page: 2 })
    expect(calls[1]?.input).toBe('/admin/users?promoter=false&page=2')

    await adapter.listUsers({ search: 'alice' })
    expect(calls[2]?.input).toBe('/admin/users?search=alice')

    await adapter.listUsers()
    expect(calls[3]?.input).toBe('/admin/users')
  })

  test('updateUser 以 PATCH 提交可选字段：显式空串 / false 保留，未传字段不下发', async () => {
    const { fetchImpl, calls } = fakeFetch(() => new Response(null, { status: 204 }))
    const adapter = makeAdapter(fetchImpl)

    await adapter.updateUser('u1', { display_name: '', user_group: '', is_promoter: false })
    expect(calls[0]?.input).toBe('/admin/users/u1')
    expect(calls[0]?.init.method).toBe('PATCH')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.body).toBe(
      JSON.stringify({ display_name: '', user_group: '', is_promoter: false }),
    )

    // Only display_name is provided: the omitted fields are absent from the JSON
    // body so the backend keeps their stored values.
    await adapter.updateUser('u1', { display_name: 'Renamed' })
    expect(calls[1]?.init.body).toBe(JSON.stringify({ display_name: 'Renamed' }))
  })
})

const POLICY_WIRE = {
  register_per_hour: 30,
  email_code_per_hour: 60,
  login_ip_per_ten_minutes: 50,
  login_account_per_ten_minutes: 10,
}

const POLICY = {
  registerPerHour: 30,
  emailCodePerHour: 60,
  loginIpPerTenMinutes: 50,
  loginAccountPerTenMinutes: 10,
}

describe('identity.policy 管理员策略轴', () => {
  test('getPolicy 调 GET /identity/admin/policy 并把 {policy, revision} 投影为 camelCase 快照', async () => {
    const signal = new AbortController().signal
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { policy: POLICY_WIRE, revision: 3 }))
    const adapter = makeAdapter(fetchImpl, '/api')

    const snapshot = await adapter.getPolicy(signal)
    expect(snapshot).toEqual({ policy: POLICY, revision: 3 })
    expect(calls[0]?.input).toBe('/api/identity/admin/policy')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(signal)
  })

  test('savePolicy 用 PUT 下发 snake_case 文档 + expected_revision，0 原样保留', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { policy: { ...POLICY_WIRE, register_per_hour: 45 }, revision: 4 }),
    )
    const adapter = makeAdapter(fetchImpl)

    const snapshot = await adapter.savePolicy({ ...POLICY, emailCodePerHour: 0 }, 3)
    expect(calls[0]?.input).toBe('/identity/admin/policy')
    expect(calls[0]?.init.method).toBe('PUT')
    expect(calls[0]?.init.headers).toEqual({ 'Content-Type': 'application/json' })
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      policy: { ...POLICY_WIRE, email_code_per_hour: 0 },
      expected_revision: 3,
    })
    expect(snapshot.revision).toBe(4)
    expect(snapshot.policy.registerPerHour).toBe(45)
  })

  test('resetPolicy 用 POST /identity/admin/policy/reset 携带 expected_revision', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { policy: POLICY_WIRE, revision: 5 }))
    const adapter = makeAdapter(fetchImpl)

    const snapshot = await adapter.resetPolicy(4)
    expect(calls[0]?.input).toBe('/identity/admin/policy/reset')
    expect(calls[0]?.init.method).toBe('POST')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({ expected_revision: 4 })
    expect(snapshot.revision).toBe(5)
  })

  test('策略面错误分类：invalid → invalid、409 → conflict、unauthenticated / denied 如实保留', async () => {
    const cases: Array<[string, number, string]> = [
      ['identity.invalid', 400, 'invalid'],
      ['identity.conflict', 409, 'conflict'],
      ['identity.unauthenticated', 401, 'unauthenticated'],
      ['identity.denied', 403, 'denied'],
    ]
    for (const [code, status, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: code }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.getPolicy()).rejects.toMatchObject({ kind, status, code })
    }
  })
})

describe('identity.admin 活跃指标只读轴', () => {
  const ACTIVITY_WIRE = {
    as_of: '2026-12-25',
    scope: 'login_active',
    window_days: 30,
    dau: { current: 3, previous: 2, delta: 1, rate_bps: 5000 },
    wau: { current: 12, previous: 10, delta: 2, rate_bps: 2000 },
    mau: { current: 30, previous: 30, delta: 0, rate_bps: null },
    trend: [
      { day: '2026-12-24', active_users: 2, logins: 4 },
      { day: '2026-12-25', active_users: 3, logins: 5 },
    ],
  }

  test('getActivityMetrics 解码 wire 全字段，GET /identity/admin/activity，无 days 不下发 query', async () => {
    const signal = new AbortController().signal
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, ACTIVITY_WIRE))
    const adapter = makeAdapter(fetchImpl, '/api')

    const result = await adapter.getActivityMetrics(undefined, signal)
    expect(result).toEqual(ACTIVITY_WIRE)
    expect(calls[0]?.input).toBe('/api/identity/admin/activity')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(signal)
  })

  test('days 编码：省略 / 0 不下发参数；传天数下发 ?days=N', async () => {
    const omitted = fakeFetch(() => jsonResponse(200, ACTIVITY_WIRE))
    await makeAdapter(omitted.fetchImpl).getActivityMetrics()
    expect(omitted.calls[0]?.input).toBe('/identity/admin/activity')

    const zero = fakeFetch(() => jsonResponse(200, ACTIVITY_WIRE))
    await makeAdapter(zero.fetchImpl).getActivityMetrics(0)
    expect(zero.calls[0]?.input).toBe('/identity/admin/activity')

    const bounded = fakeFetch(() => jsonResponse(200, ACTIVITY_WIRE))
    await makeAdapter(bounded.fetchImpl).getActivityMetrics(14)
    expect(bounded.calls[0]?.input).toBe('/identity/admin/activity?days=14')
  })

  test('活跃指标错误分类：400 invalid、403 denied、503 unavailable', async () => {
    const cases: Array<[string, number, string]> = [
      ['identity.invalid', 400, 'invalid'],
      ['identity.denied', 403, 'denied'],
      ['identity.unavailable', 503, 'unavailable'],
    ]
    for (const [code, status, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: code }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.getActivityMetrics()).rejects.toMatchObject({ kind, status, code })
    }
  })
})
