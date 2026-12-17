// G29 negative: a capability package must not import another capability implementation
// or a feature package; cross-capability collaboration is wired through app/.
import { identityClient } from '@/capabilities/identity/ports'
import { accountState } from '@/features/account'

export const adapter = { identityClient, accountState }
