import { describe, expect, test } from 'bun:test'
import {
  normalizeEmailWhitelist,
  normalizeScopes,
  validateAgreementDraft,
  validateLinuxdoDraft,
  validatePurchaseLink,
} from './access-validation'

const URLS = {
  authorizationUrl: 'https://linux.do/oauth2/authorize',
  tokenUrl: 'https://linux.do/oauth2/token',
  userInfoUrl: 'https://linux.do/api/user',
  redirectUrl: 'https://app.example.com/callback',
}

describe('Linux.do 条件必填', () => {
  test('关闭时残缺不校验', () => {
    expect(validateLinuxdoDraft(false, { authorizationUrl: '', tokenUrl: '', userInfoUrl: '', redirectUrl: '' })).toEqual({})
  })

  test('开启时四 URL 必填，缺字段报 required', () => {
    const errors = validateLinuxdoDraft(true, { ...URLS, tokenUrl: '' })
    expect(errors.tokenUrl).toBe('required')
    expect(errors.authorizationUrl).toBeUndefined()
  })

  test('其余三 URL 强制 https，回调允许回环 http', () => {
    expect(validateLinuxdoDraft(true, { ...URLS, authorizationUrl: 'http://linux.do/auth' }).authorizationUrl).toBe('invalid_scheme')
    expect(validateLinuxdoDraft(true, { ...URLS, redirectUrl: 'http://127.0.0.1:8080/cb' }).redirectUrl).toBeUndefined()
    expect(validateLinuxdoDraft(true, { ...URLS, redirectUrl: 'http://localhost:9000/cb' }).redirectUrl).toBeUndefined()
    expect(validateLinuxdoDraft(true, { ...URLS, redirectUrl: 'http://192.168.1.1/cb' }).redirectUrl).toBe('invalid_scheme')
  })
})

describe('授权范围与白名单归一化', () => {
  test('scopes 去空去重单空格 join', () => {
    expect(normalizeScopes('read  read,write ; profile')).toBe('read write profile')
  })

  test('邮箱白名单切分 / 小写 / 去 @ / 去尾点 / 去重', () => {
    expect(normalizeEmailWhitelist('@Example.com, example.com;EXAMPLE.com\n Foo.Bar. ')).toEqual([
      'example.com',
      'foo.bar',
    ])
  })
})

describe('协议文本上限', () => {
  test('标题 / 正文超长报错，空文本通过', () => {
    expect(validateAgreementDraft('', '')).toEqual({})
    expect(validateAgreementDraft('界'.repeat(61), '').title).toBe('too_long')
    expect(validateAgreementDraft('', '界'.repeat(20001)).content).toBe('too_long')
  })
})

describe('购买链接 scheme', () => {
  test('空串放行，非 https 拒绝', () => {
    expect(validatePurchaseLink('')).toBeNull()
    expect(validatePurchaseLink('https://shop.example.com')).toBeNull()
    expect(validatePurchaseLink('http://shop.example.com')).toBe('invalid_scheme')
    expect(validatePurchaseLink('javascript:alert(1)')).toBe('invalid_scheme')
  })
})
