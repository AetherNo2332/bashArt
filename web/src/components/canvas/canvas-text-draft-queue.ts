// Interaction-state text drafts are aggregated here before they are translated
// into a business-node write. Composition/IME results deliberately bypass the
// timer so concurrent three-way merges stay immediate.
export const CANVAS_TEXT_DRAFT_DEBOUNCE_MS = 400;

export type CanvasTextDraftValue = {
    nodeId: string;
    title: string;
    content: string;
    richText: Record<string, unknown>;
    locked: boolean;
    // Captured from the render that produced the draft, so a flush during a
    // node switch still checks the lease of the node the text belongs to.
    input: () => boolean;
    write: (nodeId: string, title: string, content: string, richText: Record<string, unknown>) => void | Promise<void>;
};

type QueueOptions = {
    delayMs?: number;
    publish: (draft: CanvasTextDraftValue) => boolean;
    onPendingChange?: (pending: boolean) => void;
    setTimer?: (callback: () => void, delayMs: number) => ReturnType<typeof setTimeout>;
    clearTimer?: (handle: ReturnType<typeof setTimeout>) => void;
};

export function createCanvasTextDraftQueue(options: QueueOptions) {
    const delayMs = options.delayMs ?? CANVAS_TEXT_DRAFT_DEBOUNCE_MS;
    const setTimer = options.setTimer ?? ((callback, ms) => setTimeout(callback, ms));
    const clearTimer = options.clearTimer ?? ((handle) => clearTimeout(handle));
    let pending: CanvasTextDraftValue | null = null;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let notified = false;

    const notify = (next: boolean) => {
        if (notified === next) return;
        notified = next;
        options.onPendingChange?.(next);
    };
    const clearScheduled = () => {
        if (timer !== undefined) clearTimer(timer);
        timer = undefined;
    };
    const flush = () => {
        clearScheduled();
        const draft = pending;
        if (!draft) return false;
        pending = null;
        notify(false);
        // A rejected gate keeps the draft for a later blur/close flush instead
        // of silently dropping the user's text.
        if (!options.publish(draft)) {
            pending = draft;
            notify(true);
            return false;
        }
        return true;
    };
    return {
        schedule(draft: CanvasTextDraftValue) {
            const wasPending = pending !== null;
            pending = draft;
            if (!wasPending) notify(true);
            clearScheduled();
            timer = setTimer(() => {
                timer = undefined;
                flush();
            }, delayMs);
        },
        // IME composition results carry their own three-way merge and must be
        // published at compositionend, not after the debounce window.
        commitImmediate(draft: CanvasTextDraftValue) {
            clearScheduled();
            pending = null;
            notify(false);
            if (!options.publish(draft)) {
                pending = draft;
                notify(true);
                return false;
            }
            return true;
        },
        flush,
        cancel() {
            clearScheduled();
            pending = null;
            notify(false);
        },
        hasPending: () => pending !== null,
    };
}

// Remote node content must never overwrite an unsynced local draft. After the
// write is acknowledged (lease no longer pending) the normal three-way/sync
// path realigns the editor with the business store.
export function shouldApplyRemoteCanvasText(options: { open: boolean; composing: boolean; hasPendingDraft: boolean; hasUnsavedLease: boolean }) {
    return options.open && !options.composing && !options.hasPendingDraft && !options.hasUnsavedLease;
}
