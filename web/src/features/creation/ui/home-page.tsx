import type { PublicAppearance } from '@/capabilities/policysettings'
import { createUnavailableCreationPorts } from '../api/unavailable-ports'
import { useComposer } from '../hooks/use-composer'
import { useCreationSession } from '../hooks/use-creation-session'
import type { CreationPorts } from '../model/ports'
import { AgentEntry } from './landing/agent-entry'
import { HomeFooter } from './landing/home-footer'
import { LandingHero } from './landing/hero-composer'
import { TemplateGallery } from './landing/template-gallery'

/**
 * 创作首页（`/`）：空态着陆编排。页面自身只做布局槽位与接线，
 * 取数 / 状态 / 规则分别在 hooks 与 model；未接入端口回退空态外壳。
 */
export function HomePage({
  ports,
  onRequireAuth,
  appearance,
}: {
  ports?: CreationPorts
  onRequireAuth?: () => boolean | Promise<boolean>
  appearance?: PublicAppearance
}) {
  const resolved = ports ?? createUnavailableCreationPorts()
  const session = useCreationSession(resolved, onRequireAuth)
  const composer = useComposer(resolved)

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex-1 overflow-y-auto">
        <LandingHero ports={resolved} session={session} composer={composer} />
        <TemplateGallery ports={resolved} onUseTemplate={(prompt) => session.setDraft(prompt)} />
        <AgentEntry />
      </div>
      <HomeFooter copyright={appearance?.footerCopyright} purchaseLink={appearance?.purchaseLink} />
    </div>
  )
}
