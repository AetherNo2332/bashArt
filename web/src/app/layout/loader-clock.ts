/**
 * 加载会话时钟（对齐影策 Rre 机制，docs §10.1）：
 * - `read()` 返回挂载时要写入的 CSS 自定义属性：`--loader-clock`（performance.now()，与
 *   index.html 启动壳 `--boot-signal-clock` 同一时钟 → 扫光相位对齐）与 `--loader-elapsed`
 *   （距本会话起点的毫秒数）；
 * - 400 ms 窗口内连续挂载的 loader 视为同一会话（`--loader-elapsed` 继续累计）；间隔超过
 *   400 ms 才开新会话；
 * - `enter()/leave()` 在 effect 中维护活跃计数与上次卸载时刻（不在 render 里改状态）。
 */
export const LOADER_SESSION_GAP_MS = 400

export interface LoaderClock {
  /** 读取本次挂载的 CSS 变量（不改变活跃计数）。 */
  read(): Record<string, string>
  /** 标记一个 loader 挂载。 */
  enter(): void
  /** 标记一个 loader 卸载并记录时刻。 */
  leave(): void
}

export function createLoaderClock(now: () => number = () => performance.now()): LoaderClock {
  let active = 0
  let sessionStart = 0
  let lastLeaveAt = Number.NEGATIVE_INFINITY
  return {
    read() {
      const t = now()
      if (active === 0 && t - lastLeaveAt > LOADER_SESSION_GAP_MS) sessionStart = t
      return {
        '--loader-clock': `${t}ms`,
        '--loader-elapsed': `${Math.max(0, t - sessionStart)}ms`,
      }
    },
    enter() {
      active += 1
    },
    leave() {
      active = Math.max(0, active - 1)
      lastLeaveAt = now()
    },
  }
}

/** 装配层单例：所有 loader 共享同一会话时钟。 */
export const loaderClock = createLoaderClock()