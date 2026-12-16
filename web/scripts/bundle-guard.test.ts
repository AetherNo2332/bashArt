import { describe, expect, test } from 'bun:test'
import { spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const webRoot = join(import.meta.dir, '..')

// 最小合法 manifest + sidecar：入口壳、vendor、canvas 业务 chunk 各就各位。
const goodManifest = {
  'index.html': {
    file: 'assets/index-AAA.js',
    name: 'index',
    src: 'index.html',
    isEntry: true,
    imports: ['_vendor-react.js'],
    dynamicImports: ['src/app/mount.tsx'],
  },
  '_vendor-react.js': {
    file: 'assets/vendor-react-VVV.js',
    name: 'vendor-react',
    imports: ['_rolldown-runtime.js'],
  },
  '_rolldown-runtime.js': { file: 'assets/rolldown-runtime-RRR.js', name: 'rolldown-runtime' },
  'src/app/mount.tsx': {
    file: 'assets/mount-MMM.js',
    name: 'mount',
    src: 'src/app/mount.tsx',
    isDynamicEntry: true,
    imports: ['_vendor-react.js'],
    dynamicImports: ['src/features/canvas/index.ts'],
  },
  'src/features/canvas/index.ts': {
    file: 'assets/canvas-CCC.js',
    name: 'canvas',
    src: 'src/features/canvas/index.ts',
    isDynamicEntry: true,
    imports: ['src/app/mount.tsx', '_vendor-react.js'],
  },
}

const goodSidecar = {
  'assets/index-AAA.js': [
    '\0vite/preload-helper.js',
    'src/styles.css',
    'src/i18n/index.ts',
    'src/main.tsx',
    'index.html',
  ],
  'assets/vendor-react-VVV.js': [
    'node_modules/react/index.js',
    'node_modules/react-dom/client.js',
    'node_modules/scheduler/index.js',
  ],
  'assets/rolldown-runtime-RRR.js': ['\0rolldown-runtime'],
  'assets/mount-MMM.js': ['src/app/mount.tsx', 'src/app/router.tsx', 'src/i18n/react.ts'],
  'assets/canvas-CCC.js': [
    'src/features/canvas/index.ts',
    'src/features/canvas/model/store.ts',
    'src/features/canvas/ui/canvas-page.tsx',
    'node_modules/zustand/index.js',
  ],
}

function runFixture(mutate?: (manifest: Record<string, any>, sidecar: Record<string, string[]>) => void) {
  const dir = mkdtempSync(join(tmpdir(), 'bundle-guard-'))
  try {
    const manifest = JSON.parse(JSON.stringify(goodManifest))
    const sidecar = JSON.parse(JSON.stringify(goodSidecar))
    mutate?.(manifest, sidecar)
    writeFileSync(join(dir, 'manifest.json'), JSON.stringify(manifest))
    writeFileSync(join(dir, 'bundle-modules.json'), JSON.stringify(sidecar))
    return spawnSync('node', ['scripts/bundle-guard.mjs', '--manifest', join(dir, 'manifest.json')], {
      cwd: webRoot,
      encoding: 'utf8',
    })
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

function runReal() {
  return spawnSync('node', ['scripts/bundle-guard.mjs'], { cwd: webRoot, encoding: 'utf8' })
}

describe('bundle 归属守卫', () => {
  test('真实产物零违规', () => {
    const result = runReal()
    expect(result.status, result.stdout + result.stderr).toBe(0)
    expect(result.stdout).toContain('[bundle]')
    expect(result.stdout).toContain('B1/B2/B3 全部通过')
  })

  test('归属正确的 manifest → 绿', () => {
    const result = runFixture()
    expect(result.status, result.stdout + result.stderr).toBe(0)
  })

  test('B1：canvas chunk 混入别域内部模块 → 红', () => {
    const result = runFixture((_m, sidecar) => {
      sidecar['assets/canvas-CCC.js'].push('src/features/beta/model/secret.ts')
    })
    expect(result.status).toBe(1)
    const output = result.stdout + result.stderr
    expect(output).toContain('[B1]')
    expect(output).toContain('src/features/beta/model/secret.ts')
  })

  test('B2：vendor-react 混入 src/ 业务模块 → 红', () => {
    const result = runFixture((_m, sidecar) => {
      sidecar['assets/vendor-react-VVV.js'].push('src/features/canvas/model/store.ts')
    })
    expect(result.status).toBe(1)
    const output = result.stdout + result.stderr
    expect(output).toContain('[B2]')
    expect(output).toContain('src/features/canvas/model/store.ts')
  })

  test('B3：入口静态闭环混入 features 实现模块 → 红', () => {
    const result = runFixture((_m, sidecar) => {
      sidecar['assets/index-AAA.js'].push('src/features/canvas/ui/canvas-page.tsx')
    })
    expect(result.status).toBe(1)
    const output = result.stdout + result.stderr
    expect(output).toContain('[B3]')
    expect(output).toContain('src/features/canvas/ui/canvas-page.tsx')
  })

  test('B3 允许 i18n 门与门面：入口含 messages / index.ts → 绿', () => {
    const result = runFixture((_m, sidecar) => {
      sidecar['assets/index-AAA.js'].push(
        'src/features/canvas/messages/en-US.ts',
        'src/features/canvas/index.ts',
      )
    })
    expect(result.status, result.stdout + result.stderr).toBe(0)
  })
})
