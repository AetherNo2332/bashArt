/**
 * auth-scene 门面：只再导出窄接口。装配层经此挂载登录 / 注册 / 找回密码 / 分享场景
 * 与全局登录弹窗；不认识 feature 内部路径。
 */

export { LoginPage, RegisterPage, ForgotPasswordPage } from './ui'
export type { LoginPageProps, RegisterPageProps, ForgotPasswordPageProps } from './ui'
export { AuthDialogHost } from './ui'
export type { AuthDialogHostProps } from './ui'
export { ShareCanvasScene } from './ui'
export type { ShareCanvasSceneProps } from './ui'
export { AuthPanel } from './ui'
export type { AuthPanelProps } from './ui'
export { AuthScene } from './ui'
export type { AuthSceneProps } from './ui'
export { OAuthCallbackPage } from './ui'
export type { OAuthCallbackPageProps } from './ui'

export {
  createUnavailableAuthPorts,
  defaultUnavailableSettings,
  unavailableAuthPorts,
} from './api'
export type {
  AuthPorts,
  LoginInput,
  LoginOutcome,
  OAuthBeginOutcome,
  OAuthBeginResult,
  RegisterInput,
  ResetPasswordInput,
  ResetPasswordOutcome,
  SharedCanvasOutcome,
  SharedCanvasSummary,
  VerificationOutcome,
  VerificationPurpose,
  VerificationTarget,
} from './api'

export { useAuthDialogStore } from './hooks'
export type { AuthDialogCloseReason, AuthDialogState } from './hooks'
export { useAuthSettings, useSharedCanvas, useVerificationCountdown, useReferralEntry } from './hooks'
export type { AuthSettingsState, SharedCanvasState, VerificationCountdown } from './hooks'

export type {
  AuthFailure,
  AuthFailureKind,
  AuthNoticeTone,
  AuthSession,
  AuthSettings,
  AuthView,
  LoginMethod,
  OidcProvider,
} from './model/types'
