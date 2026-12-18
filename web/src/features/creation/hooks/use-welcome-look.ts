import { useState } from 'react'

/**
 * 欢迎页外观预览档位：只改本页预览块的局部呈现，不触碰深浅主题状态
 * （主题唯一实现归 app/providers/theme-provider，G14）。
 */
export type WelcomeLook = 'default' | 'vivid' | 'mono'

export interface WelcomeLookApi {
  look: WelcomeLook
  setLook: (look: WelcomeLook) => void
}

export function useWelcomeLook(): WelcomeLookApi {
  const [look, setLook] = useState<WelcomeLook>('default')
  return { look, setLook }
}
