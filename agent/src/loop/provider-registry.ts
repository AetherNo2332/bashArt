// Single loop-provider registry. Configuration selects one closed id here;
// unknown ids fail closed rather than silently falling back to a provider.

import type { LoopProvider } from "./contract/ports.js";
import { createPiLoopProvider } from "./pi/pi-provider.js";
import { createProcessLoopProvider, PI_PROCESS_PROVIDER_ID } from "./process/process-provider.js";
import type { LoopProviderId } from "./provider-selection.js";

export type LoopProviderFactory = () => LoopProvider;

export function createLoopProvider(
  id: LoopProviderId,
  factories: Partial<Record<LoopProviderId, LoopProviderFactory>> = {},
): LoopProvider {
  switch (id) {
    case "pi":
      return (factories.pi ?? (() => createPiLoopProvider()))();
    case PI_PROCESS_PROVIDER_ID:
      return (factories[PI_PROCESS_PROVIDER_ID] ?? (() => createProcessLoopProvider()))();
    default: {
      const exhaustive: never = id;
      throw new Error(`unsupported loop provider ${JSON.stringify(exhaustive)}`);
    }
  }
}
