import { useCallback, useEffect, useRef, useState } from 'react'
import type { PublicAppearance } from '@/capabilities/policysettings'
import type { CanvasLibraryPorts } from '@/features/canvas'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { useHomeAgentEntry } from '../hooks/use-home-agent-entry'
import { useInspirations } from '../hooks/use-inspirations'
import type {
  HomeAgentModelOption,
  HomeAgentStartOptions,
} from '../model/home-agent-model'
import type { InspirationPorts } from '../model/inspirations'
import { HomeFooter } from './landing/home-footer'
import { HeroDoodles } from './landing/hero-doodles'
import { LandingHero } from './landing/hero-composer'
import { InspirationGallery } from './landing/inspiration-gallery'
import { RecentCanvases } from './landing/recent-canvases'

export type HomeShowcaseTab = 'canvases' | 'inspirations'

/**
 * 创作首页（`/`）：空态着陆编排。页面自身只做布局槽位与接线，
 * Hero 输入作为 Agent 入口；下方以切换 Tab 承载「最近访问的画布」与纯前端「灵感大厅」。
 */
export function HomePage({
  onRequireAuth,
  onStartAgentConversation,
  modelOptions,
  appearance,
  canvasLibrary,
  onOpenCanvas,
  onBrowseCanvases,
  inspirations,
  onNotify,
  greetingName,
}: {
  onRequireAuth?: () => boolean | Promise<boolean>
  onStartAgentConversation?: (prompt: string, options?: HomeAgentStartOptions) => void
  modelOptions?: readonly HomeAgentModelOption[]
  appearance?: PublicAppearance
  canvasLibrary?: CanvasLibraryPorts
  onOpenCanvas?: (canvasId: string) => void
  onBrowseCanvases?: () => void
  inspirations?: InspirationPorts
  onNotify?: (notice: { tone: 'success' | 'warning'; title: string }) => void
  greetingName?: string
}) {
  const t = useT()
  const scrollRef = useRef<HTMLDivElement>(null)
  const [activeTab, setActiveTab] = useState<HomeShowcaseTab>('inspirations')

  const entry = useHomeAgentEntry({
    models: modelOptions,
    onRequireAuth,
    onStart: onStartAgentConversation ?? (() => undefined),
  })
  const inspirationsApi = useInspirations(inspirations)
  const ensureInspirationsLoaded = inspirationsApi.ensureLoaded

  useEffect(() => {
    if (activeTab === 'inspirations') ensureInspirationsLoaded()
  }, [activeTab, ensureInspirationsLoaded])

  const handleSelectTab = useCallback((tab: HomeShowcaseTab) => {
    setActiveTab(tab)
  }, [])

  const handleUsePrompt = useCallback(
    (prompt: string) => {
      entry.setDraft(prompt)
      const container = scrollRef.current
      if (container) {
        container.scrollTo({ top: 0, behavior: 'smooth' })
        const textarea = container.querySelector('textarea')
        textarea?.focus({ preventScroll: true })
      }
      onNotify?.({ tone: 'success', title: t('creation.inspiration.appliedToast') })
    },
    [entry, onNotify, t],
  )

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div ref={scrollRef} className="bc-home-scroll flex-1 overflow-y-auto">
        <div className="bc-home-hero relative isolate">
          <HeroDoodles />
          <LandingHero entry={entry} greetingName={greetingName} />
        </div>

        <section className="mx-auto flex w-full max-w-[1280px] flex-col gap-5 px-6 pb-12">
          <div
            role="tablist"
            aria-label={t('creation.home.showcaseTabs')}
            className="inline-flex w-fit items-center gap-1 rounded-full border border-line-subtle bg-surface p-1"
          >
            <button
              type="button"
              role="tab"
              aria-selected={activeTab === 'inspirations'}
              onClick={() => handleSelectTab('inspirations')}
              className={cn(
                'inline-flex h-8 items-center rounded-full px-4 text-caption transition-colors duration-[var(--motion-dur-fast)]',
                activeTab === 'inspirations'
                  ? 'bg-control-selected-bg font-medium text-fg'
                  : 'text-muted hover:text-fg',
              )}
            >
              {t('creation.inspiration.title')}
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={activeTab === 'canvases'}
              onClick={() => handleSelectTab('canvases')}
              className={cn(
                'inline-flex h-8 items-center rounded-full px-4 text-caption transition-colors duration-[var(--motion-dur-fast)]',
                activeTab === 'canvases'
                  ? 'bg-control-selected-bg font-medium text-fg'
                  : 'text-muted hover:text-fg',
              )}
            >
              {t('creation.recentCanvases.title')}
            </button>
          </div>

          <div key={activeTab} className="bc-pane-enter">
            {activeTab === 'canvases' ? (
              <RecentCanvases
                ports={canvasLibrary}
                onOpenCanvas={onOpenCanvas}
                onBrowseCanvases={onBrowseCanvases}
                embedded
              />
            ) : (
              <InspirationGallery api={inspirationsApi} onUsePrompt={handleUsePrompt} />
            )}
          </div>
        </section>
      </div>
      <HomeFooter
        brandName={appearance?.brandName}
        copyright={appearance?.footerCopyright}
        purchaseLink={appearance?.purchaseLink}
        icpEnabled={appearance?.icpEnabled}
        icpNumber={appearance?.icpNumber}
      />
    </div>
  )
}
