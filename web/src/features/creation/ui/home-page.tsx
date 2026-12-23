import type { PublicAppearance } from '@/capabilities/policysettings'
import type { CanvasLibraryPorts } from '@/features/canvas'
import { createUnavailableCreationPorts } from '../api/unavailable-ports'
import { useComposer } from '../hooks/use-composer'
import { useCreationSession } from '../hooks/use-creation-session'
import type { CreationPorts } from '../model/ports'
import { HomeFooter } from './landing/home-footer'
import { LandingHero } from './landing/hero-composer'
import { RecentCanvases } from './landing/recent-canvases'

/**
 * 创作首页（`/`）：空态着陆编排。页面自身只做布局槽位与接线，
 * 取数 / 状态 / 规则分别在 hooks 与 model；未接入端口回退空态外壳。
 */
export function HomePage({
  ports,
  onRequireAuth,
  appearance,
  canvasLibrary,
  onOpenCanvas,
  onBrowseCanvases,
  greetingName,
}: {
  ports?: CreationPorts
  onRequireAuth?: () => boolean | Promise<boolean>
  appearance?: PublicAppearance
  canvasLibrary?: CanvasLibraryPorts
  onOpenCanvas?: (canvasId: string) => void
  onBrowseCanvases?: () => void
  greetingName?: string
}) {
  const resolved = ports ?? createUnavailableCreationPorts()
  const session = useCreationSession(resolved, onRequireAuth)
  const composer = useComposer(resolved)

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex-1 overflow-y-auto">
        <LandingHero ports={resolved} session={session} composer={composer} greetingName={greetingName} />
        <RecentCanvases
          ports={canvasLibrary}
          onOpenCanvas={onOpenCanvas}
          onBrowseCanvases={onBrowseCanvases}
        />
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
