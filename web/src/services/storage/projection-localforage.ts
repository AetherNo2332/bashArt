import localforage from 'localforage'

/**
 * 视觉边本地投影（IO 层）：按账号 scope 隔离，只存手工连线。
 * 结构形状与 `CanvasSessionPorts.projection` 同构，装配层直接注入，避免 foundation 反向依赖 feature。
 */
export interface ProjectionEdgeShape {
  id: string
  from: string
  to: string
}

const storage = localforage.createInstance({
  name: 'bashcanvas',
  storeName: 'canvas_projection',
  description: 'canvas visual edges (local projection only)',
})

function keyOf(scope: string, canvasId: string): string {
  return `${scope}::${canvasId}`
}

export function createLocalforageProjectionStore() {
  return {
    async load(scope: string, canvasId: string): Promise<ProjectionEdgeShape[]> {
      const value = await storage.getItem<ProjectionEdgeShape[]>(keyOf(scope, canvasId))
      return Array.isArray(value) ? value : []
    },
    async save(scope: string, canvasId: string, edges: ProjectionEdgeShape[]): Promise<void> {
      await storage.setItem(keyOf(scope, canvasId), edges)
    },
  }
}