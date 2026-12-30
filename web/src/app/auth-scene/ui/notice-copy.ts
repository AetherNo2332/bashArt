import type { AuthNoticeScenario } from '../model/types'

/** 通知场景 → 标题文案 key（语气由 model/noticeToneFor 派生）。 */
const NOTICE_TITLE_KEY: Record<AuthNoticeScenario, string> = {
  firstUser: 'auth.notice.firstUserTitle',
  inlineRegistration: 'auth.notice.inlineRegistrationTitle',
  configError: 'auth.notice.configErrorTitle',
  noVerificationMethod: 'auth.notice.noMethodTitle',
  recoveryEmailDisabled: 'auth.notice.recoveryEmailDisabledTitle',
  invalidCredentials: 'auth.notice.invalidCredentialsBody',
  passwordRequired: 'auth.oauth.passwordRequiredBody',
  accountLocked: 'auth.notice.lockedTitle',
  accountExists: 'auth.notice.accountExistsTitle',
  registrationClosed: 'auth.notice.registrationClosedTitle',
  registrationInvalid: 'auth.notice.registrationInvalidTitle',
  rateLimited: 'auth.notice.rateLimitedBody',
  verificationInvalid: 'auth.notice.verificationInvalidBody',
  unavailable: 'auth.notice.unavailableBody',
}

export function noticeTitleKey(scenario: AuthNoticeScenario): string {
  return NOTICE_TITLE_KEY[scenario] ?? 'auth.notice.unavailableBody'
}
