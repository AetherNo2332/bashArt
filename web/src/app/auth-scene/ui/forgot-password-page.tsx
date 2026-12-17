import { unavailableAuthPorts } from '../api/unavailable'
import type { AuthPorts } from '../api/ports'
import { AuthScene } from './auth-scene'

export interface ForgotPasswordPageProps {
  ports?: AuthPorts
}

/** `/forgot-password` 场景壳：双栏 + 两阶段找回密码表单。 */
export function ForgotPasswordPage({ ports }: ForgotPasswordPageProps) {
  return <AuthScene view="recovery" ports={ports ?? unavailableAuthPorts} />
}
