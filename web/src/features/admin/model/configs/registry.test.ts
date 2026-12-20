import { describe, expect, test } from 'bun:test'
import { ADMIN_CONFIGS } from './registry'
import { GROUP_IDS } from './groups'
import { allGroupsKnown, configById, configsByGroup, routeTemplatesUnique } from '../route'

describe('admin 配置对象注册表', () => {
  test('路由模板全局唯一', () => {
    expect(routeTemplatesUnique()).toBe(true)
  })

  test('每条配置对象的组都在 A–H 内', () => {
    expect(allGroupsKnown()).toBe(true)
  })

  test('每个配置对象都能按 id 回查', () => {
    for (const config of ADMIN_CONFIGS) {
      expect(configById(config.id)).toEqual(config)
    }
  })

  test('A–H 每组都有配置对象', () => {
    for (const group of GROUP_IDS) {
      expect(configsByGroup(group).length).toBeGreaterThan(0)
    }
  })

  test('标题 / 描述 / 缺口文案 key 前缀合规', () => {
    for (const config of ADMIN_CONFIGS) {
      expect(config.titleKey.startsWith('admin.config.')).toBe(true)
      expect(config.descriptionKey.startsWith('admin.config.')).toBe(true)
      expect(config.gapLabelKey.startsWith('admin.gap.')).toBe(true)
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

  test('payments 声明导出对账动作并携带 exportPaymentReconciliation intent', () => {
    const payments = configById('payments')
    expect(payments).toBeDefined()
    expect(payments?.group).toBe('C')
    expect(payments?.actions).toContainEqual({
      key: 'exportReconciliation',
      labelKey: 'admin.action.exportReconciliation',
      variant: 'outline',
      intent: 'exportPaymentReconciliation',
    })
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
    expect(config?.actions?.map((action) => action.key)).toEqual(['exportRuns'])
    expect(config?.detail?.port).toBe('listPaymentReconciliationItems')
    expect(config?.detail?.rowIdKey).toBe('id')
  })
})
