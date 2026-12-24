// In-process hooks used only by the Phase 0 compatibility/test seam. They are
// not part of the serialized agentloop/v1 contract and must not cross a process
// boundary in Phase 1.

export const LOOP_HOST_INTERNAL = Symbol.for("bashart.agentloop.host.internal");

export interface LoopHostInternalHooks {
  /** Legacy RunModelContext used by tests injecting createModelStream directly. */
  runModelContext?: unknown;
  /** Runtime-only system prompt carried outside the frozen contract snapshot. */
  systemPrompt?: string;
}
