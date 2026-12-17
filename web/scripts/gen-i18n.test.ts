import { describe, expect, test } from 'bun:test'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { attributeRegistryDrift, parseRegistryMessageKeys } from './i18n-drift.mjs'

const webRoot = join(import.meta.dir, '..')

function runCheck(root?: string) {
  const args = ['scripts/gen-i18n.mjs', '--check']
  if (root) args.push('--root', root)
  return spawnSync('node', args, { cwd: webRoot, encoding: 'utf8' })
}

function runGen(root: string) {
  return spawnSync('node', ['scripts/gen-i18n.mjs', '--root', root], { cwd: webRoot, encoding: 'utf8' })
}

describe('i18n 注册表漂移归因', () => {
  test('parseRegistryMessageKeys 只取 MESSAGE_KEYS 数组', () => {
    const source = [
      "import type alpha_zh from '@/features/alpha/messages/zh-CN'",
      'export type MessageKey = keyof (typeof alpha_zh)',
      'export const MESSAGE_KEYS = [',
      "  'alpha.a',",
      "  'alpha.b',",
      "  'app.x',",
      '] as const satisfies readonly MessageKey[]',
    ].join('\n')
    expect(parseRegistryMessageKeys(source)).toEqual(['alpha.a', 'alpha.b', 'app.x'])
    expect(parseRegistryMessageKeys('export const OTHER = []')).toEqual([])
  })

  test('按源归因：缺 key / 幽灵 key / 缺 chunk 加载器分别落到对应 feature', () => {
    const sources = [
      { name: 'alpha', label: 'features/alpha', importBase: '@/features/alpha/messages' },
      { name: 'beta', label: 'features/beta', importBase: '@/features/beta/messages' },
    ]
    const registrySource = [
      "export const MESSAGE_KEYS = ['alpha.a', 'alpha.ghost', 'gamma.x'] as const",
      "const loaders = [() => import('@/features/alpha/messages/zh-CN')]",
    ].join('\n')
    const problems = attributeRegistryDrift({
      sources,
      sourceKeysBySource: { 'features/alpha': ['alpha.a', 'alpha.b'], 'features/beta': ['beta.a'] },
      locales: ['zh-CN', 'en-US'],
      registrySource,
    })
    const bySource = (label: string) => problems.filter((item) => item.source === label).map((item) => item.message)
    expect(bySource('features/alpha').some((m) => m.includes('缺少 1 个 key') && m.includes('alpha.b'))).toBe(true)
    expect(bySource('features/alpha').some((m) => m.includes('多出 1 个') && m.includes('alpha.ghost'))).toBe(true)
    expect(bySource('features/alpha').some((m) => m.includes('缺少 en-US 的 chunk 加载器'))).toBe(true)
    expect(bySource('features/beta').some((m) => m.includes('缺少 1 个 key') && m.includes('beta.a'))).toBe(true)
    expect(bySource('registry').some((m) => m.includes('gamma.x'))).toBe(true)
  })

  test('注册表与源一致时零归因', () => {
    const source = [
      'export const MESSAGE_KEYS = [',
      "  'alpha.a',",
      "  'beta.b',",
      '] as const',
      'const loaders = [',
      "  () => import('@/features/alpha/messages/zh-CN'),",
      "  () => import('@/features/beta/messages/zh-CN'),",
      ']',
    ].join('\n')
    const problems = attributeRegistryDrift({
      sources: [
        { name: 'alpha', label: 'features/alpha', importBase: '@/features/alpha/messages' },
        { name: 'beta', label: 'features/beta', importBase: '@/features/beta/messages' },
      ],
      sourceKeysBySource: { 'features/alpha': ['alpha.a'], 'features/beta': ['beta.b'] },
      locales: ['zh-CN'],
      registrySource: source,
    })
    expect(problems).toEqual([])
  })

  test('真实仓库 --check 通过', () => {
    const result = runCheck()
    expect(result.status, result.stdout + result.stderr).toBe(0)
    expect(result.stdout).toContain('注册表一致')
  })

  test('--check 漂移时按 feature 归因输出，重新生成后转绿（临时夹具）', () => {
    const root = mkdtempSync(join(tmpdir(), 'bashcanvas-i18n-'))
    const write = (rel: string, content: string) => {
      const file = join(root, rel)
      mkdirSync(dirname(file), { recursive: true })
      writeFileSync(file, content)
    }
    try {
      write('src/i18n/locales.ts', "export const SUPPORTED_LOCALES = ['zh-CN', 'en-US'] as const\n")
      write('src/features/alpha/messages/zh-CN.ts', "export default {\n  'alpha.a': '甲',\n  'alpha.b': '乙',\n}\n")
      write('src/features/alpha/messages/en-US.ts', "export default {\n  'alpha.a': 'A',\n  'alpha.b': 'B',\n}\n")
      write('src/features/beta/messages/zh-CN.ts', "export default {\n  'beta.a': '丙',\n}\n")
      write('src/features/beta/messages/en-US.ts', "export default {\n  'beta.a': 'C',\n}\n")

      // 先生成，再让 beta 新增一个 key 不重新生成 → 漂移应只归因到 features/beta。
      const generated = runGen(root)
      expect(generated.status, generated.stdout + generated.stderr).toBe(0)
      expect(runCheck(root).status).toBe(0)

      write('src/features/beta/messages/zh-CN.ts', "export default {\n  'beta.a': '丙',\n  'beta.new': '丁',\n}\n")
      write('src/features/beta/messages/en-US.ts', "export default {\n  'beta.a': 'C',\n  'beta.new': 'D',\n}\n")

      const drifted = runCheck(root)
      expect(drifted.status, drifted.stdout + drifted.stderr).toBe(1)
      const output = drifted.stdout + drifted.stderr
      expect(output).toContain('按 feature 归因')
      expect(output).toContain('[features/beta]')
      expect(output).toContain('beta.new')
      expect(output).not.toContain('[features/alpha]')

      expect(runGen(root).status).toBe(0)
      expect(runCheck(root).status).toBe(0)
    } finally {
      rmSync(root, { recursive: true, force: true })
    }
  })
})