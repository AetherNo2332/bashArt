/**
 * Column lists and row -> value mappers. Every SQL read in the store uses these
 * lists so a column rename cannot silently drift between modules.
 */
import { AgentStoreError } from './errors.js';
import {
  toBool,
  toInt,
  toNullableText,
  toText,
} from './sql.js';
import { requiredStamp } from './time.js';
import type {
  Approval,
  ApprovalStatus,
  ApprovalView,
  ControlReleaseState,
  ControlState,
  Memory,
  Message,
  Queue,
  Receipt,
  ReceiptStatus,
  Run,
  RunCheckpoint,
  RunEvent,
  RunStatus,
  Session,
  SessionDelegation,
} from './types.js';

type Row = Record<string, unknown>;

export const SESSION_COLUMNS = `id, user_id, scope_type, scope_id, definition_id, definition_version,
  title, status, created_at, updated_at, archived_at, deleted_at`;

export function mapSession(row: Row): Session {
  return {
    id: toText(row['id']),
    ownerUserId: toText(row['user_id']),
    scopeType: toText(row['scope_type']),
    scopeId: toText(row['scope_id']),
    definitionId: toText(row['definition_id']),
    definitionVersion: toInt(row['definition_version']),
    title: toText(row['title']),
    status: toText(row['status']),
    createdAt: requiredStamp(row['created_at'], 'agent_sessions.created_at'),
    updatedAt: requiredStamp(row['updated_at'], 'agent_sessions.updated_at'),
    archivedAt: toNullableText(row['archived_at']),
    deletedAt: toNullableText(row['deleted_at']),
  };
}

export const QUEUE_COLUMNS = `session_id, user_id, paused, revision, active_run_id, updated_at`;

export function mapQueue(row: Row): Queue {
  return {
    sessionId: toText(row['session_id']),
    ownerUserId: toText(row['user_id']),
    paused: toBool(row['paused']),
    revision: toInt(row['revision']),
    activeRunId: toText(row['active_run_id']),
    updatedAt: requiredStamp(row['updated_at'], 'agent_session_queues.updated_at'),
  };
}

export const MESSAGE_COLUMNS = `id, session_id, user_id, text, selections_json, model_id, reasoning_level, skill_ids_json, skill_versions_json,
  budget_microcredits, status, mode, revision, promoted, created_at, updated_at,
  claimed_at, completed_at, withdrawn_at`;

export function mapMessage(row: Row): Message {
  return {
    id: toText(row['id']),
    sessionId: toText(row['session_id']),
    ownerUserId: toText(row['user_id']),
    text: toText(row['text']),
    selectionsJson: toText(row['selections_json']),
    modelId: toText(row['model_id']),
    reasoningLevel: toText(row['reasoning_level']),
    skillIdsJson: toText(row['skill_ids_json']),
    skillVersionsJson: toText(row['skill_versions_json']),
    budgetMicrocredits: toInt(row['budget_microcredits']),
    status: toText(row['status']),
    mode: toText(row['mode']),
    revision: toInt(row['revision']),
    promoted: toBool(row['promoted']),
    createdAt: requiredStamp(row['created_at'], 'agent_messages.created_at'),
    updatedAt: requiredStamp(row['updated_at'], 'agent_messages.updated_at'),
    claimedAt: toNullableText(row['claimed_at']),
    completedAt: toNullableText(row['completed_at']),
    withdrawnAt: toNullableText(row['withdrawn_at']),
  };
}

export const RUN_COLUMNS = `id, session_id, user_id, scope_type, scope_id, message_id, status, model,
  skill_ids_json, skill_versions_json, budget_microcredits, definition_id, definition_version, latest_seq, event_count,
  confirmed_seq, cleanup_pending, error_code, error_message, error_retryable, created_at, updated_at,
  started_at, completed_at,
  control_task_id, control_lease_id, control_worker_id, control_fence, control_epoch,
  control_lease_expires_at, write_expires_at, control_state, control_sealed_at, control_renewed_at,
  control_release_state, control_release_attempt, control_release_error, control_release_status,
  control_release_reason, control_release_last_attempt_at, control_release_next_attempt_at,
  control_release_at, cancel_requested, cancel_reason, cancel_requested_at`;

const CONTROL_STATES: readonly ControlState[] = ['none', 'active', 'sealed', 'released', 'abandoned'];
const RELEASE_STATES: readonly ControlReleaseState[] = ['', 'pending', 'released', 'abandoned'];

function controlState(value: unknown): ControlState {
  const raw = toText(value);
  return (CONTROL_STATES as readonly string[]).includes(raw) ? (raw as ControlState) : 'none';
}

function releaseState(value: unknown): ControlReleaseState {
  const raw = toText(value);
  return (RELEASE_STATES as readonly string[]).includes(raw) ? (raw as ControlReleaseState) : '';
}

export function mapRun(row: Row): Run {
  return {
    id: toText(row['id']),
    sessionId: toText(row['session_id']),
    ownerUserId: toText(row['user_id']),
    scopeType: toText(row['scope_type']),
    scopeId: toText(row['scope_id']),
    messageId: toText(row['message_id']),
    status: toText(row['status']) as RunStatus,
    model: toText(row['model']),
    skillIdsJson: toText(row['skill_ids_json']),
    skillVersionsJson: toText(row['skill_versions_json']),
    budgetMicrocredits: toInt(row['budget_microcredits']),
    definitionId: toText(row['definition_id']),
    definitionVersion: toInt(row['definition_version']),
    latestSeq: toInt(row['latest_seq']),
    eventCount: toInt(row['event_count']),
    confirmedSeq: toInt(row['confirmed_seq']),
    cleanupPending: toBool(row['cleanup_pending']),
    errorCode: toText(row['error_code']),
    errorMessage: toText(row['error_message']),
    errorRetryable: toBool(row['error_retryable']),
    createdAt: requiredStamp(row['created_at'], 'agent_runs.created_at'),
    updatedAt: requiredStamp(row['updated_at'], 'agent_runs.updated_at'),
    startedAt: toNullableText(row['started_at']),
    completedAt: toNullableText(row['completed_at']),
    control: {
      taskId: toText(row['control_task_id']),
      leaseId: toText(row['control_lease_id']),
      workerId: toText(row['control_worker_id']),
      fence: toInt(row['control_fence']),
      epoch: toInt(row['control_epoch']),
      leaseExpiresAt: toNullableText(row['control_lease_expires_at']),
      writeExpiresAt: toNullableText(row['write_expires_at']),
      state: controlState(row['control_state']),
      sealedAt: toNullableText(row['control_sealed_at']),
      renewedAt: toNullableText(row['control_renewed_at']),
      releaseState: releaseState(row['control_release_state']),
      releaseAttempt: toInt(row['control_release_attempt']),
      releaseError: toText(row['control_release_error']),
      releaseStatus: toText(row['control_release_status']),
      releaseReason: toText(row['control_release_reason']),
      releaseLastAttemptAt: toNullableText(row['control_release_last_attempt_at']),
      releaseNextAttemptAt: toNullableText(row['control_release_next_attempt_at']),
      releaseAt: toNullableText(row['control_release_at']),
      cancelRequested: toBool(row['cancel_requested']),
      cancelReason: toText(row['cancel_reason']),
      cancelRequestedAt: toNullableText(row['cancel_requested_at']),
    },
  };
}

export function mapRunEvent(row: Row): RunEvent {
  return {
    seq: toInt(row['seq']),
    runId: toText(row['run_id']),
    kind: toText(row['kind']),
    payloadJson: toText(row['payload_json']),
    eventId: toNullableText(row['event_id']),
    createdAt: requiredStamp(row['created_at'], 'agent_run_events.created_at'),
  };
}

export const CHECKPOINT_COLUMNS = `run_id, checkpoint_id, summary, through_entry_id, confirmed_seq,
  created_at, updated_at`;

export function mapCheckpoint(row: Row): RunCheckpoint {
  return {
    runId: toText(row['run_id']),
    checkpointId: toText(row['checkpoint_id']),
    summary: toText(row['summary']),
    throughEntryId: toText(row['through_entry_id']),
    confirmedSeq: toInt(row['confirmed_seq']),
    createdAt: requiredStamp(row['created_at'], 'agent_run_checkpoints.created_at'),
    updatedAt: requiredStamp(row['updated_at'], 'agent_run_checkpoints.updated_at'),
  };
}

export const APPROVAL_COLUMNS = `id, owner_user_id, run_id, operation_id, target_kind, target_id,
  definition_id, definition_version, tool_name, tool_version, call_digest, binding_digest,
  summary, status, requested_at, expires_at, decided_at, decided_by, updated_at,
  credential, credential_expires_at, credential_updated_at, consumed_at`;

const APPROVAL_STATUSES: readonly ApprovalStatus[] = ['pending', 'approved', 'denied', 'expired'];

function approvalStatus(value: unknown): ApprovalStatus {
  const raw = toText(value);
  return (APPROVAL_STATUSES as readonly string[]).includes(raw) ? (raw as ApprovalStatus) : 'pending';
}

export function mapApproval(row: Row): Approval {
  return {
    id: toText(row['id']),
    ownerUserId: toText(row['owner_user_id']),
    runId: toText(row['run_id']),
    operationId: toText(row['operation_id']),
    targetKind: toText(row['target_kind']),
    targetId: toText(row['target_id']),
    definitionId: toText(row['definition_id']),
    definitionVersion: toInt(row['definition_version']),
    toolName: toText(row['tool_name']),
    toolVersion: toInt(row['tool_version']),
    callDigest: toText(row['call_digest']),
    bindingDigest: toText(row['binding_digest']),
    summary: toText(row['summary']),
    status: approvalStatus(row['status']),
    requestedAt: requiredStamp(row['requested_at'], 'agent_approvals.requested_at'),
    expiresAt: requiredStamp(row['expires_at'], 'agent_approvals.expires_at'),
    decidedAt: toNullableText(row['decided_at']),
    decidedBy: toText(row['decided_by']),
    updatedAt: requiredStamp(row['updated_at'], 'agent_approvals.updated_at'),
    credential: toText(row['credential']),
    credentialExpiresAt: toNullableText(row['credential_expires_at']),
    credentialUpdatedAt: toNullableText(row['credential_updated_at']),
    consumedAt: toNullableText(row['consumed_at']),
  };
}

/** Strip every credential-bearing field before an approval leaves the store. */
export function toApprovalView(approval: Approval): ApprovalView {
  return {
    id: approval.id,
    ownerUserId: approval.ownerUserId,
    runId: approval.runId,
    operationId: approval.operationId,
    targetKind: approval.targetKind,
    targetId: approval.targetId,
    definitionId: approval.definitionId,
    definitionVersion: approval.definitionVersion,
    toolName: approval.toolName,
    toolVersion: approval.toolVersion,
    callDigest: approval.callDigest,
    bindingDigest: approval.bindingDigest,
    summary: approval.summary,
    status: approval.status,
    requestedAt: approval.requestedAt,
    expiresAt: approval.expiresAt,
    decidedAt: approval.decidedAt,
    decidedBy: approval.decidedBy,
    updatedAt: approval.updatedAt,
    hasCredential: approval.credential !== '',
    consumedAt: approval.consumedAt,
  };
}

export const RECEIPT_COLUMNS = `operation_key, owner_user_id, run_id, call_id, tool_name, tool_version,
  request_digest, status, intent_json, result_json, created_at, updated_at`;

const RECEIPT_STATUSES: readonly ReceiptStatus[] = ['intent', 'succeeded', 'failed'];

function receiptStatus(value: unknown): ReceiptStatus {
  const raw = toText(value);
  return (RECEIPT_STATUSES as readonly string[]).includes(raw) ? (raw as ReceiptStatus) : 'intent';
}

export function mapReceipt(row: Row): Receipt {
  return {
    operationKey: toText(row['operation_key']),
    ownerUserId: toText(row['owner_user_id']),
    runId: toText(row['run_id']),
    callId: toText(row['call_id']),
    toolName: toText(row['tool_name']),
    toolVersion: toInt(row['tool_version']),
    requestDigest: toText(row['request_digest']),
    status: receiptStatus(row['status']),
    intentJson: toText(row['intent_json']),
    resultJson: toText(row['result_json']),
    createdAt: requiredStamp(row['created_at'], 'agent_receipts.created_at'),
    updatedAt: requiredStamp(row['updated_at'], 'agent_receipts.updated_at'),
  };
}

export const MEMORY_COLUMNS = `owner_user_id, scope_type, scope_id, namespace, key, content, version,
  expires_at, created_at, updated_at`;

export function mapMemory(row: Row): Memory {
  return {
    ownerUserId: toText(row['owner_user_id']),
    scopeType: toText(row['scope_type']),
    scopeId: toText(row['scope_id']),
    namespace: toText(row['namespace']),
    key: toText(row['key']),
    content: toText(row['content']),
    version: toInt(row['version']),
    expiresAt: toNullableText(row['expires_at']),
    createdAt: requiredStamp(row['created_at'], 'agent_memories.created_at'),
    updatedAt: requiredStamp(row['updated_at'], 'agent_memories.updated_at'),
  };
}

export const DELEGATION_COLUMNS = `session_id, user_id, delegation, issued_at, expires_at, updated_at`;

export function mapDelegation(row: Row): SessionDelegation {
  return {
    sessionId: toText(row['session_id']),
    ownerUserId: toText(row['user_id']),
    delegation: toText(row['delegation']),
    issuedAt: requiredStamp(row['issued_at'], 'agent_session_delegations.issued_at'),
    expiresAt: requiredStamp(row['expires_at'], 'agent_session_delegations.expires_at'),
    updatedAt: requiredStamp(row['updated_at'], 'agent_session_delegations.updated_at'),
  };
}

export function requireRow<T>(row: T | undefined, message: string): T {
  if (row === undefined) throw new AgentStoreError('internal', message);
  return row;
}
