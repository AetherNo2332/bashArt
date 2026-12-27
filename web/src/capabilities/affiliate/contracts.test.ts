import { describe, expect, test } from 'bun:test'
import { isReferralCodeValid, referralLink } from './contracts'

const ORIGIN = 'https://app.example.com'

describe('referralLink（R3 纯前端派生）', () => {
  test('按 `${origin}/register?ref=<code>` 派生，含 origin 与 ?ref=', () => {
    const link = referralLink('promo', ORIGIN)
    expect(link).toBe(`${ORIGIN}/register?ref=promo`)
    expect(link.startsWith(`${ORIGIN}/register?ref=`)).toBe(true)
  })

  test('code 归一为小写，特殊字符经 encodeURIComponent 编码，与注册页解码口径对齐', () => {
    const link = referralLink('A B?x=y', ORIGIN)
    expect(link).toBe(`${ORIGIN}/register?ref=a%20b%3Fx%3Dy`)
  })

  test('空串 / 空白 / null / undefined 归一后为空，返回空串（无可展示链接）', () => {
    expect(referralLink('', ORIGIN)).toBe('')
    expect(referralLink('   ', ORIGIN)).toBe('')
    expect(referralLink(null, ORIGIN)).toBe('')
    expect(referralLink(undefined, ORIGIN)).toBe('')
  })

  test('推广码合法性校验口径不变：空码与超长码不合法，字母数字下划线短横合法', () => {
    expect(isReferralCodeValid('promo-1_2')).toBe(true)
    expect(isReferralCodeValid('')).toBe(false)
    expect(isReferralCodeValid('x'.repeat(17))).toBe(false)
  })
})
