import { createDramaAdapter } from '@/capabilities/drama'
import { createCapabilityRuntime } from './capability-runtime'
export const appDramaAdapter = createDramaAdapter(createCapabilityRuntime())
