import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import type {
  CanvasFileSink,
  CanvasLibraryPorts,
  CanvasSessionPorts,
  CanvasTransport,
  CanvasViewportPreferenceStore,
} from '@/features/canvas'
import { createBrowserLocalKvPort } from '@/foundation/storage/browser-storage'
import { useDevice } from '@/shared/device/device-context'

const CanvasPortsContext = createContext<CanvasSessionPorts | null>(null)

const VIEWPORT_PREFERENCE_KEY = (scope: string, canvasId: string) =>
  `canvas.viewport.v1:${scope}:${canvasId}`

function createFileSink(device: ReturnType<typeof useDevice>): CanvasFileSink {
  return {
    save(filename, content, mime) {
      const blob = new Blob([content], { type: mime })
      const url = device.download.createObjectUrl(blob)
      try {
        device.download.triggerDownload(url, filename)
      } finally {
        device.download.revokeObjectUrl(url)
      }
    },
  }
}

function createViewportPreferenceStore(): CanvasViewportPreferenceStore {
  const kv = createBrowserLocalKvPort()
  return {
    load(scope, canvasId) {
      return kv.get(VIEWPORT_PREFERENCE_KEY(scope, canvasId))
    },
    save(scope, canvasId, raw) {
      kv.set(VIEWPORT_PREFERENCE_KEY(scope, canvasId), raw)
    },
  }
}

export function useCanvasPorts(): CanvasSessionPorts {
  const ports = useContext(CanvasPortsContext)
  if (!ports) throw new Error('CanvasSessionProvider is missing')
  return ports
}

/**
 * 装配层：唯一认识"真实实现 / fake 实现"的地方。
 *
 * - 开发默认 fake（`VITE_CANVAS_BACKEND !== 'http'`），生产只走 HTTP；
 * - fake 只在 DEV 分支动态 import，生产构建不含 fake chunk；
 * - 外协后端交付后，只换 transport 的实现，不动内核。
 */
export function CanvasSessionProvider({ children }: { children: ReactNode }) {
  const device = useDevice()
  const [ports, setPorts] = useState<CanvasSessionPorts | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    void (async () => {
      try {
        let transport: CanvasTransport
        let library: CanvasLibraryPorts | undefined
        if (import.meta.env.DEV && import.meta.env.VITE_CANVAS_BACKEND !== 'http') {
          const [{ createFakeCanvasTransport }, { createFakeCanvasLibraryPorts }] = await Promise.all([
            import('@/app/mock/canvas-fake'),
            import('@/app/mock/canvas-library-fake'),
          ])
          transport = createFakeCanvasTransport()
          // 列表与编辑器复用同一个 transport 实例，nodeCount 与 fake 画布同源。
          library = createFakeCanvasLibraryPorts(transport, 'local-account')
        } else {
          const { createCanvasHttpLibraryPorts, createCanvasHttpTransport } = await import('@/features/canvas')
          const baseUrl = import.meta.env.VITE_API_BASE ?? '/api'
          transport = createCanvasHttpTransport({ baseUrl })
          library = createCanvasHttpLibraryPorts({ baseUrl, accountScope: 'local-account' })
        }
        if (!alive) return
        setPorts({
          transport,
          clock: {
            now: () => Date.now(),
            newOpId: () => crypto.randomUUID(),
          },
          files: createFileSink(device),
          viewportPreference: createViewportPreferenceStore(),
          accountScope: 'local-account',
          ...(library ? { library } : {}),
        })
      } catch (cause) {
        if (!alive) return
        setError(cause instanceof Error ? cause.message : String(cause))
      }
    })()
    return () => {
      alive = false
    }
  }, [device])

  if (!ports) {
    return (
      <div className="grid h-full place-items-center" aria-busy="true">
        <div className="h-px w-40 bg-sunken">
          <div
            className={
              error
                ? 'h-px w-full bg-danger'
                : 'h-px w-1/3 animate-pulse bg-accent'
            }
          />
        </div>
        {error ? <p className="mt-3 font-mono text-label text-danger">{error}</p> : null}
      </div>
    )
  }

  return <CanvasPortsContext.Provider value={ports}>{children}</CanvasPortsContext.Provider>
}