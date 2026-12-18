// G31 negative: a feature must not value-import a capability implementation;
// only `import type` of contract/port types is allowed.
import { identityAdapter } from '@/capabilities/identity/adapter'

export const caller = identityAdapter
