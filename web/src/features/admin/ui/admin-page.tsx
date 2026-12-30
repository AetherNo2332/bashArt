import type { ReactNode } from 'react'
import { createUnavailableAdminPorts } from '../api/unavailable-ports'
import { useAdminRoute } from '../hooks/use-admin-route'
import type { AdminPorts } from '../model/ports'
import type { AdminCurrentActor } from '../model/types'
import { AdminShell } from './admin-shell'

/**
 * admin 域页面入口：解析当前 `/admin/*` 路由，装配外壳与配置对象视图。
 * 端口由 app 装配层注入；未注入时走未接入回退，不造假数据。
 */
export function AdminPage(props: {
  ports?: AdminPorts
  headerAccount?: ReactNode
  currentActor?: AdminCurrentActor
  onNavigate?: (to: string) => void
  onOpenWorkspace?: () => void
  onOpenSettings?: () => void
}) {
  const route = useAdminRoute()
  const resolvedPorts = props.ports ?? createUnavailableAdminPorts()
  return (
    <AdminShell
      route={route}
      ports={resolvedPorts}
      headerAccount={props.headerAccount}
      currentActor={props.currentActor}
      onNavigate={props.onNavigate}
      onOpenWorkspace={props.onOpenWorkspace}
      onOpenSettings={props.onOpenSettings}
    />
  )
}
