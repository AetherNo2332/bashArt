import { lazy, Suspense, type ComponentType } from 'react'
import { NavLink, Outlet, useMatch } from 'react-router-dom'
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
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { preloadFeature } from '../routes/route-modules'
import { resolveRouteFeature } from '../routes/route-paths'
import { ProductControls } from './product-controls'

/** 全局 Agent 面板宿主：无路由，按需懒加载，装配层唯一挂载点。 */
const AgentPanelHost = lazy(async () => {
  const module = await import('@/features/agent')
  return { default: module.AgentPanelHost }
})

interface NavItem {
  to: string
  labelKey: MessageKey
  icon: ComponentType<{ className?: string }>
  end?: boolean
}

const PRIMARY_NAV: readonly NavItem[] = [
  { to: '/', labelKey: 'app.nav.creation', icon: Sparkles, end: true },
  { to: '/canvas/demo-canvas', labelKey: 'app.nav.canvas', icon: Frame },
  { to: '/assets', labelKey: 'app.nav.assets', icon: Images },
  { to: '/tasks', labelKey: 'app.nav.tasks', icon: ListChecks },
  { to: '/toolbox/image', labelKey: 'app.nav.workbench', icon: Wrench },
  { to: '/projects', labelKey: 'app.nav.drama', icon: Clapperboard },
  { to: '/ecommerce', labelKey: 'app.nav.ecommerce', icon: ShoppingBag },
  { to: '/skills', labelKey: 'app.nav.skills', icon: Blocks },
]

const SECONDARY_NAV: readonly NavItem[] = [
  { to: '/settings', labelKey: 'app.nav.settings', icon: Settings },
  { to: '/admin', labelKey: 'app.nav.admin', icon: ShieldCheck },
]

function NavItemLink({ item }: { item: NavItem }) {
  const t = useT()
  const Icon = item.icon
  const feature = resolveRouteFeature(item.to)
  const warmRoute = (): void => {
    if (feature) void preloadFeature(feature)
  }
  return (
    <NavLink
      to={item.to}
      end={item.end}
      onMouseEnter={warmRoute}
      onFocus={warmRoute}
      className={({ isActive }) =>
        cn(
          // 老项目侧栏导航链接：min-height 40px、圆角 12px、padding-inline 12px（globals.css L2079）。
          'inline-flex min-h-10 items-center gap-2 rounded-lg px-3 text-ui text-muted',
          'transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
          'hover:bg-line-subtle hover:text-fg',
          isActive && 'bg-control-selected-bg text-fg',
        )
      }
    >
      <Icon className="h-4 w-4 shrink-0" />
      <span className="truncate">{t(item.labelKey)}</span>
    </NavLink>
  )
}

/**
 * Workspace shell for non-canvas pages.
 *
 * The canvas page owns its own 64px top bar (with `ProductControls` injected through
 * `headerActions`); the shell must not add a second navigation strip there. Every other
 * workspace route gets the left navigation rail + theme/language controls.
 */
export function AppShell() {
  const t = useT()
  const isCanvas = useMatch('/canvas/:canvasId') !== null

  if (isCanvas) {
    return (
      <div className="flex h-full min-h-0 flex-col bg-app text-fg">
        <Outlet />
        <Suspense fallback={null}>
          <AgentPanelHost />
        </Suspense>
      </div>
    )
  }

  return (
    <div className="flex h-full min-h-0 bg-app text-fg">
      <aside className="flex w-52 shrink-0 flex-col border-r border-line bg-surface">
        <div className="flex h-14 items-center px-4">
          <span className="text-heading font-semibold tracking-[var(--ls-title)]">
            {t('app.brand.name')}
          </span>
        </div>
        <nav
          aria-label={t('app.nav.label')}
          className="flex flex-1 flex-col gap-0.5 overflow-y-auto px-2 py-2"
        >
          {PRIMARY_NAV.map((item) => (
            <NavItemLink key={item.to} item={item} />
          ))}
          <div className="my-2 h-px bg-line-subtle" role="presentation" />
          {SECONDARY_NAV.map((item) => (
            <NavItemLink key={item.to} item={item} />
          ))}
        </nav>
        <div className="flex items-center border-t border-line px-3 py-2">
          <ProductControls />
        </div>
      </aside>
      <main className="min-w-0 flex-1 overflow-y-auto">
        <Outlet />
      </main>
      <Suspense fallback={null}>
        <AgentPanelHost />
      </Suspense>
    </div>
  )
}