import type { CanvasProjectionStore, VisualEdge } from './ports'

/**
 * 视觉边（手工连线）只是本地投影：
 * - 只进 `CanvasProjectionStore`（localforage，按账号 scope）；
 * - 不写 transport、不进导出、不进快照、换设备不保证还原；
 * - 去重键 `(from, to)`，id 由端点派生，不引入随机源。
 */
export function visualEdgeId(from: string, to: string): string {
  return `${from}->${to}`
}

export function withVisualEdge(edges: readonly VisualEdge[], from: string, to: string): VisualEdge[] {
  if (from === to) return [...edges]
  const id = visualEdgeId(from, to)
  if (edges.some((edge) => edge.id === id)) return [...edges]
  return [...edges, { id, from, to }]
}

export function withoutVisualEdge(edges: readonly VisualEdge[], id: string): VisualEdge[] {
  return edges.filter((edge) => edge.id !== id)
}

export async function loadVisualEdges(
  store: CanvasProjectionStore,
  scope: string,
  canvasId: string,
): Promise<VisualEdge[]> {
  return store.load(scope, canvasId)
}

export async function persistVisualEdges(
  store: CanvasProjectionStore,
  scope: string,
  canvasId: string,
  edges: readonly VisualEdge[],
): Promise<void> {
  await store.save(scope, canvasId, [...edges])
}