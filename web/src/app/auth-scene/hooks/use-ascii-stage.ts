import { useEffect, useRef } from 'react'

/**
 * 登录侧栏轮换的字符点阵动画。
 *
 * 视觉内容直接使用 `ascii.rest`（MIT，© bas3line）的五个原生作品：
 * galaxy → aurora → jellyfish → fireworks → starfield，每 10 秒轮换一次，
 * 760ms 交叉淡入淡出；各作品按自己的网格居中绘制，四周铺本页的慢闪星点，
 * 整块侧栏始终由字符构成。
 *
 * 本 hook 只负责懒加载作品、落位与自适应：
 * - 64 列等宽，作品行数按各自 meta，垂直 / 水平居中；
 * - 24 fps 节流绘制；宽高变化后按新尺寸重绘；卸载时取消 rAF / 断开 observer；
 * - 任一步加载失败交给调用方降级（静态点阵占位，不阻断登录表单）；是否启用
 *   由调用方按 reduced-motion 决定。
 */
const COLS = 64
const FPS = 24
const BACKING_SCALE = 1.5
const LINE_RATIO = 2
const ROTATE_MS = 10_000
const FADE_MS = 760

type FrameFn = (t: number) => string
interface StagePieceModule {
  readonly default: () => FrameFn
  readonly meta: { readonly cols: number; readonly rows: number }
}
interface StagePiece {
  readonly id: string
  readonly load: () => Promise<StagePieceModule>
}
interface LoadedPiece {
  readonly frame: FrameFn
  readonly cols: number
  readonly rows: number
}

const PIECES: readonly StagePiece[] = [
  { id: 'galaxy', load: () => import('ascii.rest/pieces/galaxy') },
  { id: 'aurora', load: () => import('ascii.rest/pieces/aurora') },
  { id: 'jellyfish', load: () => import('ascii.rest/pieces/jellyfish') },
  { id: 'fireworks', load: () => import('ascii.rest/pieces/fireworks') },
  { id: 'starfield', load: () => import('ascii.rest/pieces/starfield') },
]

function hash(n: number): number {
  let h = Math.imul(n ^ 0x2c1b3c6d, 0x297a2d39)
  h = Math.imul(h ^ (h >>> 15), 0x85ebca77)
  return ((h ^ (h >>> 13)) >>> 0) / 4294967296
}

export function useAsciiStage(enabled: boolean, onError: () => void) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null)

  useEffect(() => {
    if (!enabled) return
    const canvas = canvasRef.current
    if (canvas === null) return

    let cancelled = false
    let cleanup: (() => void) | undefined

    const boot = async () => {
      try {
        const loaded: readonly LoadedPiece[] = await Promise.all(
          PIECES.map(async (spec) => {
            const mod = await spec.load()
            return {
              frame: mod.default(),
              cols: mod.meta.cols,
              rows: mod.meta.rows,
            }
          }),
        )
        if (cancelled) return
        const ctx = canvas.getContext('2d')
        if (ctx === null) throw new Error('2D canvas is unavailable')

        let rows = 0
        let charW = 0
        let lineH = 0
        let fontPx = 0
        let fontFamily = 'monospace'
        let ink = 'CanvasText'

        const syncTheme = () => {
          const styles = getComputedStyle(canvas)
          const token = (name: string) => styles.getPropertyValue(name).replace(/\s+/g, ' ').trim()
          fontFamily = token('--font-mono-stack') || styles.fontFamily || 'monospace'
          ink = token('--bc-fg') || styles.color || 'CanvasText'
        }

        const measure = () => {
          const rect = canvas.getBoundingClientRect()
          if (rect.width <= 0 || rect.height <= 0) return false
          canvas.width = Math.max(1, Math.round(rect.width * BACKING_SCALE))
          canvas.height = Math.max(1, Math.round(rect.height * BACKING_SCALE))
          charW = canvas.width / COLS
          lineH = charW * LINE_RATIO
          rows = Math.max(1, Math.floor(canvas.height / lineH))
          fontPx = Math.max(8, Math.floor(charW * 1.7))
          return true
        }

        const put = (c: number, r: number, ch: string, alpha: number) => {
          if (c < 0 || c >= COLS || r < 0 || r >= rows) return
          ctx.globalAlpha = alpha
          ctx.fillText(ch, c * charW, (r + 1) * lineH)
        }

        const drawPiece = (index: number, localMs: number, alpha: number) => {
          const piece = loaded[index]
          if (piece === undefined) return
          const lines = piece.frame(localMs / 1000).split('\n')
          const left = Math.floor((COLS - piece.cols) / 2)
          const top = Math.floor((rows - piece.rows) / 2)
          for (let i = 0; i < lines.length && i < piece.rows; i++) {
            const line = lines[i]
            if (line === undefined) continue
            const r = top + i
            if (r < 0 || r >= rows) continue
            for (let c = 0; c < line.length && c < piece.cols; c++) {
              const ch = line[c]
              if (ch === undefined || ch === ' ') continue
              put(left + c, r, ch, alpha)
            }
          }
        }

        const draw = (elapsedMs: number) => {
          if (rows <= 0) return
          syncTheme()
          ctx.clearRect(0, 0, canvas.width, canvas.height)
          ctx.font = `${fontPx}px ${fontFamily}`
          ctx.textBaseline = 'alphabetic'
          ctx.fillStyle = ink

          const t = elapsedMs / 1000

          // Ambient twinkling stars behind every piece and across the vertical margins.
          for (let r = 0; r < rows; r++) {
            for (let c = 0; c < COLS; c++) {
              const h = hash(c * 8191 + r * 131 + 17)
              if (h > 0.012) continue
              const twinkle = 0.26 + 0.3 * (0.5 + 0.5 * Math.sin(t * (0.6 + h * 16) + h * 70))
              put(c, r, h < 0.003 ? '*' : h < 0.008 ? '+' : '.', twinkle)
            }
          }

          const cycle = Math.floor(elapsedMs / ROTATE_MS)
          const index = cycle % loaded.length
          const localMs = elapsedMs - cycle * ROTATE_MS
          if (localMs < FADE_MS) {
            const p = localMs / FADE_MS
            if (cycle > 0) {
              const prev = (index - 1 + loaded.length) % loaded.length
              drawPiece(prev, ROTATE_MS + localMs, 0.94 * (1 - p))
            }
            const start = cycle > 0 ? 0 : 0.25
            drawPiece(index, localMs, 0.94 * (start + (1 - start) * p))
          } else {
            drawPiece(index, localMs, 0.94)
          }
          ctx.globalAlpha = 1
        }

        const started = performance.now()
        if (measure()) draw(0)

        let observer: ResizeObserver | undefined
        if (typeof ResizeObserver !== 'undefined') {
          observer = new ResizeObserver(() => {
            if (measure()) draw(performance.now() - started)
          })
          observer.observe(canvas)
        }

        let lastDraw = started
        let raf = 0
        const tick = (now: number) => {
          if (cancelled) return
          raf = requestAnimationFrame(tick)
          if (now - lastDraw < 1000 / FPS) return
          lastDraw = now
          draw(now - started)
        }
        raf = requestAnimationFrame(tick)

        cleanup = () => {
          cancelAnimationFrame(raf)
          observer?.disconnect()
          ctx.globalAlpha = 1
        }
      } catch {
        if (!cancelled) onError()
      }
    }

    void boot()

    return () => {
      cancelled = true
      cleanup?.()
    }
    // onError is a stable setter; the effect only reacts to enabled.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [enabled])

  return canvasRef
}
