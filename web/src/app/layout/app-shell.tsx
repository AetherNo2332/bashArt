import { type ComponentType } from 'react'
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
import type { AgentPanelDeclaration } from '@/features/agent'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { preloadFeature } from '../routes/route-modules'
import { resolveRouteFeature } from '../routes/route-paths'
import { AgentPanelMount } from './agent-panel-mount'
import { ProductControls } from './product-controls'

/** 页面级 agent 声明：非画布页面用平台助手；画布路由绑定当前画布作用域。 */
const PLATFORM_DECLARATION: AgentPanelDeclaration = {
  configId: 'platform',
  businessType: 'platform',
  definitionId: 'platform.default',
  scope: { kind: 'platform', id: 'self' },
  enabled: true,
}

function canvasDeclaration(canvasId: string): AgentPanelDeclaration {
  return {
    configId: 'canvas',
    businessType: 'canvas',
    definitionId: 'canvas.default',
    scope: { kind: 'canvas', id: canvasId },
    enabled: true,
  }
}

interface NavItem {
  to: string
  labelKey: MessageKey
  icon: ComponentType<{ className?: string }>
  end?: boolean
}

const PRIMARY_NAV: readonly NavItem[] = [
  { to: '/', labelKey: 'app.nav.creation', icon: Sparkles, end: true },
  { to: '/canvas', labelKey: 'app.nav.canvas', icon: Frame },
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
          'inline-flex min-h-10 items-center gap-2 rounded-lg border px-3 text-ui',
          'transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
          isActive
            ? 'border-line-subtle bg-menu-item-selected font-medium text-fg shadow-inset'
            : 'border-transparent text-muted hover:bg-menu-item-hover hover:text-fg',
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
  const canvasMatch = useMatch('/canvas/:canvasId')
  const isCanvas = canvasMatch !== null
  const declaration = canvasMatch ? canvasDeclaration(canvasMatch.params.canvasId ?? '') : PLATFORM_DECLARATION

  if (isCanvas) {
    return (
      <div className="relative flex h-full min-h-0 flex-col bg-app text-fg">
        <Outlet />
        <AgentPanelMount declaration={declaration} />
      </div>
    )
  }

  return (
    <div className="flex h-full min-h-0 bg-app text-fg">
      <aside className="flex w-52 shrink-0 flex-col border-r border-line bg-surface">
        <div className="flex h-14 items-center border-b border-line-subtle px-4">
          <span className="text-heading font-semibold tracking-[var(--ls-title)] text-fg">
            {t('app.brand.name')}
          </span>
        </div>
        <nav
          aria-label={t('app.nav.label')}
          className="flex flex-1 flex-col gap-1 overflow-y-auto px-2 py-3"
        >
          {PRIMARY_NAV.map((item) => (
            <NavItemLink key={item.to} item={item} />
          ))}
          <div className="mx-2 my-2 h-px bg-line-subtle" role="presentation" />
          {SECONDARY_NAV.map((item) => (
            <NavItemLink key={item.to} item={item} />
          ))}
        </nav>
        <div className="flex items-center border-t border-line bg-raised px-4 py-3 shadow-inset">
          <ProductControls />
        </div>
      </aside>
      <main className="relative min-w-0 flex-1 overflow-y-auto">
        <Outlet />
      </main>
      <AgentPanelMount declaration={declaration} />
    </div>
  )
}
