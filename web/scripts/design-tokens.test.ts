import { describe, expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { auditStyles, undeclaredRuntimeVars, undeclaredTokenRefs } from './design-tokens.mjs'

const webRoot = join(import.meta.dir, '..')

describe('设计系统 token 审计', () => {
  test('真实 styles.css：light / dark 两套颜色 token 齐备', () => {
    const source = readFileSync(join(webRoot, 'src', 'styles.css'), 'utf8')
    const audit = auditStyles(source)
    expect(audit.problems).toEqual([])
    // 抽样：两档都必须有，且是不同值（否则等于没做 dark）
    expect(audit.light.get('--bc-bg')).not.toBe(audit.dark.get('--bc-bg'))
    expect(audit.light.get('--canvas-bg')).not.toBe(audit.dark.get('--canvas-bg'))
    expect(audit.declared.has('--bc-accent')).toBe(true)
  })

  test('dark 缺一个颜色 token 就报红', () => {
    const broken = `
:root {
  --bc-bg: #ffffff;
  --bc-fg: #111827;
  --canvas-bg: #f0f0f0;
}
.dark {
  --bc-bg: #0a0a0a;
  --canvas-bg: #000000;
}
`
    const audit = auditStyles(broken)
    expect(audit.problems.some((item) => item.includes('--bc-fg'))).toBe(true)
  })

  test('dark 出现 :root 没有的颜色 token 也报红', () => {
    const broken = `
:root { --bc-bg: #ffffff; }
.dark { --bc-bg: #000000; --bc-ghost: #333333; }
`
    const audit = auditStyles(broken)
    expect(audit.problems.some((item) => item.includes('--bc-ghost'))).toBe(true)
  })

  test('缺 .dark 整块报红', () => {
    const audit = auditStyles(':root { --bc-bg: #ffffff; }')
    expect(audit.problems.some((item) => item.includes('.dark'))).toBe(true)
  })

  test('var(--bc-*) 拼错会被抓出来', () => {
    const declared = new Set(['--bc-surface'])
    expect(undeclaredTokenRefs('bg-[var(--bc-surface)]', declared)).toEqual([])
    expect(undeclaredTokenRefs('bg-[var(--bc-surfce)]', declared)).toEqual([
      'undeclared token --bc-surfce',
    ])
  })

  test('G15b 运行时样式变量：var(--vp-*) 与 setProperty(--vp-*) 必须在登记表内', () => {
    expect(undeclaredRuntimeVars("width: calc(1px * var(--canvas-vp-scale, 1)); transform: scale(var(--canvas-inv-scale, 1))")).toEqual([])
    expect(undeclaredRuntimeVars("el.style.setProperty('--canvas-vp-scale', '2')")).toEqual([])
    expect(undeclaredRuntimeVars('width: var(--vp-sclae, 1)')).toEqual([
      'undeclared runtime css var --vp-sclae',
    ])
    expect(undeclaredRuntimeVars("el.style.setProperty('--vp-ghost', '1')")).toEqual([
      'undeclared runtime css var --vp-ghost',
    ])
  })

  test('G15b 加载会话时钟：--loader-clock / --loader-elapsed / --boot-signal-clock 已登记，近似名仍报红', () => {
    expect(undeclaredRuntimeVars("transform: translateX(calc(-1 * var(--loader-clock, 0ms)));")).toEqual([])
    expect(undeclaredRuntimeVars("animation-delay: calc(120ms - var(--loader-elapsed, 0ms));")).toEqual([])
    expect(undeclaredRuntimeVars("root.style.setProperty('--boot-signal-clock', t + 'ms')")).toEqual([])
    // 设计 token（--loader-z / --loader-dur）不属 G15b 运行时变量命名空间，不在此报红。
    expect(undeclaredRuntimeVars('color: var(--loader-z);')).toEqual([])
    expect(undeclaredRuntimeVars('right: var(--loader-clock-ghost, 0ms);')).toEqual([
      'undeclared runtime css var --loader-clock-ghost',
    ])
    expect(undeclaredRuntimeVars("el.style.setProperty('--boot-signal-clock-drift', '1')")).toEqual([
      'undeclared runtime css var --boot-signal-clock-drift',
    ])
  })
})