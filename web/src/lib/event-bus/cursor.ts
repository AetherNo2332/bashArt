import type { EventCursor, EventEnvelope } from "./contracts";

function normalizeSeq(value: unknown): number {
    return typeof value === "number" && Number.isSafeInteger(value) && value >= 0 ? value : 0;
}

function normalizeRevision(value: unknown): number | undefined {
    return typeof value === "number" && Number.isSafeInteger(value) && value >= 0 ? value : undefined;
}

/**
 * Transport input is untrusted: malformed cursors collapse to the oldest
 * possible position instead of throwing.
 */
export function normalizeCursor(cursor?: Partial<EventCursor> | null): EventCursor {
    const seq = normalizeSeq(cursor?.seq);
    const revision = normalizeRevision(cursor?.revision);
    const eventId = typeof cursor?.eventId === "string" && cursor.eventId ? cursor.eventId : undefined;
    return {
        seq,
        ...(revision !== undefined ? { revision } : {}),
        ...(eventId !== undefined ? { eventId } : {}),
    };
}

/** Negative when `a` is older than `b`, positive when newer, zero when equal. */
export function compareCursor(a: EventCursor, b: EventCursor): number {
    const left = normalizeCursor(a);
    const right = normalizeCursor(b);
    if (left.seq !== right.seq) return left.seq < right.seq ? -1 : 1;
    const leftRevision = left.revision ?? 0;
    const rightRevision = right.revision ?? 0;
    if (leftRevision === rightRevision) return 0;
    return leftRevision < rightRevision ? -1 : 1;
}

export function mergeCursorMax(a: EventCursor, b: EventCursor): EventCursor {
    const left = normalizeCursor(a);
    const right = normalizeCursor(b);
    return compareCursor(left, right) >= 0 ? left : right;
}

export function cursorFromEnvelope(envelope: EventEnvelope): EventCursor {
    return normalizeCursor({ seq: envelope.seq, revision: envelope.revision, eventId: envelope.eventId });
}

export function isAfterCursor(envelope: EventEnvelope, cursor: EventCursor): boolean {
    return compareCursor(cursorFromEnvelope(envelope), normalizeCursor(cursor)) > 0;
}
