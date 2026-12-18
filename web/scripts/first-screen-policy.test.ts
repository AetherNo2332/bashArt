import { describe, expect, test } from 'bun:test'
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { auditIndexHtml, auditScriptInjection, auditStylesCss } from './first-screen-policy.mjs'

/**
 * 首屏静态策略审计测试：
 * - 真实 `index.html` / `styles.css` / `src` 源码基线必须全绿；
 * - 每类违规各有一个「写错就红」的负例，合法样例「删掉即绿」。
 */

const webRoot = join(import.meta.dir, '..')
const srcDir = join(webRoot, 'src')

function walkSourceFiles(dir: string): string[] {
  const out: string[] = []
  for (const name of readdirSync(dir)) {
    const full = join(dir, name)
    const stat = statSync(full)
    if (stat.isDirectory()) {
      out.push(...walkSourceFiles(full))
      continue
    }
    if (!/\.(ts|tsx)$/.test(name) || name.includes('.test.')) continue
    out.push(full)
  }
  return out
}

describe('首屏静态策略：真实产物基线', () => {
  test('index.html 无第三方字体源 / modulepreload / preload=auto，引导壳与入口脚本齐备', () => {
    const html = readFileSync(join(webRoot, 'index.html'), 'utf8')
    expect(auditIndexHtml(html)).toEqual([])
  })

  test('styles.css 无远程资源，@font-face 合规', () => {
    const css = readFileSync(join(srcDir, 'styles.css'), 'utf8')
    expect(auditStylesCss(css)).toEqual([])
  })

  test('src 下脚本注入只出现在 app/ 装配层', () => {
    const files = walkSourceFiles(srcDir).map((full) => ({
      path: relative(srcDir, full).split('\\').join('/'),
      code: readFileSync(full, 'utf8'),
    }))
    expect(auditScriptInjection(files)).toEqual([])
  })
})

describe('首屏静态策略：负例写错就红', () => {
  test('Google Fonts / gstatic 域链接报红', () => {
    const html = '<link rel="preconnect" href="https://fonts.gstatic.com">'
    expect(auditIndexHtml(html).some((p) => p.includes('第三方字体源'))).toBe(true)
  })

  test('入口 modulepreload 报红', () => {
    const html = '<link rel="modulepreload" href="/chunk.js">'
    expect(auditIndexHtml(html).some((p) => p.includes('modulepreload'))).toBe(true)
  })

  test('preload=auto 报红', () => {
    const html = '<video preload="auto"></video>'
    expect(auditIndexHtml(html).some((p) => p.includes('preload=auto'))).toBe(true)
  })

  test('@font-face 缺 font-display: swap 报红', () => {
    const css = '@font-face { font-family: "X"; src: url(/fonts/x.woff2) format("woff2"); }'
    expect(auditStylesCss(css).some((p) => p.includes('swap'))).toBe(true)
  })

  test('@font-face src 指向远程 URL 报红', () => {
    const css =
      '@font-face { font-family: "X"; src: url(https://cdn.example.com/x.woff2); font-display: swap; }'
    expect(auditStylesCss(css).some((p) => p.includes('远程 URL'))).toBe(true)
  })

  test('CSS 远程 @import / url() 报红', () => {
    expect(auditStylesCss("@import 'https://fonts.example.com/a.css';").length).toBeGreaterThan(0)
    expect(auditStylesCss('body { background: url(//cdn.example.com/b.png); }').some((p) =>
      p.includes('远程资源'),
    )).toBe(true)
  })

  test('非 app/ 目录直接建 script 注入报红', () => {
    const problems = auditScriptInjection([
      { path: 'features/foo/bar.ts', code: "const s = document.createElement('script')" },
    ])
    expect(problems.length).toBe(1)
    expect(problems[0]).toContain('app/')
  })

  test('启动壳缺任一恢复契约（覆盖层 / 20s 阈值 / 事件名 / 版本比对）都报红', () => {
    const base = readFileSync(join(webRoot, 'index.html'), 'utf8')
    expect(auditIndexHtml(base)).toEqual([])
    const cases: Array<[string, string, string]> = [
      ['data-boot-recovery', 'data-x', '#boot-recovery 覆盖层标记'],
      ['data-boot-message', 'data-x', '启动文案节点'],
      ['data-boot-retry', 'data-x', '启动失败重试按钮'],
      ['/*__BOOT_I18N__*/ null', 'null', '启动壳文案 i18n 注入占位'],
      ['--boot-signal-clock', '--x', '启动信号时钟变量'],
      ['var SLOW_MS = 20000', 'var SLOW_MS = 5000', '20s 慢提示阈值'],
      ['bashcanvas:boot-failed', 'bashcanvas:x', '启动失败事件名'],
      ['bashcanvas.chunk-recovery', 'x', '防循环恢复记录键'],
      ["RECOVERY_PARAM = 'recovered'", "RECOVERY_PARAM = 'x'", '一次性重载参数'],
    ]
    for (const [from, to, expected] of cases) {
      const html = base.replaceAll(from, to)
      expect(auditIndexHtml(html).some((p) => p.includes(expected))).toBe(true)
    }
  })

  test('启动壳文案硬编码在 HTML 节点里报红', () => {
    const html = '<p class="boot-message" data-boot-message>正在打开创作空间</p>'
    expect(auditIndexHtml(html).some((p) => p.includes('不得硬编码'))).toBe(true)
  })
})

describe('首屏静态策略：合法样例删掉即绿', () => {
  test('本地自托管 + swap 的 @font-face 通过', () => {
    const css =
      '@font-face { font-family: "X"; src: url(/fonts/x.woff2) format("woff2"); font-display: swap; }'
    expect(auditStylesCss(css)).toEqual([])
  })

  test('app/ 装配层建 script 注入放行', () => {
    const problems = auditScriptInjection([
      { path: 'app/deferred-third-party-scripts.ts', code: "const s = doc.createElement('script')" },
    ])
    expect(problems).toEqual([])
  })
})
