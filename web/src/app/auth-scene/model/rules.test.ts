import { describe, expect, test } from 'bun:test'
import {
  DEFAULT_VERIFICATION_COUNTDOWN,
  PASSWORD_MIN_LENGTH,
  canRegister,
  classifyFailure,
  deriveLoginMethods,
  isEmailValid,
  isPasswordValid,
  isPhoneValid,
  isVerificationCodeValid,
  nextRemaining,
  noticeToneFor,
  registrationRequirements,
  resolveSubmitBlock,
} from './rules'
import type { AuthSettings } from './types'

function makeSettings(overrides: Partial<AuthSettings> = {}): AuthSettings {
  return {
    available: true,
    firstUser: false,
    allowRegister: true,
    requireEmailOnRegister: false,
    requireVerificationOnRegister: false,
    emailRecoveryEnabled: true,
    loginMode: 'modal',
    loginMethods: [],
    agreementTitle: 'Terms',
    agreementContent: 'Body',
    oidcProviders: [],
    linuxDoEnabled: false,
    ...overrides,
  }
}

describe('validators', () => {
  test('password: shorter than 8 invalid, 8+ valid', () => {
    expect(isPasswordValid('a'.repeat(PASSWORD_MIN_LENGTH - 1))).toBe(false)
    expect(isPasswordValid('a'.repeat(PASSWORD_MIN_LENGTH))).toBe(true)
  })

  test('verification code: 6 digits only', () => {
    expect(isVerificationCodeValid('123456')).toBe(true)
    expect(isVerificationCodeValid('12345')).toBe(false)
    expect(isVerificationCodeValid('12a456')).toBe(false)
  })

  test('email and phone basic shape', () => {
    expect(isEmailValid('user@example.com')).toBe(true)
    expect(isEmailValid('nope')).toBe(false)
    expect(isPhoneValid('13800138000')).toBe(true)
    expect(isPhoneValid('12345')).toBe(false)
  })
})

describe('deriveLoginMethods', () => {
  test('empty config falls back to password only', () => {
    expect(deriveLoginMethods(makeSettings())).toEqual(['password'])
  })

  test('password stays first, configured verification methods follow in order', () => {
    expect(deriveLoginMethods(makeSettings({ loginMethods: ['sms', 'email'] }))).toEqual([
      'password',
      'sms',
      'email',
    ])
  })

  test('duplicate password in config is deduped', () => {
    expect(deriveLoginMethods(makeSettings({ loginMethods: ['password', 'dual'] }))).toEqual([
      'password',
      'dual',
    ])
  })
})

describe('registration requirements', () => {
  test('email and verification flags pass through', () => {
    expect(
      registrationRequirements(makeSettings({ requireEmailOnRegister: true, requireVerificationOnRegister: true })),
    ).toEqual({ email: true, verificationCode: true })
  })

  test('register allowed when open registration or first user', () => {
    expect(canRegister(makeSettings({ allowRegister: false, firstUser: true }))).toBe(true)
    expect(canRegister(makeSettings({ allowRegister: true, firstUser: false }))).toBe(true)
    expect(canRegister(makeSettings({ allowRegister: false, firstUser: false }))).toBe(false)
  })
})

describe('resolveSubmitBlock', () => {
  const base = { method: 'password' as const, hasCode: false, agreementAccepted: true, locked: false, retryAfter: 0 }

  test('locked blocks before other gates', () => {
    expect(resolveSubmitBlock({ ...base, locked: true, agreementAccepted: false })).toBe('accountLocked')
  })

  test('rate limited blocks while retryAfter > 0', () => {
    expect(resolveSubmitBlock({ ...base, retryAfter: 30 })).toBe('rateLimited')
  })

  test('agreement must be accepted', () => {
    expect(resolveSubmitBlock({ ...base, agreementAccepted: false })).toBe('agreementRequired')
  })

  test('verification method needs a code', () => {
    expect(resolveSubmitBlock({ ...base, method: 'sms', hasCode: false })).toBe('verificationRequired')
    expect(resolveSubmitBlock({ ...base, method: 'sms', hasCode: true })).toBe('none')
  })

  test('password method with agreement accepted passes', () => {
    expect(resolveSubmitBlock(base)).toBe('none')
  })
})

describe('notice tone and countdown', () => {
  test('scenario maps to tone', () => {
    expect(noticeToneFor('configError')).toBe('warning')
    expect(noticeToneFor('invalidCredentials')).toBe('danger')
    expect(noticeToneFor('firstUser')).toBe('info')
  })

  test('countdown decrements and clamps at zero', () => {
    expect(nextRemaining(3)).toBe(2)
    expect(nextRemaining(0)).toBe(0)
  })

  test('default countdown constant is 60s', () => {
    expect(DEFAULT_VERIFICATION_COUNTDOWN).toBe(60)
  })
})

describe('classifyFailure', () => {
  test('known reasons map to kinds', () => {
    expect(classifyFailure('account_not_registered', 'unknown')).toBe('accountNotRegistered')
    expect(classifyFailure('rate_limited', 'unknown')).toBe('rateLimited')
    expect(classifyFailure('verification_invalid', 'unknown')).toBe('verificationInvalid')
  })

  test('unknown reason falls back', () => {
    expect(classifyFailure('some_new_reason', 'network')).toBe('network')
    expect(classifyFailure(undefined, 'unknown')).toBe('unknown')
  })
})
