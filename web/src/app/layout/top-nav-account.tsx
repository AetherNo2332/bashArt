import { CircleUserRound, Gift, LogOut, Settings, ShieldCheck, Wallet } from 'lucide-react'
import { Link, useNavigate } from 'react-router-dom'
import { useT } from '@/i18n/react'
import { Avatar, AvatarFallback } from '@/shared/ui/avatar'
import { Dropdown, DropdownItem, DropdownLabel, DropdownSeparator } from '@/shared/ui/dropdown'
import { useIdentitySession, useRefreshIdentitySession } from '../providers/identity-session'

/**
 * Top-nav account entry backed by the single identity session source
 * (`IdentitySessionProvider`). A missing session stays a guest link; there is
 * no fabricated user, wallet balance or notification data.
 */
export function TopNavAccount() {
  const t = useT()
  const navigate = useNavigate()
  const { profile, isLoading } = useIdentitySession()
  const refreshIdentitySession = useRefreshIdentitySession()

  if (isLoading) {
    return <span className="studio-navigation-account-loading" aria-hidden="true" />
  }

  if (profile === null) {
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

  const displayName =
    (typeof profile.display_name === 'string' ? profile.display_name.trim() : '') ||
    (typeof profile.username === 'string' ? profile.username : '') ||
    '?'
  const initial = Array.from(displayName)[0]?.toUpperCase() || '?'
  const email = typeof profile.email === 'string' ? profile.email : ''
  const logout = () => {
    void import('../adapters/identity-runtime')
      .then(({ appIdentityAdapter }) => appIdentityAdapter.logout())
      .then(() => refreshIdentitySession())
      .then(() => navigate('/login'))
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
      <DropdownItem onSelect={() => navigate('/settings')}>
        <Wallet aria-hidden className="size-4" />
        {t('app.account.wallet')}
      </DropdownItem>
      <DropdownItem onSelect={() => navigate('/referral')}>
        <Gift aria-hidden className="size-4" />
        {t('app.account.referral')}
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
