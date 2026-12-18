import { useEffect } from 'react'
import { Link, useRouteError } from 'react-router-dom'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { classifyRouteError, currentOnline } from '../route-error-classify'
import { markFirstScreenReady } from '../first-screen'

export { classifyRouteError }

export function RouteError() {
  const t = useT()
  const error = useRouteError()
  useEffect(() => {
    markFirstScreenReady()
  }, [])
  const kind = classifyRouteError(error, currentOnline())
  const message = error instanceof Error ? error.message : String(error)

  if (kind === 'offline') {
    return (
      <div className="grid h-full place-items-center p-6">
        <div className="max-w-md rounded-lg border border-line bg-danger-soft p-4">
          <p className="text-ui font-medium text-danger">{t('app.error.offlineTitle')}</p>
          <p className="mt-1 text-caption text-muted">{t('app.error.offlineBody')}</p>
          <div className="mt-3">
            <Button type="button" variant="default" onClick={() => window.location.reload()}>
              {t('app.error.retry')}
            </Button>
          </div>
        </div>
      </div>
    )
  }

  if (kind === 'resource') {
    return (
      <div className="grid h-full place-items-center p-6">
        <div className="max-w-md rounded-lg border border-line bg-danger-soft p-4">
          <p className="text-ui font-medium text-danger">{t('app.error.resourceTitle')}</p>
          <p className="mt-1 text-caption text-muted">{t('app.error.resourceBody')}</p>
          <div className="mt-3">
            <Button type="button" variant="default" onClick={() => window.location.reload()}>
              {t('app.error.retry')}
            </Button>
          </div>
        </div>
      </div>
    )
  }

  return (
    <div className="grid h-full place-items-center p-6">
      <div className="max-w-md rounded-lg border border-line bg-danger-soft p-4">
        <p className="text-ui font-medium text-danger">{t('app.error.routeTitle')}</p>
        <p className="mt-1 text-caption text-muted">{t('app.error.routeBody')}</p>
        <p className="mt-2 break-words font-mono text-label text-danger">{message}</p>
        <div className="mt-3 flex gap-3">
          <Button type="button" variant="outline" onClick={() => window.location.reload()}>
            {t('app.error.reload')}
          </Button>
          <Link to="/" className="inline-flex items-center text-ui text-accent hover:text-accent-hover">
            {t('app.error.backHome')}
          </Link>
        </div>
      </div>
    </div>
  )
}

export function NotFound() {
  const t = useT()
  useEffect(() => {
    markFirstScreenReady()
  }, [])
  return (
    <div className="grid h-full place-items-center p-6">
      <div className="max-w-md rounded-lg border border-line bg-surface p-6 text-center">
        <p className="text-heading font-medium text-fg">{t('app.notFound.title')}</p>
        <p className="mt-1 text-caption text-muted">{t('app.notFound.body')}</p>
        <Link to="/" className="mt-4 inline-flex text-ui text-accent hover:text-accent-hover">
          {t('app.notFound.back')}
        </Link>
      </div>
    </div>
  )
}
