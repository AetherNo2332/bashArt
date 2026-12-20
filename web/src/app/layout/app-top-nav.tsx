import { ChevronDown, Menu } from 'lucide-react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import type { AnnouncementsBannerPort, AnnouncementsFeedPort } from '@/features/announcements'
import { AnnouncementsBannerSlot, ConnectedAnnouncementsFeed } from './announcements-mount'
import { ProductControls } from './product-controls'
import { TopNavAccount } from './top-nav-account'
import { TOP_NAV_GROUPS, activeTopNavGroupId, isTopNavPathActive } from './top-nav-groups'

/** Optional port injection for tests / alternate assembly; production loads the runtime lazily. */
export interface AppTopNavAnnouncements {
  bannerPort?: AnnouncementsBannerPort
  feedPort?: AnnouncementsFeedPort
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
  const currentGroupId = activeTopNavGroupId(pathname)

  const renderItems = (groupId: string) =>
    TOP_NAV_GROUPS.find((group) => group.id === groupId)?.items.map((item) => {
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
    })

  return (
    <>
      <header className="studio-navigation w-full" data-scrolled={scrolled}>
        <div className="studio-navigation-inner mx-auto flex h-full w-full max-w-[1280px] items-center gap-5 px-6 py-3">
          <Link to="/" className="studio-navigation-brand" onMouseEnter={() => undefined}>
            <span className="studio-navigation-logo" aria-hidden="true">
              <span className="studio-navigation-logo-glyph" />
            </span>
            <span>{t('app.brand.name')}</span>
          </Link>

          <nav className="studio-navigation-menus" aria-label={t('app.nav.label')}>
            <div className="studio-navigation-desktop">
              {TOP_NAV_GROUPS.map((group) => (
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
                  {renderItems(group.id)}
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
                {TOP_NAV_GROUPS.map((group) => (
                  <div key={group.id} className="studio-navigation-mobile-group">
                    <div className="studio-navigation-group-toggle">{t(group.labelKey)}</div>
                    {group.items.map((item) => {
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
                    })}
                  </div>
                ))}
              </Dropdown>
            </div>
          </nav>

          <div className="studio-navigation-account ml-auto flex shrink-0 items-center gap-2">
            <ConnectedAnnouncementsFeed port={announcements?.feedPort} />
            <ProductControls />
            <TopNavAccount />
          </div>
        </div>
      </header>
      <AnnouncementsBannerSlot port={announcements?.bannerPort} />
    </>
  )
}
