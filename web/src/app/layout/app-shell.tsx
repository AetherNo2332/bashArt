import { Outlet } from 'react-router-dom'

/**
 * Full-height theme container.
 *
 * The canvas page owns its own 64px top bar; the shell must not add a second
 * navigation strip. Theme and language controls live in product-controls and
 * are injected through the canvas top bar, not here.
 */
export function AppShell() {
  return (
    <div className="flex h-full min-h-0 flex-col bg-app text-fg">
      <Outlet />
    </div>
  )
}
