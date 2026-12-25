import type { PublicAppearance } from '@/capabilities/policysettings'
import type { CanvasLibraryPorts } from '@/features/canvas'
import { useHomeAgentEntry } from '../hooks/use-home-agent-entry'
import type {
  HomeAgentModelOption,
  HomeAgentStartOptions,
} from '../model/home-agent-model'
import { HomeFooter } from './landing/home-footer'
import { LandingHero } from './landing/hero-composer'
import { RecentCanvases } from './landing/recent-canvases'

/**
 * 创作首页（`/`）：空态着陆编排。页面自身只做布局槽位与接线，
 * Hero 输入作为 Agent 入口；实际会话创建与对话页面由 app 装配层接管。
 * 取数 / 状态 / 规则分别在 hooks 与 model；未接端口回退空态外壳。
 */
export function HomePage({
  onRequireAuth,
  onStartAgentConversation,
  modelOptions,
  appearance,
  canvasLibrary,
  onOpenCanvas,
  onBrowseCanvases,
  greetingName,
}: {
  onRequireAuth?: () => boolean | Promise<boolean>
  onStartAgentConversation?: (prompt: string, options?: HomeAgentStartOptions) => void
  modelOptions?: readonly HomeAgentModelOption[]
  appearance?: PublicAppearance
  canvasLibrary?: CanvasLibraryPorts
  onOpenCanvas?: (canvasId: string) => void
  onBrowseCanvases?: () => void
  greetingName?: string
}) {
  const entry = useHomeAgentEntry({
    models: modelOptions,
    onRequireAuth,
    onStart: onStartAgentConversation ?? (() => undefined),
  })

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex-1 overflow-y-auto">
        <LandingHero entry={entry} greetingName={greetingName} />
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
