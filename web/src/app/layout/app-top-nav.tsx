import { ChevronDown, Menu } from 'lucide-react'
import { useMemo, type CSSProperties } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import type { AnnouncementsBannerPort, AnnouncementsFeedPort } from '@/features/announcements'
import { usePublicAppearance, usePublicFeatureState } from '../providers/public-settings-provider'
import { useTheme } from '../providers/theme-provider'
import { AnnouncementsBannerSlot, ConnectedAnnouncementsFeed } from './announcements-mount'
import { ChangelogMenu } from './changelog-menu'
import { ProductControls } from './product-controls'
import { StorageQuotaMeter } from './storage-quota-meter'
import { TopNavAccount } from './top-nav-account'
import {
  activeTopNavGroupId,
  isTopNavPathActive,
  visibleTopNavGroups,
  type TopNavGroup,
  type TopNavItem,
} from './top-nav-groups'

/** Optional port injection for tests / alternate assembly; production loads the runtime lazily. */
export interface AppTopNavAnnouncements {
  bannerPort?: AnnouncementsBannerPort
  feedPort?: AnnouncementsFeedPort
}

/** 把站点外观配置的 logo 地址安全写入 CSS 变量；缺省返回 undefined 走默认 `--bc-brand-logo`。 */
function brandLogoStyle(logo: string): CSSProperties | undefined {
  const value = logo.trim()
  if (!value) return undefined
  return { '--bc-brand-logo': `url("${encodeURI(value)}")` } as CSSProperties
}

/**
 * 64px sticky glass workspace navigation, ported from legacy
 * StudioNavigation. Canvas routes keep their own 64px CanvasTopBar and do not
 * render this header. Every label comes from the i18n registry at render time.
 */
export function AppTopNav({
  scrolled,
  announcements,
}: {
  scrolled: boolean
  announcements?: AppTopNavAnnouncements
}) {
  const t = useT()
  const navigate = useNavigate()
  const { pathname } = useLocation()
  const appearance = usePublicAppearance()
  const { resolved: resolvedTheme } = useTheme()
  const { configured, flags } = usePublicFeatureState()
  const groups = useMemo(() => visibleTopNavGroups(configured, flags), [configured, flags])
  const currentGroupId = activeTopNavGroupId(pathname, groups)
  const brandName = appearance.brandName.trim() || t('app.brand.name')
  const logoSrc = resolvedTheme === 'dark' ? appearance.logoDark : appearance.logoLight
  const logoStyle = brandLogoStyle(logoSrc)

  const renderItem = (item: TopNavItem) => {
    const Icon = item.icon
    const active = isTopNavPathActive(pathname, item.to)
    return (
      <DropdownItem key={item.to} selected={active} onSelect={() => navigate(item.to)}>
        <span className="studio-navigation-menu-item">
          <Icon aria-hidden />
          <span>{t(item.labelKey)}</span>
        </span>
      </DropdownItem>
    )
  }

  const renderItems = (group: TopNavGroup) => group.items.map(renderItem)

  return (
    <>
      <header className="studio-navigation bc-vt-top-nav w-full" data-scrolled={scrolled}>
        <div className="studio-navigation-inner flex h-full w-full items-center gap-5 px-6 py-3">
          <Link to="/" className="studio-navigation-brand" onMouseEnter={() => undefined}>
            <span className="studio-navigation-logo" aria-hidden="true">
              <span className="studio-navigation-logo-glyph" style={logoStyle} />
            </span>
            <span>{brandName}</span>
          </Link>

          <nav className="studio-navigation-menus" aria-label={t('app.nav.label')}>
            <div className="studio-navigation-desktop">
              {groups.map((group) => (
                <Dropdown
                  key={group.id}
                  className="studio-navigation-menu"
                  trigger={
                    <Button
                      variant="ghost"
                      size="sm"
                      className="studio-navigation-category"
                      data-active={group.id === currentGroupId ? 'true' : undefined}
                    >
                      {t(group.labelKey)}
                      <ChevronDown aria-hidden className="size-3.5" />
                    </Button>
                  }
                >
                  {renderItems(group)}
                </Dropdown>
              ))}
            </div>

            <div className="studio-navigation-mobile">
              <Dropdown
                className="studio-navigation-menu studio-navigation-mobile-menu"
                trigger={
                  <Button variant="ghost" size="icon-sm" aria-label={t('app.nav.openMenu')}>
                    <Menu aria-hidden className="size-4" />
                  </Button>
                }
              >
                {groups.map((group) => (
                  <div key={group.id} className="studio-navigation-mobile-group">
                    <div className="studio-navigation-group-toggle">{t(group.labelKey)}</div>
                    {group.items.map(renderItem)}
                  </div>
                ))}
              </Dropdown>
            </div>
          </nav>

          <div className="studio-navigation-account ml-auto flex shrink-0 items-center gap-2">
            <ConnectedAnnouncementsFeed port={announcements?.feedPort} />
            <ChangelogMenu />
            <StorageQuotaMeter />
            <ProductControls />
            <TopNavAccount />
          </div>
        </div>
      </header>
      <AnnouncementsBannerSlot port={announcements?.bannerPort} />
    </>
  )
}
