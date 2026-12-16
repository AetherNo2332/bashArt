import { describe, expect, test } from 'bun:test'
import { spawnSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const webRoot = join(import.meta.dir, '..')

function runGuard(root?: string) {
  const args = ['scripts/guard.mjs']
  if (root) args.push('--root', root)
  return spawnSync('node', args, {
    cwd: webRoot,
    encoding: 'utf8',
  })
}

describe('架构守卫', () => {
  test('真实源码零违规', () => {
    const result = runGuard()
    expect(result.status, result.stdout + result.stderr).toBe(0)
    expect(result.stdout).toContain('[guard]')
  })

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
      'declaration-mirror',
      'no-hardcoded-type',
    ]) {
      expect(output, `${rule} should be reported`).toContain(rule)
    }
  })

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
  })

  test('declaration-mirror：手写字段清单即红，改 import 生成物即绿', () => {
    const fixture = runGuard('scripts/fixtures/violations/src')
    const output = fixture.stdout + fixture.stderr
    expect(output).toContain('declaration-mirror')
    expect(output).toContain('field-declarations.ts')
    // 真实源码里 field-declarations.ts 是适配器，不得被这条规则命中
    const real = runGuard()
    expect(real.status, real.stdout + real.stderr).toBe(0)
    expect(real.stdout + real.stderr).not.toContain('declaration-mirror')
  })

  test('declaration-mirror（控件/标签侧）：按字段名分派与 key→文案表即红', () => {
    const fixture = runGuard('scripts/fixtures/violations/src')
    const output = fixture.stdout + fixture.stderr
    expect(output).toContain('bad-field-dispatch.ts')
    expect(output).toContain('bad-field-labels.ts')
    expect(output).toContain('不许前端二次判断字段名')

    // 真实源码：面板/表单只按 control 分派、标签走 canvas.field.<key> → 不命中。
    const real = runGuard()
    const realOutput = real.stdout + real.stderr
    expect(real.status, realOutput).toBe(0)
    expect(realOutput).not.toContain('二次判断字段名')
  })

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
  })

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
      ['api 层成套业务编排', 'orchestration.ts'],
      ['页面装配文件夹带业务规则', 'beta-page.tsx'],
      ['个取数入口', 'two-entries.tsx'],
    ]
    for (const [label, file] of pairs) {
      expect(output, `${label} @ ${file}`).toContain(label)
      expect(output, `${label} @ ${file}`).toContain(file)
    }
  })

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
  })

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
  })
})