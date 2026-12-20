import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { clearReferralCode, readReferralCode, rememberReferralCode } from './referral-session'

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.sessionStorage = win.sessionStorage

describe('推广码会话缓存', () => {
  test('记住后可读取，归一为小写；空串等价清除', () => {
    rememberReferralCode('  PROMO-1  ')
    expect(readReferralCode()).toBe('promo-1')

    rememberReferralCode('')
    expect(readReferralCode()).toBe('')
  })

  test('clearReferralCode 清空会话缓存', () => {
    rememberReferralCode('promo-1')
    expect(readReferralCode()).toBe('promo-1')
    clearReferralCode()
    expect(readReferralCode()).toBe('')
  })
})
