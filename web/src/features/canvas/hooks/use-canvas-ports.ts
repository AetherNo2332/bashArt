/**
 * 画布会话端口 React 上下文（hooks 层持有）。
 *
 * 装配层 `app/providers/canvas-session.tsx` 在会话端口就绪后把
 * `CanvasSessionPorts` 注入此上下文；节点组件经 `useCanvasPorts()` 取轴，
 * 不做 prop drilling，也不直接 import app 装配层。
 */

import { createContext, useContext } from 'react'
import type { CanvasSessionPorts } from '../model/ports'

const CanvasPortsContext = createContext<CanvasSessionPorts | null>(null)

export const CanvasPortsProvider = CanvasPortsContext.Provider

/** 读取当前画布会话端口；未装配时抛错（不返回含糊默认端口）。 */
export function useCanvasPorts(): CanvasSessionPorts {
  const ports = useContext(CanvasPortsContext)
  if (!ports) throw new Error('CanvasSessionProvider is missing')
  return ports
}
