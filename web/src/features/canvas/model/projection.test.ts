import { describe, expect, test } from 'bun:test'
import {
  loadVisualEdges,
  persistVisualEdges,
  visualEdgeId,
  withVisualEdge,
  withoutVisualEdge,
} from './projection'

describe('视觉边只做本地投影', () => {
  test('去重键是 (from, to)，不以槽位为键', () => {
    const once = withVisualEdge([], 'a', 'b')
    const twice = withVisualEdge(once, 'a', 'b')
    expect(twice).toHaveLength(1)
    expect(twice[0]?.id).toBe(visualEdgeId('a', 'b'))
    expect(withVisualEdge([], 'a', 'a')).toHaveLength(0)
  })

  test('可删除指定视觉边', () => {
    const edges = withVisualEdge([], 'a', 'b')
    expect(withoutVisualEdge(edges, visualEdgeId('a', 'b'))).toHaveLength(0)
  })

  test('读写只经 CanvasProjectionStore（按账号 scope + canvasId）', async () => {
    const calls: Array<{ op: string; scope: string; canvasId: string }> = []
    const store = {
      async load(scope: string, canvasId: string) {
        calls.push({ op: 'load', scope, canvasId })
        return []
      },
      async save(scope: string, canvasId: string, edges: Array<{ id: string; from: string; to: string }>) {
        calls.push({ op: 'save', scope, canvasId })
        expect(edges).toHaveLength(1)
      },
    }
    const loaded = await loadVisualEdges(store, 'account-1', 'c1')
    expect(loaded).toEqual([])
    await persistVisualEdges(store, 'account-1', 'c1', withVisualEdge([], 'a', 'b'))
    expect(calls).toEqual([
      { op: 'load', scope: 'account-1', canvasId: 'c1' },
      { op: 'save', scope: 'account-1', canvasId: 'c1' },
    ])
  })
})