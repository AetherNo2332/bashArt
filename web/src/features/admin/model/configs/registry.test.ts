import { describe, expect, test } from 'bun:test'
import { ADMIN_CONFIGS } from './registry'
import { GROUP_IDS } from './groups'
import { allGroupsKnown, configById, configsByGroup, routeTemplatesUnique } from '../route'
import type { GapId } from '../types'

describe('admin 配置对象注册表', () => {
  test('路由模板全局唯一', () => {
    expect(routeTemplatesUnique()).toBe(true)
  })

  test('每条配置对象的组都在已登记分组内（A–H 不含已退役 E）', () => {
    expect(allGroupsKnown()).toBe(true)
  })

  test('每个配置对象都能按 id 回查', () => {
    for (const config of ADMIN_CONFIGS) {
      expect(configById(config.id)).toEqual(config)
    }
  })

  test('已登记每组都有配置对象', () => {
    for (const group of GROUP_IDS) {
      expect(configsByGroup(group).length).toBeGreaterThan(0)
    }
  })

  test('标题 / 描述 / 缺口文案 key 前缀合规', () => {
    for (const config of ADMIN_CONFIGS) {
      expect(config.titleKey.startsWith('admin.config.')).toBe(true)
      expect(config.descriptionKey.startsWith('admin.config.')).toBe(true)
      // gap 与 gapLabelKey 成对声明：已接通对象不声明，真缺后端对象才携带缺口提示。
      if (config.gap !== undefined) {
        expect(config.gapLabelKey).toBeDefined()
        expect(config.gapLabelKey?.startsWith('admin.gap.')).toBe(true)
      } else {
        expect(config.gapLabelKey).toBeUndefined()
      }
    }
  })

  test('字段 / 列 / 动作的文案 key 前缀合规', () => {
    for (const config of ADMIN_CONFIGS) {
      for (const field of config.fields ?? []) {
        expect(field.labelKey.startsWith('admin.field.')).toBe(true)
      }
      for (const column of config.columns ?? []) {
        expect(column.labelKey.startsWith('admin.column.')).toBe(true)
      }
      for (const action of config.actions ?? []) {
        expect(
          action.labelKey.startsWith('admin.common.') || action.labelKey.startsWith('admin.action.'),
        ).toBe(true)
      }
    }
  })

  test('表单类配置至少声明一个字段', () => {
    for (const config of ADMIN_CONFIGS) {
      if (config.kind === 'form') {
        expect((config.fields ?? []).length).toBeGreaterThan(0)
      }
    }
  })

  test('payments 声明订单导出动作；不再声明按日对账导出 legacy 动作', () => {
    const payments = configById('payments')
    expect(payments).toBeDefined()
    expect(payments?.group).toBe('C')
    expect(payments?.actions).toEqual([
      {
        key: 'exportOrders',
        labelKey: 'admin.action.exportOrders',
        variant: 'outline',
        intent: 'exportPaymentOrders',
      },
    ])
  })

  test('payments 已接通：移除过时 B-06 缺口，声明查单 / 关单行内动作', () => {
    const payments = configById('payments')
    expect(payments?.gap).toBeUndefined()
    expect(payments?.gapLabelKey).toBeUndefined()
    expect(payments?.rowActions).toEqual([
      { key: 'queryOrder', labelKey: 'admin.action.queryOrder', variant: 'outline', intent: 'queryPaymentOrder' },
      { key: 'closeOrder', labelKey: 'admin.action.closeOrder', variant: 'danger', intent: 'closePaymentOrder' },
      {
        key: 'refundOrder',
        labelKey: 'admin.action.refund',
        variant: 'danger',
        intent: 'refundPaymentOrder',
        showWhenStatus: ['paid', 'refunding', 'refunded'],
      },
    ])
  })

  test('payment-reconciliations 声明手动对账动作与批次导出的区分 intent', () => {
    const config = configById('payment-reconciliations')
    expect(config?.gap).toBeUndefined()
    expect(config?.actions?.map((action) => action.key)).toEqual(['runReconciliation', 'exportRuns'])
    expect(config?.actions?.map((action) => action.intent)).toEqual([
      'runPaymentReconciliation',
      'exportPaymentRuns',
    ])
  })

  test('已接通配置对象不再声明过时缺口；真缺后端 / 断链对象保留 gap', () => {
    const wired = [
      'logs',
      'users',
      'user-groups',
      'login-logs',
      'email-logs',
      'channels',
      'models',
      'logical-models',
      'payments',
      'payment-reconciliations',
      'payment-products',
      'credit-operations',
      'redemption-codes',
      'referral',
      'appearance',
      'drawing-engine',
      'features',
      'access',
      'email',
      'storage',
      'storage-access',
      'response-interception',
      'announcements',
      'banner-announcements',
      'resources',
      'workbench-tools',
      'billing-auto-refund',
      'referral-settings',
      'overview',
      'feedbacks',
      'system-performance',
      'skills',
      'skill-edit',
      'skill-curation',
      'agent',
      'provider-catalog',
      'affiliate-policy',
    ]
    for (const id of wired) {
      const config = configById(id)
      expect(config).toBeDefined()
      expect(config?.gap).toBeUndefined()
      expect(config?.gapLabelKey).toBeUndefined()
    }

    const missing: Array<[string, GapId, string]> = [
      ['ark-private-assets', 'B-06', 'admin.gap.B-06'],
      ['agent-lessons', 'B-06', 'admin.gap.B-06'],
    ]
    for (const [id, gap, labelKey] of missing) {
      const config = configById(id)
      expect(config).toBeDefined()
      expect(config?.gap).toBe(gap)
      expect(config?.gapLabelKey).toBe(labelKey)
    }
  })

  test('真缺后端的 disabled:true 动作仅剩 ark-private-assets:save', () => {
    const disabled = ADMIN_CONFIGS.flatMap((config) =>
      (config.actions ?? [])
        .filter((action) => action.disabled === true)
        .map((action) => `${config.id}:${action.key}`),
    )
    expect(disabled).toEqual(['ark-private-assets:save'])
  })

  test('agent 表单接 agent.policy：8 个 wire 字段、服务端边界与可保存动作', () => {
    const config = configById('agent')
    expect(config).toBeDefined()
    expect(config?.group).toBe('F')
    expect(config?.route).toBe('/admin/settings/agent')
    expect(config?.kind).toBe('form')
    expect(config?.port).toBe('getPolicySetting')
    expect(config?.policyKey).toBe('agent.policy')
    expect(config?.gap).toBeUndefined()
    expect(config?.gapLabelKey).toBeUndefined()

    const fields = config?.fields ?? []
    expect(fields.map((field) => field.key)).toEqual([
      'max_steps_per_turn',
      'max_tool_calls_per_step',
      'max_queue_per_session',
      'max_queue_per_user',
      'max_tokens_per_step',
      'max_cost_microcredits',
      'context_window',
      'max_read_calls_per_run',
    ])
    expect(fields.map((field) => ({ key: field.key, kind: field.kind }))).toEqual([
      { key: 'max_steps_per_turn', kind: 'number' },
      { key: 'max_tool_calls_per_step', kind: 'number' },
      { key: 'max_queue_per_session', kind: 'number' },
      { key: 'max_queue_per_user', kind: 'number' },
      { key: 'max_tokens_per_step', kind: 'number' },
      { key: 'max_cost_microcredits', kind: 'number' },
      { key: 'context_window', kind: 'number' },
      { key: 'max_read_calls_per_run', kind: 'number' },
    ])
    // 上下界镜像 backend/capability/agentgateway/api/policy.go 的 agentgatewayapi.* 常量。
    expect(fields.map((field) => ({ key: field.key, min: field.min, max: field.max }))).toEqual([
      { key: 'max_steps_per_turn', min: 1, max: 100 },
      { key: 'max_tool_calls_per_step', min: 1, max: 64 },
      { key: 'max_queue_per_session', min: 1, max: 100 },
      { key: 'max_queue_per_user', min: 1, max: 200 },
      { key: 'max_tokens_per_step', min: 1, max: 131072 },
      { key: 'max_cost_microcredits', min: 1, max: 1000000000 },
      { key: 'context_window', min: 1, max: 4194304 },
      { key: 'max_read_calls_per_run', min: 1, max: 200 },
    ])
    // 单次运行读取调用预算：第 8 个 wire 字段排在 context_window 之后，文案 / 提示成对声明，
    // allowEmpty 让旧 7 字段行缺省留空、保存不下发 0，由后端回落默认 20。
    expect(fields[7]).toEqual({
      key: 'max_read_calls_per_run',
      labelKey: 'admin.field.agent.maxReadCallsPerRun',
      kind: 'number',
      min: 1,
      max: 200,
      hintKey: 'admin.field.agent.maxReadCallsPerRun.hint',
      allowEmpty: true,
    })
    for (const field of fields) {
      expect(field.hintKey?.startsWith('admin.field.agent.')).toBe(true)
      // 旧 4 字段行缺的新字段留空可保存：留空不下发该键，由后端回落内置默认。
      expect(field.allowEmpty).toBe(true)
      // 表单 key 必须保持 wire snake_case，才能经 generic pass-through 原样读写。
      expect(field.key).toMatch(/^[a-z][a-z0-9_]*$/)
      expect(field.key).not.toMatch(/[A-Z]/)
    }

    for (const legacy of [
      'slotCount',
      'residentEnabled',
      'canvasLimit',
      'dynamicSubagents',
      'webSearch',
      'defaultSkills',
    ]) {
      expect(fields.some((field) => field.key === legacy)).toBe(false)
    }

    expect(config?.actions).toEqual([
      { key: 'save', labelKey: 'admin.common.save', variant: 'default' },
    ])
    expect(config?.actions?.some((action) => action.disabled === true)).toBe(false)
  })

  test('agent 表单声明可点击提示链接：指向 /admin/skill-curation?tab=defaults 管理默认技能', () => {
    const config = configById('agent')
    const fields = config?.fields ?? []
    const linkField = fields.find((field) => field.hintLink !== undefined)
    expect(linkField).toBeDefined()
    expect(linkField?.hintLink).toEqual({
      to: '/admin/skill-curation?tab=defaults',
      labelKey: 'admin.field.agent.contextWindow.link',
    })
    // 目标（去掉查询串后）必须是已登记的配置对象路由，避免声明死链。
    const targetPath = linkField?.hintLink?.to.split('?')[0]
    expect(ADMIN_CONFIGS.some((item) => item.route === targetPath)).toBe(true)
    // context_window / max_tokens_per_step 的说明 key 必须声明（文案见 handoff）。
    expect(fields.find((field) => field.key === 'max_tokens_per_step')?.hintKey).toBe(
      'admin.field.agent.maxTokensPerStep.hint',
    )
    expect(fields.find((field) => field.key === 'context_window')?.hintKey).toBe(
      'admin.field.agent.contextWindow.hint',
    )
    expect(fields.find((field) => field.key === 'max_read_calls_per_run')?.hintKey).toBe(
      'admin.field.agent.maxReadCallsPerRun.hint',
    )
  })

  test('system-performance 改为只读专用面板：无缺口 / 无字段 / 无动作', () => {
    const config = configById('system-performance')
    expect(config).toBeDefined()
    expect(config?.group).toBe('F')
    expect(config?.kind).toBe('system-performance')
    expect(config?.port).toBe('getSystemPerformance')
    expect(config?.gap).toBeUndefined()
    expect(config?.gapLabelKey).toBeUndefined()
    // 后端没有写端点与缓存清理端点，故不声明字段与动作。
    expect(config?.fields).toBeUndefined()
    expect(config?.actions).toBeUndefined()
  })

  test('feedbacks 改为专用收件箱面板：无缺口 / 列表读端口 / 唯一路由', () => {
    const config = configById('feedbacks')
    expect(config).toBeDefined()
    expect(config?.group).toBe('A')
    expect(config?.kind).toBe('feedback-inbox')
    expect(config?.port).toBe('listFeedbacks')
    expect(config?.gap).toBeUndefined()
    expect(config?.gapLabelKey).toBeUndefined()
    expect(ADMIN_CONFIGS.filter((item) => item.route === '/admin/feedbacks')).toHaveLength(1)
    expect(ADMIN_CONFIGS.filter((item) => item.id === 'feedbacks')).toHaveLength(1)
  })

  test('access 表单用「使用验证码」总开关，不出现旧的 requireVerification 字段', () => {
    const access = configById('access')
    const fields = access?.fields ?? []
    const field = fields.find((item) => item.key === 'useVerificationCode')
    expect(field).toEqual({
      key: 'useVerificationCode',
      labelKey: 'admin.field.useVerificationCode',
      kind: 'switch',
      policyKey: 'verification_code_enabled',
      hintKey: 'admin.field.useVerificationCode.hint',
    })
    expect(fields.some((item) => item.key === 'requireVerification')).toBe(false)
    expect(fields.some((item) => item.policyKey === 'require_verification_on_register')).toBe(false)
  })

  test('appearance 表单不保留零消费的 brandSlug 死字段，其余已消费字段仍在', () => {
    const appearance = configById('appearance')
    const keys = (appearance?.fields ?? []).map((field) => field.key)
    expect(keys).not.toContain('brandSlug')
    expect(keys).toEqual(
      expect.arrayContaining([
        'brandName',
        'logoLight',
        'logoDark',
        'loginVideo',
        'loginPoster',
        'loginAutoplay',
        'seoTitle',
        'seoDescription',
        'seoKeywords',
        'icpEnabled',
        'icpNumber',
      ]),
    )
  })

  test('access 表单含密码型 Client Secret 字段：留空保持不变，只在输入时下发', () => {
    const field = configById('access')?.fields?.find((item) => item.key === 'linuxdoClientSecret')
    expect(field).toEqual({
      key: 'linuxdoClientSecret',
      labelKey: 'admin.field.linuxdoClientSecret',
      kind: 'password',
      policyKey: 'linuxdo_oauth.client_secret',
      placeholderKey: 'admin.field.linuxdoClientSecret.placeholder',
      hintKey: 'admin.field.linuxdoClientSecret.hint',
    })
  })

  test('payment-reconciliations 配置对象：C 组 / list / 对账读端口 / 列声明', () => {
    const config = configById('payment-reconciliations')
    expect(config).toBeDefined()
    expect(config?.group).toBe('C')
    expect(config?.kind).toBe('list')
    expect(config?.route).toBe('/admin/payment-reconciliations')
    expect(config?.port).toBe('listPaymentReconciliations')
    expect(config?.columns?.map((column) => column.key)).toEqual([
      'day',
      'checked',
      'mismatched',
      'status',
      'time',
    ])
    expect(config?.actions?.map((action) => action.key)).toEqual(['runReconciliation', 'exportRuns'])
    expect(config?.detail?.port).toBe('listPaymentReconciliationItems')
    expect(config?.detail?.rowIdKey).toBe('id')
  })

  test('logical-models 声明新建与编辑 / 归档行内动作；发布修订 / 线路 / SKU 由面板编辑器闭环承载', () => {
    const config = configById('logical-models')
    expect(config).toBeDefined()
    expect(config?.actions?.map((action) => action.intent)).toEqual(['createLogicalModel'])
    expect(config?.rowActions?.map((action) => action.key)).toEqual([
      'edit',
      'archive',
    ])
    expect(config?.rowActions?.map((action) => action.intent)).toEqual([
      'editLogicalModel',
      'archiveLogicalModel',
    ])
  })

  test('models 声明 moveUp / moveDown 行内排序动作（与 channels 同 intent，走模型排序轴）', () => {
    const models = configById('models')
    expect(models?.rowActions?.map((action) => action.key)).toEqual([
      'moveUp',
      'moveDown',
      'toggle',
      'probe',
      'edit',
      'delete',
    ])
    expect(models?.rowActions?.slice(0, 2)).toEqual([
      { key: 'moveUp', labelKey: 'admin.action.moveUp', variant: 'ghost', intent: 'reorderChannelUp' },
      { key: 'moveDown', labelKey: 'admin.action.moveDown', variant: 'ghost', intent: 'reorderChannelDown' },
    ])
  })

  test('billing-auto-refund 表单映射 auto_refund_enabled 标量键并声明可保存', () => {
    const config = configById('billing-auto-refund')
    expect(config).toBeDefined()
    expect(config?.group).toBe('F')
    expect(config?.kind).toBe('form')
    expect(config?.route).toBe('/admin/settings/billing-auto-refund')
    expect(config?.port).toBe('getPolicySetting')
    expect(config?.policyKey).toBe('auto_refund_enabled')
    expect(config?.gap).toBeUndefined()
    expect(config?.gapLabelKey).toBeUndefined()
    expect(config?.fields).toEqual([
      {
        key: 'autoRefundEnabled',
        labelKey: 'admin.field.autoRefundEnabled',
        kind: 'switch',
        hintKey: 'admin.field.autoRefundEnabled.hint',
      },
    ])
    expect(config?.actions).toEqual([
      { key: 'save', labelKey: 'admin.common.save', variant: 'default' },
    ])
  })

  test('referral 佣金表列对齐行投影七字段（推广人 / 被推广人 / 订单积分 / 倍率 / 金额 / 充值金额 / 时间）', () => {
    const config = configById('referral')
    expect(config).toBeDefined()
    expect(config?.port).toBe('listAffiliateCommissions')
    expect(config?.columns?.map((column) => column.key)).toEqual([
      'referrerName',
      'referredName',
      'orderCredits',
      'rate',
      'amount',
      'rechargeCents',
      'time',
    ])
    expect(config?.gap).toBeUndefined()
  })

  test('referral-settings 表单覆盖 affiliate.enabled / mode / rate_bps 三个策略键', () => {
    const config = configById('referral-settings')
    expect(config).toBeDefined()
    expect(config?.group).toBe('F')
    expect(config?.kind).toBe('form')
    expect(config?.route).toBe('/admin/settings/referral')
    expect(config?.port).toBe('getPolicySetting')
    expect(config?.gap).toBeUndefined()
    // 多键投影 scope（affiliate.enabled / affiliate.mode / affiliate.rate_bps）由适配器按 id 分派。
    expect(config?.policyKey).toBeUndefined()
    expect(config?.fields?.map((field) => field.key)).toEqual([
      'affiliateEnabled',
      'affiliateMode',
      'affiliateRateBps',
    ])
    expect(config?.fields?.[1]?.options).toEqual([
      { value: 'all', labelKey: 'admin.field.affiliateMode.all' },
      { value: 'assigned', labelKey: 'admin.field.affiliateMode.assigned' },
    ])
    expect(config?.fields?.[2]).toMatchObject({ kind: 'number', min: 0, max: 5000 })
    expect(config?.actions).toEqual([
      { key: 'save', labelKey: 'admin.common.save', variant: 'default' },
    ])
  })

  test('workbench-tools 已接通：管理员全量目录端口与列声明，不残留 B-05 缺口', () => {
    const config = configById('workbench-tools')
    expect(config).toBeDefined()
    expect(config?.port).toBe('listWorkbenchTools')
    expect(config?.columns?.map((column) => column.key)).toEqual(['name', 'kind', 'status'])
    expect(config?.gap).toBeUndefined()
    expect(config?.gapLabelKey).toBeUndefined()
  })

  test('email-logs 列声明含投递阶段 / 耗时 / SMTP 主机', () => {
    const config = configById('email-logs')
    expect(config?.columns?.map((column) => column.key)).toEqual([
      'recipient',
      'kind',
      'status',
      'stage',
      'durationMs',
      'smtpHost',
      'time',
    ])
    expect(config?.columns?.map((column) => column.labelKey)).toContain('admin.column.stage')
    expect(config?.columns?.map((column) => column.labelKey)).toContain('admin.column.durationMs')
    expect(config?.columns?.map((column) => column.labelKey)).toContain('admin.column.smtpHost')
  })

  test('credit-operations 订单表声明模型列（复用 admin.column.model 标题）', () => {
    const config = configById('credit-operations')
    expect(config?.port).toBe('listBillingOrders')
    expect(config?.columns?.map((column) => column.key)).toEqual([
      'order',
      'user',
      'kind',
      'model',
      'amount',
      'status',
      'time',
    ])
    expect(config?.columns?.find((column) => column.key === 'model')?.labelKey).toBe('admin.column.model')
  })

  test('C 组新增三个支付管理面配置对象：唯一路由 / 前缀 / 端口 / 动作', () => {
    const expected = [
      {
        id: 'payment-channels',
        route: '/admin/payment-channels',
        kind: 'list',
        port: 'listPaymentChannelConfigs',
        gap: undefined,
      },
      {
        id: 'payment-products',
        route: '/admin/payment-products',
        kind: 'list',
        port: 'listPaymentProducts',
        gap: undefined,
      },
      {
        id: 'payment-settings',
        route: '/admin/payment-settings',
        kind: 'form',
        port: 'getPaymentSettings',
        gap: undefined,
      },
    ] as const
    const routes = ADMIN_CONFIGS.map((item) => item.route)
    for (const entry of expected) {
      const config = configById(entry.id)
      expect(config).toBeDefined()
      expect(config?.group).toBe('C')
      expect(config?.route).toBe(entry.route)
      expect(routes.filter((route) => route === entry.route)).toHaveLength(1)
      expect(config?.titleKey).toBe(`admin.config.${entry.id}.title`)
      expect(config?.descriptionKey).toBe(`admin.config.${entry.id}.description`)
      expect(config?.kind).toBe(entry.kind)
      expect(config?.port).toBe(entry.port)
      expect(config?.gap).toBe(entry.gap)
    }
    expect(configById('payment-channels')?.columns?.map((column) => column.key)).toEqual([
      'channel',
      'status',
      'paymentMethods',
      'version',
      'time',
    ])
    expect(configById('payment-channels')?.rowActions?.map((action) => action.intent)).toEqual([
      'editPaymentChannelConfig',
      'enablePaymentChannel',
      'probePaymentChannel',
    ])
    expect(configById('payment-channels')?.actions?.map((action) => action.intent)).toEqual([
      'refreshPaymentChannelCatalog',
    ])
    expect(configById('payment-products')?.gapLabelKey).toBeUndefined()
    expect(configById('payment-products')?.columns?.map((column) => column.key)).toEqual([
      'name',
      'kind',
      'price',
      'stock',
      'status',
    ])
    expect(configById('payment-settings')?.fields?.map((field) => field.key)).toEqual([
      'defaultCurrency',
      'usdCnyRateMicros',
    ])
    expect(configById('payment-settings')?.actions).toEqual([
      { key: 'save', labelKey: 'admin.action.updatePaymentSettings', variant: 'default', intent: 'updatePaymentSettings' },
    ])
  })

  test('payment-products 已接通商品目录读面：无时间列，写面动作保留', () => {
    const config = configById('payment-products')
    expect(config?.gap).toBeUndefined()
    expect(config?.gapLabelKey).toBeUndefined()
    expect(config?.port).toBe('listPaymentProducts')
    // 后端 Product 没有时间字段，列必须是 price / stock / status 等有数据来源的字段。
    expect(config?.columns?.map((column) => column.key)).toEqual([
      'name',
      'kind',
      'price',
      'stock',
      'status',
    ])
    expect(config?.actions?.map((action) => action.intent)).toEqual(['createPaymentProduct'])
    expect(config?.rowActions?.map((action) => action.intent)).toEqual([
      'updatePaymentProduct',
      'activatePaymentProduct',
    ])
    expect(config?.actions?.some((action) => action.disabled === true)).toBe(false)
  })

  test('storage-quota 配置对象：F 组 / 专用策略面板 / 策略端口 / 无过时缺口', () => {
    const config = configById('storage-quota')
    expect(config).toBeDefined()
    expect(config?.group).toBe('F')
    expect(config?.route).toBe('/admin/settings/storage-quota')
    expect(config?.titleKey).toBe('admin.config.storage-quota.title')
    expect(config?.descriptionKey).toBe('admin.config.storage-quota.description')
    expect(config?.kind).toBe('storage-quota-policy')
    expect(config?.port).toBe('getStorageQuotaPolicy')
    expect(config?.gap).toBeUndefined()
    expect(config?.gapLabelKey).toBeUndefined()
  })

  test('response-interception 改为专用面板：行内规则表 + 本地预览，不再声明原始 JSON 字段', () => {
    const config = configById('response-interception')
    expect(config).toBeDefined()
    expect(config?.group).toBe('F')
    expect(config?.route).toBe('/admin/settings/response-interception')
    expect(config?.kind).toBe('response-interception')
    expect(config?.port).toBe('getPolicySetting')
    expect(config?.policyKey).toBe('response_interception')
    expect(config?.gap).toBeUndefined()
    // 规则字段形状归能力包 `RESPONSE_INTERCEPTION_SHAPE`，注册表不再用 kind: 'json' 文本框承载规则。
    expect(config?.fields).toBeUndefined()
    expect(config?.actions).toBeUndefined()
    expect(
      ADMIN_CONFIGS.filter((item) => item.route === '/admin/settings/response-interception'),
    ).toHaveLength(1)
  })
  test('model-defaults 配置对象：B 组 / 系统默认模型面板 / 唯一路由与端口 / 无过时缺口', () => {
    const config = configById('model-defaults')
    expect(config).toBeDefined()
    expect(config?.group).toBe('B')
    expect(config?.route).toBe('/admin/model-defaults')
    expect(config?.titleKey).toBe('admin.config.model-defaults.title')
    expect(config?.descriptionKey).toBe('admin.config.model-defaults.description')
    expect(config?.kind).toBe('model-defaults')
    expect(config?.port).toBe('getModelDefaults')
    // `/admin/model-defaults` 已由 logicalmodel 能力包后端端点接通，不再声明缺口占位。
    expect(config?.gap).toBeUndefined()
    expect(config?.gapLabelKey).toBeUndefined()
    expect(ADMIN_CONFIGS.filter((item) => item.route === '/admin/model-defaults')).toHaveLength(1)
    expect(ADMIN_CONFIGS.filter((item) => item.id === 'model-defaults')).toHaveLength(1)
  })

  test('redemption-codes 声明批次禁用行内动作；单码禁用由详情抽屉承载', () => {
    const config = configById('redemption-codes')
    expect(config?.rowActions).toEqual([
      { key: 'disable', labelKey: 'admin.action.disable', variant: 'danger', intent: 'disableRedemptionBatch' },
    ])
  })

  test('user-groups 列带出分组四事实（默认 / 覆盖规则 / 用户数 / 渠道），不再出现旧 currency 派生列', () => {
    const config = configById('user-groups')
    expect(config?.columns?.map((column) => column.key)).toEqual([
      'name',
      'rate',
      'isDefault',
      'overrideCount',
      'userCount',
      'channelIds',
    ])
    expect(config?.columns?.map((column) => column.key)).not.toContain('currency')
  })

  test('login-logs 声明 actorUserId / keyword / ip 三个文本筛选', () => {
    const config = configById('login-logs')
    expect(config?.filters?.map((filter) => filter.key)).toEqual(['actorUserId', 'keyword', 'ip'])
  })

  test('announcements / banner-announcements 贯通 keyword + status 筛选与默认分页；横幅列面补类型 / 链接 / 排序 / 起止窗口', () => {
    const announcements = configById('announcements')
    expect(announcements?.filters?.map((filter) => filter.key)).toEqual(['keyword', 'status'])
    expect(announcements?.defaultPageSize).toBe(20)
    expect(announcements?.columns?.map((column) => column.key)).toEqual(['title', 'status', 'time'])

    const banner = configById('banner-announcements')
    expect(banner?.filters?.map((filter) => filter.key)).toEqual(['keyword', 'status'])
    expect(banner?.defaultPageSize).toBe(20)
    expect(banner?.columns?.map((column) => column.key)).toEqual([
      'noticeType',
      'title',
      'link',
      'sortOrder',
      'startsAt',
      'endsAt',
      'status',
      'time',
    ])
    expect(banner?.columns?.find((column) => column.key === 'noticeType')?.toneKey).toBe('badge')
  })

  test('provider-catalog 配置对象：B 组 / 三步向导专用面板 / 唯一路由 / 安装后刷新渠道列表', () => {
    const config = configById('provider-catalog')
    expect(config).toBeDefined()
    expect(config?.group).toBe('B')
    expect(config?.route).toBe('/admin/provider-catalog')
    expect(config?.titleKey).toBe('admin.config.provider-catalog.title')
    expect(config?.descriptionKey).toBe('admin.config.provider-catalog.description')
    expect(config?.kind).toBe('provider-catalog')
    expect(config?.port).toBe('listChannels')
    expect(config?.gap).toBeUndefined()
    expect(config?.gapLabelKey).toBeUndefined()
    expect(ADMIN_CONFIGS.filter((item) => item.route === '/admin/provider-catalog')).toHaveLength(1)
    expect(ADMIN_CONFIGS.filter((item) => item.id === 'provider-catalog')).toHaveLength(1)
  })
})
