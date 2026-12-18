import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'

/**
 * Minimal transitional page used while a route's feature domain is not delivered yet.
 * Replaced route-by-route by the integrator as each domain lands.
 */
export function ComingSoon({ titleKey }: { titleKey?: MessageKey }) {
  const t = useT()
  return (
    <div className="grid min-h-full place-items-center p-8">
      <div className="max-w-md rounded-2xl border border-line bg-surface p-8 text-center shadow-sm">
        <p className="text-heading font-semibold text-fg">
          {t(titleKey ?? 'app.placeholder.title')}
        </p>
        <p className="mt-2 text-caption text-muted">{t('app.placeholder.body')}</p>
      </div>
    </div>
  )
}