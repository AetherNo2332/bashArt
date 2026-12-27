// Framed /internal-agent HTTP client for the Node worker. Every request is a
// strict agentprotocol frame; every response is validated before it reaches
// the runner. Credentials live only in the request headers and never appear in
// errors or logs.

import { FrameError, MAX_FRAME_BYTES, PROTOCOL, classOf, validateFrame } from "./protocol.js";
import type {
  BridgeEvent,
  CancelResult,
  ClaimResult,
  CompactionResult,
  EventsResult,
  Lease,
  ModelRequest,
  ModelStepResult,
  RenewResult,
  Snapshot,
  TerminalResult,
  ToolAdvanceResult,
  ToolBatchResult,
  ToolCall,
  Usage,
  UsageBreakdown,
} from "./frames.js";

export type RequestType =
  | "claim.request"
  | "renew.request"
  | "cancel.request"
  | "snapshot.request"
  | "model-step.request"
  | "tool-batch.request"
  | "tool-advance.request"
  | "compaction.request"
  | "events.request"
  | "terminal.request";

const ROUTES: Record<RequestType, string> = {
  "claim.request": "/claim",
  "renew.request": "/renew",
  "cancel.request": "/cancel",
  "snapshot.request": "/snapshot",
  "model-step.request": "/model-step",
  "tool-batch.request": "/tool-batch",
  "tool-advance.request": "/tool-advance",
  "compaction.request": "/compaction",
  "events.request": "/events",
  "terminal.request": "/terminal",
};

export function framePath(type: RequestType): string {
  return `/internal-agent${ROUTES[type]}`;
}

/** Classified bridge failure. `retryable` follows the frozen protocol class. */
export class BridgeError extends Error {
  readonly code: string;
  readonly retryable: boolean;
  readonly retryAfterMs: number | undefined;
  /** Step the server attributed a classified error to (e.g. stream_interrupted). */
  readonly stepId: string | undefined;

  constructor(code: string, message: string, retryable?: boolean, retryAfterMs?: number, stepId?: string) {
    super(message);
    this.name = "BridgeError";
    this.code = code;
    this.retryable = retryable ?? classOf(code) === "retryable";
    this.retryAfterMs = retryAfterMs;
    this.stepId = stepId;
  }
}

export interface BridgeOptions {
  baseUrl: string;
  token: string;
  workerId: string;
  fetchImpl?: typeof fetch;
  timeoutMs?: number;
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

export class AgentBridge {
  private readonly baseUrl: string;
  private readonly token: string;
  private readonly workerId: string;
  private readonly fetchImpl: typeof fetch;
  private readonly timeoutMs: number;

  constructor(options: BridgeOptions) {
    const baseUrl = options.baseUrl.trim();
    const token = options.token.trim();
    const workerId = options.workerId.trim();
    if (!baseUrl || !token || !workerId) throw new Error("bridge requires baseUrl, token and workerId");
    this.baseUrl = baseUrl.replace(/\/+$/, "");
    this.token = token;
    this.workerId = workerId;
    this.fetchImpl = options.fetchImpl ?? globalThis.fetch;
    this.timeoutMs = options.timeoutMs ?? 60_000;
  }

  claim(slotsFree: number, signal?: AbortSignal): Promise<ClaimResult> {
    return this.call<ClaimResult>("claim.request", { worker_id: this.workerId, slots_free: slotsFree }, signal);
  }

  renew(lease: Lease, signal?: AbortSignal): Promise<RenewResult> {
    return this.call<RenewResult>("renew.request", { lease }, signal);
  }

  cancel(lease: Lease, reason: string, signal?: AbortSignal): Promise<CancelResult> {
    return this.call<CancelResult>("cancel.request", { lease, reason }, signal);
  }

  async snapshot(lease: Lease, signal?: AbortSignal): Promise<Snapshot> {
    const result = await this.call<{ snapshot: Snapshot }>("snapshot.request", { lease }, signal);
    return result.snapshot;
  }

  modelStep(
    lease: Lease,
    stepId: string,
    stepIndex: number,
    request: ModelRequest,
    signal?: AbortSignal,
  ): Promise<ModelStepResult> {
    return this.call<ModelStepResult>("model-step.request", { lease, step_id: stepId, step_index: stepIndex, request }, signal);
  }

  toolBatch(
    lease: Lease,
    batchId: string,
    stepId: string,
    calls: ToolCall[],
    signal?: AbortSignal,
  ): Promise<ToolBatchResult> {
    return this.call<ToolBatchResult>("tool-batch.request", { lease, batch_id: batchId, step_id: stepId, calls }, signal);
  }

  toolAdvance(lease: Lease, batchId: string, afterIndex: number, signal?: AbortSignal): Promise<ToolAdvanceResult> {
    return this.call<ToolAdvanceResult>("tool-advance.request", { lease, batch_id: batchId, after_index: afterIndex }, signal);
  }

  compaction(
    lease: Lease,
    compactionId: string,
    reason: "budget" | "overflow" | "manual",
    checkpoint: { summary: string; replaces_through_index: number; tokens_before: number; tokens_after: number },
    signal?: AbortSignal,
  ): Promise<CompactionResult> {
    return this.call<CompactionResult>("compaction.request", { lease, compaction_id: compactionId, reason, checkpoint }, signal);
  }

  events(lease: Lease, events: BridgeEvent[], signal?: AbortSignal): Promise<EventsResult> {
    return this.call<EventsResult>("events.request", { lease, events }, signal);
  }

  terminal(
    lease: Lease,
    input: {
      status: "succeeded" | "failed" | "canceled";
      final_text?: string;
      error?: { code: string; message: string; retryable?: boolean };
      usage?: Usage;
      last_usage?: Usage;
      last_chat_usage?: Usage;
      usage_breakdown?: UsageBreakdown;
    },
    signal?: AbortSignal,
  ): Promise<TerminalResult> {
    return this.call<TerminalResult>("terminal.request", { lease, ...input }, signal);
  }

  private async call<T>(type: RequestType, payload: Record<string, unknown>, signal?: AbortSignal): Promise<T> {
    const frame = { type, protocol: PROTOCOL, ...payload };
    const outgoing = validateFrame(frame);
    if (!outgoing.valid) throw new FrameError(outgoing.code, `refusing to send invalid frame: ${outgoing.message}`);
    const url = `${this.baseUrl}${framePath(type)}`;
    const timeout = AbortSignal.timeout(this.timeoutMs);
    const combined = signal ? AbortSignal.any([signal, timeout]) : timeout;

    let response: Response;
    try {
      response = await this.fetchImpl(url, {
        method: "POST",
        headers: {
          "content-type": "application/json",
          authorization: `Bearer ${this.token}`,
        },
        body: JSON.stringify(frame),
        signal: combined,
      });
    } catch (error) {
      throw this.transportError(error, signal, timeout);
    }

    let text: string;
    try {
      text = await response.text();
    } catch (error) {
      throw this.transportError(error, signal, timeout);
    }
    if (text.length > MAX_FRAME_BYTES) throw new BridgeError("invalid_frame", "response frame too large");
    let parsed: unknown;
    try {
      parsed = JSON.parse(text);
    } catch {
      throw this.statusError(response.status);
    }
    if (isRecord(parsed) && parsed.type === "error") {
      const check = validateFrame(parsed);
      if (check.valid) {
        const code = String(parsed.code);
        const retryAfter = typeof parsed.retry_after_ms === "number" ? parsed.retry_after_ms : undefined;
        const stepId = typeof parsed.step_id === "string" ? parsed.step_id : undefined;
        throw new BridgeError(code, String(parsed.message), parsed.class === "retryable", retryAfter, stepId);
      }
    }
    if (!response.ok) throw this.statusError(response.status);
    const check = validateFrame(parsed);
    if (!check.valid) throw new BridgeError("invalid_frame", `invalid response frame: ${check.code}`);
    if (!isRecord(parsed) || typeof parsed.type !== "string" || !parsed.type.endsWith(".result")) {
      throw new BridgeError("invalid_frame", "response is not a result frame");
    }
    return parsed as T;
  }

  private transportError(error: unknown, signal: AbortSignal | undefined, timeout: AbortSignal): BridgeError {
    if (signal?.aborted) return new BridgeError("canceled", "request canceled", false);
    if (timeout.aborted) return new BridgeError("timeout", "bridge request timed out", true);
    return new BridgeError("unavailable", "worker bridge unreachable", true);
  }

  private statusError(status: number): BridgeError {
    if (status === 401) return new BridgeError("unauthenticated", "worker bridge rejected the worker token", false);
    if (status === 403) return new BridgeError("forbidden", "worker bridge denied the request", false);
    if (status === 404) return new BridgeError("run_not_found", "run not found", false);
    if (status === 409) return new BridgeError("lease_lost", "lease is stale or lost", false);
    if (status === 408) return new BridgeError("timeout", "worker bridge request timed out", true);
    if (status === 425 || status === 429) {
      return new BridgeError("rate_limited", "worker bridge is rate limited", true);
    }
    if (status >= 500) return new BridgeError("unavailable", "worker bridge unavailable", true);
    return new BridgeError("internal", `worker bridge returned HTTP ${status}`, false);
  }
}
