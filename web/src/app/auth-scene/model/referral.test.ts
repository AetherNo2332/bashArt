import { describe, expect, test } from 'bun:test'
import { REFERRAL_CODE_MAX_LENGTH, isReferralCodeValid, normalizeReferralCode } from './referral'

describe('normalizeReferralCode', () => {
  test('trims whitespace and lowercases (matches backend NormalizeCode)', () => {
    expect(normalizeReferralCode('  AB-12_X  ')).toBe('ab-12_x')
  })

  test('blank input normalizes to empty string', () => {
    expect(normalizeReferralCode('   ')).toBe('')
  })
})

describe('isReferralCodeValid', () => {
  test('alnum with dash/underscore passes', () => {
    expect(isReferralCodeValid('AB12-XY_3')).toBe(true)
  })

  test('empty code invalid', () => {
    expect(isReferralCodeValid('')).toBe(false)
  })

  test('invalid characters rejected', () => {
    expect(isReferralCodeValid('ab!12')).toBe(false)
  })

  test('over max length rejected', () => {
    expect(isReferralCodeValid('a'.repeat(REFERRAL_CODE_MAX_LENGTH + 1))).toBe(false)
  })
})
