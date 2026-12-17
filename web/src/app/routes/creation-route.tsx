import { lazy, Suspense } from 'react'

/** creation 路由：只经 `@/features/creation` 门面懒加载。 */
const HomePage = lazy(async () => {
  const module = await import('@/features/creation')
  return { default: module.HomePage }
})

const CreatePage = lazy(async () => {
  const module = await import('@/features/creation')
  return { default: module.CreatePage }
})

const WelcomePage = lazy(async () => {
  const module = await import('@/features/creation')
  return { default: module.WelcomePage }
})

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-faint"
      aria-busy="true"
    >
      <span className="font-mono">creation</span>
    </div>
  )
}

export function CreationHomeRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <HomePage />
    </Suspense>
  )
}

export function CreationSessionRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <CreatePage />
    </Suspense>
  )
}

/** `/welcome` 是工作区外壳之外的公开独立页，页面自带整页布局。 */
export function WelcomeRoute() {
  return (
    <Suspense
      fallback={
        <div
          className="grid min-h-dvh place-items-center bg-app text-caption text-faint"
          aria-busy="true"
        >
          <span className="font-mono">welcome</span>
        </div>
      }
    >
      <WelcomePage />
    </Suspense>
  )
}