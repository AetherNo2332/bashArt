import { useCallback, useRef, useState } from "react";
import { CANVAS_TEXT_DRAFT_DEBOUNCE_MS, createCanvasTextDraftQueue, type CanvasTextDraftValue } from "./canvas-text-draft-queue";

export function useCanvasTextDraft(publish: (draft: CanvasTextDraftValue) => boolean, delayMs: number = CANVAS_TEXT_DRAFT_DEBOUNCE_MS) {
    const publishRef = useRef(publish);
    publishRef.current = publish;
    const [pending, setPending] = useState(false);
    const queueRef = useRef<ReturnType<typeof createCanvasTextDraftQueue> | undefined>(undefined);
    queueRef.current ??= createCanvasTextDraftQueue({ delayMs, publish: (draft) => publishRef.current(draft), onPendingChange: setPending });

    const schedule = useCallback((draft: CanvasTextDraftValue) => queueRef.current!.schedule(draft), []);
    const commitImmediate = useCallback((draft: CanvasTextDraftValue) => queueRef.current!.commitImmediate(draft), []);
    const flush = useCallback(() => queueRef.current!.flush(), []);
    const cancel = useCallback(() => queueRef.current!.cancel(), []);
    const hasPending = useCallback(() => queueRef.current!.hasPending(), []);

    return { pending, schedule, commitImmediate, flush, cancel, hasPending };
}
