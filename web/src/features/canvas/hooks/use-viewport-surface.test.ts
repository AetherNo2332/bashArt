import { describe, expect, test } from 'bun:test'
import { gridMetrics } from '../model/viewport'
import { applyViewportSurface } from './use-viewport-surface'

function fakeElement() {
  const props = new Map<string, string>()
  return {
    textContent: '',
    style: {
      transform: '',
      backgroundSize: '',
      backgroundPosition: '',
      setProperty(name: string, value: string) {
        props.set(name, value)
      },
    },
    props,
  }
}

describe('viewport-surface 写样式', () => {
  test('世界层 transform + 网格 backgroundSize/Position + 宿主 CSS 变量', () => {
    const host = fakeElement()
    const world = fakeElement()
    const grid = fakeElement()
    const pose = { x: 30, y: -40, scale: 1.5 }

    applyViewportSurface(pose, {
      host: host as unknown as HTMLElement,
      world: world as unknown as HTMLElement,
      grid: grid as unknown as HTMLElement,
      gridMode: 'dots',
    })

    expect(world.style.transform).toBe('translate3d(30px, -40px, 0px) scale(1.5)')

    const dots = gridMetrics(pose, 24)
    expect(grid.style.backgroundSize).toBe(`${dots.step}px ${dots.step}px`)
    expect(grid.style.backgroundPosition).toBe(`${dots.offsetX}px ${dots.offsetY}px`)

    expect(host.props.get('--canvas-vp-scale')).toBe('1.5')
    expect(host.props.get('--canvas-inv-scale')).toBe(String(1 / 1.5))
  })

  test('缩放百分比读数由帧任务直写文本（多读数同源）', () => {
    const a = fakeElement()
    const b = fakeElement()
    applyViewportSurface(
      { x: 0, y: 0, scale: 1.234 },
      {
        host: null,
        world: null,
        grid: null,
        gridMode: 'dots',
        zoomLabels: [a as unknown as HTMLElement, b as unknown as HTMLElement],
      },
    )
    expect(a.textContent).toBe('123%')
    expect(b.textContent).toBe('123%')
  })

  test('lines 模式用 32 基准；blank 模式不写网格尺寸', () => {
    const grid = fakeElement()
    const pose = { x: 12, y: 18, scale: 0.8 }
    applyViewportSurface(pose, {
      host: null,
      world: null,
      grid: grid as unknown as HTMLElement,
      gridMode: 'lines',
    })
    const lines = gridMetrics(pose, 32)
    expect(grid.style.backgroundSize).toBe(`${lines.step}px ${lines.step}px`)

    const blankGrid = fakeElement()
    applyViewportSurface(pose, {
      host: null,
      world: null,
      grid: blankGrid as unknown as HTMLElement,
      gridMode: 'blank',
    })
    expect(blankGrid.style.backgroundSize).toBe('')
    expect(blankGrid.style.backgroundPosition).toBe('')
  })

  test('元素缺失时安全跳过', () => {
    expect(() =>
      applyViewportSurface(
        { x: 0, y: 0, scale: 1 },
        { host: null, world: null, grid: null, gridMode: 'dots' },
      ),
    ).not.toThrow()
  })
})