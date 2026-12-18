/**
 * 第三方脚本声明清单与注入逻辑（设计 §9.3）。
 *
 * 当前项目第三方脚本为 0；后续接入只能：
 *   1. 在 `THIRD_PARTY_SCRIPTS` 追加声明（唯一真源）；
 *   2. 由 `DeferredThirdPartyScriptsHost` 在首屏信号后注入（async）；
 *   3. 标 `requiresConsent` 的脚本先过同意门控，无同意不加载。
 * feature / shared 内禁止自建 script 注入（静态策略审计守只允许 `app/`）。
 */

export interface ThirdPartyScriptSpec {
  id: string
  src: string
  /** 需用户同意后才加载，默认 true（保守）。 */
  requiresConsent?: boolean
  crossOrigin?: 'anonymous' | 'use-credentials'
  integrity?: string
}

/** 声明清单唯一真源：当前为空；接入时只在此追加，加载只由宿主在首屏信号后触发。 */
export const THIRD_PARTY_SCRIPTS: readonly ThirdPartyScriptSpec[] = []

export interface InjectThirdPartyScriptsOptions {
  hasConsent: (spec: ThirdPartyScriptSpec) => boolean
  doc?: Document
}

/**
 * 把声明清单逐个注入 `head`（async）。返回本次实际注入成功的脚本 id 列表。
 * 幂等：同 id 已存在则跳过；不抛错、不处理 onload 重试（失败由浏览器 / 后续观测处理）。
 */
export function injectThirdPartyScripts(
  specs: readonly ThirdPartyScriptSpec[],
  options: InjectThirdPartyScriptsOptions,
): string[] {
  const doc = options.doc ?? document
  const injected: string[] = []
  for (const spec of specs) {
    if (spec.requiresConsent !== false && !options.hasConsent(spec)) continue
    if (doc.getElementById(spec.id) !== null) continue
    const script = doc.createElement('script')
    script.id = spec.id
    script.src = spec.src
    script.async = true
    if (spec.crossOrigin !== undefined) script.crossOrigin = spec.crossOrigin
    if (spec.integrity !== undefined) script.integrity = spec.integrity
    doc.head.appendChild(script)
    injected.push(spec.id)
  }
  return injected
}
