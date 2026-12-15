import { createBrowserRouter, Navigate } from 'react-router-dom'
import { AppShell } from './layout/app-shell'
import { NotFound, RouteError } from './pages/errors'
import { CanvasRoute } from './routes/canvas-route'

/** 路由集中在 app/：页面不自建路由守卫。 */
export const router = createBrowserRouter([
  {
    path: '/',
    element: <AppShell />,
    errorElement: <RouteError />,
    children: [
      { index: true, element: <Navigate to="/canvas/demo-canvas" replace /> },
      { path: 'canvas/:canvasId', element: <CanvasRoute /> },
      { path: '*', element: <NotFound /> },
    ],
  },
])