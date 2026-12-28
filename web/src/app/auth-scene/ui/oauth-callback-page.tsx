import { useCallback, useEffect, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { useRefreshIdentitySession } from '../../providers/identity-session'
import type { AuthPorts } from '../api/ports'
import { clearOAuthPending, loadOAuthPending } from '../model/oauth-pending'
import { resolveSafeNext } from '../model/safe-next'
import { noticeToneFor, scenarioForFailure } from '../model/rules'
import type { AuthFailure, AuthFailureKind } from '../model/types'
import { AuthNotice } from './auth-notice'
import { noticeTitleKey } from './notice-copy'

type CallbackErrorReason = 'missingParams' | 'pendingMissing' | 'stateMismatch' | 'completeFailed'

interface CallbackError {
  kind: AuthFailureKind
  detail?: string
  reason: CallbackErrorReason
}

interface PendingRef {
  provider: string
  code: string
  state: string
  next: string
}

export interface OAuthCallbackPageProps {
  ports: AuthPorts
}

/**
 * 第三方登录回调页（`/auth/callback?code&state`）。
 *
 * 读取会话 pending 并校验一次性 state：缺参 / 无 pending / state 不符 / 完成失败给分类提示，
 * 成功后刷新单一真源并回跳安全 next。不在页面内直连后端；完成经 `ports.completeOAuth`。
 *
 * 重绑当前账号时，后端按 401 `unauthenticated` 要求当前密码：页面在失败后收集当前密码并
 * 带 `currentPassword` 重放完成请求；匿名登录 / 注册流程不下发密码。
 */
export function OAuthCallbackPage({ ports }: OAuthCallbackPageProps) {
  const t = useT()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const refreshIdentitySession = useRefreshIdentitySession()
  const [error, setError] = useState<CallbackError | null>(null)
  const [pendingRef, setPendingRef] = useState<PendingRef | null>(null)
  const [password, setPassword] = useState('')
  const [retrying, setRetrying] = useState(false)
  const ranRef = useRef(false)

  const finishSuccess = useCallback(
    (next: string) => {
      clearOAuthPending()
      void refreshIdentitySession()
      navigate(resolveSafeNext(next), { replace: true })
    },
    [navigate, refreshIdentitySession],
  )

  useEffect(() => {
    if (ranRef.current) return
    ranRef.current = true

    const code = searchParams.get('code')
    const state = searchParams.get('state')
    const pending = loadOAuthPending()

    if (!code || !state) {
      clearOAuthPending()
      setError({ kind: 'unavailable', reason: 'missingParams' })
      return
    }
    if (!pending) {
      setError({ kind: 'unavailable', reason: 'pendingMissing' })
      return
    }
    if (pending.state !== state) {
      clearOAuthPending()
      setError({ kind: 'verificationInvalid', reason: 'stateMismatch' })
      return
    }

    const ref: PendingRef = { provider: pending.provider, code, state, next: pending.next }
    setPendingRef(ref)
    ports
      .completeOAuth(ref.provider, ref.code, ref.state)
      .then((outcome) => {
        if (outcome.ok) {
          finishSuccess(ref.next)
        } else {
          setError({ kind: outcome.failure.kind, detail: outcome.failure.detail, reason: 'completeFailed' })
        }
      })
      .catch((err: AuthFailure) => {
        setError({ kind: err.kind, detail: err.detail, reason: 'completeFailed' })
      })
  }, [ports, searchParams, finishSuccess])

  async function retryWithPassword() {
    if (!pendingRef || !password.trim() || retrying) return
    setRetrying(true)
    const outcome = await ports.completeOAuth(
      pendingRef.provider,
      pendingRef.code,
      pendingRef.state,
      password,
    )
    setRetrying(false)
    if (outcome.ok) {
      finishSuccess(pendingRef.next)
    } else {
      setError({ kind: outcome.failure.kind, detail: outcome.failure.detail, reason: 'completeFailed' })
    }
  }

  const structuralError = error !== null && error.reason !== 'completeFailed'
  const scenario = error ? scenarioForFailure(error.kind) : null
  const titleKey = structuralError
    ? 'auth.oauth.callbackInvalidTitle'
    : scenario
      ? noticeTitleKey(scenario)
      : 'auth.oauth.callbackInvalidTitle'
  const needsPassword = error?.kind === 'passwordRequired' && pendingRef !== null

  return (
    <div className="flex h-dvh flex-col items-center justify-center gap-5 bg-app px-4">
      {error === null ? (
        <p className="text-ui text-muted" role="status" aria-busy="true">
          {t('auth.oauth.loading')}
        </p>
      ) : (
        <div className="flex w-full max-w-md flex-col gap-4">
          <AuthNotice
            tone={structuralError ? 'danger' : noticeToneFor(scenario ?? 'unavailable')}
            title={t(titleKey as Parameters<typeof t>[0])}
            description={structuralError ? t('auth.oauth.callbackInvalidBody') : error.detail}
          />
          {needsPassword ? (
            <form
              className="flex flex-col gap-3"
              onSubmit={(event) => {
                event.preventDefault()
                void retryWithPassword()
              }}
            >
              <Input
                type="password"
                aria-label={t('auth.oauth.currentPasswordLabel')}
                placeholder={t('auth.oauth.currentPasswordPlaceholder')}
                autoComplete="current-password"
                value={password}
                disabled={retrying}
                onChange={(event) => setPassword(event.target.value)}
              />
              <Button type="submit" variant="default" size="md" disabled={retrying || !password.trim()}>
                {t('auth.oauth.passwordConfirm')}
              </Button>
            </form>
          ) : null}
          <Button type="button" variant="outline" size="md" onClick={() => navigate('/login')}>
            {t('auth.oauth.backToLogin')}
          </Button>
        </div>
      )}
    </div>
  )
}
