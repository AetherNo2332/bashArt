// Typed projections of the frozen agentprotocol face. The validator in
// protocol.ts is authoritative for shape; these interfaces type the bridge.

export interface Lease {
  run_id: string;
  lease_id: string;
  fence: number;
}

export interface Claim {
  run_id: string;
  lease_id: string;
  fence: number;
  lease_expires_at: string;
}

export interface ClaimResult {
  type: "claim.result";
  protocol: string;
  claim: Claim | null;
  retry_after_ms: number;
}

export interface RenewResult {
  type: "renew.result";
  protocol: string;
  lease_expires_at: string;
  cancel_requested: boolean;
}

export interface CancelResult {
  type: "cancel.result";
  protocol: string;
  status: "canceled" | "terminal";
}

export interface ModelMessage {
  role: "user" | "assistant" | "tool";
  content: string;
  tool_call_id?: string;
  name?: string;
}

export interface ToolCall {
  call_id: string;
  name: string;
  args: Record<string, unknown>;
}

export interface ModelRequest {
  system?: string;
  tools?: string[];
  max_output_tokens?: number;
  /** Canonical Pi thinking level; omitted when reasoning is off. */
  reasoning?: string;
  messages: ModelMessage[];
}

export interface Usage {
  input_tokens: number;
  output_tokens: number;
  cached_tokens?: number;
  cache_write_tokens?: number;
}

/** Model calls are either the conversation itself or Pi's compaction summary. */
export type UsagePurpose = "chat" | "compaction";

/**
 * Per-purpose usage over all completed model steps of one run. `steps` counts
 * calls (one compaction candidate may summarize more than once);
 * `cache_countable_input_tokens` is the input of steps that actually reported
 * `cached_tokens`, so a run whose provider omitted the cache counter has no
 * valid cache-hit denominator instead of a zero/partial one.
 */
export interface UsageBucket {
  steps: number;
  input_tokens: number;
  output_tokens: number;
  cached_tokens?: number;
  cache_write_tokens?: number;
  cache_countable_input_tokens: number;
}

export interface UsageBreakdown {
  chat: UsageBucket;
  compaction: UsageBucket;
}

export interface ModelStepResult {
  type: "model-step.result";
  protocol: string;
  step_id: string;
  status: "completed";
  message: { text: string; tool_calls: ToolCall[] };
  usage: Usage;
  stop_reason: "stop" | "tool_use" | "length";
  cost_microcredits: number;
}

export interface ToolSpec {
  name: string;
  version: number;
  description?: string;
  input_schema: unknown;
  output_schema?: unknown;
  write: boolean;
  approval: "none" | "always" | "by_policy";
}

export type RecoveryContentPart =
  | { type: "text"; text: string }
  | { type: "asset"; ref: string; version: string; kind: "image" | "video" | "audio" | "file"; mime_type?: string; alt?: string };

export interface RecoveryToolCall {
  call_id: string;
  name: string;
  args: Record<string, unknown>;
  receipt_id?: string;
}

export interface RecoveryEntry {
  id: string;
  parent_id: string | null;
  run_id: string;
  role: "user" | "assistant" | "tool" | "injected";
  content: RecoveryContentPart[];
  message_id?: string;
  tool_calls?: RecoveryToolCall[];
  tool_call_id?: string;
  name?: string;
  is_error?: boolean;
  receipt_id?: string;
}

export interface RecoveryCheckpoint {
  id: string;
  summary: string;
  through_entry_id: string;
  confirmed_seq: number;
}

export interface Recovery {
  format: "agent-recovery/v1";
  entries: RecoveryEntry[];
  leaf_id: string | null;
  injected_message_ids: string[];
  confirmed_seq: number;
  checkpoint?: RecoveryCheckpoint | null;
}

export interface Snapshot {
  run_id: string;
  session_id: string;
  definition_id: string;
  definition_version: number;
  scope: { type: string; id: string };
  owner_user_id: string;
  status: "running";
  model: { id: string; context_window: number; max_output_tokens: number };
  input: { text: string; selections?: Array<{ id: string; kind: string; ref: string }> };
  history: Array<{ role: "user" | "assistant" | "tool"; content: string }>;
  tools: ToolSpec[];
  budget: { max_steps: number; max_cost_microcredits: number };
  /** Canonical Pi thinking level frozen for this run; omitted means off. */
  reasoning_level?: string;
  cancel_requested: boolean;
  recovery?: Recovery;
}

export interface ToolDecision {
  call_id: string;
  status: "execute" | "pending_approval" | "denied";
  approval_id?: string;
  reason?: string;
}

export interface ToolBatchResult {
  type: "tool-batch.result";
  protocol: string;
  batch_id: string;
  decisions: ToolDecision[];
  next_index: number;
}

export interface ToolResult {
  call_id: string;
  status: "ok" | "error" | "denied" | "pending_approval";
  content?: Array<{ kind: string; text?: string; ref?: string }>;
  error?: { class: string; message: string; retryable?: boolean };
  cost?: Array<{ unit: string; amount: number; ledger: string }>;
  /** Compact run-level call counter (e.g. "16/20") emitted only when quota is low or exhausted. */
  calls?: string;
}

export interface ToolAdvanceResult {
  type: "tool-advance.result";
  protocol: string;
  batch_id: string;
  status: "pending_approval" | "partial" | "complete" | "denied";
  results: ToolResult[];
  next_index: number;
  approval?: { approval_id: string; status: "pending" | "approved" | "denied" };
}

export interface CompactionResult {
  type: "compaction.result";
  protocol: string;
  compaction_id: string;
  status: "accepted" | "rejected" | "stale";
  checkpoint_id?: string;
}

export interface BridgeEvent {
  event_id: string;
  kind: "text_delta" | "tool_call" | "tool_result" | "status";
  text?: string;
  call_id?: string;
  name?: string;
  status?: string;
}

export interface EventsResult {
  type: "events.result";
  protocol: string;
  accepted: number;
  latest_seq: number;
}

export interface TerminalResult {
  type: "terminal.result";
  protocol: string;
  status: "succeeded" | "failed" | "canceled";
  duplicate: boolean;
}
