import { describe, expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { MINIMAP_HEIGHT, MINIMAP_WIDTH } from '../model/minimap'

/**
 * 布局骨架对齐回归：顶栏 / 左轨 / dock / 缩放 HUD / 任务面板 / 右键菜单 / 冲突条
 * 的定位、尺寸、inset、层级必须与老项目契约一致。断言锁定的是 DOM class 契约，
 * 主体组件由各域独占维护，改动类名时这里会第一时间变红。
 */
const here = dirname(fileURLToPath(import.meta.url))
const source = (file: string) => readFileSync(join(here, file), 'utf8')

describe('顶栏：绝对浮层 + 三列栅格', () => {
  test('inset-x-0/top-0、h-topbar(64)、z-toolbar、surface-glass、pointer-events-none 容器', () => {
    const src = source('canvas-top-bar.tsx')
    expect(src).toContain(
      'pointer-events-none surface-glass absolute inset-x-0 top-0 z-toolbar h-topbar',
    )
    expect(src).toContain('grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]')
    // 三个交互簇都要把指针事件接回来，避免透明区吞掉画布点击（老项目同构）。
    expect(src.match(/pointer-events-auto/g)?.length ?? 0).toBeGreaterThanOrEqual(3)
  })

  test('搜索 / 积分 / 分享保持禁用外观', () => {
    const src = source('canvas-top-bar.tsx')
    for (const key of ['canvas.topbar.search', 'canvas.topbar.credits', 'canvas.topbar.share']) {
      expect(src).toContain(key)
    }
    // 三个占位控件都带 disabled。
    expect((src.match(/\bdisabled\b/g) ?? []).length).toBeGreaterThanOrEqual(3)
  })
})

describe('左工作区：rail 宽 + 展开 320px aside', () => {
  test('折叠 w-rail、展开 w-workspace-panel（老 w-80≈320px）', () => {
    const src = source('canvas-workspace-panel.tsx')
    expect(src).toContain("collapsed ? 'w-rail' : 'w-workspace-panel'")
    expect(src).toContain('left-inset-x top-topbar-offset bottom-inset-y z-panel')
  })

  test('assets / history 保留入口但禁用，不实现功能', () => {
    const src = source('canvas-workspace-panel.tsx')
    expect(src).toContain("{ id: 'assets', icon: Images, labelKey: 'canvas.panel.tab.assets', disabled: true }")
    expect(src).toContain("{ id: 'history', icon: History, labelKey: 'canvas.panel.tab.history', disabled: true }")
    expect(src).toContain('disabled={entry.disabled}')
    expect(src).toContain('disabled:cursor-not-allowed disabled:opacity-50')
  })
})

describe('底部 dock：inset-x 居中胶囊', () => {
  test('容器 absolute inset-x + bottom-inset-y + justify-center；胶囊 pointer-events-auto', () => {
    const src = source('canvas-toolbar.tsx')
    expect(src).toContain(
      'pointer-events-none absolute inset-x-[var(--canvas-inset-x)] bottom-inset-y z-panel-floating flex justify-center',
    )
    expect(src).toContain('surface-float pointer-events-auto flex items-center gap-1 rounded-full')
  })
})

describe('缩放 HUD：左下 inset 定位', () => {
  test('窄屏抬升让开 dock，lg 落回 inset-y', () => {
    const src = source('canvas-zoom-controls.tsx')
    expect(src).toContain(
      'absolute bottom-[calc(var(--canvas-inset-y)+var(--space-16))] left-inset-x z-panel',
    )
    expect(src).toContain('lg:bottom-inset-y')
  })
})

describe('小地图：右下定位 + 240×160 尺寸', () => {
  test('bottom/right inset 定位与 240×160 常量尺寸（常量归属 model/minimap.ts）', () => {
    const src = source('canvas-mini-map.tsx')
    expect(src).toContain('absolute bottom-inset-y right-inset-x z-panel cursor-crosshair')
    expect(src).toContain('MINIMAP_WIDTH')
    expect(src).toContain('MINIMAP_HEIGHT')
    expect(MINIMAP_WIDTH).toBe(240)
    expect(MINIMAP_HEIGHT).toBe(160)
  })
})

describe('右上任务面板：pointer-events 分层', () => {
  test('容器 pointer-events-none，内容 pointer-events-auto（页面层负责 absolute/z/顶栏偏移）', () => {
    const src = source('canvas-task-panel.tsx')
    expect(src).toContain('surface-float pointer-events-none shrink-0 rounded-2xl')
    expect(src).toContain('<div className="pointer-events-auto">')
  })
})

describe('右键菜单：fixed 定位 + 224px 宽', () => {
  test('fixed 跟随指针、z-modal、w-56', () => {
    const src = source('context-menu.tsx')
    expect(src).toContain("position: 'fixed'")
    expect(src).toContain('surface-float z-modal w-56 rounded-lg border border-line p-1.5')
  })
})

describe('冲突条：底部居中 + token inset', () => {
  test('bottom 用 --space-16 token、left-1/2、z-panel、w-80', () => {
    const src = source('conflict-bar.tsx')
    expect(src).toContain(
      'absolute bottom-[calc(var(--canvas-inset-y)+var(--space-16))] left-1/2 z-panel flex w-80 -translate-x-1/2',
    )
  })
})
