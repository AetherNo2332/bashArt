import { CanvasPage } from './ui/canvas-page'

export const answer = 42

export function facadeWithLogic(): number {
  return answer
}

export { CanvasPage }
export { useAlpha } from './hooks/use-alpha'
export { pureFn } from './model/pure'