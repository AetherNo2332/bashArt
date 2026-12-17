import { lazy, Suspense } from 'react'
import { useParams } from 'react-router-dom'
import { ProductControls } from '../layout/product-controls'
import { useCanvasPorts } from '../providers/canvas-session'

/** 路由级懒加载：画布 chunk 与入口壳分离，深链只拉当前路由。 */
const CanvasPage = lazy(async () => {
  const module = await import('@/features/canvas')
  return { default: module.CanvasPage }
})

export function CanvasRoute() {
  const params = useParams<{ canvasId: string }>()
  const ports = useCanvasPorts()
  const canvasId = params.canvasId ?? 'demo-canvas'
  return (
    <Suspense
      fallback={
        <div
          className="grid h-full place-items-center bg-app text-faint text-caption"
          aria-busy="true"
        >
          <span className="font-mono">canvas</span>
        </div>
      }
    >
      {/* key=canvasId：切换画布时重挂载页面，视口本机偏好按画布各自注入初始 pose。 */}
      <CanvasPage key={canvasId} canvasId={canvasId} ports={ports} headerActions={<ProductControls />} />
    </Suspense>
  )
}
