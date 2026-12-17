import { ExternalLink } from 'lucide-react'
import { useT } from '@/i18n/react'
import { createUnavailableAssetsPorts } from '../api/unavailable-ports'
import { useExternalSource } from '../hooks/use-external-source'
import type { AssetsPorts } from '../model/ports'
import { assetIcon } from './asset-icon'
import { AssetEmptyState } from './empty-state'

export interface EagleSourcePageProps {
  ports?: AssetsPorts
}

/** 外部素材源页（Eagle）：端口由 app 注入；未接入时呈现占位外壳 + 缺口文案。 */
export function EagleSourcePage(props: EagleSourcePageProps) {
  const t = useT()
  const ports = props.ports ?? createUnavailableAssetsPorts()
  const external = useExternalSource(ports)

  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <header className="flex flex-col gap-1">
        <h1 className="text-title font-semibold text-fg">{t('assets.eagle.title')}</h1>
        <p className="text-body text-muted">{t('assets.eagle.body')}</p>
      </header>

      {external.enabled ? (
        <div className="flex min-h-0 flex-1 gap-3">
          <aside className="flex w-56 shrink-0 flex-col gap-1 overflow-y-auto rounded-md border border-line bg-surface p-3">
            {external.sources.map((source) => (
              <button
                key={source.id}
                type="button"
                aria-pressed={external.activeSourceId === source.id}
                onClick={() => external.selectSource(source.id)}
                className="flex items-center gap-2 rounded-md px-2 py-1.5 text-left text-ui text-fg hover:bg-line-subtle"
              >
                <ExternalLink className="size-4 shrink-0 text-faint" />
                <span className="min-w-0 flex-1 truncate">{source.name}</span>
              </button>
            ))}
          </aside>
          <div className="grid min-h-0 flex-1 auto-rows-min gap-3 overflow-y-auto">
            {external.items.map((item) => {
              const Icon = assetIcon(item.kind)
              return (
                <div key={item.id} className="flex items-center gap-3 rounded-md border border-line bg-surface p-3">
                  <Icon className="size-6 text-faint" aria-hidden />
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-ui text-fg">{item.title}</p>
                    <p className="truncate text-caption text-muted">{item.note}</p>
                  </div>
                </div>
              )
            })}
          </div>
        </div>
      ) : (
        <AssetEmptyState
          icon={ExternalLink}
          title={t('assets.eagle.title')}
          body={t('assets.eagle.body')}
          hint={t('assets.eagle.gap')}
        />
      )}
    </div>
  )
}
