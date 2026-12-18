import { describe, expect, test } from 'bun:test'
import {
  buildVisibilityPalette,
  checkBaseCascade,
  checkVisibility,
  contrastRatio,
  MIN_CONTRAST,
} from './visibility-guard.mjs'

const styles = `
:root { --bc-bg: #ffffff; --bc-fg: #111827; --bc-muted: #4b5563; --bc-faint: #9ca3af; --bc-panel: #f0f1f3; }
.dark { --bc-bg: #0a0a0a; --bc-fg: #ededed; --bc-muted: #a3a3a3; --bc-faint: #8a8a8a; --bc-panel: #141414; }
@theme inline {
  --color-bg: var(--bc-bg);
  --color-fg: var(--bc-fg);
  --color-muted: var(--bc-muted);
  --color-faint: var(--bc-faint);
  --color-panel: var(--bc-panel);
}
`

describe('visibility-guard', () => {
  test('对比度：黑白 21:1，同色 1:1，半透明前景与底合成', () => {
    const white = [255, 255, 255, 1]
    const black = [0, 0, 0, 1]
    expect(contrastRatio(white, black, null)).toBeCloseTo(21, 1)
    expect(contrastRatio(white, white, null)).toBeCloseTo(1, 3)
    // 50% 黑在白上 = 中灰，对比度明显高于 1 且低于 21。
    const gray = contrastRatio([0, 0, 0, 0.5], white, null)!
    expect(gray).toBeGreaterThan(3.5)
    expect(gray).toBeLessThan(6)
    // 解析不了返回 null。
    expect(contrastRatio(null, white, null)).toBeNull()
  })

  test('调色板来自 styles.css 的 @theme 映射与 light/dark 声明', () => {
    const palette = buildVisibilityPalette(styles)
    expect(palette.colors.get('fg')?.light).toEqual([17, 24, 39, 1])
    expect(palette.colors.get('faint')?.dark).toEqual([138, 138, 138, 1])
    expect(palette.page.light).toEqual([255, 255, 255, 1])
    expect(palette.page.dark).toEqual([10, 10, 10, 1])
  })

  test('G35：显式灰底灰字即红，换高对比语义 token 即绿', () => {
    const palette = buildVisibilityPalette(styles)
    const red = checkVisibility(
      `export const bad = () => <span className="bg-panel px-2 text-label text-faint">x</span>`,
      palette,
    )
    expect(red.map((p) => p.rule)).toContain('G35')
    expect(red[0].message).toContain('bg-panel + text-faint')

    const green = checkVisibility(
      `export const ok = () => <span className="bg-panel px-2 text-label text-muted">x</span>`,
      palette,
    )
    expect(green).toEqual([])
  })

  test('G35：交互态继承底/字一起校验（hover 覆盖了背景就要重算）', () => {
    const palette = buildVisibilityPalette(styles)
    const red = checkVisibility(
      `const cls = 'bg-bg text-fg hover:bg-panel hover:text-faint'`,
      palette,
    )
    expect(red.some((p) => p.rule === 'G35' && p.message.includes('hover'))).toBe(true)

    const green = checkVisibility(
      `const cls = 'bg-bg text-fg hover:bg-panel hover:text-fg'`,
      palette,
    )
    expect(green).toEqual([])
  })

  test('G34：禁用态整钮 opacity ≤ 0.55 即红；显式禁用配色或 opacity-0 隐藏即绿', () => {
    const palette = buildVisibilityPalette(styles)
    const red = checkVisibility(
      `const cls = 'rounded-md bg-panel text-fg disabled:cursor-not-allowed disabled:opacity-50'`,
      palette,
    )
    expect(red.some((p) => p.rule === 'G34')).toBe(true)

    const obfuscated = checkVisibility(`const cls = 'text-fg disabled:opacity-[0.42]'`, palette)
    expect(obfuscated.some((p) => p.rule === 'G34')).toBe(true)

    const green = checkVisibility(
      `const cls = 'rounded-md bg-panel text-fg disabled:cursor-not-allowed disabled:bg-bg disabled:text-muted disabled:opacity-60'`,
      palette,
    )
    expect(green.some((p) => p.rule === 'G34')).toBe(false)

    // 整元素 hidden（opacity-0）不是「压淡」，不报。
    const hidden = checkVisibility(`const cls = 'text-fg opacity-0 disabled:opacity-0'`, palette)
    expect(hidden).toEqual([])
  })

  test('G36：可读文字叠基础 opacity 即红；只有装饰图标（无字号类）不误伤', () => {
    const palette = buildVisibilityPalette(styles)
    const red = checkVisibility(`const cls = 'text-label opacity-50 text-muted'`, palette)
    expect(red.some((p) => p.rule === 'G36')).toBe(true)

    const icon = checkVisibility(`const cls = 'size-4 opacity-40 text-muted'`, palette)
    expect(icon).toEqual([])
  })

  test('对比度阈值是 4.5:1，且跳过动态类名 / 非色板项', () => {
    expect(MIN_CONTRAST).toBe(4.5)
    const palette = buildVisibilityPalette(styles)
    const dynamic = checkVisibility(
      "const cls = `bg-panel ${active ? 'text-fg' : 'text-muted'} text-${size}`",
      palette,
    )
    expect(dynamic).toEqual([])
  })

  test('G38：未分层的 button 重置 color: inherit 即红（会压过 text-* 工具类）；移入 @layer base 即绿', () => {
    const red = checkBaseCascade(`button, input, textarea, select { font: inherit; color: inherit; }`)
    expect(red.some((p) => p.rule === 'G38')).toBe(true)
    expect(red[0]?.message).toContain('@layer base')

    const wildcard = checkBaseCascade(`*:focus-visible { outline: 2px solid var(--bc-focus); }`)
    expect(wildcard.some((p) => p.rule === 'G38')).toBe(true)

    const green = checkBaseCascade(
      `@layer base {\n  button, input, textarea, select { font: inherit; color: inherit; }\n  *:focus-visible { outline: 2px solid var(--bc-focus); }\n}`,
    )
    expect(green).toEqual([])

    // 非元素自定义类与 @utility 不误伤。
    const scoped = checkBaseCascade(
      `.canvas-node { color: var(--bc-fg); }\n@utility surface-glass { background: var(--bc-glass); }`,
    )
    expect(scoped).toEqual([])

    // @media 内未分层的元素规则仍要拦。
    const nested = checkBaseCascade(`@media (prefers-reduced-motion: reduce) {\n  button { color: red; }\n}`)
    expect(nested.some((p) => p.rule === 'G38')).toBe(true)
  })
})