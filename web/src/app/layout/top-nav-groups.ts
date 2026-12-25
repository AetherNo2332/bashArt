import {
  Blocks,
  Film,
  History,
  Image,
  Images,
  MessageSquare,
  PencilRuler,
  ShoppingBag,
  Sparkles,
  Video,
  type LucideIcon,
} from 'lucide-react'
import type { MessageKey } from '@/i18n'
import type { PublicFeatures } from '@/capabilities/policysettings'

export interface TopNavItem {
  to: string
  labelKey: MessageKey
  icon: LucideIcon
}

/**
 * 入口 → 已接路由守卫的公开特性开关。只登记已经有真实 `RequireFeature` /
 * 消费面门禁的域；`/plugins`、`/ecommerce` 等尚未落地壳域不在此制造假门控。
 */
export const TOP_NAV_ITEM_FEATURES: Readonly<Partial<Record<string, keyof PublicFeatures>>> = {
  '/projects': 'shortDramaEnabled',
  '/toolbox/image': 'imageWorkbenchEnabled',
  '/toolbox/video': 'videoWorkbenchEnabled',
  '/tasks': 'taskCenterEnabled',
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
    items: [
      { to: '/agent', labelKey: 'app.nav.agent', icon: MessageSquare },
      { to: '/tasks', labelKey: 'app.nav.tasks', icon: History },
    ],
  },
]

/**
 * 按公开特性投影裁剪顶栏入口：仅「已配置且开关显式 true」放行受门控入口；
 * 未加载 / 未配置 / 缺省时 fail-closed 隐藏，无门控入口保持原样。
 * 裁剪后为空的分组整体隐藏，避免出现空菜单。
 */
export function visibleTopNavGroups(
  configured: boolean,
  flags: PublicFeatures,
): readonly TopNavGroup[] {
  return TOP_NAV_GROUPS.flatMap((group) => {
    const items = group.items.filter((item) => {
      const gate = TOP_NAV_ITEM_FEATURES[item.to]
      return gate === undefined || (configured && flags[gate] === true)
    })
    return items.length > 0 ? [{ ...group, items }] : []
  })
}

export function isTopNavPathActive(pathname: string, to: string): boolean {
  return pathname === to || pathname.startsWith(`${to}/`)
}

export function activeTopNavGroupId(
  pathname: string,
  groups: readonly TopNavGroup[] = TOP_NAV_GROUPS,
): TopNavGroup['id'] | null {
  return groups.find((group) => group.items.some((item) => isTopNavPathActive(pathname, item.to)))?.id ?? null
}
