import { createBrowserRouter } from 'react-router-dom'
import { AppShell } from './layout/app-shell'
import { NotFound, RouteError } from './pages/errors'
import { ReferralRoute, SettingsRoute } from './routes/account-route'
import { AdminRoute } from './routes/admin-route'
import { AssetsRoute, EagleSourceRoute } from './routes/assets-route'
import {
  ForgotPasswordRoute,
  LoginRoute,
  RegisterRoute,
  ShareCanvasRoute,
} from './routes/auth-scene-route'
import { CanvasRoute } from './routes/canvas-route'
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
 * 页面数据/端口由 `app/` 装配层注入；独立场景路由（auth-scene / welcome / share）
 * 不套工作区外壳。
 */
export const router = createBrowserRouter([
  {
    path: '/',
    element: <AppShell />,
    errorElement: <RouteError />,
    children: [
      { index: true, element: <CreationHomeRoute /> },
      { path: 'create', element: <CreationSessionRoute /> },
      { path: 'canvas/:canvasId', element: <CanvasRoute /> },
      { path: 'assets', element: <AssetsRoute /> },
      { path: 'plugins/eagle', element: <EagleSourceRoute /> },
      { path: 'tasks', element: <TasksRoute /> },
      { path: 'toolbox/image', element: <ImageWorkbenchRoute /> },
      { path: 'toolbox/video', element: <VideoWorkbenchRoute /> },
      { path: 'skills', element: <SkillsRoute /> },
      { path: 'skills/:skillId/edit', element: <SkillIdeRoute /> },
      { path: 'plugins', element: <PluginsRoute /> },
      { path: 'settings', element: <SettingsRoute /> },
      { path: 'referral', element: <ReferralRoute /> },
      { path: 'projects', element: <DramaListRoute /> },
      { path: 'projects/new', element: <DramaNewRoute /> },
      { path: 'projects/:projectId', element: <DramaWorkspaceRoute /> },
      { path: 'projects/:projectId/e/:episodeId', element: <DramaEpisodeRoute /> },
      { path: 'shortplays', element: <ShortplayListRoute /> },
      { path: 'shortplays/new', element: <ShortplayNewRoute /> },
      { path: 'shortplays/:projectId', element: <ShortplayDetailRoute /> },
      { path: 'ecommerce', element: <EcommerceRoute /> },
      { path: 'admin/*', element: <AdminRoute /> },
      { path: '*', element: <NotFound /> },
    ],
  },
  { path: '/login', element: <LoginRoute />, errorElement: <RouteError /> },
  { path: '/register', element: <RegisterRoute />, errorElement: <RouteError /> },
  { path: '/forgot-password', element: <ForgotPasswordRoute />, errorElement: <RouteError /> },
  { path: '/welcome', element: <WelcomeRoute />, errorElement: <RouteError /> },
  { path: '/share/canvas/:token', element: <ShareCanvasRoute />, errorElement: <RouteError /> },
])