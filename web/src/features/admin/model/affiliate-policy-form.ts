/**
 * 注册赠送 / 签到赠送策略表单的纯求值（无 IO、不重写后端规则）。
 *
 * 口径对齐后端 `capability/affiliate/api/policy.go` 与 `bonus/internal/logic.go`：
 * - 金额单位微积分；0 表示该赠送关闭，负值后端 fail-closed 到 0；
 * - 单档上限 `MaxBonusMicrocredits`（100_000_000 微积分 = 100 积分）；
 * - 表单以积分录入（最多 6 位小数），提交前折算回整数微积分；错误以字段 key + 错误码返回，文案由渲染层按码取 i18n。
 */

import type {
  AdminAffiliateBonusPolicy,
  AdminAffiliateBonusPolicySnapshot,
} from './types'

/** 单档赠送微积分上限（对齐后端 api.MaxBonusMicrocredits）。 */
export const MAX_BONUS_MICROCREDITS = 100_000_000

const MICROCREDITS_PER_CREDIT = 1_000_000
const MAX_DECIMALS = 6

export type BonusPolicyFieldKey = 'signupBonus' | 'checkinBonus'

export type BonusPolicyFieldError = 'nan' | 'negative' | 'too_precise' | 'out_of_range'

/** 表单草稿：积分按字符串录入，空串按 0（关闭）处理。 */
export interface BonusPolicyForm {
  signupBonus: string
  checkinBonus: string
}

export interface BonusPolicyEvaluation {
  policy: AdminAffiliateBonusPolicy | null
  errors: Record<BonusPolicyFieldKey, BonusPolicyFieldError | undefined>
}

const EMPTY_FORM: BonusPolicyForm = { signupBonus: '', checkinBonus: '' }

function microcreditsToInput(microcredits: number): string {
  if (!Number.isSafeInteger(microcredits) || microcredits < 0) return ''
  if (microcredits === 0) return ''
  const value = BigInt(microcredits)
  const whole = value / BigInt(MICROCREDITS_PER_CREDIT)
  const fraction = String(value % BigInt(MICROCREDITS_PER_CREDIT))
    .padStart(MAX_DECIMALS, '0')
    .replace(/0+$/, '')
  return fraction ? `${whole}.${fraction}` : `${whole}`
}

/** 策略文档 → 表单草稿。 */
export function bonusPolicyToForm(policy: AdminAffiliateBonusPolicy): BonusPolicyForm {
  return {
    signupBonus: microcreditsToInput(policy.signupBonusMicrocredits),
    checkinBonus: microcreditsToInput(policy.checkinBonusMicrocredits),
  }
}

/** 策略快照 → 表单草稿（revision 不进草稿）。 */
export function snapshotToForm(snapshot: AdminAffiliateBonusPolicySnapshot): BonusPolicyForm {
  return bonusPolicyToForm(snapshot.policy)
}

type ParseResult =
  | { ok: true; microcredits: number }
  | { ok: false; reason: BonusPolicyFieldError }

/** 积分原文 → 整数微积分；空串按 0（关闭）。 */
function parseBonusInput(raw: string): ParseResult {
  const text = raw.trim()
  if (text === '') return { ok: true, microcredits: 0 }
  if (!/^[+-]?(?:\d+(?:\.\d*)?|\.\d+)$/.test(text)) return { ok: false, reason: 'nan' }
  if (text.startsWith('-') && /[1-9]/.test(text)) return { ok: false, reason: 'negative' }
  const unsigned = text.replace(/^[+-]/, '')
  const dot = unsigned.indexOf('.')
  const integerText = dot === -1 ? unsigned : unsigned.slice(0, dot) || '0'
  const fractionText = dot === -1 ? '' : unsigned.slice(dot + 1)
  if (fractionText.length > MAX_DECIMALS) return { ok: false, reason: 'too_precise' }
  const microcredits = BigInt(integerText) * BigInt(MICROCREDITS_PER_CREDIT) +
    BigInt(fractionText.padEnd(MAX_DECIMALS, '0'))
  if (microcredits > BigInt(MAX_BONUS_MICROCREDITS)) return { ok: false, reason: 'out_of_range' }
  return { ok: true, microcredits: Number(microcredits) }
}

/** 草稿校验 + 折算；任一非法字段不产出写 payload。 */
export function evaluateBonusPolicyForm(form: BonusPolicyForm): BonusPolicyEvaluation {
  const signup = parseBonusInput(form.signupBonus)
  const checkin = parseBonusInput(form.checkinBonus)
  const errors: Record<BonusPolicyFieldKey, BonusPolicyFieldError | undefined> = {
    signupBonus: signup.ok ? undefined : signup.reason,
    checkinBonus: checkin.ok ? undefined : checkin.reason,
  }
  if (!signup.ok || !checkin.ok) return { policy: null, errors }
  return {
    policy: {
      signupBonusMicrocredits: signup.microcredits,
      checkinBonusMicrocredits: checkin.microcredits,
    },
    errors,
  }
}

/** 空表单草稿（读轴未接通 / 首次挂载占位，不伪造默认赠送额度）。 */
export function emptyBonusPolicyForm(): BonusPolicyForm {
  return { ...EMPTY_FORM }
}
