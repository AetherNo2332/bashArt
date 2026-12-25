/**
 * 管理员「模型响应拦截」面板的纯求值（无 IO、不重写后端规则）。
 *
 * 口径对齐后端 `capability/policysettings/policy/policy.go`：
 * - 值形状 `InterceptionSetting { enabled, rules: [{ contains, replace }] }`；
 * - 上限 `MaxInterceptionRules` / `MaxInterceptionContainsRunes` / `MaxInterceptionReplaceRunes`
 *   = 100 条 / 200 字符 / 500 字符（按 rune 计，首尾空白先 trim 再判空与计长）；
 * - 命中判定同 `ApplyInterception`：开关关闭 / 无规则 / 空文本原样返回；规则按存储顺序，
 *   第一条 `contains` 为大小写不敏感子串即命中，整体返回 `replace`（不回填被匹配片段）。
 *
 * 行键真源是 `@/capabilities/policysettings` 的 `RESPONSE_INTERCEPTION_SHAPE`
 * （`interceptEnabled` ↔ wire `enabled`，`rules` 以 JSON 文本穿透 wire `rules`）。
 * G31 禁止 feature 生产代码值引入能力包，故这里只是镜像；一致性由单测对着形状真源校验。
 */

import type { AdminRow } from './types'

/** 规则条数上限（对齐后端 `policy.MaxInterceptionRules`）。 */
export const INTERCEPTION_MAX_RULES = 100
/** 匹配文本长度上限（对齐后端 `policy.MaxInterceptionContainsRunes`）。 */
export const INTERCEPTION_MAX_CONTAINS_RUNES = 200
/** 替换文本长度上限（对齐后端 `policy.MaxInterceptionReplaceRunes`）。 */
export const INTERCEPTION_MAX_REPLACE_RUNES = 500

/** 策略行键：与 `RESPONSE_INTERCEPTION_SHAPE` 的 rowKey 一致（单测校验）。 */
export const INTERCEPTION_ENABLED_ROW_KEY = 'interceptEnabled'
/** 策略行键：`rules` 在管理面行里以 JSON 文本承载（形状 kind 为 jsonArray）。 */
export const INTERCEPTION_RULES_ROW_KEY = 'rules'

/** 一条规则行（与后端 `InterceptionRule` 的 wire 键同名，规则数组原样穿透）。 */
export interface InterceptionRuleDraft {
  contains: string
  replace: string
}

/** 面板草稿：开关 + 有序规则行。 */
export interface ResponseInterceptionForm {
  enabled: boolean
  rules: InterceptionRuleDraft[]
}

/** 规则字段错误码；文案由渲染层按码取 i18n。 */
export type InterceptionFieldError = 'required' | 'tooLong'

/** 逐字段错误：行下标 → 字段 → 错误码。 */
export interface InterceptionRuleErrors {
  contains?: InterceptionFieldError
  replace?: InterceptionFieldError
}

export interface InterceptionFormErrors {
  /** 规则条数超上限（整表级，不归属某一行）。 */
  tooManyRules: boolean
  rules: Record<number, InterceptionRuleErrors>
}

export interface InterceptionFormEvaluation {
  errors: InterceptionFormErrors
  /** 合法时的策略行（`revision` 由调用方补）；非法为 null，坏草稿不下发。 */
  row: AdminRow | null
}

/** 本地预览的判定原因（只用于选文案，不影响替换结果）。 */
export type InterceptionPreviewReason = 'disabled' | 'noRules' | 'emptySample' | 'matched' | 'noMatch'

export interface InterceptionPreview {
  reason: InterceptionPreviewReason
  /** 命中的规则下标（0 基）；未命中为 null。 */
  matchedIndex: number | null
  /** 用户可见文本（与后端 `ApplyInterception` 同口径）。 */
  output: string
}

/** 新建规则行的默认草稿。 */
export function emptyRuleDraft(): InterceptionRuleDraft {
  return { contains: '', replace: '' }
}

/** 规则数组（JSON 文本）→ 规则行；非数组 / 非对象项按空串行投影，行数不丢。 */
function parseRuleRows(value: unknown): InterceptionRuleDraft[] {
  if (typeof value !== 'string' || value.trim() === '') return []
  let parsed: unknown
  try {
    parsed = JSON.parse(value)
  } catch {
    return []
  }
  if (!Array.isArray(parsed)) return []
  return parsed.map((item) => {
    const record: Record<string, unknown> =
      typeof item === 'object' && item !== null ? (item as Record<string, unknown>) : {}
    return {
      contains: typeof record['contains'] === 'string' ? (record['contains'] as string) : '',
      replace: typeof record['replace'] === 'string' ? (record['replace'] as string) : '',
    }
  })
}

/** 规则行 → 管理面行的 JSON 文本（原样序列化，不替用户裁剪空白）。 */
function ruleRowsText(rules: readonly InterceptionRuleDraft[]): string {
  return JSON.stringify(rules.map((rule) => ({ contains: rule.contains, replace: rule.replace })))
}

/** 读轴行 → 面板草稿；缺行 / 畸形按「关闭 + 空规则」投影，控件不出现 undefined 态。 */
export function formFromRow(row: AdminRow): ResponseInterceptionForm {
  return {
    enabled: row[INTERCEPTION_ENABLED_ROW_KEY] === true,
    rules: parseRuleRows(row[INTERCEPTION_RULES_ROW_KEY]),
  }
}

/** 草稿与基线的顺序敏感比较（规则是有序的，顺序变化即改动）。 */
export function isFormDirty(
  baseline: ResponseInterceptionForm,
  form: ResponseInterceptionForm,
): boolean {
  if (baseline.enabled !== form.enabled) return true
  if (baseline.rules.length !== form.rules.length) return true
  return form.rules.some((rule, index) => {
    const base = baseline.rules[index]
    return base === undefined || base.contains !== rule.contains || base.replace !== rule.replace
  })
}

/** 字段错误：trim 后为空即 required，超过 rune 上限即 tooLong（与后端校验同序）。 */
function ruleFieldError(text: string, maxRunes: number): InterceptionFieldError | null {
  const trimmed = text.trim()
  if (trimmed === '') return 'required'
  return Array.from(trimmed).length > maxRunes ? 'tooLong' : null
}

/** 提交前求值：条数 / 逐行字段按后端口径校验，非法即不给出行（不发请求、不静默丢输入）。 */
export function evaluateForm(form: ResponseInterceptionForm): InterceptionFormEvaluation {
  const errors: InterceptionFormErrors = {
    tooManyRules: form.rules.length > INTERCEPTION_MAX_RULES,
    rules: {},
  }
  form.rules.forEach((rule, index) => {
    const contains = ruleFieldError(rule.contains, INTERCEPTION_MAX_CONTAINS_RUNES)
    const replace = ruleFieldError(rule.replace, INTERCEPTION_MAX_REPLACE_RUNES)
    if (contains === null && replace === null) return
    errors.rules[index] = {
      ...(contains === null ? {} : { contains }),
      ...(replace === null ? {} : { replace }),
    }
  })
  const invalid = errors.tooManyRules || Object.keys(errors.rules).length > 0
  if (invalid) return { errors, row: null }
  return {
    errors,
    row: {
      [INTERCEPTION_ENABLED_ROW_KEY]: form.enabled,
      [INTERCEPTION_RULES_ROW_KEY]: ruleRowsText(form.rules),
    },
  }
}

/**
 * 本地预览：按当前草稿对一段样本用户可见文本求命中与替换结果（纯前端、不发请求）。
 * 判定顺序与后端 `ApplyInterception` 一致：开关 → 规则数 → 样本空 → 逐条大小写不敏感子串。
 */
export function previewInterception(
  form: ResponseInterceptionForm,
  sample: string,
): InterceptionPreview {
  if (!form.enabled) {
    return { reason: 'disabled', matchedIndex: null, output: sample }
  }
  if (form.rules.length === 0) {
    return { reason: 'noRules', matchedIndex: null, output: sample }
  }
  if (sample === '') {
    return { reason: 'emptySample', matchedIndex: null, output: sample }
  }
  const haystack = sample.toLowerCase()
  for (let index = 0; index < form.rules.length; index += 1) {
    const contains = form.rules[index]!.contains.trim()
    // 空匹配文本在运行时被跳过（后端 Validate 已拒绝入库，草稿期仍可能为空）。
    if (contains === '') continue
    if (haystack.includes(contains.toLowerCase())) {
      return { reason: 'matched', matchedIndex: index, output: form.rules[index]!.replace }
    }
  }
  return { reason: 'noMatch', matchedIndex: null, output: sample }
}
