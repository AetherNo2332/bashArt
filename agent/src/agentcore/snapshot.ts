// B09 frozen initial snapshot builder (B02 §3.1). Pure projection over the
// trusted scheduler inputs (run/session/message/owner), the Go platform profile
// endpoint and the Node static profile + durable continuation branch.
//
// The builder never widens a platform limit: model, tools, budget, tokens and
// context window are chosen/narrowed from the profile response, the message
// request can only ask for an allowed model/skill subset, and a positive
// message budget may only lower the profile cost ceiling. The snapshot is
// validated with the shared agentprotocol validator before it is returned, so
// a malformed frozen profile can never become claimable work. `snapshotJson`
// is the exact canonical JSON (Go snapshotDoc key order).

import type { Recovery, RecoveryCheckpoint, RecoveryEntry, Snapshot, ToolSpec } from "../frames.js";
import { PROTOCOL, validateRawFrame } from "../protocol.js";
import type { BuildSnapshot, BuiltSnapshot, SnapshotBuildRequest } from "../scheduler/types.js";
import type { Message, Session } from "../store/index.js";
import { AgentCoreError } from "./errors.js";
import {
  formatSkillsPromptSection,
  mergeProfileSkills,
  normalizeProfile,
  parseSkillIdsJson,
  parseSkillVersionsJson,
  resolveBudgetMicrocredits,
  resolveReasoningLevel,
  resolveSelectedSkills,
  resolveStaticProfile,
  selectFrozenSkillVersions,
  selectProfileModel,
  selectProfileTools,
  type StaticAgentProfileInput,
} from "./profile.js";
import { buildContinuationRecovery } from "./recovery.js";
import { PROTOCOL_ID_RE, isPlainObject, isRecord, trimmed } from "./util.js";

export interface SnapshotBuildOptions {
  /** Optional platform override; defaults to `input.platform`. */
  platform?: SnapshotBuildRequest["platform"];
  /** Optional Node static profile overrides (definition binding, prompt, skills, tool allowlist). */
  staticProfile?: StaticAgentProfileInput;
  /** Reserved (snapshots are timeless); accepted for B10 wiring parity. */
  now?: () => number;
}

export interface SnapshotBuilderOptions extends SnapshotBuildOptions {}

/**
 * Extended snapshot build result carrying the runtime-only system prompt when
 * resolved skills are selected for the run. The frozen wire `snapshot` and
 * `snapshotJson` are never modified.
 */
export interface BuiltSnapshotWithPrompt extends BuiltSnapshot {
  systemPrompt?: string;
}

export interface SnapshotSelection {
  id: string;
  kind: string;
  ref: string;
}

function parseSelectionsJson(json: unknown): SnapshotSelection[] {
  const raw = typeof json === "string" ? json.trim() : "";
  if (raw === "" || raw === "null") return [];
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    throw new AgentCoreError("invalid_message", "message selections must be valid JSON");
  }
  if (!Array.isArray(parsed)) throw new AgentCoreError("invalid_message", "message selections must be a JSON array");
  const out: SnapshotSelection[] = [];
  for (const item of parsed) {
    if (!isPlainObject(item)) throw new AgentCoreError("invalid_message", "each selection must be an object");
    const id = item["id"];
    const kind = item["kind"];
    const ref = item["ref"];
    if (
      typeof id !== "string" ||
      trimmed(id) === "" ||
      typeof kind !== "string" ||
      trimmed(kind) === "" ||
      typeof ref !== "string" ||
      trimmed(ref) === ""
    ) {
      throw new AgentCoreError("invalid_message", "every selection needs id, kind and ref");
    }
    out.push({ id, kind, ref });
  }
  return out;
}

function validateIdentity(runId: string, sessionId: string, ownerUserId: string, messageId: string): void {
  if (!PROTOCOL_ID_RE.test(runId)) throw new AgentCoreError("invalid_input", "run id is not a valid protocol id");
  if (!PROTOCOL_ID_RE.test(sessionId)) throw new AgentCoreError("invalid_input", "session id is not a valid protocol id");
  if (!PROTOCOL_ID_RE.test(ownerUserId)) throw new AgentCoreError("invalid_input", "owner id is not a valid protocol id");
  if (!PROTOCOL_ID_RE.test(messageId)) throw new AgentCoreError("invalid_input", "message id is not a valid protocol id");
}

function validateSession(session: Session, ownerUserId: string, sessionId: string): { scopeType: string; scopeId: string } {
  if (!isRecord(session)) throw new AgentCoreError("invalid_input", "session is required");
  if (session.id !== sessionId) throw new AgentCoreError("invalid_input", "session does not match the requested session id");
  if (session.ownerUserId !== ownerUserId) throw new AgentCoreError("invalid_input", "session belongs to another owner");
  const scopeType = typeof session.scopeType === "string" ? session.scopeType : "";
  const scopeId = typeof session.scopeId === "string" ? session.scopeId : "";
  if (trimmed(scopeType) === "") throw new AgentCoreError("invalid_input", "session scope type is required");
  if (!PROTOCOL_ID_RE.test(scopeId)) throw new AgentCoreError("invalid_input", "session scope id is not a valid protocol id");
  if (session.deletedAt !== null && session.deletedAt !== undefined) {
    throw new AgentCoreError("invalid_input", "session is deleted");
  }
  return { scopeType, scopeId };
}

function validateMessage(message: Message, ownerUserId: string, sessionId: string, messageId: string): { text: string } {
  if (!isRecord(message)) throw new AgentCoreError("invalid_message", "message is required");
  if (message.id !== messageId) throw new AgentCoreError("invalid_message", "message does not match the requested message id");
  if (message.ownerUserId !== ownerUserId) throw new AgentCoreError("invalid_message", "message belongs to another owner");
  if (message.sessionId !== sessionId) throw new AgentCoreError("invalid_message", "message belongs to another session");
  if (typeof message.text !== "string" || trimmed(message.text) === "") {
    throw new AgentCoreError("invalid_message", "message text is required");
  }
  return { text: message.text };
}

function maxEntryIndex(entries: readonly RecoveryEntry[]): number {
  let max = 0;
  for (const entry of entries) {
    if (typeof entry.id === "string" && entry.id.startsWith("e_")) {
      const raw = entry.id.slice(2);
      if (/^\d+$/.test(raw)) {
        const value = Number(raw);
        if (Number.isSafeInteger(value) && value > max) max = value;
      }
    }
  }
  return max;
}

function userRecoveryEntry(id: string, parentId: string | null, runId: string, messageId: string, text: string): RecoveryEntry {
  return {
    id,
    parent_id: parentId,
    run_id: runId,
    role: "user",
    message_id: messageId,
    content: [{ type: "text", text }],
  };
}

/**
 * Build the deterministic initial snapshot for one queued run. The platform
 * profile is required to be owner-active and scope-enabled; any other profile
 * problem fails closed and leaves the message queued (scheduler contract).
 *
 * When the session already has prior runs, their confirmed branch is rebuilt
 * from durable store state (see `buildContinuationRecovery`) and carried into
 * `recovery`, with the new run's input appended as the last entry. A session
 * with more than 200 prior runs fails closed (no silent truncation).
 */
export async function buildInitialSnapshot(
  input: SnapshotBuildRequest,
  options: SnapshotBuildOptions = {},
): Promise<BuiltSnapshotWithPrompt> {
  if (typeof input !== "object" || input === null || Array.isArray(input)) {
    throw new AgentCoreError("invalid_input", "snapshot build input must be an object");
  }
  if (typeof options !== "object" || options === null || Array.isArray(options)) {
    throw new AgentCoreError("invalid_input", "snapshot build options must be an object");
  }
  const platform = options.platform ?? input.platform;
  if (typeof platform !== "object" || platform === null || typeof platform.profile !== "function") {
    throw new AgentCoreError("invalid_input", "platform profile port is required");
  }
  const runId = typeof input.runId === "string" ? input.runId : "";
  const ownerUserId = typeof input.ownerUserId === "string" ? input.ownerUserId : "";
  const sessionId = typeof input.sessionId === "string" ? input.sessionId : "";
  const messageId = typeof input.messageId === "string" ? input.messageId : "";
  validateIdentity(runId, sessionId, ownerUserId, messageId);
  const { scopeType, scopeId } = validateSession(input.session, ownerUserId, sessionId);
  const { text } = validateMessage(input.message, ownerUserId, sessionId, messageId);
  const delegation = trimmed(input.delegation);
  if (delegation === "") throw new AgentCoreError("invalid_input", "user delegation is required to build a snapshot");

  const staticProfile = resolveStaticProfile(options.staticProfile);

  // Reads the current allowed profile. PlatformError (owner_inactive/forbidden/
  // unavailable/...) propagates with its frozen classification.
  const profile = await platform.profile({
    ownerUserId,
    scope: { type: scopeType, id: scopeId },
    delegation: input.delegation,
  });
  const normalized = normalizeProfile(profile);
  const effectiveStatic = mergeProfileSkills(profile, options.staticProfile);

  const model = selectProfileModel(normalized, input.message.modelId);
  const reasoningLevel = resolveReasoningLevel(model.reasoning, input.message.reasoningLevel);
  const budget = resolveBudgetMicrocredits(normalized, input.message.budgetMicrocredits);
  const selections = parseSelectionsJson(input.message.selectionsJson);
  const requestedSkills = parseSkillIdsJson(input.message.skillIdsJson);
  // The message's frozen skill version pins are validated fail-closed here but
  // never synthesized from the live profile: an old message with no pins is
  // valid (reads then fail closed), malformed persisted pins do not dispatch.
  parseSkillVersionsJson(input.message.skillVersionsJson);
  // `message.skillIdsJson` is already the send-time frozen selection (defaults
  // ∪ explicitly requested skills). Snapshot build / execution / recovery
  // validate it as an exact list: an empty list stays empty and never
  // re-expands the profile's current defaults. The frozen wire Snapshot schema
  // has no skills/prompt field, so only the lightweight skill index (summary +
  // entry path) is attached to runtime-only `systemPrompt`; full SKILL.md
  // content is loaded on demand via skill.file.read.
  const selectedSkills = resolveSelectedSkills(effectiveStatic, requestedSkills);
  const frozenSkillVersions = selectFrozenSkillVersions(
    selectedSkills.map((skill) => skill.id),
    parseSkillVersionsJson(input.message.skillVersionsJson),
  );
  const skillsSection = formatSkillsPromptSection(selectedSkills);
  const tools: ToolSpec[] = selectProfileTools(normalized, {
    scopeType,
    staticProfile: effectiveStatic,
    hasPinnedSkills: Object.keys(frozenSkillVersions).length > 0,
  });

  // Continuation recovery (prior terminal runs of this session), if any.
  let continuation: Awaited<ReturnType<typeof buildContinuationRecovery>> = null;
  if (input.store !== undefined && input.store !== null) {
    if (
      !isRecord(input.store) ||
      !isRecord(input.store.runs) ||
      typeof input.store.runs.listSessionRunsForRecovery !== "function"
    ) {
      throw new AgentCoreError("invalid_input", "snapshot builder requires the agent store recovery reads");
    }
    continuation = await buildContinuationRecovery({ runId, ownerUserId, sessionId, messageId, store: input.store });
  }

  let recovery: Recovery;
  if (continuation === null) {
    recovery = {
      format: "agent-recovery/v1",
      entries: [userRecoveryEntry("e_1", null, runId, messageId, text)],
      leaf_id: "e_1",
      injected_message_ids: [],
      confirmed_seq: 0,
    };
  } else {
    // Copy so the snapshot owns its ledger.
    const entries: RecoveryEntry[] = continuation.entries.map((entry) => ({ ...entry }));
    let nextId = maxEntryIndex(entries) + 1;
    // Guard against gaps in imported ids: ensure a unique fresh id.
    const usedIds = new Set(entries.map((entry) => entry.id));
    while (usedIds.has(`e_${nextId}`)) nextId += 1;
    const parentId = entries.length > 0 ? entries[entries.length - 1]!.id : null;
    const currentEntry = userRecoveryEntry(`e_${nextId}`, parentId, runId, messageId, text);
    entries.push(currentEntry);
    const injected = [...continuation.injectedMessageIds];
    const checkpoint: RecoveryCheckpoint | null = continuation.checkpoint
      ? { ...continuation.checkpoint }
      : null;
    recovery = {
      format: "agent-recovery/v1",
      entries,
      leaf_id: currentEntry.id,
      injected_message_ids: injected,
      confirmed_seq: 0,
      ...(checkpoint !== null ? { checkpoint } : {}),
    };
  }

  const inputDoc: Snapshot["input"] = selections.length > 0 ? { text, selections } : { text };
  const snapshot: Snapshot = {
    run_id: runId,
    session_id: sessionId,
    definition_id: staticProfile.definitionId,
    definition_version: staticProfile.definitionVersion,
    scope: { type: scopeType, id: scopeId },
    owner_user_id: ownerUserId,
    status: "running",
    model: { id: model.id, context_window: model.contextWindow, max_output_tokens: model.maxOutputTokens },
    input: inputDoc,
    history: [],
    tools,
    budget: { max_steps: normalized.limits.maxSteps, max_cost_microcredits: budget },
    ...(reasoningLevel !== "off" ? { reasoning_level: reasoningLevel } : {}),
    cancel_requested: false,
    recovery,
  };

  const snapshotJson = JSON.stringify(snapshot);
  const validationFrame = JSON.stringify({ type: "snapshot.result", protocol: PROTOCOL, snapshot });
  const validation = validateRawFrame(validationFrame);
  if (!validation.valid) {
    throw new AgentCoreError(
      "invalid_snapshot",
      `built snapshot violates agentprotocol (${validation.code}): ${validation.message}`,
    );
  }
  if (skillsSection === "") {
    return { snapshot, snapshotJson };
  }
  const basePrompt = staticProfile.systemPrompt;
  const systemPrompt = basePrompt.trim() !== "" ? `${basePrompt}\n\n${skillsSection}` : skillsSection;
  return { snapshot, snapshotJson, systemPrompt };
}

/**
 * Returns a `BuildSnapshot` compatible with the B08 scheduler. The optional
 * static profile is validated once at construction so a misconfigured profile
 * fails before the scheduler starts.
 */
export function createSnapshotBuilder(options: SnapshotBuilderOptions = {}): BuildSnapshot {
  if (typeof options !== "object" || options === null || Array.isArray(options)) {
    throw new AgentCoreError("invalid_input", "snapshot builder options must be an object");
  }
  // Validate overrides eagerly at construction, but forward the raw override so
  // omitted `skills` / `resolvedSkills` still inherit live skills from profile().
  resolveStaticProfile(options.staticProfile);
  const rawStaticProfile = options.staticProfile;
  const platform = options.platform;
  if (platform !== undefined && (typeof platform !== "object" || platform === null || typeof platform.profile !== "function")) {
    throw new AgentCoreError("invalid_input", "snapshot builder platform must expose profile()");
  }
  return async (input: SnapshotBuildRequest): Promise<BuiltSnapshot> => {
    return buildInitialSnapshot(input, {
      ...(platform !== undefined ? { platform } : {}),
      ...(rawStaticProfile !== undefined ? { staticProfile: rawStaticProfile } : {}),
      ...(options.now !== undefined ? { now: options.now } : {}),
    });
  };
}
