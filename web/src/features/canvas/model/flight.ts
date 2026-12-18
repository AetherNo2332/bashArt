import type { ConflictActionId } from './conflicts'

/**
 * 冲突动作的防重复提交守卫（flight ref）。
 * 每个动作在进入确认/请求前 `tryStart`，结束 `finish`；同一 (冲突, 动作) 同时只允许一个。
 */
export class FlightRef {
  private readonly inFlight = new Set<string>()

  tryStart(key: string): boolean {
    if (this.inFlight.has(key)) return false
    this.inFlight.add(key)
    return true
  }

  finish(key: string): void {
    this.inFlight.delete(key)
  }

  isInFlight(key: string): boolean {
    return this.inFlight.has(key)
  }

  clear(): void {
    this.inFlight.clear()
  }
}

export function flightKey(conflictId: string, action: ConflictActionId): string {
  return `${conflictId}:${action}`
}