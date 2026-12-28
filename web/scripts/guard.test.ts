import { describe, expect, test } from 'bun:test'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'

const webRoot = join(import.meta.dir, '..')

function runGuard(root?: string) {
  const args = ['scripts/guard.mjs']
  if (root) args.push('--root', root)
  return spawnSync('node', args, {
    cwd: webRoot,
    encoding: 'utf8',
  })
}

/** 守卫自测：带额外环境变量跑（G49 注入 AGENTS.md 夹具路径）。 */
function runGuardEnv(root: string | undefined, extraEnv: Record<string, string>) {
  const args = ['scripts/guard.mjs']
  if (root) args.push('--root', root)
  return spawnSync('node', args, {
    cwd: webRoot,
    encoding: 'utf8',
    env: { ...process.env, ...extraEnv },
  })
}

/** 生成 n 行的占位生产代码（G48 行数观测夹具）。 */
function placeholderLines(n: number): string {
  return Array.from({ length: n }, (_, i) => `export const v${i} = ${i}`).join('\n')
}

/**
 * 管理员工作区夹具：configs/registry.ts（带 route 的导航配置 + 无 route 的嵌入配置，与真实注册表同形）
 * 与可选的 configs/workspaces.ts（工作区声明单一真源）。
 */
const ADMIN_WORKSPACE_CONFIGS = [
  'export const ADMIN_CONFIGS = [',
  "  { id: 'payments', route: '/admin/payments', kind: 'payments-workspace', titleKey: 'admin.config.payments.title' },",
  "  { id: 'settings', route: '/admin/settings', kind: 'settings-center', titleKey: 'admin.config.settings.title' },",
  "  { id: 'channels', route: '/admin/channels', kind: 'channels-workspace', titleKey: 'admin.config.channels.title' },",
  ']',
  '',
  'export const EMBEDDED_CONFIGS = [',
  "  { id: 'payment-channels', kind: 'form', titleKey: 'admin.config.payment-channels.title' },",
  "  { id: 'appearance', kind: 'form', titleKey: 'admin.config.appearance.title' },",
  "  { id: 'access', kind: 'form', titleKey: 'admin.config.access.title' },",
  ']',
].join('\n')

/** 合规工作区声明：三条工作区恰好覆盖全部无 route 配置（settings 带 sections，channels 带 paneKey）。 */
const ADMIN_WORKSPACES_GREEN = [
  'export const WORKSPACES: readonly WorkspaceDecl[] = [',
  '  {',
  "    id: 'payments',",
  "    hostConfigId: 'payments',",
  "    members: [{ configId: 'payment-channels' }, { configId: 'payments' }],",
  '  },',
  '  {',
  "    id: 'settings',",
  "    hostConfigId: 'settings',",
  '    members: [',
  "      { configId: 'appearance', sectionKey: 'appearance' },",
  "      { configId: 'access', sectionKey: 'appearance' },",
  '    ],',
  "    sections: [{ key: 'appearance', titleKey: 'admin.config.appearance.title' }],",
  '  },',
  '  {',
  "    id: 'channels',",
  "    hostConfigId: 'channels',",
  "    members: [{ configId: 'channels' }, { paneKey: 'models' }],",
  '  },',
  ']',
].join('\n')

/** 写管理员工作区夹具：registry.ts 必有；workspaces 传 null 表示未落盘（fail-closed 用例）。 */
function writeAdminWorkspaceFixture(
  configsDir: string,
  workspaces: string | null,
  registry: string = ADMIN_WORKSPACE_CONFIGS,
) {
  mkdirSync(configsDir, { recursive: true })
  writeFileSync(join(configsDir, 'registry.ts'), `${registry}\n`)
  if (workspaces !== null) writeFileSync(join(configsDir, 'workspaces.ts'), `${workspaces}\n`)
}

/** 从守卫输出里抽出指定规则的观测行（`- [Gxx] file:line message`）。 */
function observeLines(output: string, rule: string): string[] {
  return output
    .split(/\r?\n/)
    .filter((line) => line.includes(`[${rule}]`))
}

/** 守卫自测：换一份 styles.css 扫（默认唯一真源是 src/styles.css）。 */
function runGuardWithStyles(root: string, styles: string) {
  return spawnSync('node', ['scripts/guard.mjs', '--root', root, '--styles', styles], {
    cwd: webRoot,
    encoding: 'utf8',
  })
}

/** 守卫自测：取守卫自己的规则注册表（硬判 / advisory），不在测试里手写规则 id 清单。 */
function runGuardList() {
  const result = spawnSync('node', ['scripts/guard.mjs', '--list-rules'], {
    cwd: webRoot,
    encoding: 'utf8',
  })
  expect(result.status, result.stdout + result.stderr).toBe(0)
  return JSON.parse(result.stdout) as { hard: { id: string }[]; advisory: { id: string }[] }
}

/** 守卫自测：解析守卫输出里的规则 id（违规走 stderr；stdout 上的警告 / 观测不算规则）。 */
function reportedRuleIds(result: { stdout: string; stderr: string }): Set<string> {
  const ids = new Set<string>()
  for (const line of result.stderr.split(/\r?\n/)) {
    const match = line.match(/^\s*-\s+([A-Za-z][A-Za-z0-9-]*)\s/)
    if (match) ids.add(match[1])
  }
  return ids
}

/**
 * 守卫自测：从本文件的测试标题里抽规则 id（覆盖点）。
 * `G34–G36` 这类区间写法会展开成 G34 / G35 / G36；非 G 前缀的 id 按字面出现判定。
 */
function ruleIdsFromTestTitles(registryIds: string[]): Set<string> {
  const source = readFileSync(join(import.meta.dir, 'guard.test.ts'), 'utf8')
  const ids = new Set<string>()
  const plainIds = registryIds.filter((id) => !id.startsWith('G'))
  for (const match of source.matchAll(/\btest\(\s*'([^']*)'/g)) {
    const title = match[1]
    for (const hit of title.matchAll(/G(\d+[a-z]?)(?:\s*[–\-—~]\s*G?(\d+[a-z]?))?/g)) {
      ids.add(`G${hit[1]}`)
      if (hit[2]) {
        const from = Number.parseInt(hit[1], 10)
        const to = Number.parseInt(hit[2], 10)
        if (Number.isFinite(from) && Number.isFinite(to) && to > from) {
          for (let step = from + 1; step <= to; step += 1) ids.add(`G${step}`)
        }
      }
    }
    for (const id of plainIds) {
      if (title.includes(id)) ids.add(id)
    }
  }
  return ids
}

describe('架构守卫', () => {
  test('真实源码零违规', () => {
    const result = runGuard()
    expect(result.status, result.stdout + result.stderr).toBe(0)
    expect(result.stdout).toContain('[guard]')
  }, 15000)

  test('违规夹具逐条报出（自测证明守卫会红）', () => {
    const result = runGuard('scripts/fixtures/violations/src')
    expect(result.status).toBe(1)
    const output = result.stdout + result.stderr
    for (const rule of [
      'G1',
      'G2',
      'G3',
      'G4',
      'G5',
      'G6',
      'G7',
      'G8',
      'G12',
      'G13',
      'G14',
      'G15',
      'G16',
      'G19',
      'G21',
      'G25',
      'G28',
      'G29',
      'G30',
      'G31',
      'G37',
      'G39',
      'G40',
      'G47',
      'G51',
      'declaration-mirror',
      'no-hardcoded-type',
    ]) {
      expect(output, `${rule} should be reported`).toContain(rule)
    }
  }, 15000)

  test('G37 禁轮询：setInterval / refetchInterval / 自递归 setTimeout 即红，一次性 setTimeout 与登记倒计时即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-polling-'))
    const hook = join(dir, 'features', 'gamma', 'hooks', 'use-polling.ts')
    mkdirSync(dirname(hook), { recursive: true })
    try {
      writeFileSync(hook, 'export function usePoll() {\n  const timer = setInterval(() => undefined, 1000)\n  void timer\n}\n')
      const redInterval = runGuard(dir)
      expect(redInterval.status, redInterval.stdout + redInterval.stderr).toBe(1)
      expect(redInterval.stdout + redInterval.stderr).toContain('G37')

      writeFileSync(hook, 'export const opts = { refetchInterval: 5000 }\n')
      const redRefetch = runGuard(dir)
      expect(redRefetch.status).toBe(1)
      expect(redRefetch.stdout + redRefetch.stderr).toContain('refetchInterval')

      writeFileSync(
        hook,
        'export function useRecursive() {\n  const tick = () => {\n    setTimeout(tick, 1000)\n  }\n  tick()\n  void tick\n}\n',
      )
      const redRecursive = runGuard(dir)
      expect(redRecursive.status).toBe(1)
      expect(redRecursive.stdout + redRecursive.stderr).toContain('自递归 setTimeout')

      // 一次性 setTimeout（复制反馈 / 防抖）不是轮询 → 绿。
      writeFileSync(
        hook,
        'export function useCopied() {\n  const timer = setTimeout(() => undefined, 2000)\n  void timer\n}\n',
      )
      expect(runGuard(dir).status).toBe(0)

      // 只有登记在 roster 的纯本地 UI 时钟（验证码倒计时）放行。
      rmSync(hook)
      const countdown = join(dir, 'app', 'auth-scene', 'hooks', 'use-verification-countdown.ts')
      mkdirSync(dirname(countdown), { recursive: true })
      writeFileSync(
        countdown,
        'export function useCountdown() {\n  const timer = setInterval(() => undefined, 1000)\n  void timer\n}\n',
      )
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G51 单一 URL 链路：能力包硬编码 /api 或装配层第二套 origin runtime 即红，统一注入即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-url-chain-'))
    const adapter = join(dir, 'capabilities', 'gamma', 'adapter.ts')
    const runtime = join(dir, 'app', 'adapters', 'gamma-runtime.ts')
    mkdirSync(dirname(adapter), { recursive: true })
    mkdirSync(dirname(runtime), { recursive: true })
    try {
      writeFileSync(adapter, "export const path = '/api/admin/gamma'\n")
      writeFileSync(runtime, "export const runtime = { baseUrl: '' }\n")
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G51')

      writeFileSync(adapter, "export const path = '/admin/gamma'\n")
      writeFileSync(
        runtime,
        "export const runtime = { baseUrl: import.meta.env.VITE_API_BASE ?? '/api' }\n",
      )
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('no-hardcoded-type：硬编码字号/行高即红，改 token 或语义类即绿', () => {
    const fixture = runGuard('scripts/fixtures/violations/src')
    const output = fixture.stdout + fixture.stderr
    expect(output).toContain('bad-hardcoded-type.tsx')
    expect(output).toContain('text-[…px]')
    expect(output).toContain('内联 fontSize')

    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-type-'))
    const file = join(dir, 'widget.tsx')
    try {
      writeFileSync(
        file,
        'export function Widget() {\n  return <span className="text-[13px]">x</span>\n}\n',
      )
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('no-hardcoded-type')

      // 换成 token / 语义类 → 绿。
      writeFileSync(
        file,
        'export function Widget() {\n  return <span className="text-body text-[length:var(--fs-label)]">x</span>\n}\n',
      )
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('declaration-mirror：手写字段清单即红，改 import 生成物即绿', () => {
    const fixture = runGuard('scripts/fixtures/violations/src')
    const output = fixture.stdout + fixture.stderr
    expect(output).toContain('declaration-mirror')
    expect(output).toContain('field-declarations.ts')
    // 真实源码里 field-declarations.ts 是适配器，不得被这条规则命中
    const real = runGuard()
    expect(real.status, real.stdout + real.stderr).toBe(0)
    expect(real.stdout + real.stderr).not.toContain('declaration-mirror')
  }, 15000)

  test('declaration-mirror（控件/标签侧）：按字段名分派与 key→文案表即红', () => {
    const fixture = runGuard('scripts/fixtures/violations/src')
    const output = fixture.stdout + fixture.stderr
    expect(output).toContain('bad-field-dispatch.ts')
    expect(output).toContain('bad-field-labels.ts')
    expect(output).toContain('bad-slot-accept.ts')
    expect(output).toContain('不许前端二次判断字段名')
    expect(output).toContain('手写槽位接受关系表')
    expect(output).toContain('按节点类型字面量分派')

    // 真实源码：面板/表单只按 control 分派、标签走 canvas.field.<key>、槽位接受关系走生成物 → 不命中。
    const real = runGuard()
    const realOutput = real.stdout + real.stderr
    expect(real.status, realOutput).toBe(0)
    expect(realOutput).not.toContain('二次判断字段名')
    expect(realOutput).not.toContain('按节点类型字面量分派')
    expect(realOutput).not.toContain('手写槽位接受关系表')
  }, 15000)

  test('declaration-mirror（槽位接受/节点类型分派）：写错就红、删掉即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-slot-accept-'))
    const file = join(dir, 'features', 'gamma', 'model', 'accept.ts')
    try {
      mkdirSync(join(dir, 'features', 'gamma', 'model'), { recursive: true })
      writeFileSync(
        file,
        "export const acceptKinds = { image: ['media.image', 'text'] }\n" +
          "export const pick = (node: { type: string }) => node.type === 'video'\n",
      )
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('手写槽位接受关系表')
      expect(red.stdout + red.stderr).toContain('按节点类型字面量分派')

      // 改成从生成物派生/不比较类型字面量 → 绿。
      writeFileSync(
        file,
        "import { acceptsSlotKind } from './field-declarations'\n" +
          "export const pick = (type: string, kind: string) => acceptsSlotKind(type, kind)\n",
      )
      const green = runGuard(dir)
      expect(green.status, green.stdout + green.stderr).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('declaration-mirror（控件/标签侧）：写错就红、删掉即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-decl-'))
    const file = join(dir, 'features', 'gamma', 'model', 'dispatch.ts')
    try {
      mkdirSync(join(dir, 'features', 'gamma', 'model'), { recursive: true })
      writeFileSync(file, "export const pick = (field: { key: string }) => field.key === 'content'\n")
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('二次判断字段名')

      // 改成按 domain/control 派生 → 绿。
      writeFileSync(file, "export const pick = (field: { control: string }) => field.control\n")
      expect(runGuard(dir).status, runGuard(dir).stderr).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G16 单一职责：每条禁共现对写错即红', () => {
    const result = runGuard('scripts/fixtures/violations/src')
    const output = result.stdout + result.stderr
    expect(result.status, output).toBe(1)
    const pairs = [
      ['JSX + IO', 'jsx-io.tsx'],
      ['JSX + 全局事件监听', 'jsx-listener.tsx'],
      ['JSX + 状态仓创建', 'jsx-store.tsx'],
      ['JSX + 契约校验', 'jsx-schema.tsx'],
      ['JSX + 文案表', 'jsx-messages.tsx'],
      ['ui 直接取 model 写函数', 'write-import.tsx'],
      ['api 层夹带业务规则', 'orchestration.ts'],
      ['页面装配文件夹带业务规则', 'beta-page.tsx'],
    ]
    for (const [label, file] of pairs) {
      expect(output, `${label} @ ${file}`).toContain(label)
      expect(output, `${label} @ ${file}`).toContain(file)
    }
  }, 15000)

  test('G16 依赖方向：api 值 import 业务 model / 页面 import features 内部路径即红，删掉即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g16-direction-'))
    const apiFile = join(dir, 'features', 'gamma', 'api', 'adapter.ts')
    const pageFile = join(dir, 'app', 'pages', 'gamma.tsx')
    try {
      mkdirSync(dirname(apiFile), { recursive: true })
      mkdirSync(dirname(pageFile), { recursive: true })

      writeFileSync(apiFile, "import { BAD_RULE } from '@/features/gamma/model/rules'\nexport const x = BAD_RULE\n")
      let result = runGuard(dir)
      expect(result.status, result.stdout + result.stderr).toBe(1)
      expect(result.stdout + result.stderr).toContain('api 层夹带业务规则')
      expect(result.stdout + result.stderr).toContain('adapter.ts')

      // type-only import 放行：G16 的 api label 消失（G1 仍按深路径另报，属另一条规则）。
      writeFileSync(apiFile, "import type { Rule } from '@/features/gamma/model/rules'\nexport const x: Rule | null = null\n")
      result = runGuard(dir)
      expect(result.stdout + result.stderr).not.toContain('api 层夹带业务规则')

      writeFileSync(
        pageFile,
        "import { useGamma } from '@/features/gamma/hooks/use-gamma'\nexport function GammaPage() { return <div>{String(useGamma)}</div> }\n",
      )
      result = runGuard(dir)
      expect(result.status, result.stdout + result.stderr).toBe(1)
      expect(result.stdout + result.stderr).toContain('页面装配文件夹带业务规则')

      // 页面改走门面、api 去掉深路径 import → 绿。
      writeFileSync(pageFile, "import { useGamma } from '@/features/gamma'\nexport function GammaPage() { return <div>{String(useGamma)}</div> }\n")
      writeFileSync(apiFile, 'export const x = 1\n')
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G16 取数入口：多来源模块只观测警告，不判红（§2.1 不当硬门）', () => {
    const fixture = runGuard('scripts/fixtures/violations/src')
    const output = fixture.stdout + fixture.stderr
    expect(output).toContain('two-entries.tsx')
    expect(output).toContain('通常意味着两条取数职责混写')

    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g16-entries-'))
    const file = join(dir, 'entries.tsx')
    try {
      writeFileSync(
        file,
        [
          "import { useQuery } from '@tanstack/react-query'",
          "import { useInfiniteQuery } from '@/hooks/remote-query'",
          'export function Panel() {',
          '  const a = useQuery({ queryKey: ["a"], queryFn: () => null })',
          '  const b = useInfiniteQuery({ queryKey: ["b"], queryFn: () => null })',
          '  return <div>{String(a.isLoading)}{String(b.isLoading)}</div>',
          '}',
        ].join('\n'),
      )
      const warned = runGuard(dir)
      expect(warned.status, warned.stdout + warned.stderr).toBe(0)
      expect(warned.stdout).toContain('两条取数职责混写')

      // 删掉第二个来源 → 警告消失。
      writeFileSync(
        file,
        [
          "import { useQuery } from '@tanstack/react-query'",
          'export function Panel() {',
          '  const a = useQuery({ queryKey: ["a"], queryFn: () => null })',
          '  return <div>{String(a.isLoading)}</div>',
          '}',
        ].join('\n'),
      )
      expect(runGuard(dir).stdout).not.toContain('两条取数职责混写')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G16 写错就红、删掉即绿，且纯渲染文件不红', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g16-'))
    const file = join(dir, 'panel.tsx')
    try {
      writeFileSync(
        file,
        [
          'export function Panel() {',
          "  const load = async () => fetch('/api/panel')",
          '  return <button onClick={load}>load</button>',
          '}',
        ].join('\n'),
      )
      const red = runGuard(dir)
      const redOutput = red.stdout + red.stderr
      expect(red.status, redOutput).toBe(1)
      expect(redOutput).toContain('JSX + IO')

      // 同一文件只保留视图职责 → 绿。
      writeFileSync(file, 'export function Panel() {\n  return <div>ok</div>\n}\n')
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }

    // 目录不存在 = 无源码可扫，仍是绿。
    expect(runGuard(dir).status).toBe(0)
  }, 15000)

  test('G16 规模只做体检：超长单职责文件不判红，且在报告里被点名', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g16-size-'))
    const file = join(dir, 'big-table.ts')
    try {
      writeFileSync(
        file,
        Array.from({ length: 600 }, (_, index) => `export const row${index} = ${index}`).join('\n'),
      )
      const result = runGuard(dir)
      const output = result.stdout + result.stderr
      expect(result.status, output).toBe(0)
      expect(output).toContain('top-10')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G16 写函数按行为判：纯 create* 工厂放行，非前缀命名的写状态函数仍拦', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g16-semantic-'))
    const model = join(dir, 'features', 'beta', 'model', 'state.ts')
    const ui = join(dir, 'features', 'beta', 'ui', 'panel.tsx')
    try {
      mkdirSync(dirname(model), { recursive: true })
      mkdirSync(dirname(ui), { recursive: true })
      writeFileSync(
        model,
        [
          'export function createTracker() {',
          '  return { count: 0 }',
          '}',
          'export function reconcileFields(target: { x: number }) {',
          '  target.x = 1',
          '}',
        ].join('\n'),
      )

      // 纯 create* 工厂：名字命中旧写动词前缀，但函数体不写状态 → 放行。
      writeFileSync(
        ui,
        "import { createTracker } from '../model/state'\nexport function Panel() {\n  return <div>{String(createTracker())}</div>\n}\n",
      )
      let result = runGuard(dir)
      expect(result.status, result.stdout + result.stderr).toBe(0)
      expect(result.stdout + result.stderr).not.toContain('ui 直接取 model 写函数')

      // 不在写动词前缀表里、但函数体写成员 → 按行为拦下。
      writeFileSync(
        ui,
        "import { reconcileFields } from '../model/state'\nexport function Panel() {\n  return <div>{String(reconcileFields({ x: 0 }))}</div>\n}\n",
      )
      result = runGuard(dir)
      expect(result.status, result.stdout + result.stderr).toBe(1)
      expect(result.stdout + result.stderr).toContain('ui 直接取 model 写函数 reconcileFields')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G17 帧调度单点：canvas 非调度器文件出现 rAF 即红，收进 use-frame-scheduler 即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g17-'))
    const bad = join(dir, 'features', 'canvas', 'hooks', 'use-bad.ts')
    const good = join(dir, 'features', 'canvas', 'hooks', 'use-frame-scheduler.ts')
    try {
      mkdirSync(dirname(bad), { recursive: true })
      writeFileSync(bad, 'export const loop = () => requestAnimationFrame(() => {})\n')
      let result = runGuard(dir)
      expect(result.status, result.stdout + result.stderr).toBe(1)
      expect(result.stdout + result.stderr).toContain('G17')

      // 收进唯一调度器文件 → 绿。
      writeFileSync(good, 'export const loop = () => requestAnimationFrame(() => {})\n')
      rmSync(bad)
      result = runGuard(dir)
      expect(result.status, result.stdout + result.stderr).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G18 双通道依赖方向：viewport-controller 只允许依赖 ./viewport 与 ./geometry', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g18-'))
    const file = join(dir, 'features', 'canvas', 'model', 'viewport-controller.ts')
    try {
      mkdirSync(dirname(file), { recursive: true })
      writeFileSync(file, "import { useCanvasStore } from './store'\nexport const x = useCanvasStore\n")
      let result = runGuard(dir)
      expect(result.status, result.stdout + result.stderr).toBe(1)
      const output = result.stdout + result.stderr
      expect(output).toContain('G18')
      expect(output).toContain('./store')

      // 只依赖视口/几何纯类型 → 绿。
      writeFileSync(
        file,
        "import type { ViewportState } from './viewport'\nexport const x: ViewportState | null = null\n",
      )
      result = runGuard(dir)
      expect(result.status, result.stdout + result.stderr).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G19 跨域门面纯度：值导入对方 hook 实现即红，model 纯函数 / type-only 即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g19-'))
    const alphaIndex = join(dir, 'features', 'alpha', 'index.ts')
    const alphaHook = join(dir, 'features', 'alpha', 'hooks', 'use-alpha.ts')
    const alphaModel = join(dir, 'features', 'alpha', 'model', 'pure.ts')
    const betaFile = join(dir, 'features', 'beta', 'hooks', 'use-cross.ts')
    try {
      mkdirSync(dirname(alphaIndex), { recursive: true })
      mkdirSync(dirname(alphaHook), { recursive: true })
      mkdirSync(dirname(alphaModel), { recursive: true })
      mkdirSync(dirname(betaFile), { recursive: true })
      writeFileSync(alphaHook, 'export function useAlpha(): number { return 1 }\n')
      writeFileSync(alphaModel, 'export const pureFn = (n: number): number => n + 1\n')
      writeFileSync(
        alphaIndex,
        ["export { useAlpha } from './hooks/use-alpha'", "export { pureFn } from './model/pure'"].join('\n') + '\n',
      )

      writeFileSync(betaFile, "import { useAlpha } from '@/features/alpha'\nexport const x = useAlpha\n")
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G19')
      expect(red.stdout + red.stderr).toContain('hooks 层')

      // model 纯函数值导入 → 绿。
      writeFileSync(betaFile, "import { pureFn } from '@/features/alpha'\nexport const x = pureFn(1)\n")
      expect(runGuard(dir).status).toBe(0)

      // type-only 导入 → 绿。
      writeFileSync(betaFile, "import type { PureFn } from '@/features/alpha'\nexport const x: PureFn | null = null\n")
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G21 端口类型纯洁：引别域/服务类型即红，改本域相对路径即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g21-'))
    const ports = join(dir, 'features', 'gamma', 'model', 'ports.ts')
    const types = join(dir, 'features', 'gamma', 'model', 'types.ts')
    try {
      mkdirSync(dirname(ports), { recursive: true })
      writeFileSync(types, 'export interface LocalDto { id: string }\n')
      writeFileSync(
        ports,
        "import type { OtherDto } from '@/features/alpha/model/types'\nexport interface GammaPorts { inspect(d: OtherDto): void }\n",
      )
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G21')

      writeFileSync(
        ports,
        "import type { LocalDto } from './types'\nexport interface GammaPorts { inspect(d: LocalDto): void }\n",
      )
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('端口声明在子目录下仍被扫描：model/axes/<轴>.ts 的 G24/G24b/G22a 照常生效，删掉即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-port-subdir-'))
    const axis = join(dir, 'features', 'gamma', 'model', 'axes', 'catalog.ts')
    const body = [
      'export interface GammaCatalogPorts {',
      '  available: boolean',
      '  listItems(): Promise<Item[] | null>',
      '  saveItem(): Promise<boolean>',
      '}',
    ].join('\n')
    try {
      mkdirSync(dirname(axis), { recursive: true })
      writeFileSync(axis, body)
      const observed = runGuard(dir)
      expect(observed.status, observed.stdout + observed.stderr).toBe(0)
      const out = observed.stdout + observed.stderr
      for (const rule of ['G24', 'G24b', 'G22a']) {
        expect(out, `${rule} should be observed in axes/<轴>.ts`).toContain(rule)
      }
      expect(out).toContain('catalog.ts')

      // 同一份声明挪回单文件形态 → 覆盖面不变（拆分不得降低检查覆盖）。
      const single = join(dir, 'features', 'gamma', 'model', 'ports.ts')
      writeFileSync(single, body)
      rmSync(axis)
      const sameOut = runGuard(dir).stdout
      for (const rule of ['G24', 'G24b', 'G22a']) {
        expect(sameOut, `${rule} should be observed in model/ports.ts`).toContain(rule)
      }

      // 删掉端口声明 → 观测消失（删掉即绿）。
      rmSync(single)
      const clean = runGuard(dir).stdout
      for (const rule of ['G24', 'G24b', 'G22a']) {
        expect(clean, `${rule} should disappear`).not.toContain(rule)
      }
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('端口目录里的非端口辅助文件不被误扫：纯值类型聚合体不触发 G22a/G24/G24b，同目录端口文件仍生效', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-port-aux-'))
    const aux = join(dir, 'features', 'gamma', 'model', 'axes', 'value-types.ts')
    const axis = join(dir, 'features', 'gamma', 'model', 'axes', 'catalog.ts')
    try {
      mkdirSync(dirname(aux), { recursive: true })
      // 非端口性质的辅助文件：纯值类型聚合体（没有方法 → 不是端口契约）。
      writeFileSync(
        aux,
        ['export interface GammaValueTypes {', '  available: boolean', '  id: string', '}'].join('\n'),
      )
      // 同目录的端口声明文件：照常生效。
      writeFileSync(
        axis,
        [
          'export interface GammaCatalogPorts {',
          '  available: boolean',
          '  listItems(): Promise<Item[] | null>',
          '}',
        ].join('\n'),
      )
      const result = runGuard(dir)
      const out = result.stdout + result.stderr
      // 只看端口类规则的观测行（体检报告里的文件清单不算规则命中）。
      const portObservations = out
        .split(/\r?\n/)
        .filter((line) => /\[(?:G20|G21|G22a|G22b|G24|G24b)\]/.test(line))
        .join('\n')
      expect(portObservations).toContain('G22a')
      expect(portObservations).toContain('catalog.ts')
      expect(portObservations, '非端口性质的端口目录辅助文件不应被端口类规则扫到').not.toContain('value-types.ts')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G21 端口类型纯洁：子目录端口文件引别域类型即红，改本域相对路径即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g21-subdir-'))
    const axis = join(dir, 'features', 'gamma', 'model', 'axes', 'catalog.ts')
    const types = join(dir, 'features', 'gamma', 'model', 'types.ts')
    try {
      mkdirSync(dirname(axis), { recursive: true })
      writeFileSync(types, 'export interface LocalDto { id: string }\n')
      writeFileSync(
        axis,
        "import type { OtherDto } from '@/features/alpha/model/types'\nexport interface GammaCatalogPorts {\n  inspect(item: OtherDto): void\n}\n",
      )
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G21')
      expect(red.stdout + red.stderr).toContain('catalog.ts')

      // 改本域相对路径 → 绿。
      writeFileSync(
        axis,
        "import type { LocalDto } from '../types'\nexport interface GammaCatalogPorts {\n  inspect(item: LocalDto): void\n}\n",
      )
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('端口声明在子目录下仍被扫描：违规夹具里的子目录端口文件照常报出（拆进子目录不得免检）', () => {
    const result = runGuard('scripts/fixtures/violations/src')
    const output = result.stdout + result.stderr
    expect(result.status).toBe(1)
    expect(output).toContain('axes/bad-ports.ts')
    expect(output).toContain('G21')
  }, 15000)

  test('G21 端口声明区目录名登记驱动：features/admin/model/axes/<轴>.ts 的 G21 覆盖仍在（引别域类型即红，改本域相对路径即绿）', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-port-area-admin-'))
    const axis = join(dir, 'features', 'admin', 'model', 'axes', 'audit.ts')
    const types = join(dir, 'features', 'admin', 'model', 'types.ts')
    try {
      mkdirSync(dirname(axis), { recursive: true })
      writeFileSync(types, 'export interface LocalDto { id: string }\n')
      writeFileSync(
        axis,
        "import type { OtherDto } from '@/features/alpha/model/types'\nexport interface AdminAuditPorts {\n  inspect(item: OtherDto): void\n}\n",
      )
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G21')
      expect(red.stdout + red.stderr).toContain('audit.ts')

      // 改本域相对路径 → 绿。
      writeFileSync(
        axis,
        "import type { LocalDto } from '../types'\nexport interface AdminAuditPorts {\n  inspect(item: LocalDto): void\n}\n",
      )
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G25 适配器落点：hooks 直连 services 即红；api 仅 services/api 线合同放行，其它 services 即红', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g25-'))
    const hooks = join(dir, 'features', 'gamma', 'hooks', 'use-x.ts')
    const apiOk = join(dir, 'features', 'gamma', 'api', 'adapter.ts')
    const apiBad = join(dir, 'features', 'gamma', 'api', 'storage-adapter.ts')
    try {
      mkdirSync(dirname(hooks), { recursive: true })
      mkdirSync(dirname(apiOk), { recursive: true })
      mkdirSync(dirname(apiBad), { recursive: true })
      writeFileSync(hooks, "import { http } from '@/services/api/http'\nexport const caller = http\n")
      let result = runGuard(dir)
      expect(result.status, result.stdout + result.stderr).toBe(1)
      expect(result.stdout + result.stderr).toContain('G25')
      expect(result.stdout + result.stderr).toContain('hooks 层直连 services')

      // api 层引 services/api 线合同 → 绿。
      writeFileSync(hooks, 'export const caller = null\n')
      writeFileSync(apiOk, "import { http } from '@/services/api/http'\nexport const caller = http\n")
      result = runGuard(dir)
      expect(result.status, result.stdout + result.stderr).toBe(0)

      // api 层引非线合同 services（storage）→ 红。
      writeFileSync(apiBad, "import { store } from '@/services/storage/x'\nexport const caller = store\n")
      result = runGuard(dir)
      expect(result.status, result.stdout + result.stderr).toBe(1)
      expect(result.stdout + result.stderr).toContain('G25')
      expect(result.stdout + result.stderr).toContain('非线合同 services')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G20/G22a/G22b/G23/G24/G24b/G26/G27：观测项出现且退出 0，删除后消失', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-observe-'))
    const apiPorts = join(dir, 'features', 'delta', 'api', 'ports.ts')
    const modelPorts = join(dir, 'features', 'delta', 'model', 'ports.ts')
    const hook = join(dir, 'features', 'delta', 'hooks', 'use-x.ts')
    // G26/G27 的设备/主题直读在 G32 下只允许落在已登记的 canvas 名册文件内。
    const rosterHook = join(dir, 'features', 'canvas', 'hooks', 'use-theme-signature.ts')
    try {
      mkdirSync(dirname(apiPorts), { recursive: true })
      mkdirSync(dirname(modelPorts), { recursive: true })
      mkdirSync(dirname(hook), { recursive: true })
      mkdirSync(dirname(rosterHook), { recursive: true })
      writeFileSync(apiPorts, 'export interface DeltaTransport { ping(): Promise<void> }\n')
      writeFileSync(
        modelPorts,
        [
          'export interface DeltaPorts {',
          '  available: boolean',
          '  openVideoWorkbench(): Promise<void>',
          '  saveDraft(): Promise<boolean>',
          '  getProfile(): Promise<Profile | null>',
          '}',
          'export interface Profile { id: string }',
        ].join('\n'),
      )
      writeFileSync(
        hook,
        [
          "import { useLocation } from 'react-router-dom'",
          'export function useX() {',
          '  const loc = useLocation()',
          '  return { loc }',
          '}',
        ].join('\n'),
      )
      writeFileSync(
        rosterHook,
        [
          'export function observeTheme() {',
          '  const clip = navigator.clipboard',
          '  const dark = document.documentElement.classList.contains("dark")',
          '  return { clip, dark }',
          '}',
        ].join('\n'),
      )

      const observed = runGuard(dir)
      expect(observed.status, observed.stdout + observed.stderr).toBe(0)
      const observedOut = observed.stdout + observed.stderr
      for (const rule of ['G20', 'G22a', 'G22b', 'G23', 'G24', 'G24b', 'G26', 'G27']) {
        expect(observedOut, `${rule} should be observed`).toContain(rule)
      }

      // 清空负例：api/ports.ts 归位删除，端口 / hook / 名册文件只留干净形态 → 观测消失。
      rmSync(apiPorts)
      rmSync(rosterHook)
      writeFileSync(modelPorts, 'export interface Profile { id: string }\n')
      writeFileSync(hook, 'export function useX() { return null }\n')
      const clean = runGuard(dir)
      expect(clean.status, clean.stdout + clean.stderr).toBe(0)
      const cleanOut = clean.stdout + clean.stderr
      for (const rule of ['G20', 'G22a', 'G22b', 'G23', 'G24', 'G24b', 'G26', 'G27']) {
        expect(cleanOut, `${rule} should disappear`).not.toContain(rule)
      }
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G28 foundation 不反向依赖：引 feature/capability/app/shared/services 即红，内部相对引用即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g28-'))
    const file = join(dir, 'foundation', 'result', 'flags.ts')
    try {
      mkdirSync(dirname(file), { recursive: true })
      writeFileSync(file, "import { accountFeature } from '@/features/account'\nexport const flag = accountFeature\n")
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G28')

      // 基础包内部相对引用 + @/foundation/* 放行。
      writeFileSync(file, "import { ok } from './result'\nexport const flag = ok\n")
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G29 capabilities 方向 + 包间禁互引实现：跨包值导入/引 feature 即红；同包/foundation/type-only 即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g29-'))
    const adapter = join(dir, 'capabilities', 'assets', 'adapter.ts')
    const ownPorts = join(dir, 'capabilities', 'assets', 'ports.ts')
    const identityPorts = join(dir, 'capabilities', 'identity', 'ports.ts')
    try {
      mkdirSync(dirname(adapter), { recursive: true })
      mkdirSync(dirname(ownPorts), { recursive: true })
      mkdirSync(dirname(identityPorts), { recursive: true })
      writeFileSync(identityPorts, 'export type IdentityDto = { id: string }\n')
      writeFileSync(ownPorts, 'export const ok = 1\n')

      // 跨能力包值导入实现 → 红。
      writeFileSync(adapter, "import { IdentityDto } from '@/capabilities/identity/ports'\nexport const a = IdentityDto\n")
      let red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G29')
      expect(red.stdout + red.stderr).toContain('跨能力包实现引用')

      // 跨包 type-only 合同形状复用 → 绿。
      writeFileSync(adapter, "import type { IdentityDto } from '@/capabilities/identity/ports'\nexport const a: IdentityDto | null = null\n")
      expect(runGuard(dir).status).toBe(0)

      // 引 feature 业务域 → 红。
      writeFileSync(adapter, "import { accountState } from '@/features/account'\nexport const a = accountState\n")
      red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G29')

      // 本包相对路径 + @/foundation/* 底座 → 绿（G33：能力包 adapter 引 foundation/http 合法）。
      writeFileSync(
        adapter,
        "import { ok } from './ports'\nimport { requestJson } from '@/foundation/http'\nexport const a = { ok, requestJson }\n",
      )
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G30 capabilities 禁 JSX：.tsx / react import / JSX 即红；纯合同 .ts 即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g30-'))
    const ui = join(dir, 'capabilities', 'identity', 'ui.tsx')
    const contract = join(dir, 'capabilities', 'identity', 'contracts.ts')
    try {
      mkdirSync(dirname(ui), { recursive: true })
      writeFileSync(ui, "import { useState } from 'react'\nexport function Panel() { return <div>x</div> }\n")
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      const out = red.stdout + red.stderr
      expect(out).toContain('G30')
      expect(out).toContain('.tsx')

      // 纯合同 / 端口 .ts，无 React 无 JSX → 绿。
      rmSync(ui)
      writeFileSync(contract, 'export type IdentityDto = { id: string }\nexport const REASON = "ok"\n')
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G31 feature 不直连能力包实现：值导入 capabilities 即红；import type / 删去即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g31-'))
    const hook = join(dir, 'features', 'gamma', 'hooks', 'use-x.ts')
    const capAdapter = join(dir, 'capabilities', 'identity', 'adapter.ts')
    try {
      mkdirSync(dirname(hook), { recursive: true })
      mkdirSync(dirname(capAdapter), { recursive: true })
      writeFileSync(capAdapter, 'export const adapter = {}\n')

      // alias 值导入能力包实现 → 红。
      writeFileSync(hook, "import { adapter } from '@/capabilities/identity/adapter'\nexport const caller = adapter\n")
      let red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G31')

      // type-only 合同引用 → 绿。
      writeFileSync(hook, "import type { Adapter } from '@/capabilities/identity/adapter'\nexport const caller: Adapter | null = null\n")
      expect(runGuard(dir).status).toBe(0)

      // 深层相对路径解析进 capabilities 同样判红。
      writeFileSync(hook, "import { adapter } from '../../../capabilities/identity/adapter'\nexport const caller = adapter\n")
      red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G31')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G32 设备 API 落点：未登记文件直连即红；名册内文件 / 删去 API 即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g32-'))
    const hook = join(dir, 'features', 'gamma', 'hooks', 'use-copy.ts')
    const rosterFile = join(dir, 'features', 'canvas', 'hooks', 'use-theme-signature.ts')
    const adapter = join(dir, 'foundation', 'device', 'browser-device.ts')
    try {
      mkdirSync(dirname(hook), { recursive: true })
      mkdirSync(dirname(rosterFile), { recursive: true })
      mkdirSync(dirname(adapter), { recursive: true })

      // 未登记 feature hook 直连 clipboard → 红。
      writeFileSync(hook, 'export function useCopy() { return navigator.clipboard }\n')
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G32')

      // 名册内 canvas 私有观测文件 + foundation 唯一适配器命中设备 API → 绿。
      writeFileSync(
        rosterFile,
        "export function observe() { const m = new MutationObserver(() => {})\n  const dark = document.documentElement.classList.contains('dark')\n  return { m, dark } }\n",
      )
      writeFileSync(adapter, 'export function save() { const url = URL.createObjectURL(new Blob())\n  return url }\n')
      // 删掉 hook 里的直连 → 绿。
      writeFileSync(hook, 'export function useCopy() { return null }\n')
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G34–G36 可见性：禁用整钮 opacity / 灰底灰字 / 文字叠 opacity 即红，显式禁用配色即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g34-'))
    const file = join(dir, 'features', 'agent', 'ui', 'bad-visibility.tsx')
    try {
      mkdirSync(dirname(file), { recursive: true })
      writeFileSync(
        file,
        [
          'export function Bad() {',
          '  return (',
          '    <div>',
          `      <button className="rounded-md bg-control-surface-disabled text-ui text-muted disabled:opacity-50">x</button>`,
          `      <span className="bg-line-subtle px-2 text-label text-faint">y</span>`,
          `      <span className="text-label opacity-50 text-muted">z</span>`,
          '    </div>',
          '  )',
          '}',
          '',
        ].join('\n'),
      )
      const red = runGuard(dir)
      const out = red.stdout + red.stderr
      expect(red.status, out).toBe(1)
      for (const rule of ['G34', 'G35', 'G36']) {
        expect(out, `${rule} should be reported`).toContain(rule)
      }

      // 改成显式禁用配色 + 高对比语义文字色 + 去整层 opacity → 绿。
      writeFileSync(
        file,
        [
          'export function Good() {',
          '  return (',
          '    <div>',
          `      <button className="rounded-md disabled:bg-control-surface-disabled disabled:text-muted">x</button>`,
          `      <span className="bg-line-subtle px-2 text-label text-muted">y</span>`,
          `      <span className="text-label text-muted">z</span>`,
          '    </div>',
          '  )',
          '}',
          '',
        ].join('\n'),
      )
      const green = runGuard(dir)
      expect(green.status, green.stdout + green.stderr).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G8 目录名黑名单：域根一层与子包内任意深度都禁，改名 / 删目录即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g8-'))
    const write = (rel: string, content: string) => {
      const target = join(dir, rel)
      mkdirSync(dirname(target), { recursive: true })
      writeFileSync(target, content)
    }
    try {
      // ① 域根一层：共享桶目录即红（既有语义不变）。
      write('features/gamma/shared/placeholder.ts', 'export const placeholder = true\n')
      const redRoot = runGuard(dir)
      const rootOut = redRoot.stdout + redRoot.stderr
      expect(redRoot.status, rootOut).toBe(1)
      expect(rootOut).toContain('G8')
      expect(rootOut).toContain('forbidden domain-root directory: shared')
      expect(rootOut).toContain('features/gamma/shared')

      // ② 删掉域根违规目录 → 绿。
      rmSync(join(dir, 'features', 'gamma', 'shared'), { recursive: true, force: true })
      expect(runGuard(dir).status).toBe(0)

      // ③ 子包内：共享桶目录拆进子目录不得成为免检通道 → 红。
      write('features/gamma/model/utils/helper.ts', 'export const helper = 1\n')
      const redDeep = runGuard(dir)
      const deepOut = redDeep.stdout + redDeep.stderr
      expect(redDeep.status, deepOut).toBe(1)
      expect(deepOut).toContain('G8')
      expect(deepOut).toContain('forbidden shared-bucket directory: utils')
      expect(deepOut).toContain('features/gamma/model/utils')

      // ④ 再深一层同样判红（递归到任意深度）。
      rmSync(join(dir, 'features', 'gamma', 'model', 'utils'), { recursive: true, force: true })
      write('features/gamma/ui/panels/common/panel.ts', 'export const panel = true\n')
      const redDeeper = runGuard(dir)
      const deeperOut = redDeeper.stdout + redDeeper.stderr
      expect(redDeeper.status, deeperOut).toBe(1)
      expect(deeperOut).toContain('G8')
      expect(deeperOut).toContain('features/gamma/ui/panels/common')

      // ⑤ 改名即绿（判据是目录名语义，不是放置位置）。
      rmSync(join(dir, 'features', 'gamma', 'ui', 'panels', 'common'), { recursive: true, force: true })
      write('features/gamma/ui/panels/detail/panel.ts', 'export const panel = true\n')
      expect(runGuard(dir).status).toBe(0)

      // ⑥ 域内合法形态：model/axes/（一轴一文件的端口声明目录形态，目录名见 PORT_AREA_NAMES 登记）不判红 → 绿。
      write('features/gamma/model/axes/axis.ts', 'export interface GammaAxisPort {\n  read(): number\n}\n')
      expect(runGuard(dir).status).toBe(0)

      // ⑥b 域内合法形态：model/run-request/（不变量目录：运行请求轴，原 model/adapters/ 消名后的新路径）
      // 不判红 → 绿（改名不得变成新的黑名单命中）。
      write('features/gamma/model/run-request/contract.ts', 'export const contract = true\n')
      const greenRunRequest = runGuard(dir)
      expect(greenRunRequest.status, greenRunRequest.stdout + greenRunRequest.stderr).toBe(0)
      expect(greenRunRequest.stdout + greenRunRequest.stderr).not.toContain('G8')

      // ⑥c depth≥2 的形态目录（技术分层名拆进子目录）→ 红：任意深度生效，depth≥2 不再是免检通道。
      write('features/gamma/model/adapters/thing.ts', 'export const thing = true\n')
      const redLayerBucket = runGuard(dir)
      const layerBucketOut = redLayerBucket.stdout + redLayerBucket.stderr
      expect(redLayerBucket.status, layerBucketOut).toBe(1)
      expect(layerBucketOut).toContain('G8')
      expect(layerBucketOut).toContain('forbidden technical-layer directory: adapters')
      expect(layerBucketOut).toContain('features/gamma/model/adapters')

      // ⑥d 删掉即绿。
      rmSync(join(dir, 'features', 'gamma', 'model', 'adapters'), { recursive: true, force: true })
      expect(runGuard(dir).status).toBe(0)

      // ⑥e 域根直接子目录的老命中面不得回退：features/gamma/ports/ → 红。
      write('features/gamma/ports/thing.ts', 'export const thing = true\n')
      const redDomainRoot = runGuard(dir)
      const domainRootOut = redDomainRoot.stdout + redDomainRoot.stderr
      expect(redDomainRoot.status, domainRootOut).toBe(1)
      expect(domainRootOut).toContain('G8')
      expect(domainRootOut).toContain('forbidden domain-root directory: ports')
      expect(domainRootOut).toContain('features/gamma/ports')

      // ⑥f 删掉即绿。
      rmSync(join(dir, 'features', 'gamma', 'ports'), { recursive: true, force: true })
      expect(runGuard(dir).status).toBe(0)

      // ⑦ 新锚点：`app/auth-scene/`（显式登记的域根，§7.12 与 13 个域同等看待）同样受黑名单约束 → 红。
      write('app/auth-scene/model/shared/placeholder.ts', 'export const placeholder = true\n')
      const redAuthScene = runGuard(dir)
      const authSceneOut = redAuthScene.stdout + redAuthScene.stderr
      expect(redAuthScene.status, authSceneOut).toBe(1)
      expect(authSceneOut).toContain('G8')
      expect(authSceneOut).toContain('forbidden shared-bucket directory: shared')
      expect(authSceneOut).toContain('app/auth-scene/model/shared')

      // ⑧ 删掉即绿。
      rmSync(join(dir, 'app', 'auth-scene', 'model', 'shared'), { recursive: true, force: true })
      expect(runGuard(dir).status).toBe(0)

      // ⑨ 新锚点：`capabilities/<name>/`（能力包根，扫描派生不硬编码名字）同样受黑名单约束 → 红。
      write('capabilities/gamma/shared/placeholder.ts', 'export const placeholder = true\n')
      const redCapability = runGuard(dir)
      const capabilityOut = redCapability.stdout + redCapability.stderr
      expect(redCapability.status, capabilityOut).toBe(1)
      expect(capabilityOut).toContain('G8')
      expect(capabilityOut).toContain('forbidden domain-root directory: shared')
      expect(capabilityOut).toContain('capabilities/gamma/shared')

      // ⑩ 删掉即绿。
      rmSync(join(dir, 'capabilities', 'gamma', 'shared'), { recursive: true, force: true })
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G41 顶层分层清单：清单外顶层目录即红（新增顶层不得绕过全部检查），已登记分层位置即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g41-'))
    const write = (rel: string, content: string) => {
      const target = join(dir, rel)
      mkdirSync(dirname(target), { recursive: true })
      writeFileSync(target, content)
    }
    try {
      // ① 已登记的分层位置 `shared/`：不按目录名判红（理由是架构认这个位置）→ 绿。
      write('shared/placeholder.ts', 'export const placeholder = true\n')
      const greenShared = runGuard(dir)
      expect(greenShared.status, greenShared.stdout + greenShared.stderr).toBe(0)

      // ② 已登记的装配位置 `app/adapters/`（目录名在黑名单内，但 `app/` 是已登记分层）→ 绿。
      write('app/adapters/thing.ts', 'export const thing = true\n')
      const greenAdapters = runGuard(dir)
      expect(greenAdapters.status, greenAdapters.stdout + greenAdapters.stderr).toBe(0)

      // ③ 清单外顶层目录 → 红（新增顶层不得绕过全部 G8 检查）。
      write('roguelayer/thing.ts', 'export const thing = true\n')
      const redTop = runGuard(dir)
      const topOut = redTop.stdout + redTop.stderr
      expect(redTop.status, topOut).toBe(1)
      expect(topOut).toContain('G41')
      expect(topOut).toContain('顶层目录不在已登记分层清单：roguelayer')
      expect(topOut).toContain('roguelayer')

      // ④ 删掉清单外顶层目录即绿。
      rmSync(join(dir, 'roguelayer'), { recursive: true, force: true })
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G41 待裁定层已裁定：contracts/ 不再是登记层，清单外顶层目录即红（G41a 机制保留）', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g41-'))
    try {
      mkdirSync(join(dir, 'contracts'), { recursive: true })
      writeFileSync(join(dir, 'contracts', 'limits.ts'), 'export const limit = 1\n')
      const red = runGuard(dir)
      const out = red.stdout + red.stderr
      expect(red.status, out).toBe(1)
      expect(out).toContain('G41')
      expect(out).toContain('顶层目录不在已登记分层清单：contracts')
      // contracts 层已裁定归并 drama 域：不再 observe，直接判红（无豁免）。
      expect(out).not.toContain('G41a')
      // G41a 机制保留：待裁定层的 observe 通道仍在注册表里（当前清单没有待裁定层）。
      expect(runGuardList().advisory.map((rule) => rule.id)).toContain('G41a')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)
  test('handwritten-limit-mirror：手写跨端数值清单即红，改读后端生成物即绿', () => {
    const fixture = runGuard('scripts/fixtures/violations/src')
    const fixtureIds = reportedRuleIds(fixture)
    expect(fixtureIds.has('handwritten-limit-mirror')).toBe(true)
    expect(fixture.stdout + fixture.stderr).toContain('handwritten-limits.ts')

    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-mirror-'))
    const file = join(dir, 'features', 'beta', 'model', 'limits.ts')
    try {
      mkdirSync(dirname(file), { recursive: true })
      // ① 手写一份「键名 → 字面量数值」= 第二份清单 → 红。
      writeFileSync(file, 'export const LIMITS = {\n  maxConcurrency: 16,\n  maxChapterChars: 60000,\n}\n')
      const red = runGuard(dir)
      const redOut = red.stdout + red.stderr
      expect(red.status, redOut).toBe(1)
      expect(reportedRuleIds(red).has('handwritten-limit-mirror')).toBe(true)
      expect(redOut).toContain('maxConcurrency')
      expect(redOut).toContain('drama-limits.json')

      // ② 改成从后端生成物 import + 只做适配 → 不再手写数值 → 该规则不命中（删掉即绿）。
      //    近似形态一并验证不误报：属性读取、从生成物派生的键值、字符串里的键名。
      writeFileSync(
        file,
        [
          "import artifact from './generated/drama-limits.json'",
          '',
          'export const LIMITS = artifact',
          '',
          'export const DERIVED = { maxConcurrency: LIMITS.maxConcurrency }',
          '',
          "export function limitOf(key: 'maxConcurrency'): number {",
          '  return LIMITS[key]',
          '}',
          '',
        ].join('\n'),
      )
      const green = runGuard(dir)
      const greenOut = green.stdout + green.stderr
      expect(reportedRuleIds(green).has('handwritten-limit-mirror')).toBe(false)
      expect(green.status, greenOut).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G9 i18n key：未注册 key 即红，注册 key 即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g9-'))
    const file = join(dir, 'features', 'gamma', 'ui', 'label.ts')
    try {
      mkdirSync(dirname(file), { recursive: true })
      writeFileSync(file, "export function label(): string {\n  return t('no.such.key')\n}\n")
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G9')

      writeFileSync(file, "export function label(): string {\n  return t('canvas.a11y.grid')\n}\n")
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G10 方向：shared 引 features 即红，引 foundation 即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g10-'))
    const file = join(dir, 'shared', 'thing.ts')
    try {
      mkdirSync(dirname(file), { recursive: true })
      writeFileSync(file, "import { alpha } from '@/features/alpha'\n\nexport const thing = alpha\n")
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G10')

      writeFileSync(file, "import { alpha } from '@/foundation/alpha'\n\nexport const thing = alpha\n")
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G11 / G15b / G38 设计系统：缺 dark 档 / 未登记运行时变量 / 未分层基础规则即红，修好即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-styles-'))
    const styles = join(dir, 'styles.css')
    const marker = join(dir, 'features', 'gamma', 'ui', 'marker.tsx')
    try {
      mkdirSync(dirname(marker), { recursive: true })

      // G11：缺 dark 档（颜色 token 只有 light 一套）→ 红。
      writeFileSync(styles, ':root {\n  --bc-fg: #101014;\n}\n')
      const missingDark = runGuardWithStyles(dir, styles)
      expect(missingDark.status, missingDark.stdout + missingDark.stderr).toBe(1)
      expect(missingDark.stdout + missingDark.stderr).toContain('G11')

      // G15b：运行时变量未登记 RUNTIME_STYLE_VARS → 红。
      writeFileSync(styles, ':root {\n  --bc-fg: #101014;\n}\n\n.dark {\n  --bc-fg: #f5f5f7;\n}\n')
      writeFileSync(marker, "export function Marker() {\n  return <div style={{ width: 'var(--vp-missing)' }} />\n}\n")
      const runtimeVar = runGuardWithStyles(dir, styles)
      expect(runtimeVar.status, runtimeVar.stdout + runtimeVar.stderr).toBe(1)
      expect(runtimeVar.stdout + runtimeVar.stderr).toContain('G15b')

      // G38：未分层的元素基础规则声明 color → 红。
      rmSync(marker)
      writeFileSync(
        styles,
        ':root {\n  --bc-fg: #101014;\n}\n\n.dark {\n  --bc-fg: #f5f5f7;\n}\n\nbutton {\n  color: #ff0000;\n}\n',
      )
      const cascade = runGuardWithStyles(dir, styles)
      expect(cascade.status, cascade.stdout + cascade.stderr).toBe(1)
      expect(cascade.stdout + cascade.stderr).toContain('G38')

      // 三处都修好 → 绿。
      writeFileSync(styles, ':root {\n  --bc-fg: #101014;\n}\n\n.dark {\n  --bc-fg: #f5f5f7;\n}\n')
      expect(runGuardWithStyles(dir, styles).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G39 跨 feature 深引用：动态 import / 相对跨 feature 深路径即红，走门面即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g39-'))
    const consumer = join(dir, 'features', 'alpha', 'ui', 'consumer.ts')
    try {
      mkdirSync(dirname(consumer), { recursive: true })
      mkdirSync(join(dir, 'features', 'beta', 'model'), { recursive: true })
      writeFileSync(join(dir, 'features', 'beta', 'model', 'pure.ts'), 'export function pureFn(): number {\n  return 1\n}\n')
      writeFileSync(join(dir, 'features', 'beta', 'index.ts'), "export { pureFn } from './model/pure'\n")

      // 动态别名深路径 → 红。
      writeFileSync(consumer, "export async function load() {\n  return import('@/features/beta/ui/internal')\n}\n")
      const redDynamic = runGuard(dir)
      expect(redDynamic.status, redDynamic.stdout + redDynamic.stderr).toBe(1)
      expect(redDynamic.stdout + redDynamic.stderr).toContain('G39')

      // 相对跨 feature 深路径 → 红。
      writeFileSync(consumer, "import { linkApi } from '../../beta/ui/internal'\n\nexport const value = linkApi\n")
      const redRelative = runGuard(dir)
      expect(redRelative.status, redRelative.stdout + redRelative.stderr).toBe(1)
      expect(redRelative.stdout + redRelative.stderr).toContain('G39')

      // 跨域只经门面 @/features/<x> → 绿。
      writeFileSync(consumer, "import { pureFn } from '@/features/beta'\n\nexport const value = pureFn\n")
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G39 深路径引用：相对形态放宽到任何层深进 feature 内部即红；门面出口与同 feature 内部引用放行', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g39-scope-'))
    const write = (rel: string, content: string) => {
      const target = join(dir, rel)
      mkdirSync(dirname(target), { recursive: true })
      writeFileSync(target, content)
    }
    try {
      // 目标 feature：门面出口 + 内部深路径 + 本地化包。
      write('features/beta/model/pure.ts', 'export function pureFn(): number {\n  return 1\n}\n')
      write('features/beta/index.ts', "export { pureFn } from './model/pure'\n")
      write('features/alpha/model/pure.ts', 'export function pureFn(): number {\n  return 1\n}\n')
      write('features/alpha/index.ts', "export { pureFn } from './model/pure'\n")

      // ① 任何层深进 feature 内部 → 红（相对形态，逐层验）。
      const layers: [string, string][] = [
        ['app/layout/consumer.ts', '../../features/beta/ui/internal'],
        ['shared/device/consumer.ts', '../../features/beta/ui/internal'],
        ['services/api/consumer.ts', '../../features/beta/ui/internal'],
        ['lib/consumer.ts', '../features/beta/ui/internal'],
        ['foundation/device/consumer.ts', '../../features/beta/ui/internal'],
        ['capabilities/assets/consumer.ts', '../../features/beta/ui/internal'],
        ['i18n/consumer.ts', '../features/beta/ui/internal'],
      ]
      for (const [rel, spec] of layers) {
        write(rel, `import { linkApi } from '${spec}'\n\nexport const value = linkApi\n`)
        const result = runGuard(dir)
        expect(result.status, `${rel} → ${spec} 应判红：${result.stdout}${result.stderr}`).toBe(1)
        expect(result.stdout + result.stderr, rel).toContain('G39')
        rmSync(join(dir, rel))
      }

      // ② 动态相对形态同样判红（任何层）。
      write('app/layout/consumer.ts', "export async function load() {\n  return import('../../features/beta/ui/internal')\n}\n")
      const redDynamic = runGuard(dir)
      expect(redDynamic.status, redDynamic.stdout + redDynamic.stderr).toBe(1)
      expect(redDynamic.stdout + redDynamic.stderr).toContain('G39')
      rmSync(join(dir, 'app/layout/consumer.ts'))

      // ③ 同 feature 内部相对深引用 → 绿（域内相对引用是既有惯例）。
      write('features/alpha/ui/consumer.ts', "import { pureFn } from '../model/pure'\n\nexport const value = pureFn\n")
      expect(runGuard(dir).status, '同 feature 内部相对引用不应判红').toBe(0)
      rmSync(join(dir, 'features/alpha/ui/consumer.ts'))

      // ④ feature 门面相对引用 → 绿（门面出口放行）。
      write('app/layout/consumer.ts', "import { pureFn } from '../../features/beta'\n\nexport const value = pureFn\n")
      expect(runGuard(dir).status, 'feature 门面相对引用不应判红').toBe(0)
      rmSync(join(dir, 'app/layout/consumer.ts'))

      // ⑤ 跨 feature 门面相对引用 → 绿。
      write('features/alpha/ui/consumer.ts', "import { pureFn } from '../../beta'\n\nexport const value = pureFn\n")
      expect(runGuard(dir).status, '跨 feature 门面相对引用不应判红').toBe(0)
      rmSync(join(dir, 'features/alpha/ui/consumer.ts'))

      // ⑥ 本地化包：声明生成链内（既有白名单）放行，链外判红。
      write('i18n/generated/registry.ts', "import type messages from '../../features/beta/messages/zh-CN'\n\nexport const value = messages\n")
      expect(runGuard(dir).status, '声明生成链内的本地化包引用不应判红').toBe(0)
      rmSync(join(dir, 'i18n/generated/registry.ts'))
      write('app/layout/consumer.ts', "import type messages from '../../features/beta/messages/zh-CN'\n\nexport const value = messages\n")
      const redMessages = runGuard(dir)
      expect(redMessages.status, redMessages.stdout + redMessages.stderr).toBe(1)
      expect(redMessages.stdout + redMessages.stderr).toContain('G39')
      rmSync(join(dir, 'app/layout/consumer.ts'))
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G40 shared 端口轴：shared 内声明端口 interface 即红，搬回 foundation 只留接线即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g40-'))
    const ports = join(dir, 'shared', 'device', 'ports.ts')
    try {
      mkdirSync(dirname(ports), { recursive: true })
      writeFileSync(ports, 'export interface ClipboardPort {\n  writeText(text: string): Promise<void>\n}\n')
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(red.stdout + red.stderr).toContain('G40')

      // 端口轴真源搬回 foundation/<axis>/ports.ts，shared 只留 React 注入接线 → 绿。
      rmSync(ports)
      writeFileSync(
        join(dir, 'shared', 'device', 'device-context.tsx'),
        [
          "import { createContext, useContext } from 'react'",
          "import type { ClipboardPort } from '@/foundation/device'",
          '',
          'const ClipboardContext = createContext<ClipboardPort | null>(null)',
          '',
          'export function useClipboard(): ClipboardPort {',
          '  const ports = useContext(ClipboardContext)',
          "  if (ports === null) throw new Error('provider missing')",
          '  return ports',
          '}',
          '',
        ].join('\n'),
      )
      expect(runGuard(dir).status).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G43 管理员配置注册表完整性：重复 id / route 模板即红，唯一声明即绿', () => {
    const fixture = runGuard('scripts/fixtures/violations/src')
    const fixtureOut = fixture.stdout + fixture.stderr
    expect(reportedRuleIds(fixture).has('G43')).toBe(true)
    expect(fixtureOut).toContain('管理员配置对象 id 重复')
    expect(fixtureOut).toContain('管理员配置对象 route 模板重复')

    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g43-'))
    const file = join(dir, 'features', 'admin', 'model', 'configs', 'registry.ts')
    try {
      mkdirSync(dirname(file), { recursive: true })
      writeFileSync(
        file,
        [
          'export const ADMIN_CONFIGS = [',
          "  { id: 'alpha', route: '/admin/alpha', titleKey: 'admin.config.alpha.title' },",
          "  { id: 'alpha', route: '/admin/alpha', titleKey: 'admin.config.alpha.title' },",
          ']',
          '',
        ].join('\n'),
      )
      const red = runGuard(dir)
      const redOut = red.stdout + red.stderr
      expect(red.status, redOut).toBe(1)
      expect(reportedRuleIds(red).has('G43')).toBe(true)

      writeFileSync(
        file,
        [
          'export const ADMIN_CONFIGS = [',
          "  { id: 'alpha', route: '/admin/alpha', titleKey: 'admin.config.alpha.title' },",
          "  { id: 'beta', route: '/admin/beta', titleKey: 'admin.config.beta.title' },",
          ']',
          '',
        ].join('\n'),
      )
      const green = runGuard(dir)
      expect(green.status, green.stdout + green.stderr).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G44 管理员策略入口冻结：runtime_policy（已退场）/ 单 json 文本域 / mapperFor 任意 key 分支即红（legacy 已空）', () => {
    const fixture = runGuard('scripts/fixtures/violations/src')
    const fixtureOut = fixture.stdout + fixture.stderr
    expect(reportedRuleIds(fixture).has('G44')).toBe(true)
    expect(fixtureOut).toContain('新增管理员配置条目使用 runtime_policy 聚合键')
    expect(fixtureOut).toContain("单个 kind: 'json' 文本域承载复合策略")
    expect(fixtureOut).toContain('mapperFor 新增策略 key→形状分支：new_hardcoded_scope')

    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g44-'))
    const registry = join(dir, 'features', 'admin', 'model', 'configs', 'registry.ts')
    const ports = join(dir, 'app', 'adapters', 'admin-capability-ports.ts')
    try {
      mkdirSync(dirname(registry), { recursive: true })
      mkdirSync(dirname(ports), { recursive: true })

      const jsonFields = [
        'const PAYLOAD_FIELDS = [',
        "  { key: 'payload', labelKey: 'admin.field.payload', kind: 'json' },",
        ']',
        '',
      ].join('\n')

      writeFileSync(
        registry,
        [
          'export const ADMIN_CONFIGS = [',
          '  {',
          "    id: 'appearance',",
          "    route: '/admin/settings/appearance',",
          "    titleKey: 'admin.config.appearance.title',",
          "    policyKey: 'site_appearance',",
          '  },',
          ']',
          '',
        ].join('\n'),
      )

      // 适配器不再有 key→形状分支（形状元数据已下沉到能力包）：mapperFor 只剩 default 即绿。
      writeFileSync(
        ports,
        [
          'function mapperFor(scope: string) {',
          '  switch (scope) {',
          '    default:',
          '      return PASSTHROUGH_MAPPER',
          '  }',
          '}',
          '',
        ].join('\n'),
      )
      const migrated = runGuard(dir)
      expect(migrated.status, migrated.stdout + migrated.stderr).toBe(0)

      // legacy 清单已清空：原存量 key（site_appearance 等）的分支同样判红。
      writeFileSync(
        ports,
        [
          'function mapperFor(scope: string) {',
          '  switch (scope) {',
          "    case 'site_appearance':",
          '      return APPEARANCE_MAPPER',
          '    default:',
          '      return PASSTHROUGH_MAPPER',
          '  }',
          '}',
          '',
        ].join('\n'),
      )
      const redLegacy = runGuard(dir)
      const redLegacyOut = redLegacy.stdout + redLegacy.stderr
      expect(redLegacy.status, redLegacyOut).toBe(1)
      expect(reportedRuleIds(redLegacy).has('G44')).toBe(true)
      expect(redLegacyOut).toContain('site_appearance')

      // runtime_policy 聚合键已退场：原存量 id 也不在 legacy 里，出现即红。
      writeFileSync(
        registry,
        [
          jsonFields,
          'export const ADMIN_CONFIGS = [',
          '  {',
          "    id: 'runtime-policy',",
          "    route: '/admin/settings/runtime-policy',",
          "    titleKey: 'admin.config.runtime-policy.title',",
          "    policyKey: 'runtime_policy',",
          '    fields: PAYLOAD_FIELDS,',
          '  },',
          ']',
          '',
        ].join('\n'),
      )
      const redPolicy = runGuard(dir)
      expect(redPolicy.status, redPolicy.stdout + redPolicy.stderr).toBe(1)
      expect(reportedRuleIds(redPolicy).has('G44')).toBe(true)

      // 单个 kind: 'json' 文本域承载复合策略即红。
      writeFileSync(
        registry,
        [
          jsonFields,
          'export const ADMIN_CONFIGS = [',
          '  {',
          "    id: 'composite-v2',",
          "    route: '/admin/settings/composite-v2',",
          "    titleKey: 'admin.config.composite-v2.title',",
          '    fields: PAYLOAD_FIELDS,',
          '  },',
          ']',
          '',
        ].join('\n'),
      )
      const redJson = runGuard(dir)
      expect(redJson.status, redJson.stdout + redJson.stderr).toBe(1)
      expect(reportedRuleIds(redJson).has('G44')).toBe(true)

      // 适配器新增 key→形状分支即红（清单外 key 与已迁移 key 同一口径）。
      writeFileSync(
        ports,
        [
          'function mapperFor(scope: string) {',
          '  switch (scope) {',
          "    case 'new_hardcoded_scope':",
          '      return NEW_MAPPER',
          '    default:',
          '      return PASSTHROUGH_MAPPER',
          '  }',
          '}',
          '',
        ].join('\n'),
      )
      const redMapper = runGuard(dir)
      const redMapperOut = redMapper.stdout + redMapper.stderr
      expect(redMapper.status, redMapperOut).toBe(1)
      expect(reportedRuleIds(redMapper).has('G44')).toBe(true)
      expect(redMapperOut).toContain('new_hardcoded_scope')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G47 公告/富文本禁 HTML 裸渲染：innerHTML 赋值 / dangerouslySetInnerHTML 即红，移除即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g47-'))
    const file = join(dir, 'features', 'beta', 'ui', 'raw.tsx')
    try {
      mkdirSync(dirname(file), { recursive: true })
      writeFileSync(
        file,
        [
          'export function RawHtml() {',
          '  return (',
          '    <div',
          '      dangerouslySetInnerHTML={{ __html: \'<span>raw</span>\' }}',
          '      ref={(node) => {',
          '        if (node) node.innerHTML = \'<span>raw</span>\'',
          '      }}',
          '    />',
          '  )',
          '}',
          '',
        ].join('\n'),
      )
      const red = runGuard(dir)
      expect(red.status, red.stdout + red.stderr).toBe(1)
      expect(reportedRuleIds(red).has('G47')).toBe(true)

      writeFileSync(file, 'export function Clean() { return <div>text</div> }\n')
      const green = runGuard(dir)
      expect(green.status, green.stdout + green.stderr).toBe(0)
      expect(reportedRuleIds(green).has('G47')).toBe(false)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G45 列表注册表 filters / 分页档位：越界档位与未消费 filters 观测，合规即消失（advisory）', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g45-'))
    const registry = join(dir, 'features', 'admin', 'model', 'configs', 'registry.ts')
    const list = join(dir, 'features', 'admin', 'ui', 'config-list.tsx')
    try {
      mkdirSync(dirname(registry), { recursive: true })
      mkdirSync(dirname(list), { recursive: true })
      writeFileSync(
        registry,
        [
          'export const ADMIN_CONFIGS = [',
          '  {',
          "    id: 'logs',",
          "    route: '/admin/logs',",
          "    kind: 'list',",
          "    port: 'listLogs',",
          '    defaultPageSize: 30,',
          '    filters: [{ key: \'status\', labelKey: \'admin.column.status\', kind: \'text\' }],',
          '  },',
          ']',
          '',
        ].join('\n'),
      )
      writeFileSync(list, 'export function ConfigList() { return null }\n')
      const observed = runGuard(dir)
      expect(observed.status, observed.stdout + observed.stderr).toBe(0)
      const observedOut = observed.stdout + observed.stderr
      expect(observedOut).toContain('G45')
      expect(observedOut).toContain('30')

      // 合规：档位 20 + config-list 消费 filters 声明 → 观测消失。
      writeFileSync(
        registry,
        [
          'export const ADMIN_CONFIGS = [',
          '  {',
          "    id: 'logs',",
          "    route: '/admin/logs',",
          "    kind: 'list',",
          "    port: 'listLogs',",
          '    defaultPageSize: 20,',
          '    filters: [{ key: \'status\', labelKey: \'admin.column.status\', kind: \'text\' }],',
          '  },',
          ']',
          '',
        ].join('\n'),
      )
      writeFileSync(
        list,
        [
          'export function ConfigList(props: { config: { filters?: unknown[] } }) {',
          '  const declaredFilters = props.config.filters ?? []',
          '  return declaredFilters.length',
          '}',
          '',
        ].join('\n'),
      )
      const clean = runGuard(dir)
      expect(clean.status, clean.stdout + clean.stderr).toBe(0)
      expect(clean.stdout + clean.stderr).not.toContain('G45')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G43 多文件注册表：跨文件重复 id 即红（目录聚合判重）', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g43-multi-id-'))
    const configs = join(dir, 'features', 'admin', 'model', 'configs')
    try {
      mkdirSync(configs, { recursive: true })
      writeFileSync(
        join(configs, 'alpha.ts'),
        ["export const ALPHA_CONFIGS = [", "  { id: 'shared', route: '/admin/alpha', titleKey: 'admin.config.shared.title' },", ']', ''].join('\n'),
      )
      writeFileSync(
        join(configs, 'beta.ts'),
        ["export const BETA_CONFIGS = [", "  { id: 'shared', route: '/admin/beta', titleKey: 'admin.config.shared.title' },", ']', ''].join('\n'),
      )
      const red = runGuard(dir)
      const redOut = red.stdout + red.stderr
      expect(red.status, redOut).toBe(1)
      expect(reportedRuleIds(red).has('G43')).toBe(true)
      expect(redOut).toContain('管理员配置对象 id 重复：shared')
      expect(redOut).toContain('alpha.ts')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 30000)

  test('G43 多文件注册表：跨文件重复 route 模板即红（目录聚合判重）', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g43-multi-route-'))
    const configs = join(dir, 'features', 'admin', 'model', 'configs')
    try {
      mkdirSync(configs, { recursive: true })
      writeFileSync(
        join(configs, 'alpha.ts'),
        ["export const ALPHA_CONFIGS = [", "  { id: 'alpha', route: '/admin/shared', titleKey: 'admin.config.alpha.title' },", ']', ''].join('\n'),
      )
      writeFileSync(
        join(configs, 'beta.ts'),
        ["export const BETA_CONFIGS = [", "  { id: 'beta', route: '/admin/shared', titleKey: 'admin.config.beta.title' },", ']', ''].join('\n'),
      )
      const red = runGuard(dir)
      const redOut = red.stdout + red.stderr
      expect(red.status, redOut).toBe(1)
      expect(reportedRuleIds(red).has('G43')).toBe(true)
      expect(redOut).toContain('管理员配置对象 route 模板重复：/admin/shared')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 30000)

  test('G43 多文件注册表：registry.ts 只做数组展开且各域文件为对象字面量数组即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g43-multi-green-'))
    const configs = join(dir, 'features', 'admin', 'model', 'configs')
    try {
      mkdirSync(configs, { recursive: true })
      writeFileSync(
        join(configs, 'alpha.ts'),
        [
          'export const ALPHA_CONFIGS = [',
          '  {',
          "    id: 'alpha',",
          "    route: '/admin/alpha',",
          "    titleKey: 'admin.config.alpha.title',",
          '  },',
          ']',
          '',
        ].join('\n'),
      )
      writeFileSync(
        join(configs, 'beta.ts'),
        [
          'export const BETA_CONFIGS = [',
          '  {',
          "    id: 'beta',",
          "    route: '/admin/beta',",
          "    titleKey: 'admin.config.beta.title',",
          '  },',
          ']',
          '',
        ].join('\n'),
      )
      writeFileSync(
        join(configs, 'registry.ts'),
        [
          "import { ALPHA_CONFIGS } from './alpha'",
          "import { BETA_CONFIGS } from './beta'",
          '',
          'export const ADMIN_CONFIGS = [...ALPHA_CONFIGS, ...BETA_CONFIGS]',
          '',
        ].join('\n'),
      )
      const green = runGuard(dir)
      expect(green.status, green.stdout + green.stderr).toBe(0)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 30000)

  test('G43 fail-closed：ADMIN_CONFIGS 为数组展开但目录聚合 0 条即红（注册表形状不可静态识别）', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g43-failclosed-'))
    const configs = join(dir, 'features', 'admin', 'model', 'configs')
    try {
      mkdirSync(configs, { recursive: true })
      writeFileSync(join(configs, 'alpha.ts'), "export const ALPHA = createAlphaConfigs('alpha')\n")
      writeFileSync(join(configs, 'beta.ts'), "export const BETA = createBetaConfigs('beta')\n")
      writeFileSync(
        join(configs, 'registry.ts'),
        [
          "import { ALPHA } from './alpha'",
          "import { BETA } from './beta'",
          '',
          'export const ADMIN_CONFIGS = [...ALPHA, ...BETA]',
          '',
        ].join('\n'),
      )
      const red = runGuard(dir)
      const redOut = red.stdout + red.stderr
      expect(red.status, redOut).toBe(1)
      expect(reportedRuleIds(red).has('G43')).toBe(true)
      expect(redOut).toContain('注册表形状不可静态识别：ADMIN_CONFIGS 必须由对象字面量数组装配')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 30000)

  test('G43 形状判据：只有分组元数据数组（GROUPS，无 kind / titleKey）不计入条目，fail-closed 仍判红', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g43-groups-'))
    const configs = join(dir, 'features', 'admin', 'model', 'configs')
    try {
      mkdirSync(configs, { recursive: true })
      // 分组元数据：有 id 但无 kind / titleKey，不是配置条目（计入就会把 fail-closed 填满而失效）。
      writeFileSync(
        join(configs, 'groups.ts'),
        [
          'export const GROUPS = [',
          "  { id: 'A', labelKey: 'admin.group.users', descriptionKey: 'admin.group.users.desc' },",
          "  { id: 'M', labelKey: 'admin.group.mail', descriptionKey: 'admin.group.mail.desc' },",
          '] as const',
          '',
        ].join('\n'),
      )
      // 零个真实配置条目文件，registry.ts 只做数组展开。
      writeFileSync(
        join(configs, 'registry.ts'),
        ["import { GROUPS } from './groups'", '', 'export const ADMIN_CONFIGS = [...GROUPS]', ''].join('\n'),
      )
      const red = runGuard(dir)
      const redOut = red.stdout + red.stderr
      expect(red.status, redOut).toBe(1)
      expect(reportedRuleIds(red).has('G43')).toBe(true)
      expect(redOut).toContain('注册表形状不可静态识别：ADMIN_CONFIGS 必须由对象字面量数组装配')
      // 分组 id 不得进入条目判重域。
      expect(redOut).not.toContain('id 重复：A')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 30000)

  test('G46 表单 dirty 纪律：未落地 dirty 声明跳过；出现声明后缺导出 / 凭证排除即观测（advisory）', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g46-'))
    const form = join(dir, 'features', 'admin', 'ui', 'config-form.tsx')
    try {
      mkdirSync(dirname(form), { recursive: true })
      // 未出现 dirty 声明：规则跳过，不算观测。
      writeFileSync(form, 'export function ConfigForm() { return null }\n')
      const skipped = runGuard(dir)
      expect(skipped.status, skipped.stdout + skipped.stderr).toBe(0)
      expect(skipped.stdout + skipped.stderr).not.toContain('G46')

      // dirty 已声明，但未导出 dirty 判定 / 未挂 useBlocker，且比较未排除 password 字段。
      writeFileSync(
        form,
        [
          'export function ConfigForm() {',
          '  const dirty = false',
          '  return dirty',
          '}',
          '',
        ].join('\n'),
      )
      const observed = runGuard(dir)
      expect(observed.status, observed.stdout + observed.stderr).toBe(0)
      expect(observed.stdout + observed.stderr).toContain('G46')

      // 合规：离开拦截 hook 调用证据 + 比较函数排除 password 字段 + clean 时保存禁用 → 观测消失。
      writeFileSync(
        form,
        [
          'export function ConfigForm() {',
          '  const dirty = false',
          '  const guard = useLeaveGuard(() => !dirty)',
          "  const isPassword = (field: { kind: string }) => field.kind === 'password'",
          '  return guard ?? isPassword ?? !dirty',
          '}',
          '',
        ].join('\n'),
      )
      const clean = runGuard(dir)
      expect(clean.status, clean.stdout + clean.stderr).toBe(0)
      expect(clean.stdout + clean.stderr).not.toContain('G46')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G52 G53 工作区声明完整性：三条工作区覆盖全部内嵌配置即绿，workspaces.ts 不被 G43 误吞（id settings 不计重复）', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g52-green-'))
    try {
      writeAdminWorkspaceFixture(join(dir, 'features', 'admin', 'model', 'configs'), ADMIN_WORKSPACES_GREEN)
      const green = runGuard(dir)
      const out = green.stdout + green.stderr
      expect(green.status, out).toBe(0)
      expect(reportedRuleIds(green).has('G52')).toBe(false)
      expect(reportedRuleIds(green).has('G53')).toBe(false)
      // WorkspaceDecl 元素只有 id（如 settings）而无 kind / titleKey，不得被 G43 条目聚合吞入。
      expect(reportedRuleIds(green).has('G43')).toBe(false)
      expect(out).not.toContain('管理员配置对象 id 重复')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 30000)

  test('G53 唯一挂载：同一 configId 在两个工作区重复挂载即红', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g53-dup-'))
    const workspaces = ADMIN_WORKSPACES_GREEN.replace(
      "    members: [{ configId: 'payment-channels' }, { configId: 'payments' }],",
      "    members: [{ configId: 'payment-channels' }, { configId: 'appearance' }, { configId: 'payments' }],",
    )
    try {
      writeAdminWorkspaceFixture(join(dir, 'features', 'admin', 'model', 'configs'), workspaces)
      const red = runGuard(dir)
      const out = red.stdout + red.stderr
      expect(red.status, out).toBe(1)
      expect(reportedRuleIds(red).has('G53')).toBe(true)
      expect(out).toContain('重复挂载')
      expect(out).toContain('appearance')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 30000)

  test('G53 无孤儿：无 route 配置未被任何工作区声明即红（删一行声明 = 配置静默不可达）', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g53-orphan-'))
    const workspaces = ADMIN_WORKSPACES_GREEN.replace("      { configId: 'access', sectionKey: 'appearance' },\n", '')
    try {
      writeAdminWorkspaceFixture(join(dir, 'features', 'admin', 'model', 'configs'), workspaces)
      const red = runGuard(dir)
      const out = red.stdout + red.stderr
      expect(red.status, out).toBe(1)
      expect(reportedRuleIds(red).has('G53')).toBe(true)
      expect(out).toContain('无 route 配置未归属任何工作区：access')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 30000)

  test('G53 fail-closed：workspaces.ts 缺失但存在无 route 配置即红（工作区声明缺失或形状不可静态识别）', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g53-missing-'))
    try {
      writeAdminWorkspaceFixture(join(dir, 'features', 'admin', 'model', 'configs'), null)
      const red = runGuard(dir)
      const out = red.stdout + red.stderr
      expect(red.status, out).toBe(1)
      expect(reportedRuleIds(red).has('G53')).toBe(true)
      expect(out).toContain('工作区声明缺失或形状不可静态识别')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 30000)

  test('G52 引用完整性：hostConfigId 不存在或该条无 route 即红', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g52-host-'))
    const configsDir = join(dir, 'features', 'admin', 'model', 'configs')
    try {
      const missingHost = ADMIN_WORKSPACES_GREEN.replace("    hostConfigId: 'payments',", "    hostConfigId: 'ghost-host',")
      writeAdminWorkspaceFixture(configsDir, missingHost)
      const redMissing = runGuard(dir)
      const missingOut = redMissing.stdout + redMissing.stderr
      expect(redMissing.status, missingOut).toBe(1)
      expect(reportedRuleIds(redMissing).has('G52')).toBe(true)
      expect(missingOut).toContain('hostConfigId 不在 ADMIN_CONFIGS')

      const routeLessHost = ADMIN_WORKSPACES_GREEN.replace("    hostConfigId: 'payments',", "    hostConfigId: 'appearance',")
      writeAdminWorkspaceFixture(configsDir, routeLessHost)
      const redRoute = runGuard(dir)
      const routeOut = redRoute.stdout + redRoute.stderr
      expect(redRoute.status, routeOut).toBe(1)
      expect(reportedRuleIds(redRoute).has('G52')).toBe(true)
      expect(routeOut).toContain('hostConfigId 无 route')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 30000)

  test('G52 引用完整性：成员 configId 不在注册表即红', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g52-member-'))
    const workspaces = ADMIN_WORKSPACES_GREEN.replace(
      "    members: [{ configId: 'payment-channels' }, { configId: 'payments' }],",
      "    members: [{ configId: 'ghost-pane' }, { configId: 'payments' }],",
    )
    try {
      writeAdminWorkspaceFixture(join(dir, 'features', 'admin', 'model', 'configs'), workspaces)
      const red = runGuard(dir)
      const out = red.stdout + red.stderr
      expect(red.status, out).toBe(1)
      expect(reportedRuleIds(red).has('G52')).toBe(true)
      expect(out).toContain('引用不存在的配置 id：ghost-pane')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 30000)

  test('G54 视图清单只能来自声明：ui 层全为已知配置 id 的联合类型 / 字面量数组 / 非函数值对象键集即红', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g54-hard-'))
    const ui = join(dir, 'features', 'admin', 'ui', 'setting-tabs.ts')
    try {
      writeAdminWorkspaceFixture(join(dir, 'features', 'admin', 'model', 'configs'), ADMIN_WORKSPACES_GREEN)
      mkdirSync(dirname(ui), { recursive: true })

      // 1) 联合类型成员全是已知配置 id → 红（视图清单应来自 configs/workspaces.ts）。
      writeFileSync(ui, ['export type SettingId =', "  | 'appearance'", "  | 'access'", ''].join('\n'))
      const unionRed = runGuard(dir)
      const unionOut = unionRed.stdout + unionRed.stderr
      expect(unionRed.status, unionOut).toBe(1)
      expect(reportedRuleIds(unionRed).has('G54')).toBe(true)
      expect(unionOut).toContain('configs/workspaces.ts')

      // 2) 字符串字面量数组元素全是已知配置 id → 红。
      writeFileSync(ui, "export const SETTING_TABS = ['appearance', 'access']\n")
      const arrayRed = runGuard(dir)
      const arrayOut = arrayRed.stdout + arrayRed.stderr
      expect(arrayRed.status, arrayOut).toBe(1)
      expect(reportedRuleIds(arrayRed).has('G54')).toBe(true)
      expect(arrayOut).toContain('SETTING_TABS')

      // 3) 键全是已知配置 id、值是组件 / 函数的渲染分派表 → 绿（不是视图清单，合法装配）。
      writeFileSync(
        ui,
        [
          "import type { ReactNode } from 'react'",
          'declare function AppearancePane(): ReactNode',
          'declare function AccessPane(): ReactNode',
          'export const PANE_BY_ID: Record<string, () => ReactNode> = {',
          '  appearance: AppearancePane,',
          "  'access': () => null,",
          '}',
          '',
        ].join('\n'),
      )
      const dispatchGreen = runGuard(dir)
      expect(dispatchGreen.status, dispatchGreen.stdout + dispatchGreen.stderr).toBe(0)
      expect(reportedRuleIds(dispatchGreen).has('G54')).toBe(false)

      // 3b) 键全是已知配置 id、值是字符串文案（key→文案表）→ 红（值不是函数 / 组件）。
      writeFileSync(
        ui,
        [
          'export const PANE_LABELS: Record<string, string> = {',
          "  appearance: 'admin.config.appearance.title',",
          "  access: 'admin.config.access.title',",
          '}',
          '',
        ].join('\n'),
      )
      const labelRed = runGuard(dir)
      const labelOut = labelRed.stdout + labelRed.stderr
      expect(labelRed.status, labelOut).toBe(1)
      expect(reportedRuleIds(labelRed).has('G54')).toBe(true)
      expect(labelOut).toContain('PANE_LABELS')

      // 4) 正常声明派生形态：从 WORKSPACES 遍历取视图键，无字面量清单 → 绿。
      writeFileSync(
        ui,
        [
          'declare const WORKSPACES: readonly { id: string; members: readonly Record<string, string>[] }[]',
          "const settings = WORKSPACES.find((workspace) => workspace.id === 'settings')",
          'export const VIEW_IDS = (settings?.members ?? []).map((member) => member.configId ?? member.paneKey)',
          '',
        ].join('\n'),
      )
      const derivedGreen = runGuard(dir)
      expect(derivedGreen.status, derivedGreen.stdout + derivedGreen.stderr).toBe(0)
      expect(reportedRuleIds(derivedGreen).has('G54')).toBe(false)

      // 非配置 id 的联合类型 / 字面量数组不受影响（只判与聚合配置 id 集合完全重合的清单）。
      writeFileSync(ui, ["export type Kind = 'alpha' | 'beta'", "export const TABS = ['alpha', 'beta']", ''].join('\n'))
      const otherGreen = runGuard(dir)
      expect(otherGreen.status, otherGreen.stdout + otherGreen.stderr).toBe(0)
      expect(reportedRuleIds(otherGreen).has('G54')).toBe(false)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 60000)

  test('G55 字面量引用可解析：ui 引用未挂载的无 route 配置即红，引用有 route / 已挂载 id 即绿', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g55-'))
    const configsDir = join(dir, 'features', 'admin', 'model', 'configs')
    const ui = join(dir, 'features', 'admin', 'ui', 'view-tabs.ts')
    try {
      mkdirSync(dirname(ui), { recursive: true })
      writeAdminWorkspaceFixture(configsDir, ADMIN_WORKSPACES_GREEN)
      // 单条字面量引用（不是视图清单）：列表形态会同时触发 G54 硬判，故 G55 绿例用单条引用。
      writeFileSync(ui, "export const VIEW_TAB = 'payments'\n")
      const green = runGuard(dir)
      expect(green.status, green.stdout + green.stderr).toBe(0)
      expect(reportedRuleIds(green).has('G55')).toBe(false)

      // 新增一条无 route 配置但不在任何工作区声明 → G55（同时 G53 孤儿）判红。
      const withUnmounted = ADMIN_WORKSPACE_CONFIGS.replace(
        "  { id: 'access', kind: 'form', titleKey: 'admin.config.access.title' },",
        "  { id: 'access', kind: 'form', titleKey: 'admin.config.access.title' },\n  { id: 'unmounted-pane', kind: 'form', titleKey: 'admin.config.unmounted.title' },",
      )
      writeAdminWorkspaceFixture(configsDir, ADMIN_WORKSPACES_GREEN, withUnmounted)
      writeFileSync(ui, "export const VIEW_TABS = ['unmounted-pane']\n")
      const red = runGuard(dir)
      const out = red.stdout + red.stderr
      expect(red.status, out).toBe(1)
      expect(reportedRuleIds(red).has('G55')).toBe(true)
      expect(out).toContain('配置 id 字面量无工作区归属：unmounted-pane')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 30000)

  test('元测试：每条硬判规则都有夹具覆盖（新增硬判规则缺夹具即红）', () => {
    const listed = runGuardList()
    const hardIds = listed.hard.map((rule) => rule.id)
    expect(hardIds.length).toBeGreaterThan(0)

    const fixtureIds = reportedRuleIds(runGuard('scripts/fixtures/violations/src'))
    const titleIds = ruleIdsFromTestTitles(hardIds)
    const uncovered = hardIds.filter((id) => !fixtureIds.has(id) && !titleIds.has(id))
    expect(uncovered, `未覆盖的硬判规则（需补夹具或用例）：${uncovered.join(', ')}`).toEqual([])

    // 反向检查：夹具报出的规则 id 必须已登记，避免规则清单与实现漂移。
    const unregistered = [...fixtureIds].filter((id) => !hardIds.includes(id))
    expect(unregistered, `夹具报出未登记的规则 id：${unregistered.join(', ')}`).toEqual([])
  }, 15000)

  test('G48 生产文件行数观测：超长手写文件命中，生成物 / 测试 / spec 不命中，且不判红', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-size-'))
    const big = join(dir, 'features', 'alpha', 'ui', 'big-panel.tsx')
    const generated = join(dir, 'features', 'alpha', 'model', 'generated', 'registry.ts')
    const testFile = join(dir, 'features', 'alpha', 'ui', 'big-panel.test.ts')
    try {
      mkdirSync(dirname(big), { recursive: true })
      mkdirSync(dirname(generated), { recursive: true })
      mkdirSync(dirname(testFile), { recursive: true })
      writeFileSync(big, placeholderLines(801))
      writeFileSync(generated, placeholderLines(801))
      writeFileSync(testFile, placeholderLines(801))

      const result = runGuard(dir)
      const output = result.stdout + result.stderr
      expect(result.status, output).toBe(0)

      const g48 = observeLines(output, 'G48')
      expect(g48.some((line) => line.includes('big-panel.tsx') && line.includes('801'))).toBe(true)
      // 生成物镜像与测试夹具不进 G48 观测。
      expect(g48.some((line) => line.includes('generated/registry.ts'))).toBe(false)
      expect(g48.some((line) => line.includes('big-panel.test.ts'))).toBe(false)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G48 仓库脚本观测：超长脚本命中（scripts/guard.mjs），测试脚本不命中', () => {
    const result = runGuard()
    const output = result.stdout + result.stderr
    expect(result.status, output).toBe(0)
    const g48 = observeLines(output, 'G48')
    expect(g48.some((line) => line.includes('scripts/guard.mjs'))).toBe(true)
    expect(g48.some((line) => line.includes('guard.test.ts'))).toBe(false)
  }, 15000)

  test('G49 AGENTS.md 体积观测：超 20KB 字节即报告，未超线静默', () => {
    const big = join(tmpdir(), 'bashcanvas-agents-big.md')
    const clean = join(tmpdir(), 'bashcanvas-agents-clean.md')
    try {
      writeFileSync(big, '# summary\n' + 'x'.repeat(20480))
      writeFileSync(clean, '# design summary\n')
      const bigOut = runGuardEnv(undefined, { GUARD_AGENTS_MD: big })
      expect(bigOut.status, bigOut.stdout + bigOut.stderr).toBe(0)
      expect(observeLines(bigOut.stdout + bigOut.stderr, 'G49').some((line) => line.includes('字节'))).toBe(true)

      const cleanOut = runGuardEnv(undefined, { GUARD_AGENTS_MD: clean })
      expect(cleanOut.status, cleanOut.stdout + cleanOut.stderr).toBe(0)
      expect(observeLines(cleanOut.stdout + cleanOut.stderr, 'G49')).toEqual([])
    } finally {
      rmSync(big, { force: true })
      rmSync(clean, { force: true })
    }
  }, 15000)

  test('G49 历史标记观测：40 位提交哈希与「旧·病灶」残留按行报告，缺失文件静默', () => {
    const hash = '0123456789abcdef0123456789abcdef01234567'
    const cases = ['hash', 'legacy'] as const
    const dirs = new Map<string, string>()
    const files = new Map<string, string>()
    for (const name of cases) {
      const dir = mkdtempSync(join(tmpdir(), `bashcanvas-g49-${name}-`))
      dirs.set(name, dir)
      files.set(name, join(dir, 'AGENTS.md'))
    }
    const missing = join(dirs.get('hash')!, 'does-not-exist.md')
    try {
      writeFileSync(files.get('hash')!, `# summary\nsee commit ${hash} above\n`)
      writeFileSync(files.get('legacy')!, '# summary\n【旧·病灶】historical snapshot\n')

      const hashOut = runGuardEnv(dirs.get('hash')!, { GUARD_AGENTS_MD: files.get('hash')! })
      expect(hashOut.status, hashOut.stdout + hashOut.stderr).toBe(0)
      const hashNotes = observeLines(hashOut.stdout + hashOut.stderr, 'G49')
      expect(hashNotes.some((line) => line.includes(hash))).toBe(true)

      const legacyOut = runGuardEnv(dirs.get('legacy')!, { GUARD_AGENTS_MD: files.get('legacy')! })
      expect(legacyOut.status, legacyOut.stdout + legacyOut.stderr).toBe(0)
      expect(observeLines(legacyOut.stdout + legacyOut.stderr, 'G49').some((line) => line.includes('旧·病灶'))).toBe(true)

      const missingOut = runGuardEnv(dirs.get('hash')!, { GUARD_AGENTS_MD: missing })
      expect(missingOut.status, missingOut.stdout + missingOut.stderr).toBe(0)
      expect(observeLines(missingOut.stdout + missingOut.stderr, 'G49')).toEqual([])
    } finally {
      for (const dir of dirs.values()) rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G50 契约形状观测：本地 classify / 手写 contracts.ts 命中，收敛后消失（advisory）', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g50-'))
    const adapter = join(dir, 'capabilities', 'foo', 'adapter.ts')
    const contracts = join(dir, 'capabilities', 'foo', 'contracts.ts')
    try {
      mkdirSync(dirname(adapter), { recursive: true })
      writeFileSync(adapter, 'function classify(code: number) { return code }\nexport { classify }\n')
      writeFileSync(contracts, 'export interface FooWire { foo_bar: string }\n')
      const hit = runGuard(dir)
      expect(hit.status, hit.stdout + hit.stderr).toBe(0)
      const hitOut = hit.stdout + hit.stderr
      expect(observeLines(hitOut, 'G50').some((line) => line.includes('classify/readErrorBody'))).toBe(true)
      expect(observeLines(hitOut, 'G50').some((line) => line.includes('Code generated'))).toBe(true)

      // 合规：adapter 不再本地定义错误分类，contracts.ts 带生成标记 → 观测消失。
      writeFileSync(adapter, 'export function createFooAdapter() { return {} }\n')
      writeFileSync(contracts, '// Code generated by declgen; DO NOT EDIT.\nexport interface FooWire { foo_bar: string }\n')
      const clean = runGuard(dir)
      expect(clean.status, clean.stdout + clean.stderr).toBe(0)
      expect(observeLines(clean.stdout + clean.stderr, 'G50')).toEqual([])
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G50 生成物转发观测：生成物缺标记 / 手写同名重复类型命中，转发生成物后消失（advisory）', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g50-gen-'))
    const contracts = join(dir, 'capabilities', 'foo', 'contracts.ts')
    const generated = join(dir, 'capabilities', 'foo', 'generated', 'contracts.ts')
    try {
      mkdirSync(dirname(contracts), { recursive: true })
      mkdirSync(dirname(generated), { recursive: true })

      // 1) 生成物缺 Code generated 标记 → observe；手写 contracts.ts 已转发生成物，不再因缺标记告警。
      writeFileSync(generated, 'export interface Entry { id: string }\n')
      writeFileSync(
        contracts,
        "export type { Entry as AuditEntryWire } from './generated/contracts'\nexport interface AuditEntry { id: string }\n",
      )
      let hit = runGuard(dir)
      expect(hit.status, hit.stdout + hit.stderr).toBe(0)
      let hitOut = hit.stdout + hit.stderr
      expect(
        observeLines(hitOut, 'G50').some((line) => line.includes('generated/contracts.ts') && line.includes('Code generated')),
      ).toBe(true)

      // 生成物补标记 → 生成物标记观测消失。
      writeFileSync(generated, '// Code generated by tsdeclgen; DO NOT EDIT.\nexport interface Entry { id: string }\n')
      hit = runGuard(dir)
      expect(hit.status, hit.stdout + hit.stderr).toBe(0)
      hitOut = hit.stdout + hit.stderr
      expect(observeLines(hitOut, 'G50').some((line) => line.includes('Code generated'))).toBe(false)

      // 2) 手写 contracts.ts 与生成物同名声明 → observe「同名重复类型」。
      writeFileSync(contracts, 'export interface Entry { id: string }\nexport interface AuditEntry { id: string }\n')
      hit = runGuard(dir)
      expect(hit.status, hit.stdout + hit.stderr).toBe(0)
      hitOut = hit.stdout + hit.stderr
      expect(observeLines(hitOut, 'G50').some((line) => line.includes('Entry') && line.includes('同名'))).toBe(true)

      // 3) 同级生成物存在，但 contracts 既不转发也不重名 → observe「未从生成物转发」。
      writeFileSync(contracts, 'export interface AuditEntry { id: string }\n')
      hit = runGuard(dir)
      expect(hit.status, hit.stdout + hit.stderr).toBe(0)
      hitOut = hit.stdout + hit.stderr
      expect(
        observeLines(hitOut, 'G50').some((line) => line.includes('generated/contracts') && line.includes('转发')),
      ).toBe(true)

      // 4) 改为转发生成物 + 保留投影类型 → G50 观测消失。
      writeFileSync(
        contracts,
        "export type { Entry as AuditEntryWire } from './generated/contracts'\nexport interface AuditEntry { id: string }\n",
      )
      const clean = runGuard(dir)
      expect(clean.status, clean.stdout + clean.stderr).toBe(0)
      expect(observeLines(clean.stdout + clean.stderr, 'G50')).toEqual([])
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)

  test('G50 装配层手写 Admin*View 字段清单观测：interface 手抄命中，派生类型后消失（advisory）', () => {
    const dir = mkdtempSync(join(tmpdir(), 'bashcanvas-g50-admin-view-'))
    const adminPorts = join(dir, 'app', 'adapters', 'admin-capability-ports.ts')
    try {
      mkdirSync(dirname(adminPorts), { recursive: true })
      writeFileSync(adminPorts, 'export interface AdminPromoterView { id: string }\n')
      const hit = runGuard(dir)
      expect(hit.status, hit.stdout + hit.stderr).toBe(0)
      const hitLines = observeLines(hit.stdout + hit.stderr, 'G50')
      expect(hitLines.some((line) => line.includes('Admin*View') && line.includes('AdminPromoterView'))).toBe(true)

      // 合规：视图形状从端口签名 / 生成物派生（Pick），词法上不再出现 interface 声明 → 观测消失。
      writeFileSync(adminPorts, 'export type AdminPromoterView = Pick<SomePort, "id">\n')
      const clean = runGuard(dir)
      expect(clean.status, clean.stdout + clean.stderr).toBe(0)
      const cleanLines = observeLines(clean.stdout + clean.stderr, 'G50')
      expect(cleanLines.some((line) => line.includes('Admin*View'))).toBe(false)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  }, 15000)
})
