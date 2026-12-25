// Closed loop provider selection shared by worker and scheduler configuration.

export const LOOP_PROVIDER_IDS = ["pi", "pi-process"] as const;
export type LoopProviderId = (typeof LOOP_PROVIDER_IDS)[number];
export const DEFAULT_LOOP_PROVIDER_ID: LoopProviderId = "pi-process";

export function parseLoopProviderId(
  raw: string | undefined,
  fail: (message: string) => never,
): LoopProviderId {
  const value = (raw ?? "").trim();
  if (value === "") return DEFAULT_LOOP_PROVIDER_ID;
  if ((LOOP_PROVIDER_IDS as readonly string[]).includes(value)) return value as LoopProviderId;
  fail(`BASHART_AGENT_LOOP_PROVIDER must be one of: ${LOOP_PROVIDER_IDS.join(", ")}`);
}
