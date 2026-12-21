import type { MouseEvent } from 'react'
import { ChevronDown, Gift, LogOut, Settings, ShieldCheck, Wallet } from 'lucide-react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { useT } from '@/i18n/react'
import { Avatar, AvatarFallback } from '@/shared/ui/avatar'
import { buttonVariants } from '@/shared/ui/button'
import { Dropdown, DropdownItem, DropdownLabel, DropdownSeparator } from '@/shared/ui/dropdown'
import { useAuthDialogStore } from '../auth-scene'
import { useIdentitySession, useRefreshIdentitySession } from '../providers/identity-session'

/**
 * Top-nav account entry backed by the single identity session source
 * (`IdentitySessionProvider`). Guests see Sign in / Create account links;
 * there is no fabricated user, wallet balance or notification data.
 */
export function TopNavAccount({ variant = 'compact' }: { variant?: 'compact' | 'sidebar' } = {}) {
  const t = useT()
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const openAuthDialog = useAuthDialogStore((state) => state.openDialog)
  const { profile, isLoading } = useIdentitySession()
  const refreshIdentitySession = useRefreshIdentitySession()

  if (isLoading) {
    if (variant === 'sidebar') {
      return <div className="mx-2 my-1 h-11 animate-pulse rounded-lg bg-surface" aria-hidden="true" />
    }
    return <span className="studio-navigation-account-loading" aria-hidden="true" />
  }

  if (profile === null) {
    const openModal = (view: 'login' | 'register') => (event: MouseEvent<HTMLAnchorElement>) => {
      if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) return
      event.preventDefault()
      openAuthDialog(view, pathname)
    }
    return (
      <div className="flex shrink-0 items-center gap-2">
        <Link
          to="/login"
          aria-label={t('app.account.login')}
          onClick={openModal('login')}
          className={buttonVariants({ variant: 'outline', size: 'sm', className: 'h-8 rounded-md px-3' })}
        >
          {t('app.account.login')}
        </Link>
        <Link
          to="/register"
          aria-label={t('app.account.register')}
          onClick={openModal('register')}
          className={buttonVariants({ variant: 'default', size: 'sm', className: 'h-8 rounded-md px-3' })}
        >
          {t('app.account.register')}
        </Link>
      </div>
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

  const trigger =
    variant === 'sidebar' ? (
      <button
        type="button"
        className="flex w-full items-center gap-2.5 rounded-lg px-2 py-2 text-left transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:bg-surface"
        aria-label={t('app.account.label')}
        title={displayName}
      >
        <Avatar className="size-8 shrink-0 border border-line bg-raised">
          <AvatarFallback className="bg-transparent text-caption font-semibold text-fg">
            {initial}
          </AvatarFallback>
        </Avatar>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-ui font-medium text-fg">{displayName}</span>
          {email ? (
            <span className="block truncate text-caption text-muted">{email}</span>
          ) : null}
        </span>
        <ChevronDown aria-hidden className="size-3.5 shrink-0 text-faint" />
      </button>
    ) : (
      <button
        type="button"
        className="inline-flex size-8 shrink-0 items-center justify-center rounded-full border border-line bg-raised text-caption font-semibold text-fg shadow-xs transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:border-line-strong hover:bg-surface-hover"
        aria-label={t('app.account.label')}
        title={displayName}
      >
        <Avatar className="border-0 bg-transparent" aria-hidden="true">
          <AvatarFallback className="bg-transparent font-semibold text-current">
            {initial}
          </AvatarFallback>
        </Avatar>
      </button>
    )

  return (
    <Dropdown
      align={variant === 'sidebar' ? 'start' : 'end'}
      side={variant === 'sidebar' ? 'top' : 'bottom'}
      className={variant === 'sidebar' ? 'min-w-56' : undefined}
      trigger={trigger}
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
