import { useEffect } from 'react'
import { THIRD_PARTY_SCRIPTS, injectThirdPartyScripts } from './deferred-third-party-scripts'
import type { ThirdPartyScriptSpec } from './deferred-third-party-scripts'
import { useFirstScreenReady } from './first-screen'

/**
 * 第三方脚本宿主：只经本组件在首屏信号后挂载注入（设计 §9.3）。
 * 默认无同意不加载需同意脚本；清单为空时不产生任何请求。
 */
export function DeferredThirdPartyScriptsHost({
  scripts = THIRD_PARTY_SCRIPTS,
  hasConsent = () => false,
}: {
  scripts?: readonly ThirdPartyScriptSpec[]
  hasConsent?: (spec: ThirdPartyScriptSpec) => boolean
}) {
  const ready = useFirstScreenReady()

  useEffect(() => {
    if (!ready) return
    injectThirdPartyScripts(scripts, { hasConsent })
  }, [ready, scripts, hasConsent])

  return null
}
