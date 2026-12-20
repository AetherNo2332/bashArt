import { createBrowserRouter } from 'react-router-dom'
import { AppShell } from './layout/app-shell'
import { NotFound, RouteError } from './pages/errors'
import { ReferralRoute } from './routes/affiliate-route'
import { SettingsRoute } from './routes/account-route'
import { AdminRoute } from './routes/admin-route'
import { AssetsRoute, EagleSourceRoute } from './routes/assets-route'
import {
  ForgotPasswordRoute,
  LoginRoute,
  RegisterRoute,
  ShareCanvasRoute,
} from './routes/auth-scene-route'
import { CanvasLibraryRoute, CanvasRoute } from './routes/canvas-route'
import {
  CreationHomeRoute,
  CreationSessionRoute,
  WelcomeRoute,
} from './routes/creation-route'
import {
  DramaEpisodeRoute,
  DramaListRoute,
  DramaNewRoute,
  DramaWorkspaceRoute,
} from './routes/drama-route'
import { EcommerceRoute } from './routes/ecommerce-route'
import { RequireAuth, RequireRole } from './routes/route-guards'
import { ADMIN_ROLE } from './providers/identity-session'
import {
  ShortplayDetailRoute,
  ShortplayListRoute,
  ShortplayNewRoute,
} from './routes/shortplay-route'
import { PluginsRoute, SkillIdeRoute, SkillsRoute } from './routes/skills-route'
import { TasksRoute } from './routes/tasks-route'
import { ImageWorkbenchRoute, VideoWorkbenchRoute } from './routes/workbench-route'

/**
 * 路由集中在 app/：页面不自建路由守卫。
 *
 * 每域路由文件只经 `@/features/<域>`（auth-scene 经 `@/app/auth-scene`）门面懒加载，
 * 页面数据/端口由 `app/` 装配层注入；工作区外壳由 `RequireAuth` 统一门禁，
 * 独立场景路由（auth-scene / welcome / share）不套工作区外壳与守卫。
 */
export const router = createBrowserRouter([
  {
    path: '/',
    element: (
      <RequireAuth>
        <AppShell />
      </RequireAuth>
    ),
    errorElement: <RouteError />,
    children: [
      { index: true, element: <CreationHomeRoute />, handle: { feature: 'creation' } },
      { path: 'create', element: <CreationSessionRoute />, handle: { feature: 'creation' } },
      { path: 'canvas', element: <CanvasLibraryRoute />, handle: { feature: 'canvas' } },
      { path: 'canvas/:canvasId', element: <CanvasRoute />, handle: { feature: 'canvas' } },
      { path: 'assets', element: <AssetsRoute />, handle: { feature: 'assets' } },
      { path: 'plugins/eagle', element: <EagleSourceRoute />, handle: { feature: 'assets' } },
      { path: 'tasks', element: <TasksRoute />, handle: { feature: 'tasks' } },
      { path: 'toolbox/image', element: <ImageWorkbenchRoute />, handle: { feature: 'workbench' } },
      { path: 'toolbox/video', element: <VideoWorkbenchRoute />, handle: { feature: 'workbench' } },
      { path: 'skills', element: <SkillsRoute />, handle: { feature: 'skills' } },
      { path: 'skills/:skillId/edit', element: <SkillIdeRoute />, handle: { feature: 'skills' } },
      { path: 'plugins', element: <PluginsRoute />, handle: { feature: 'skills' } },
      { path: 'settings', element: <SettingsRoute />, handle: { feature: 'account' } },
      { path: 'referral', element: <ReferralRoute />, handle: { feature: 'affiliate' } },
      { path: 'projects', element: <DramaListRoute />, handle: { feature: 'drama' } },
      { path: 'projects/new', element: <DramaNewRoute />, handle: { feature: 'drama' } },
      { path: 'projects/:projectId', element: <DramaWorkspaceRoute />, handle: { feature: 'drama' } },
      { path: 'projects/:projectId/e/:episodeId', element: <DramaEpisodeRoute />, handle: { feature: 'drama' } },
      { path: 'shortplays', element: <ShortplayListRoute />, handle: { feature: 'shortplay' } },
      { path: 'shortplays/new', element: <ShortplayNewRoute />, handle: { feature: 'shortplay' } },
      { path: 'shortplays/:projectId', element: <ShortplayDetailRoute />, handle: { feature: 'shortplay' } },
      { path: 'ecommerce', element: <EcommerceRoute />, handle: { feature: 'ecommerce' } },
      {
        path: 'admin/*',
        element: (
          <RequireRole role={ADMIN_ROLE}>
            <AdminRoute />
          </RequireRole>
        ),
        handle: { feature: 'admin' },
      },
      { path: '*', element: <NotFound /> },
    ],
  },
  { path: '/login', element: <LoginRoute />, handle: { feature: 'auth' }, errorElement: <RouteError /> },
  { path: '/register', element: <RegisterRoute />, handle: { feature: 'auth' }, errorElement: <RouteError /> },
  { path: '/forgot-password', element: <ForgotPasswordRoute />, handle: { feature: 'auth' }, errorElement: <RouteError /> },
  { path: '/welcome', element: <WelcomeRoute />, handle: { feature: 'creation' }, errorElement: <RouteError /> },
  { path: '/share/canvas/:token', element: <ShareCanvasRoute />, handle: { feature: 'auth' }, errorElement: <RouteError /> },
])