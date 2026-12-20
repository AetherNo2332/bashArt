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
const FONT_STACK = '"Cascadia Mono", "Cascadia Code", Consolas, "Courier New", monospace'

type FrameFn = (t: number) => string
interface StagePiece {
  readonly id: string
  readonly cols: number
  readonly rows: number
  readonly load: () => Promise<{ default: () => FrameFn }>
}

const PIECES: readonly StagePiece[] = [
  { id: 'galaxy', cols: 64, rows: 26, load: () => import('ascii.rest/pieces/galaxy') },
  { id: 'aurora', cols: 64, rows: 20, load: () => import('ascii.rest/pieces/aurora') },
  { id: 'jellyfish', cols: 44, rows: 26, load: () => import('ascii.rest/pieces/jellyfish') },
  { id: 'fireworks', cols: 64, rows: 24, load: () => import('ascii.rest/pieces/fireworks') },
  { id: 'starfield', cols: 64, rows: 24, load: () => import('ascii.rest/pieces/starfield') },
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
        const frames = await Promise.all(
          PIECES.map(async (spec) => {
            const mod = (await spec.load()) as unknown as { default: () => FrameFn }
            return mod.default()
          }),
        )
        if (cancelled) return
        const ctx = canvas.getContext('2d')
        if (ctx === null) throw new Error('2D canvas is unavailable')

        let rows = 0
        let charW = 0
        let lineH = 0
        let fontPx = 0

        const measure = () => {
          const rect = canvas.getBoundingClientRect()
          if (rect.width <= 0 || rect.height <= 0) return false
          canvas.width = Math.max(1, Math.round(rect.width * BACKING_SCALE))
          canvas.height = Math.max(1, Math.round(rect.height * BACKING_SCALE))
          charW = canvas.width / COLS
          lineH = charW * LINE_RATIO
          rows = Math.max(1, Math.floor(canvas.height / lineH))
          fontPx = Math.max(8, Math.floor(charW * 1.7))
          ctx.font = `${fontPx}px ${FONT_STACK}`
          ctx.textBaseline = 'alphabetic'
          return true
        }

        const put = (c: number, r: number, ch: string, alpha: number) => {
          if (c < 0 || c >= COLS || r < 0 || r >= rows) return
          ctx.globalAlpha = alpha
          ctx.fillText(ch, c * charW, (r + 1) * lineH)
        }

        const drawPiece = (index: number, localMs: number, alpha: number) => {
          const spec = PIECES[index]
          const make = frames[index]
          if (spec === undefined || make === undefined) return
          const lines = make(localMs / 1000).split('\n')
          const left = Math.floor((COLS - spec.cols) / 2)
          const top = Math.floor((rows - spec.rows) / 2)
          for (let i = 0; i < lines.length && i < spec.rows; i++) {
            const line = lines[i]
            if (line === undefined) continue
            const r = top + i
            if (r < 0 || r >= rows) continue
            for (let c = 0; c < line.length && c < spec.cols; c++) {
              const ch = line[c]
              if (ch === undefined || ch === ' ') continue
              put(left + c, r, ch, alpha)
            }
          }
        }

        const draw = (elapsedMs: number) => {
          if (rows <= 0) return
          ctx.clearRect(0, 0, canvas.width, canvas.height)
          ctx.font = `${fontPx}px ${FONT_STACK}`
          ctx.textBaseline = 'alphabetic'
          ctx.fillStyle = 'white'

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
          const index = cycle % PIECES.length
          const localMs = elapsedMs - cycle * ROTATE_MS
          if (localMs < FADE_MS) {
            const p = localMs / FADE_MS
            if (cycle > 0) {
              const prev = (index - 1 + PIECES.length) % PIECES.length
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
