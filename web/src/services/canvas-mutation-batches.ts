import type { CanvasOperation, CanvasOperationsRequest, RemoteUserDataSummary } from "@/services/api/user-data";
import type { CanvasEventDto } from "@/services/api/canvas-events";

// ApplyUserCanvasOperations accepts at most 500 operations per transaction.
const batchLimit = 500;
export type CanvasMutationBatchState = {
    request: CanvasOperationsRequest;
    remainingOperations?: CanvasOperation[];
};
type MutationResponse = { project: RemoteUserDataSummary & { revision: number }; mutationId: string; receipt?: CanvasEventDto };

/**
 * W1(E-A) 纯判定：写响应 receipt 只作自写 ACK 等值证据。
 * 命中条件=operationId 属于本批已知 mutationId 且 documentEpoch 与当前确认基线一致；
 * null/undefined（后端 S1 幂等重放）一律返回 null，交由事件页 ACK 路径，不伪造回执。
 * 只读 receipt 的身份/世代字段，绝不读 receipt.changes（D3「写响应不直接安装」不变）。
 */
export function matchCanvasReceiptSelfAck(
    receipt: CanvasEventDto | null | undefined,
    knownMutationIds: readonly string[],
    baselineDocumentEpoch?: string,
): string | null {
    if (!receipt || typeof receipt.operationId !== "string" || !receipt.operationId) return null;
    if (!knownMutationIds.includes(receipt.operationId)) return null;
    if (baselineDocumentEpoch && receipt.documentEpoch !== baselineDocumentEpoch) return null;
    return receipt.operationId;
}

/** Persist each exact request before sending; keep the last request until the caller acknowledges the full snapshot. */
export async function submitCanvasMutationBatches(
    state: CanvasMutationBatchState,
    deps: {
        persist: () => Promise<void>;
        assertSession: () => void;
        send: (request: CanvasOperationsRequest) => Promise<MutationResponse>;
        newId: () => string;
    },
) {
    deps.assertSession();
    if (state.request.operations.length > batchLimit) {
        state.remainingOperations = [...state.request.operations.slice(batchLimit), ...(state.remainingOperations || [])];
        state.request = { ...state.request, operations: state.request.operations.slice(0, batchLimit) };
    }
    for (;;) {
        await deps.persist();
        deps.assertSession();
        const response = await deps.send(state.request);
        deps.assertSession();
        if (!Number.isSafeInteger(response.project.revision)) throw new Error("服务端未返回有效画布版本");
        if (!state.remainingOperations?.length) return response;
        // If this checkpoint fails, the persisted previous batch can be replayed
        // with its receipt. No later batch is sent before its journal is durable.
        state.request = {
            ...state.request,
            mutationId: deps.newId(),
            baseRevision: response.project.revision,
            operations: state.remainingOperations.slice(0, batchLimit),
        };
        state.remainingOperations = state.remainingOperations.slice(batchLimit);
    }
}
