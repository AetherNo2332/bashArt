import { unavailableAuthPorts } from '../api/unavailable'
import type { AuthPorts } from '../api/ports'
import type { AuthSession } from '../model/types'
import { AuthScene } from './auth-scene'

export interface LoginPageProps {
  ports?: AuthPorts
  onSuccess?: (session?: AuthSession) => void
}

/** `/login` 场景壳：双栏 + 登录一体表单。 */
export function LoginPage({ ports, onSuccess }: LoginPageProps) {
  return <AuthScene view="login" ports={ports ?? unavailableAuthPorts} onSuccess={onSuccess} />
}
