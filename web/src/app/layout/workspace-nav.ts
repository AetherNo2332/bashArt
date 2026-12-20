import type { ComponentType } from 'react'
import {
  Blocks,
  Clapperboard,
  Frame,
  Images,
  ListChecks,
  Settings,
  ShieldCheck,
  ShoppingBag,
  Sparkles,
  Wrench,
} from 'lucide-react'
import type { MessageKey } from '@/i18n'

/** Workspace rail item declaration: route, message key and icon only (no business rules). */
export interface NavItem {
  to: string
  labelKey: MessageKey
  icon: ComponentType<{ className?: string }>
  end?: boolean
  /** Role-gated items are hidden unless the identity profile grants that role. */
  requiresAdmin?: boolean
}

export const PRIMARY_NAV: readonly NavItem[] = [
  { to: '/', labelKey: 'app.nav.creation', icon: Sparkles, end: true },
  { to: '/canvas', labelKey: 'app.nav.canvas', icon: Frame },
  { to: '/assets', labelKey: 'app.nav.assets', icon: Images },
  { to: '/tasks', labelKey: 'app.nav.tasks', icon: ListChecks },
  { to: '/toolbox/image', labelKey: 'app.nav.workbench', icon: Wrench },
  { to: '/projects', labelKey: 'app.nav.drama', icon: Clapperboard },
  { to: '/ecommerce', labelKey: 'app.nav.ecommerce', icon: ShoppingBag },
  { to: '/skills', labelKey: 'app.nav.skills', icon: Blocks },
]

export const SECONDARY_NAV: readonly NavItem[] = [
  { to: '/settings', labelKey: 'app.nav.settings', icon: Settings },
  { to: '/admin', labelKey: 'app.nav.admin', icon: ShieldCheck, requiresAdmin: true },
]

/** Single visibility rule for the admin rail entry; derives from the identity profile role. */
export function selectSecondaryNav(isAdmin: boolean): readonly NavItem[] {
  return SECONDARY_NAV.filter((item) => !item.requiresAdmin || isAdmin)
}
