// PR189 D2 / P2-D2-09 supplementary evidence.
// Count caliber (actual files): this file = 5 pure-function cases + 3 production-chain cases;
// canvas-projection-event-hook.test.tsx = 1 case (browser-UI evidence gap harness).
// The old "function-level 4, hook-level 2" mapping is inaccurate and must not be reused.
import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import localforage from "localforage";

import { canvasAppearanceForTheme, DEFAULT_CANVAS_BACKGROUND_MODE, normalizeCanvasAppearance } from "../src/lib/canvas/canvas-appearance";
import { applyCanvasChangeSet } from "../src/lib/canvas/canvas-changes";
import { canvasContentHash, sameCanvasContent } from "../src/lib/canvas/canvas-content";
import { normalizeCanvasProject } from "../src/lib/canvas/canvas-document-normalization";
import { rebaseCanvasLocalEdits } from "../src/lib/canvas/canvas-sync-rebase";
import { setActiveUserScope } from "../src/lib/user-scope";
import { installCanvasProjectionEvent } from "../src/pages/canvas/install-canvas-projection-event";
import {
    CANVAS_EVENT_CONFIRM_BASELINES_KEY,
    CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY,
    configureCanvasPairLocks,
    consumeCanvasEvents,
    createCanvasConfirmPairStore,
    disposeCanvasEventCatchUps,
    readCanvasEventConfirmCheckpoint,
    type CanvasEventConsumerDeps,
    type CanvasEventDto,
    type CanvasEventPageDto,
    type CanvasPairLocks,
} from "../src/services/canvas-event-consumer";
import { flushCanvasStorePersistence, useCanvasStore, type CanvasProject } from "../src/stores/canvas/use-canvas-store";
import { CanvasNodeType, type CanvasAssistantSession, type CanvasConnection, type CanvasNodeData } from "../src/types/canvas";

const node = (id: string, title = id): CanvasNodeData => ({ id, type: CanvasNodeType.Text, title, position: { x: 0, y: 0 }, width: 100, height: 80 });
const connection = (id: string, from: string, to: string): CanvasConnection => ({ id, fromNodeId: from, toNodeId: to });
const session = (id: string, title: string): CanvasAssistantSession => ({ id, title, messages: [], createdAt: "2026-12-06", updatedAt: "2026-12-06" });

function project(patch: Partial<CanvasProject> = {}): CanvasProject {
    return {
        id: "canvas",
        revision: 1,
        title: "Canvas",
        createdAt: "2026-12-06",
        updatedAt: "2026-12-06",
        nodes: [node("base")],
        connections: [connection("base-edge", "base", "base")],
        chatSessions: [session("base-session", "Base session")],
        activeChatId: "base-session",
        appearance: canvasAppearanceForTheme("light"),
        backgroundMode: DEFAULT_CANVAS_BACKGROUND_MODE,
        showImageInfo: false,
        referenceFieldsVersion: 1,
        viewport: { x: 0, y: 0, k: 1 },
        previsScenes: [],
        ...patch,
    };
}

const fallbackTheme = "light" as const;

describe("installCanvasProjectionEvent（source=event 完整投影安装）", () => {
    test("非节点字段事件：页面无本地编辑时完整采用 project（含 appearance/backgroundMode/chatSessions/activeChatId/showImageInfo/referenceFieldsVersion）", () => {
        const previous = project();
        const remote = project({
            revision: 2,
            nodes: [node("remote")],
            connections: [connection("remote-edge", "remote", "remote")],
            chatSessions: [session("remote-session", "Remote session")],
            activeChatId: "remote-session",
            appearance: canvasAppearanceForTheme("dark"),
            backgroundMode: "lines",
            showImageInfo: true,
            referenceFieldsVersion: 2,
        });
        const editor = {
            nodes: previous.nodes,
            connections: previous.connections,
            chatSessions: previous.chatSessions,
            activeChatId: previous.activeChatId,
            canvasAppearance: previous.appearance!,
            backgroundMode: previous.backgroundMode,
            showImageInfo: previous.showImageInfo,
            referenceFieldsVersion: previous.referenceFieldsVersion,
        };
        const { snapshot, preservedFields } = installCanvasProjectionEvent({ previous, project: remote, editor, fallbackTheme });
        expect(preservedFields).toEqual([]);
        expect(snapshot.nodes).toBe(remote.nodes);
        expect(snapshot.connections).toBe(remote.connections);
        expect(snapshot.chatSessions).toBe(remote.chatSessions);
        expect(snapshot.activeChatId).toBe("remote-session");
        expect(snapshot.backgroundMode).toBe("lines");
        expect(snapshot.showImageInfo).toBe(true);
        expect(snapshot.referenceFieldsVersion).toBe(2);
        expect(snapshot.canvasAppearance).toEqual(canvasAppearanceForTheme("dark"));
    });

    test("reset 语义：kind=reset 的完整投影同样安装非节点字段，页面快照与 project 一致", () => {
        const previous = project({ backgroundMode: "dots", showImageInfo: false, chatSessions: [session("before", "Before reset")] });
        const resetProject = project({
            revision: 9,
            nodes: [node("after-reset")],
            connections: [],
            chatSessions: [session("after", "After reset")],
            activeChatId: "after",
            appearance: canvasAppearanceForTheme("dark"),
            backgroundMode: "blank",
            showImageInfo: true,
            referenceFieldsVersion: 3,
        });
        const editor = {
            nodes: previous.nodes,
            connections: previous.connections,
            chatSessions: previous.chatSessions,
            activeChatId: previous.activeChatId,
            canvasAppearance: previous.appearance!,
            backgroundMode: previous.backgroundMode,
            showImageInfo: previous.showImageInfo,
            referenceFieldsVersion: previous.referenceFieldsVersion,
        };
        const { snapshot, preservedFields } = installCanvasProjectionEvent({ previous, project: resetProject, editor, fallbackTheme });
        expect(preservedFields).toEqual([]);
        expect(snapshot.chatSessions).toEqual(resetProject.chatSessions);
        expect(snapshot.backgroundMode).toBe("blank");
        expect(snapshot.showImageInfo).toBe(true);
        expect(snapshot.activeChatId).toBe("after");
        expect(snapshot.canvasAppearance).toEqual(canvasAppearanceForTheme("dark"));
    });

    test("debounce 未落盘本地编辑按字段保留：本地 chatSessions/appearance 不被事件覆盖，未编辑字段采用 project", () => {
        const previous = project();
        const localSessions = [session("local-session", "Local draft session")];
        const localAppearance = canvasAppearanceForTheme("dark");
        const remote = project({
            revision: 4,
            nodes: [node("remote-nodes")],
            chatSessions: [session("remote-session", "Remote session")],
            activeChatId: "remote-session",
            appearance: canvasAppearanceForTheme("light"),
            backgroundMode: "lines",
            showImageInfo: true,
        });
        const editor = {
            nodes: previous.nodes,
            connections: previous.connections,
            chatSessions: localSessions,
            activeChatId: "local-session",
            canvasAppearance: localAppearance,
            backgroundMode: previous.backgroundMode,
            showImageInfo: previous.showImageInfo,
            referenceFieldsVersion: previous.referenceFieldsVersion,
        };
        const { snapshot, preservedFields } = installCanvasProjectionEvent({ previous, project: remote, editor, fallbackTheme });
        expect(preservedFields.sort()).toEqual(["activeChatId", "canvasAppearance", "chatSessions"]);
        // 本地替换会话与远端新增会话不相交：两侧都保留，服务端在保存时裁决冲突。
        expect(snapshot.chatSessions).toEqual([...remote.chatSessions, ...localSessions]);
        expect(snapshot.activeChatId).toBe("local-session");
        expect(snapshot.canvasAppearance).toBe(localAppearance);
        // 未编辑字段采用远端：节点/连线/背景/图片信息。
        expect(snapshot.nodes).toBe(remote.nodes);
        expect(snapshot.backgroundMode).toBe("lines");
        expect(snapshot.showImageInfo).toBe(true);
    });

    test("实体数组逐项合并：本地改 A 时仍安装远端新增 B，不能把 B 当作本地删除", () => {
        const previous = project({ nodes: [node("a", "A"), node("b", "B")], connections: [], chatSessions: [] });
        const editor = {
            nodes: [node("a", "A-local"), node("b", "B")],
            connections: previous.connections,
            chatSessions: previous.chatSessions,
            activeChatId: previous.activeChatId,
            canvasAppearance: previous.appearance!,
            backgroundMode: previous.backgroundMode,
            showImageInfo: previous.showImageInfo,
            referenceFieldsVersion: previous.referenceFieldsVersion,
        };
        const remote = project({ revision: 2, nodes: [node("a", "A"), node("b", "B"), node("c", "C")], connections: [], chatSessions: [] });
        const { snapshot, projection } = installCanvasProjectionEvent({ previous, project: remote, editor, fallbackTheme });
        expect(snapshot.nodes.map((item) => [item.id, item.title])).toEqual([
            ["a", "A-local"],
            ["b", "B"],
            ["c", "C"],
        ]);
        expect(projection.nodes.map((item) => item.title)).toEqual(["A", "B", "C"]);
    });

    test("确认推进后本地节点编辑回写：安装快照已携带 project 非节点字段，回写不复活旧值", () => {
        const previous = project({ chatSessions: [session("old", "Old remote")], backgroundMode: "dots", showImageInfo: false });
        const remote = project({
            revision: 5,
            nodes: [node("remote-node")],
            chatSessions: [session("new", "New remote")],
            activeChatId: "new",
            appearance: canvasAppearanceForTheme("dark"),
            backgroundMode: "lines",
            showImageInfo: true,
        });
        const editor = {
            nodes: previous.nodes,
            connections: previous.connections,
            chatSessions: previous.chatSessions,
            activeChatId: previous.activeChatId,
            canvasAppearance: previous.appearance!,
            backgroundMode: previous.backgroundMode,
            showImageInfo: previous.showImageInfo,
            referenceFieldsVersion: previous.referenceFieldsVersion,
        };
        const { snapshot, projection } = installCanvasProjectionEvent({ previous, project: remote, editor, fallbackTheme });
        // observedContentRef 采用 projection：完整携带来 project 的非节点字段。
        expect(projection.chatSessions).toEqual(remote.chatSessions);
        expect(projection.backgroundMode).toBe("lines");
        expect(projection.showImageInfo).toBe(true);
        // 模拟随后一次本地节点编辑触发的既有回写（snapshot = 页面字段 + projection 基线；页面非节点字段已安装为 project 值）。
        const writeBack = { ...snapshot, nodes: [...snapshot.nodes, node("local-edit")] };
        expect(writeBack.chatSessions).toEqual(remote.chatSessions);
        expect(writeBack.chatSessions).not.toEqual(previous.chatSessions);
        expect(writeBack.backgroundMode).toBe("lines");
        expect(writeBack.showImageInfo).toBe(true);
        expect(writeBack.canvasAppearance).toEqual(canvasAppearanceForTheme("dark"));
    });
});

// P2-D2-09: production install chain. Real consumer + real installCanvasProjectionEvent +
// real store + real pair store + real flush; mocks limited to external boundaries
// (HTTP fetcher / clock / localforage persistence seam / WS frames via direct notify).
// Asserts observed projection, updateProject visible in store, and checkpoint advance + reload.
describe("production install chain (consumer -> acceptProjection -> installCanvasProjectionEvent -> observed -> updateProject -> checkpoint)", () => {
    class BarrierMutex implements CanvasPairLocks {
        private tail: Promise<unknown> = Promise.resolve();
        request<T>(name: string, callback: () => Promise<T>): Promise<T> {
            void name;
            const run = this.tail.then(callback) as Promise<T>;
            this.tail = run.then(
                () => undefined,
                () => undefined,
            );
            return run;
        }
    }

    const canvasId = "canvas";
    const originalWindow = globalThis.window;
    const originalGet = localforage.getItem;
    const originalSet = localforage.setItem;
    const originalRemove = localforage.removeItem;
    const disk = new Map<string, unknown>();
    let scope: string;
    let clock: number;
    let seq = 0;

    const OCCURRED_AT = "2026-12-06T00:00:00.000Z";
    const eventDto = (eventSeq: number, changes: Parameters<typeof applyCanvasChangeSet>[1]): CanvasEventDto => ({
        eventSeq,
        documentEpoch: "e1",
        revision: eventSeq,
        operationId: `op-${eventSeq}`,
        changes,
        occurredAt: OCCURRED_AT,
    });
    const pageDto = (events: CanvasEventDto[], eventSeq: number, revision: number, nextCursor: string | null = null): CanvasEventPageDto => ({
        canvasId,
        documentEpoch: "e1",
        revision,
        eventSeq,
        events,
        nextCursor,
        catchUpState: "contiguous",
    });

    beforeEach(() => {
        disposeCanvasEventCatchUps();
        disk.clear();
        seq += 1;
        scope = `install-chain-${seq}`;
        clock = 1_000;
        Object.defineProperty(globalThis, "window", {
            configurable: true,
            value: {
                setTimeout: (callback: () => void, delay?: number) => setTimeout(callback, delay),
                clearTimeout: (timer: ReturnType<typeof setTimeout>) => clearTimeout(timer),
                localStorage: { getItem: (key: string) => (disk.has(key) ? String(disk.get(key)) : null), setItem: (key: string, value: string) => disk.set(key, value) },
                addEventListener: () => {},
                removeEventListener: () => {},
            },
        });
        localforage.getItem = (async (key: string) => disk.get(key) ?? null) as typeof localforage.getItem;
        localforage.setItem = (async (key: string, value: unknown) => {
            disk.set(key, value);
            return value;
        }) as typeof localforage.setItem;
        localforage.removeItem = async (key: string) => {
            disk.delete(key);
        };
        configureCanvasPairLocks(new BarrierMutex());
        setActiveUserScope(scope);
    });

    afterEach(async () => {
        disposeCanvasEventCatchUps();
        await flushCanvasStorePersistence();
        useCanvasStore.setState({ projects: [] });
        configureCanvasPairLocks(undefined);
        localforage.getItem = originalGet;
        localforage.setItem = originalSet;
        localforage.removeItem = originalRemove;
        if (originalWindow === undefined) delete (globalThis as { window?: unknown }).window;
        else Object.defineProperty(globalThis, "window", { configurable: true, value: originalWindow });
    });

    test("zero events with independent draft: authoritative install observed/updateProject + checkpoint advance + reload idempotent", async () => {
        // Authority B from a real GET; empty event page: after=0 rebuild must still install B once.
        const remoteB = project({ revision: 7, title: "Remote B", nodes: [node("remote")], backgroundMode: "lines", showImageInfo: true, chatSessions: [session("remote", "Remote session")], activeChatId: "remote", referenceFieldsVersion: 5 });
        const localDraft = project({ revision: 1, title: "Local draft", nodes: [node("base")], chatSessions: [session("local", "Local draft session")], activeChatId: "local", backgroundMode: "dots", showImageInfo: false });
        useCanvasStore.setState({ projects: [localDraft] });
        await flushCanvasStorePersistence();

        const pairStore = createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope });
        const afterLog: number[] = [];
        const observed: Array<{ kind: string; projection: CanvasProject; previous: CanvasProject | null }> = [];
        const writeBacks: CanvasProject[] = [];
        let bootstrapReads = 0;

        const deps: CanvasEventConsumerDeps = {
            scope: () => scope,
            epochProvider: () => 1,
            now: () => clock,
            fetcher: async (_id, query) => {
                afterLog.push(query.after);
                return pageDto([], 0, 0);
            },
            apply: applyCanvasChangeSet,
            persist: pairStore,
            bootstrapProject: async (id) => {
                bootstrapReads += 1;
                expect(id).toBe(canvasId);
                return structuredClone(remoteB);
            },
            acceptProjection: async (input) => {
                // Mirror production lifecycle source=event: real install decides snapshot vs projected,
                // observed records the pure projection, writeback lands in store via updateProject-equivalent.
                const { snapshot, projection } = installCanvasProjectionEvent({
                    previous: input.previous ?? undefined,
                    project: input.projected,
                    editor: {
                        nodes: input.previous?.nodes ?? [],
                        connections: input.previous?.connections ?? [],
                        chatSessions: input.previous?.chatSessions ?? [],
                        activeChatId: input.previous?.activeChatId ?? null,
                        canvasAppearance: input.previous?.appearance ? normalizeCanvasAppearance(input.previous.appearance, "light") : canvasAppearanceForTheme("light"),
                        backgroundMode: input.previous?.backgroundMode ?? DEFAULT_CANVAS_BACKGROUND_MODE,
                        showImageInfo: input.previous?.showImageInfo ?? false,
                        referenceFieldsVersion: input.previous?.referenceFieldsVersion,
                    },
                    fallbackTheme: "light",
                });
                observed.push({ kind: input.kind, projection, previous: input.previous });
                const hash = await canvasContentHash(projection);
                // history snapshot has no id/createdAt: merge onto the previous project, as the page does.
                const next: CanvasProject = {
                    ...(input.previous ?? project()),
                    ...snapshot,
                    appearance: snapshot.canvasAppearance,
                    remoteContentHash: hash,
                };
                writeBacks.push(next);
                useCanvasStore.setState((state) => ({ projects: state.projects.map((item) => (item.id === canvasId ? next : item)) }));
                await flushCanvasStorePersistence();
            },
        };

        await consumeCanvasEvents(canvasId, deps);
        expect(afterLog[0]).toBe(0); // zero valid pairing -> after=0 rebuild (no preset baseline).
        expect(bootstrapReads).toBe(1); // real bootstrapProject succeeded (no preset baseline).
        expect(observed).toHaveLength(1);
        expect(observed[0]!.kind).toBe("reset");
        // observed = pure remote projection: all non-node fields from B, never local draft values.
        expect(observed[0]!.projection.chatSessions).toEqual(remoteB.chatSessions);
        expect(observed[0]!.projection.backgroundMode).toBe("lines");
        expect(observed[0]!.projection.showImageInfo).toBe(true);
        expect(observed[0]!.projection.referenceFieldsVersion).toBe(5);
        // local draft preserved as previous at the seam (consumer never overwrote store).
        expect(observed[0]!.previous?.title).toBe("Local draft");
        expect(writeBacks).toHaveLength(1);

        const checkpoint = await readCanvasEventConfirmCheckpoint(canvasId, scope);
        expect(checkpoint).toMatchObject({ canvasId, eventSeq: 0, revision: 0, generation: 1 });
        const load = await pairStore.load(canvasId);
        expect(load.paired).not.toBeNull();
        expect(load.paired!.builtAtSeq).toBe(0);
        // authoritative baseline == remote B, not local draft (createdAt identity anchor included).
        expect(load.paired!.content.title).toBe("Remote B");
        expect(load.paired!.content.createdAt).toBe(remoteB.createdAt);
        expect(await canvasContentHash(load.paired!.content)).toBe(load.paired!.remoteContentHash);
        expect(disk.has(`${CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY}:user:${scope}`)).toBe(true);
        expect(disk.has(`${CANVAS_EVENT_CONFIRM_BASELINES_KEY}:user:${scope}`)).toBe(true);
        // store writeback visible via updateProject-equivalent (real store + real flush).
        const live = useCanvasStore.getState().openProject(canvasId);
        expect(live).not.toBeNull();
        expect(live!.chatSessions).toEqual(remoteB.chatSessions);
        expect(live!.backgroundMode).toBe("lines");

        // Reload: new pair-store context, zero-row idempotent recheck -> no second install, no baseline overwrite.
        disposeCanvasEventCatchUps(canvasId);
        const reloadAfterLog: number[] = [];
        let reloadBootstrapReads = 0;
        const reloadStore = createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope });
        const reloadDeps: CanvasEventConsumerDeps = {
            ...deps,
            fetcher: async (_id, query) => {
                reloadAfterLog.push(query.after);
                return pageDto([], 0, 0);
            },
            bootstrapProject: async () => {
                reloadBootstrapReads += 1;
                return structuredClone(remoteB);
            },
            persist: reloadStore,
        };
        await consumeCanvasEvents(canvasId, reloadDeps);
        expect(reloadAfterLog[0]).toBe(0);
        expect(reloadBootstrapReads).toBe(0); // valid pairing -> bootstrap must not re-run.
        expect(observed).toHaveLength(1); // no second install: zero-row idempotent recheck.
        const reloadCheckpoint = await readCanvasEventConfirmCheckpoint(canvasId, scope);
        expect(reloadCheckpoint!.eventSeq).toBe(0);
        const reloadLoad = await reloadStore.load(canvasId);
        expect(reloadLoad.paired).not.toBeNull();
        expect(await sameContentIgnoringOrder(reloadLoad.paired!.content, load.paired!.content)).toBe(true);
    });

    test("idempotent event replay: repeated changes install once and checkpoint stays consistent", async () => {
        const base = project({ revision: 1, nodes: [node("a", "A")], connections: [] });
        const localDraft = project({ revision: 1, nodes: [node("a", "A")], connections: [], chatSessions: [session("local", "Local draft")], activeChatId: "local" });
        useCanvasStore.setState({ projects: [localDraft] });
        await flushCanvasStorePersistence();
        const pairStore = createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope });
        const installs: string[] = [];
        const changes = { entities: [{ key: "node:b", value: { ...node("b", "B-remote"), metadata: {} } }], fields: { backgroundMode: { value: "lines" } } };
        const deps: CanvasEventConsumerDeps = {
            scope: () => scope,
            epochProvider: () => 1,
            now: () => clock,
            fetcher: async () => pageDto([eventDto(1, changes)], 1, 2),
            apply: applyCanvasChangeSet,
            persist: pairStore,
            bootstrapProject: async () => structuredClone(base),
            acceptProjection: async (input) => {
                installs.push(input.kind);
                useCanvasStore.setState((state) => ({ projects: state.projects.map((item) => (item.id === canvasId ? { ...item, ...input.projected } : item)) }));
                await flushCanvasStorePersistence();
            },
        };
        await consumeCanvasEvents(canvasId, deps);
        expect(installs).toHaveLength(1);
        const first = await pairStore.load(canvasId);
        expect(first.checkpoint!.eventSeq).toBe(1);
        const firstNodes = first.paired!.content.nodes.map((item) => item.id).sort();

        // Replay the identical event (same eventSeq/operationId) -> applyCanvasChangeSet is idempotent
        // (upsert by id), no second projection install, node not duplicated.
        disposeCanvasEventCatchUps(canvasId);
        await consumeCanvasEvents(canvasId, { ...deps, fetcher: async () => pageDto([eventDto(1, changes)], 1, 2), persist: pairStore });
        expect(installs).toHaveLength(1);
        const second = await pairStore.load(canvasId);
        expect(second.checkpoint!.eventSeq).toBe(1);
        const secondNodes = second.paired!.content.nodes.map((item) => item.id).sort();
        expect(secondNodes).toEqual(firstNodes);
        expect(secondNodes.filter((id) => id === "b")).toHaveLength(1);
    });

    test("bootstrap failure then retry: fail-fast leaves two keys unwritten, retry succeeds", async () => {
        const localDraft = project({ title: "Local draft" });
        useCanvasStore.setState({ projects: [localDraft] });
        await flushCanvasStorePersistence();
        const pairStore = createCanvasConfirmPairStore({ locks: new BarrierMutex(), scopeProvider: () => scope });
        const makeDeps = (bootstrap: () => Promise<CanvasProject | null>): CanvasEventConsumerDeps => ({
            scope: () => scope,
            epochProvider: () => 1,
            now: () => clock,
            fetcher: async () => {
                throw new Error("fail-fast: event network must not be consumed");
            },
            apply: applyCanvasChangeSet,
            persist: pairStore,
            bootstrapProject: bootstrap,
            acceptProjection: async () => {},
        });
        let calls = 0;
        const error = await consumeCanvasEvents(canvasId, makeDeps(async () => {
            calls += 1;
            throw new Error("authoritative GET failed");
        })).then(
            () => undefined,
            (caught: unknown) => caught,
        );
        expect(calls).toBe(1);
        expect(error).toBeInstanceOf(Error);
        expect((error as Error).message).toContain("bootstrap");
        expect(disk.has(`${CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY}:user:${scope}`)).toBe(false);
        expect(disk.has(`${CANVAS_EVENT_CONFIRM_BASELINES_KEY}:user:${scope}`)).toBe(false);
        expect(useCanvasStore.getState().openProject(canvasId)!.title).toBe("Local draft");

        disposeCanvasEventCatchUps(canvasId);
        const retryDeps = makeDeps(async () => structuredClone(project({ revision: 2, title: "Remote after retry" })));
        retryDeps.fetcher = async () => pageDto([], 0, 0); // after bootstrap succeeds, event network is allowed.
        await consumeCanvasEvents(canvasId, retryDeps);
        const checkpoint = await readCanvasEventConfirmCheckpoint(canvasId, scope);
        expect(checkpoint).toMatchObject({ eventSeq: 0, generation: 1 });
        expect(disk.has(`${CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY}:user:${scope}`)).toBe(true);
    });
});

async function sameContentIgnoringOrder(left: CanvasProject, right: CanvasProject) {
    const sort = (value: CanvasProject): CanvasProject => ({ ...value, nodes: [...value.nodes].sort((a, b) => a.id.localeCompare(b.id)), connections: [...value.connections].sort((a, b) => a.id.localeCompare(b.id)) });
    return (await canvasContentHash(sort(left))) === (await canvasContentHash(sort(right)));
}
