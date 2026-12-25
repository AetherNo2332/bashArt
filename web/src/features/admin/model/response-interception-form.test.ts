import { describe, expect, test } from 'bun:test'
// 形状真源在能力包：只有测试能值引入（G31 允许 test 文件），生产代码只镜像行键。
import {
  RESPONSE_INTERCEPTION_SHAPE,
  policyShapeToRow,
  policyShapeToValue,
} from '@/capabilities/policysettings'
import {
  INTERCEPTION_ENABLED_ROW_KEY,
  INTERCEPTION_MAX_CONTAINS_RUNES,
  INTERCEPTION_MAX_RULES,
  INTERCEPTION_MAX_REPLACE_RUNES,
  INTERCEPTION_RULES_ROW_KEY,
  emptyRuleDraft,
  evaluateForm,
  formFromRow,
  isFormDirty,
  previewInterception,
  type ResponseInterceptionForm,
} from './response-interception-form'

const FORM: ResponseInterceptionForm = {
  enabled: true,
  rules: [
    { contains: 'timeout', replace: 'service busy, please retry' },
    { contains: 'error', replace: 'generic failure' },
  ],
}

describe('admin 模型响应拦截表单求值', () => {
  test('读轴行 → 草稿：开关缺省关闭，规则从 JSON 文本还原且保留顺序', () => {
    expect(
      formFromRow({
        interceptEnabled: true,
        rules: '[{"contains":"timeout","replace":"busy"},{"contains":"error","replace":"fail"}]',
        revision: 3,
      }),
    ).toEqual({
      enabled: true,
      rules: [
        { contains: 'timeout', replace: 'busy' },
        { contains: 'error', replace: 'fail' },
      ],
    })
    expect(formFromRow({ rules: '[]', revision: 0 })).toEqual({ enabled: false, rules: [] })
  })

  test('畸形规则文本按空数组投影，不抛出也不藏行', () => {
    expect(formFromRow({ interceptEnabled: true, rules: 'not json' }).rules).toEqual([])
    expect(formFromRow({ interceptEnabled: true, rules: '{"contains":"x"}' }).rules).toEqual([])
    // 行数保留：非对象项退化为空串行，交给校验就地报错而不是静默吞掉。
    expect(formFromRow({ interceptEnabled: true, rules: '["x"]' }).rules).toEqual([
      { contains: '', replace: '' },
    ])
  })

  test('dirty 比较顺序敏感：同集合换序也算改动', () => {
    const base = formFromRow({
      interceptEnabled: true,
      rules: '[{"contains":"a","replace":"1"},{"contains":"b","replace":"2"}]',
    })
    expect(isFormDirty(base, base)).toBe(false)
    expect(isFormDirty(base, { ...base, enabled: false })).toBe(true)
    expect(isFormDirty(base, { ...base, rules: [base.rules[1]!, base.rules[0]!] })).toBe(true)
    expect(isFormDirty(base, { ...base, rules: base.rules.slice(0, 1) })).toBe(true)
  })

  test('求值：合法草稿产出与 wire 形状一致的行（开关 + 规则数组 JSON 文本）', () => {
    const evaluation = evaluateForm(FORM)
    expect(evaluation.errors).toEqual({ tooManyRules: false, rules: {} })
    expect(evaluation.row).toEqual({
      interceptEnabled: true,
      rules: '[{"contains":"timeout","replace":"service busy, please retry"},{"contains":"error","replace":"generic failure"}]',
    })
    // 空规则数组仍下发 `[]`（不是缺行），与后端「开关关闭也不能把规则吞掉」的读轴口径一致。
    expect(evaluateForm({ enabled: false, rules: [] }).row).toEqual({
      interceptEnabled: false,
      rules: '[]',
    })
  })

  test('求值：空匹配 / 空替换 / 超长按字段就地报错，行不下发', () => {
    const evaluation = evaluateForm({
      enabled: true,
      rules: [
        { contains: '   ', replace: 'y' },
        { contains: 'x', replace: '' },
        { contains: '字'.repeat(INTERCEPTION_MAX_CONTAINS_RUNES + 1), replace: '字'.repeat(INTERCEPTION_MAX_REPLACE_RUNES + 1) },
        { contains: 'ok', replace: 'fine' },
      ],
    })
    expect(evaluation.row).toBeNull()
    expect(evaluation.errors.rules).toEqual({
      0: { contains: 'required' },
      1: { replace: 'required' },
      2: { contains: 'tooLong', replace: 'tooLong' },
    })
    // 边界值本身合法（trim 后正好等于上限）。
    const atLimit = evaluateForm({
      enabled: true,
      rules: [
        {
          contains: '  ' + '字'.repeat(INTERCEPTION_MAX_CONTAINS_RUNES) + '  ',
          replace: '字'.repeat(INTERCEPTION_MAX_REPLACE_RUNES),
        },
      ],
    })
    expect(atLimit.row).not.toBeNull()
    expect(atLimit.errors).toEqual({ tooManyRules: false, rules: {} })
  })

  test('求值：条数超上限整表报错', () => {
    const rules = Array.from({ length: INTERCEPTION_MAX_RULES + 1 }, (_, index) => ({
      contains: 'k' + index,
      replace: 'v' + index,
    }))
    const evaluation = evaluateForm({ enabled: true, rules })
    expect(evaluation.errors.tooManyRules).toBe(true)
    expect(evaluation.row).toBeNull()
    expect(evaluateForm({ enabled: true, rules: rules.slice(1) }).errors.tooManyRules).toBe(false)
  })

  test('本地预览：开关关闭 / 无规则 / 空样本都原样返回', () => {
    expect(previewInterception({ enabled: false, rules: FORM.rules }, 'upstream error')).toEqual({
      reason: 'disabled',
      matchedIndex: null,
      output: 'upstream error',
    })
    expect(previewInterception({ enabled: true, rules: [] }, 'upstream error')).toEqual({
      reason: 'noRules',
      matchedIndex: null,
      output: 'upstream error',
    })
    expect(previewInterception(FORM, '')).toEqual({
      reason: 'emptySample',
      matchedIndex: null,
      output: '',
    })
  })

  test('本地预览：首条命中胜出、大小写不敏感、整体替换（不回填匹配片段）', () => {
    expect(previewInterception(FORM, 'upstream TIMEOUT while waiting')).toEqual({
      reason: 'matched',
      matchedIndex: 0,
      output: 'service busy, please retry',
    })
    expect(previewInterception(FORM, 'upstream error: 400')).toEqual({
      reason: 'matched',
      matchedIndex: 1,
      output: 'generic failure',
    })
    expect(previewInterception(FORM, 'system error: detail').output).toBe('generic failure')
    expect(previewInterception(FORM, 'everything ok')).toEqual({
      reason: 'noMatch',
      matchedIndex: null,
      output: 'everything ok',
    })
  })

  test('本地预览：空匹配文本被跳过，匹配文本 trim 后再比对', () => {
    const withBlank: ResponseInterceptionForm = {
      enabled: true,
      rules: [
        { contains: '   ', replace: 'never' },
        { contains: '  Limit  ', replace: 'slow down' },
      ],
    }
    expect(previewInterception(withBlank, 'rate limit reached')).toEqual({
      reason: 'matched',
      matchedIndex: 1,
      output: 'slow down',
    })
    expect(previewInterception(withBlank, 'ok').reason).toBe('noMatch')
  })

  test('新增规则行默认两个空串（校验期就地报缺，不预填假值）', () => {
    expect(emptyRuleDraft()).toEqual({ contains: '', replace: '' })
  })
})

describe('行键与 policysettings 形状真源一致', () => {
  const shape = RESPONSE_INTERCEPTION_SHAPE

  test('面板行键 = RESPONSE_INTERCEPTION_SHAPE 声明的 rowKey / wireKey / 值类别', () => {
    expect(shape.fields.map((field) => field.rowKey)).toEqual([
      INTERCEPTION_ENABLED_ROW_KEY,
      INTERCEPTION_RULES_ROW_KEY,
    ])
    expect(shape.fields.map((field) => field.wireKey)).toEqual(['enabled', 'rules'])
    // 规则数组在端口边界仍是 JSON 文本（面板在其上渲染规则表），不是结构化数组值。
    expect(shape.fields.map((field) => field.kind)).toEqual(['bool', 'jsonArray'])
  })

  test('合法草稿经形状写轴 = 后端 InterceptionSetting wire 形状', () => {
    expect(policyShapeToValue(shape, evaluateForm(FORM).row!)).toEqual({
      enabled: true,
      rules: [
        { contains: 'timeout', replace: 'service busy, please retry' },
        { contains: 'error', replace: 'generic failure' },
      ],
    })
  })

  test('后端 wire 值经形状读轴 → 面板草稿（往返一致）', () => {
    const wire = {
      enabled: true,
      rules: [{ contains: 'timeout', replace: 'busy' }],
    }
    const row = policyShapeToRow(shape, wire, 7)
    expect(row.revision).toBe(7)
    expect(formFromRow(row)).toEqual({
      enabled: true,
      rules: [{ contains: 'timeout', replace: 'busy' }],
    })
  })
})
