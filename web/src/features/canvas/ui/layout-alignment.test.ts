import { describe, expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { MINIMAP_HEIGHT, MINIMAP_WIDTH } from '../model/minimap'

/**
 * 布局骨架对齐回归：顶栏 / 左轨 / dock / 缩放 HUD / 右键菜单 / 冲突条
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

  test('视图切换对齐老 canvas-topbar-view-switch：浮簇玻璃胶囊 + 32px 圆形图标按钮 + 反色实心选中圆', () => {
    const src = source('canvas-top-bar.tsx')
    expect(src).toContain('surface-topbar-cluster pointer-events-auto hidden items-center gap-1 rounded-full p-1 xl:flex')
    expect(src).toContain('size-8 place-items-center rounded-full')
    expect(src).toContain('bg-canvas-view-switch-active-bg')
    expect(src).toContain('text-canvas-view-switch-active-fg')
    expect(src).toContain('shadow-canvas-view-switch-active')
    expect(src).not.toContain('rounded-full bg-sunken p-1')
    expect(src).not.toContain('bg-raised px-3 py-1')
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
    expect(src).toContain('disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted')
    expect(src).not.toContain('disabled:opacity-')
  })
})

describe('底部 dock：inset-x 居中胶囊', () => {
  test('容器 absolute inset-x + bottom-inset-y + justify-center；胶囊 pointer-events-auto', () => {
    const src = source('canvas-toolbar.tsx')
    expect(src).toContain(
      'pointer-events-none absolute inset-x-[var(--canvas-inset-x)] bottom-inset-y z-panel-floating flex justify-center',
    )
    expect(src).toContain('surface-float pointer-events-auto flex items-center gap-0.5 rounded-lg p-2')
  })

  test('Dock 子按钮半径与容器同心：容器 12 / 命令 8（32px）/ 开关轨道 10 / 滑块 8（28px）', () => {
    const src = source('canvas-toolbar.tsx')
    expect(src).toContain('inline-flex size-8 shrink-0 items-center justify-center rounded-md')
    expect(src).toContain('inline-flex items-center gap-0.5 rounded-[10px] bg-canvas-toolbar-item-hover p-0.5')
    expect(src).toContain('relative grid size-7 place-items-center rounded-md')
    expect(src).not.toContain('rounded-full px-1.5 py-1.5')
  })

  test('抓手 / 框选对齐老 dock 分段开关：role=radio + aria-checked，选中走滑块 token 而非反相主按钮', () => {
    const src = source('canvas-toolbar.tsx')
    expect(src).toContain('role="radiogroup"')
    expect(src).toContain('role="radio"')
    expect(src).toContain('aria-checked={checked}')
    expect(src).toContain('items-center gap-0.5 rounded-[10px] bg-canvas-toolbar-item-hover p-0.5')
    expect(src).toContain('bg-canvas-toolbar-thumb text-canvas-toolbar-thumb-fg')
    expect(src).toContain('text-canvas-toolbar-item opacity-[0.62]')
    // 普通命令 hover/active 走 canvas-toolbar 语义色
    expect(src).toContain('hover:bg-canvas-toolbar-item-hover')
    expect(src).toContain('active:bg-canvas-toolbar-active-bg')
    expect(src).not.toContain("variant={props.panMode === 'hand' ? 'default' : 'ghost'}")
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

describe('右键菜单：fixed 定位 + 224px 宽', () => {
  test('fixed 跟随指针、z-modal、w-56', () => {
    const src = source('context-menu.tsx')
    expect(src).toContain("position: 'fixed'")
    expect(src).toContain('surface-float z-modal w-56 rounded-lg border border-line p-1.5')
  })
})

describe('节点工具条：内容定宽不穿出胶囊', () => {
  test('absolute left-1/2 下用 w-max + nowrap，避免被半节点宽压缩盒宽', () => {
    const src = source('node-toolbar.tsx')
    expect(src).toContain(
      'surface-float absolute left-1/2 z-node-toolbar flex h-toolbar w-max items-center gap-0.5 whitespace-nowrap',
    )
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
