import {
  Blocks,
  Film,
  History,
  Image,
  Images,
  PencilRuler,
  ShoppingBag,
  Sparkles,
  Video,
  type LucideIcon,
} from 'lucide-react'
import type { MessageKey } from '@/i18n'

export interface TopNavItem {
  to: string
  labelKey: MessageKey
  icon: LucideIcon
}

export interface TopNavGroup {
  id: 'create' | 'tools' | 'resources' | 'history'
  labelKey: MessageKey
  items: readonly TopNavItem[]
}

/**
 * Legacy StudioNavigation's four category menus mapped onto the routes the
 * greenfield router actually owns. The retired shortplay surface is not
 * advertised again.
 */
export const TOP_NAV_GROUPS: readonly TopNavGroup[] = [
  {
    id: 'create',
    labelKey: 'app.nav.group.create',
    items: [
      { to: '/canvas', labelKey: 'app.nav.canvas', icon: PencilRuler },
      { to: '/projects', labelKey: 'app.nav.drama', icon: Film },
    ],
  },
  {
    id: 'tools',
    labelKey: 'app.nav.group.tools',
    items: [
      { to: '/ecommerce', labelKey: 'app.nav.ecommerce', icon: ShoppingBag },
      { to: '/toolbox/image', labelKey: 'app.nav.imageWorkbench', icon: Image },
      { to: '/toolbox/video', labelKey: 'app.nav.videoWorkbench', icon: Video },
    ],
  },
  {
    id: 'resources',
    labelKey: 'app.nav.group.resources',
    items: [
      { to: '/skills', labelKey: 'app.nav.skills', icon: Sparkles },
      { to: '/plugins', labelKey: 'app.nav.plugins', icon: Blocks },
      { to: '/assets', labelKey: 'app.nav.assets', icon: Images },
    ],
  },
  {
    id: 'history',
    labelKey: 'app.nav.group.history',
    items: [{ to: '/tasks', labelKey: 'app.nav.tasks', icon: History }],
  },
]

export function isTopNavPathActive(pathname: string, to: string): boolean {
  return pathname === to || pathname.startsWith(`${to}/`)
}

export function activeTopNavGroupId(
  pathname: string,
  groups: readonly TopNavGroup[] = TOP_NAV_GROUPS,
): TopNavGroup['id'] | null {
  return groups.find((group) => group.items.some((item) => isTopNavPathActive(pathname, item.to)))?.id ?? null
}
