import { useEffect, useState } from 'react'

/**
 * 主题签名：`documentElement` 的 class 变化（light ↔ dark）产出一个可比较的值。
 *
 * 为什么需要它：canvas 2d 的小地图用 `getComputedStyle` 读 CSS 变量上色，
 * 而 canvas 不会随变量变化自动重绘。主题切换是 `class` 变更（`theme-provider`
 * 唯一实现），所以在 hooks 层观察它，把"该重绘"变成 prop 依赖，UI 组件保持纯渲染。
 */
export function useThemeSignature(): string {
  const [signature, setSignature] = useState(() => themeSignatureOf())

  useEffect(() => {
    if (typeof MutationObserver === 'undefined') return
    const root = document.documentElement
    const observer = new MutationObserver(() => setSignature(themeSignatureOf()))
    observer.observe(root, { attributes: true, attributeFilter: ['class'] })
    return () => observer.disconnect()
  }, [])

  return signature
}

function themeSignatureOf(): string {
  return document.documentElement.classList.contains('dark') ? 'dark' : 'light'
}