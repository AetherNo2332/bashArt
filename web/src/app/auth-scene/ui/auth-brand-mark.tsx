import type { CSSProperties } from 'react'
import { usePublicAppearance } from '../../providers/public-settings-provider'

/**
 * 极简单色品牌徽标：直接浮于认证画布中央，无外框与多余装饰。
 * 优先使用站点外观配置的 logo，缺省通过 CSS mask 渲染 `--bc-brand-logo`（随明暗主题自动反色）。
 */
export function AuthBrandMark() {
  const appearance = usePublicAppearance()
  const customLogo = appearance.logoDark.trim() || appearance.logoLight.trim()

  if (customLogo) {
    const style = { '--bc-brand-logo': `url("${encodeURI(customLogo)}")` } as CSSProperties
    return (
      <span
        aria-hidden="true"
        className="inline-block size-11 text-fg"
        style={style}
      >
        <span className="studio-navigation-logo-glyph block h-full w-full" style={style} />
      </span>
    )
  }

  return (
    <span aria-hidden="true" className="inline-flex size-11 items-center justify-center text-fg">
      <span className="studio-navigation-logo-glyph block size-11" />
    </span>
  )
}
