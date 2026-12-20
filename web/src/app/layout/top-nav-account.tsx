import { CircleUserRound, LogOut, Settings, ShieldCheck } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import type { IdentityProfile } from '@/capabilities/identity'
import { useT } from '@/i18n/react'
import { Avatar, AvatarFallback } from '@/shared/ui/avatar'
import { Dropdown, DropdownItem, DropdownLabel, DropdownSeparator } from '@/shared/ui/dropdown'

type AccountState = { status: 'loading' } | { status: 'guest' } | { status: 'user'; profile: IdentityProfile }

/**
 * Top-nav account entry backed by the real identity port. A missing session
 * stays a guest link; there is no fabricated user, wallet or notification data.
 */
export function TopNavAccount() {
  const t = useT()
  const navigate = useNavigate()
  const [account, setAccount] = useState<AccountState>({ status: 'loading' })

  useEffect(() => {
    const controller = new AbortController()
    let alive = true
    void import('../adapters/identity-runtime')
      .then(({ appIdentityAdapter }) => appIdentityAdapter.getProfile(controller.signal))
      .then((profile) => {
        if (!alive) return
        const valid =
          profile !== null && typeof profile === 'object' && typeof (profile as IdentityProfile).username === 'string'
        setAccount(valid ? { status: 'user', profile } : { status: 'guest' })
      })
      .catch(() => {
        if (alive) setAccount({ status: 'guest' })
      })
    return () => {
      alive = false
      controller.abort()
    }
  }, [])

  if (account.status === 'loading') {
    return <span className="studio-navigation-account-loading" aria-hidden="true" />
  }

  if (account.status === 'guest') {
    return (
      <Link
        to="/login"
        className="studio-navigation-icon studio-navigation-account-trigger"
        aria-label={t('app.account.login')}
        title={t('app.account.login')}
      >
        <CircleUserRound aria-hidden />
      </Link>
    )
  }

  const { profile } = account
  const displayName =
    (typeof profile.display_name === 'string' ? profile.display_name.trim() : '') ||
    (typeof profile.username === 'string' ? profile.username : '') ||
    '?'
  const initial = Array.from(displayName)[0]?.toUpperCase() || '?'
  const email = typeof profile.email === 'string' ? profile.email : ''
  const logout = () => {
    void import('../adapters/identity-runtime')
      .then(({ appIdentityAdapter }) => appIdentityAdapter.logout())
      .then(() => {
        setAccount({ status: 'guest' })
        navigate('/login')
      })
      .catch(() => undefined)
  }

  return (
    <Dropdown
      align="end"
      trigger={
        <button
          type="button"
          className="studio-navigation-icon studio-navigation-account-trigger"
          aria-label={t('app.account.label')}
          title={displayName}
        >
          <Avatar className="border-0 bg-transparent" aria-hidden="true">
            <AvatarFallback className="bg-transparent font-semibold text-current">
              {initial}
            </AvatarFallback>
          </Avatar>
        </button>
      }
    >
      <DropdownLabel>
        <span className="block truncate normal-case tracking-normal text-fg">{displayName}</span>
        {email ? (
          <span className="block truncate text-caption normal-case tracking-normal text-muted">{email}</span>
        ) : null}
      </DropdownLabel>
      <DropdownSeparator />
      <DropdownItem onSelect={() => navigate('/settings')}>
        <Settings aria-hidden className="size-4" />
        {t('app.nav.settings')}
      </DropdownItem>
      {profile.role === 'admin' ? (
        <DropdownItem onSelect={() => navigate('/admin')}>
          <ShieldCheck aria-hidden className="size-4" />
          {t('app.nav.admin')}
        </DropdownItem>
      ) : null}
      <DropdownSeparator />
      <DropdownItem onSelect={logout}>
        <LogOut aria-hidden className="size-4" />
        {t('app.account.logout')}
      </DropdownItem>
    </Dropdown>
  )
}
