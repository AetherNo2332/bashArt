import { unavailableAuthPorts } from '../api/unavailable'
import type { AuthPorts } from '../api/ports'
import type { AuthSession } from '../model/types'
import { AuthScene } from './auth-scene'

export interface RegisterPageProps {
  ports?: AuthPorts
  onSuccess?: (session?: AuthSession) => void
}

/** `/register` 场景壳：双栏 + 注册 / 补注册一体表单。 */
export function RegisterPage({ ports, onSuccess }: RegisterPageProps) {
  return <AuthScene view="register" ports={ports ?? unavailableAuthPorts} onSuccess={onSuccess} />
}
