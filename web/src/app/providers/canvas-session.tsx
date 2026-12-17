import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import type { CanvasSessionPorts, CanvasTransport } from '@/features/canvas'
import { createBrowserFileSink } from '@/services/storage/file-download'
import { createLocalforageProjectionStore } from '@/services/storage/projection-localforage'
import { createLocalViewportPreferenceStore } from '@/services/storage/viewport-preference-local'

const CanvasPortsContext = createContext<CanvasSessionPorts | null>(null)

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
  const [ports, setPorts] = useState<CanvasSessionPorts | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    void (async () => {
      try {
        let transport: CanvasTransport
        if (import.meta.env.DEV && import.meta.env.VITE_CANVAS_BACKEND !== 'http') {
          const { createFakeCanvasTransport } = await import('@/app/mock/canvas-fake')
          transport = createFakeCanvasTransport()
        } else {
          const { createCanvasHttpTransport } = await import('@/features/canvas')
          transport = createCanvasHttpTransport({
            baseUrl: import.meta.env.VITE_API_BASE ?? '/api',
          })
        }
        if (!alive) return
        setPorts({
          transport,
          clock: {
            now: () => Date.now(),
            newOpId: () => crypto.randomUUID(),
          },
          projection: createLocalforageProjectionStore(),
          files: createBrowserFileSink(),
          viewportPreference: createLocalViewportPreferenceStore(),
          accountScope: 'local-account',
        })
      } catch (cause) {
        if (!alive) return
        setError(cause instanceof Error ? cause.message : String(cause))
      }
    })()
    return () => {
      alive = false
    }
  }, [])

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