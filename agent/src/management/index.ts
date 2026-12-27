/**
 * Node Agent management surface (B07): gateway header/token authentication
 * (`../auth`), facades over the Node-owned Agent store, private HTTP handler
 * and persistent Run SSE.
 *
 * Mounting (B08/B10):
 *   const { createManagementHandler } = await import('./management/index.js');
 *   const handler = createManagementHandler({ store, config: { delegationKey, clockSkewMs } });
 *   const server = handler.createServer();          // or mount handler.handle on a composite server
 */
export { createManagementHandler, createManagementServer, matchPublicRoute, decodeRevision } from './handler.js';
export type { ManagementHandler, RouteMatch } from './handler.js';
export {
  DEFAULT_DEFINITION_ID,
  DEFAULT_DEFINITION_VERSION,
  DEFAULT_SSE_BATCH_LIMIT,
  DEFAULT_SSE_POLL_INTERVAL_MS,
  readManagementConfigFromEnv,
  resolveManagementConfig,
} from './config.js';
export type {
  ManagementConfig,
  ManagementEnvOptions,
  ManagementHandlerOptions,
  ResolvedManagementConfig,
} from './config.js';
export { ManagementService, createManagementService } from './service.js';
export type {
  DecideApprovalManagementInput,
  SendManagementInput,
  UpdateQueueManagementInput,
} from './service.js';
export { httpStatusForError, platformErrorCodeFor } from './errors.js';
export {
  DEFAULT_SESSION_EVENTS_FALLBACK_POLL_MS,
  DEFAULT_SESSION_EVENTS_HEARTBEAT_MS,
  parseAfterCursor,
  sessionEventsFingerprint,
  streamRunEvents,
  streamSessionEvents,
} from './sse.js';
export type {
  RunStreamPort,
  SessionEventDTO,
  SessionEventsHub,
  SessionEventsPort,
  SessionEventsState,
  SessionEventsWakeHub,
  SessionEventsWakeSource,
  StreamRunEventsOptions,
  StreamSessionEventsOptions,
} from './sse.js';
export { goJsonString, sendFingerprint, sendFingerprintBody } from './fingerprint.js';
export type { SendFingerprintInput } from './fingerprint.js';
export {
  approvalBindingDTO,
  approvalViewDTO,
  cancelResultDTO,
  deleteResultDTO,
  eventDTO,
  messageDTO,
  queueDTO,
  rfc3339Nano,
  runDTO,
  runPageDTO,
  sendResultDTO,
  sessionDTO,
  sessionPageDTO,
  withdrawResultDTO,
} from './dto.js';
export type {
  ApprovalBindingDTO,
  ApprovalViewDTO,
  CancelResultDTO,
  DeleteResultDTO,
  EventDTO,
  QueuedMessageDTO,
  QueueDTO,
  RunDetailDTO,
  RunDTO,
  RunErrorDTO,
  RunPageDTO,
  ScopeRefDTO,
  SendResultDTO,
  SessionCheckpointDTO,
  SessionContextDTO,
  SessionContextModelDTO,
  SessionDTO,
  SessionMessageDTO,
  SessionMessagePageDTO,
  SessionMessageToolCallDTO,
  SessionPageDTO,
  SessionTraceDTO,
  SessionTraceRowDTO,
  SessionTraceStatsDTO,
  SessionUsageDTO,
  WithdrawResultDTO,
} from './dto.js';
