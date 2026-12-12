import { afterEach, beforeEach, describe, expect, jest, test } from "bun:test";
import { readFileSync } from "node:fs";
import { CANVAS_TEXT_DRAFT_DEBOUNCE_MS, createCanvasTextDraftQueue, shouldApplyRemoteCanvasText, type CanvasTextDraftValue } from "../src/components/canvas/canvas-text-draft-queue";

type Write = [string, string, string, Record<string, unknown>];

function fixture() {
    const writes: Write[] = [];
    let accepted = true;
    const inputCalls: string[] = [];
    const draft = (nodeId: string, content: string, title = "title"): CanvasTextDraftValue => ({
        nodeId,
        title,
        content,
        richText: { type: "doc", content: [{ type: "paragraph", content: content ? [{ type: "text", text: content }] : [] }] },
        locked: false,
        input: () => {
            inputCalls.push(nodeId);
            return accepted;
        },
        write: (...args) => {
            writes.push(args);
        },
    });
    const queue = createCanvasTextDraftQueue({
        delayMs: CANVAS_TEXT_DRAFT_DEBOUNCE_MS,
        publish: (value) => {
            if (!accepted || !value.input()) return false;
            value.write(value.nodeId, value.title, value.content, value.richText);
            return true;
        },
    });
    return {
        queue,
        writes,
        inputCalls,
        draft,
        gate: (value: boolean) => {
            accepted = value;
        },
    };
}

describe("canvas text draft aggregation", () => {
    beforeEach(() => {
        jest.useFakeTimers();
    });
    afterEach(() => {
        jest.useRealTimers();
    });

    test("consecutive editor updates write once with the last draft", () => {
        const f = fixture();
        for (let i = 0; i < 12; i++) f.queue.schedule(f.draft("node", `text-${i}`));
        jest.advanceTimersByTime(CANVAS_TEXT_DRAFT_DEBOUNCE_MS - 1);
        expect(f.writes).toHaveLength(0);
        expect(f.queue.hasPending()).toBe(true);
        jest.advanceTimersByTime(1);
        expect(f.writes).toHaveLength(1);
        expect(f.writes[0]!.slice(0, 3)).toEqual(["node", "title", "text-11"]);
        expect(f.queue.hasPending()).toBe(false);
    });

    test("close/flush writes the last segment and is idempotent with blur", () => {
        const f = fixture();
        f.queue.schedule(f.draft("node", "未提交段落"));
        jest.advanceTimersByTime(50);
        expect(f.queue.flush()).toBe(true);
        expect(f.queue.flush()).toBe(false);
        expect(f.writes).toHaveLength(1);
        expect(f.writes[0]![2]).toBe("未提交段落");
        jest.advanceTimersByTime(2000);
        expect(f.writes).toHaveLength(1);
    });

    test("a node switch flush writes the original node and uses its lease gate", () => {
        const f = fixture();
        f.queue.schedule(f.draft("old-node", "old text"));
        const nextNodeDraft = f.draft("new-node", "new text");
        expect(nextNodeDraft.nodeId).toBe("new-node");
        f.queue.flush();
        expect(f.writes).toHaveLength(1);
        expect(f.writes[0]![0]).toBe("old-node");
        expect(f.inputCalls).toEqual(["old-node"]);
    });

    test("compositionend commit is immediate and cancels the aggregated draft", () => {
        const f = fixture();
        f.queue.schedule(f.draft("node", "合成前"));
        f.queue.commitImmediate(f.draft("node", "三方合并结果"));
        expect(f.writes).toHaveLength(1);
        expect(f.writes[0]![2]).toBe("三方合并结果");
        expect(f.queue.hasPending()).toBe(false);
        jest.advanceTimersByTime(2000);
        expect(f.writes).toHaveLength(1);
    });

    test("a rejected gate keeps the draft for a later flush", () => {
        const f = fixture();
        f.gate(false);
        f.queue.schedule(f.draft("node", "保留草稿"));
        jest.advanceTimersByTime(CANVAS_TEXT_DRAFT_DEBOUNCE_MS);
        expect(f.writes).toHaveLength(0);
        expect(f.queue.hasPending()).toBe(true);
        f.gate(true);
        expect(f.queue.flush()).toBe(true);
        expect(f.writes[0]![2]).toBe("保留草稿");
    });
});

describe("remote canvas text alignment guard", () => {
    test("pending local draft or unsynced lease blocks remote overwrite", () => {
        expect(shouldApplyRemoteCanvasText({ open: true, composing: false, hasPendingDraft: true, hasUnsavedLease: false })).toBe(false);
        expect(shouldApplyRemoteCanvasText({ open: true, composing: false, hasPendingDraft: false, hasUnsavedLease: true })).toBe(false);
        expect(shouldApplyRemoteCanvasText({ open: true, composing: true, hasPendingDraft: false, hasUnsavedLease: false })).toBe(false);
        expect(shouldApplyRemoteCanvasText({ open: false, composing: false, hasPendingDraft: false, hasUnsavedLease: false })).toBe(false);
        expect(shouldApplyRemoteCanvasText({ open: true, composing: false, hasPendingDraft: false, hasUnsavedLease: false })).toBe(true);
    });
});

describe("modal wiring", () => {
    const source = readFileSync(new URL("../src/components/canvas/canvas-text-editor-modal.tsx", import.meta.url), "utf8");

    test("typing is scheduled, IME commit is immediate, flush covers close/blur/unmount", () => {
        expect(source).toContain("schedule(makeDraft(updated.getText");
        expect(source).toContain("commitImmediateRef.current(makeDraft(merged.content, merged.richText))");
        expect(source).toContain("commitImmediate(makeDraft(merged, {}))");
        expect(source).toContain("if (previous.open && (previous.nodeId !== next.nodeId || !next.open)) flush();");
        expect(source).toContain("useEffect(() => () => { flushRef.current(); }, []);");
        expect(source).toContain("const close = () => {\n        flush();\n        onClose();");
        expect(source.match(/onBlur=\{\(\) => flush\(\)\}/g)).toHaveLength(2);
        expect(source).toContain("onBlur: () => {\n            flushRef.current();");
    });

    test("the lease gate, locked check and three-way merge remain on the write path", () => {
        expect(source).toContain("if (!draft.nodeId || draft.locked || !draft.input()) return false;");
        expect(source).toContain("mergeCanvasRichText(base.richText, remote, active.getJSON())");
        expect(source).toContain("mergeCanvasText(base.content, draftRef.current.node?.metadata?.content || \"\", event.currentTarget.value)");
        expect(source).toContain("hasPendingDraft: hasPending(), hasUnsavedLease: textLease.pending");
    });
});
