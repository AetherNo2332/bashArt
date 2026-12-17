// Small pure helpers shared by agentcore modules. No IO, no platform/worker
// imports: everything here is deterministic.

import { createHash } from "node:crypto";

/** Same id pattern the frozen agentprotocol validator applies to ids. */
export const PROTOCOL_ID_RE = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,95}$/;

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function isPlainObject(value: unknown): value is Record<string, unknown> {
  if (!isRecord(value)) return false;
  const proto = Object.getPrototypeOf(value);
  return proto === Object.prototype || proto === null;
}

export function trimmed(value: unknown): string {
  return typeof value === "string" ? value.trim() : "";
}

export function sha256Hex(text: string): string {
  return createHash("sha256").update(text).digest("hex");
}

/**
 * Canonical compact JSON: object keys sorted recursively, array order kept.
 * Matches the canonical JSON used by the worker/tool runtime so request
 * digests are stable across key-order differences.
 */
export function canonicalJson(value: unknown): string {
  if (value === null || typeof value !== "object") return JSON.stringify(value ?? null);
  if (Array.isArray(value)) return `[${value.map((item) => canonicalJson(item)).join(",")}]`;
  const record = value as Record<string, unknown>;
  const keys = Object.keys(record).sort();
  return `{${keys.map((key) => `${JSON.stringify(key)}:${canonicalJson(record[key])}`).join(",")}}`;
}

/** Stable step id for (run, step index); mirrors worker/model-stream.ts. */
export function recoveryStepId(runId: string, stepIndex: number): string {
  return `ms_${sha256Hex(`${runId}\u0000${stepIndex}`).slice(0, 32)}`;
}

/** Stable tool batch id for (run, step id); mirrors scheduler/tool-runtime.ts. */
export function recoveryBatchId(runId: string, stepId: string): string {
  return `tb_${sha256Hex(`${runId}\u0000${stepId}\u0000tool-batch`).slice(0, 32)}`;
}
