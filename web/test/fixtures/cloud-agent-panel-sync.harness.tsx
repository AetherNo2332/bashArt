import { afterAll, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import type { AgentCapabilities, AgentConversation, AgentEvent, AgentMessageInput, AgentMessageReceipt, AgentQueuedMessage, AgentRunRequest, AgentRunSnapshot } from "@/sdk/agent";
import type { AgentConversationRecord, AgentPendingSubmission } from "@/services/agent/conversation-types";
import type { AgentPrefillInput, AgentPrefillOutcome } from "@/stores/use-global-agent-store";

const dom = new Window({ url: "http://localhost/" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    localStorage: dom.localStorage,
    HTMLElement: dom.HTMLElement,
    SVGElement: dom.SVGElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    ShadowRoot: dom.ShadowRoot,
    MutationObserver: dom.MutationObserver,
    ResizeObserver: dom.ResizeObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });

const React = await import("react");
const { act } = React;
const { createRoot } = await import("react-dom/client");
const storage = await import("@/services/agent/conversation-storage");
const userDataSync = await import("@/services/user-data-sync");
const skillsApi = await import("@/services/api/skills");
const agentChatUI = await import("@/components/agent/agent-chat-ui");
const { setActiveUserScope } = await import("@/lib/user-scope");
const { useUserStore } = await import("@/stores/use-user-store");
const { createModelChannel, defaultConfig, normalizeConfigSnapshot, useConfigStore } = await import("@/stores/use-config-store");
const { requestAgentPrefill, useGlobalAgentStore } = await import("@/stores/use-global-agent-store");
const { publishAgentPageContext } = await import("@/services/agent/business-context");
const { resolveAgentPanelConfig } = await import("@/services/agent/panel-config");
await import("@/services/agent/configs");

let local: AgentConversationRecord[] = [];
let remoteRuns: AgentRunSnapshot[] = [];
let pending: AgentPendingSubmission | null = null;
let composer: any;
let skillLibrary: { onToggle: (id: string) => void; frozenUserSkillIds: string[]; globalDefaultSkillIds: string[] };
let questionBar: any;
let serverSendMode: "queue" | "interject" = "interject";
let awaitingQuestionId = "";
const queueItems: AgentQueuedMessage[] = [];
const createdRequests: AgentRunRequest[] = [];
const continuedRequests: Array<{ parentId: string; request: AgentRunRequest }> = [];
const conversationRequests: AgentMessageInput[] = [];
const subscriptions: Array<{ id: string; closed: boolean; receive: (event: AgentEvent) => void }> = [];
let listConversationsOverride: ((signal?: AbortSignal) => Promise<{ items: AgentConversation[] }>) | undefined;
let queueMessageOverride: ((input: AgentMessageInput) => Promise<AgentMessageReceipt>) | undefined;
let loadFailure: Error | undefined;
let preparationFailure: Error | undefined;
const silent = () => {};

mock.module("file-saver", () => ({ saveAs: silent }));
const Box = ({ children }: any) => <div>{children}</div>;
mock.module("motion/react", () => ({ AnimatePresence: Box, motion: { aside: Box, div: Box }, useReducedMotion: () => true }));
mock.module("@/services/api/skills", () => ({
    ...skillsApi,
    listSkillPresets: async () => ({ presets: [] }),
    listSkills: async () => ({ skills: [] }),
    listAddedSkills: async () => ({ skills: [] }),
    addSkill: silent,
}));
mock.module("@/services/user-data-sync", () => ({
    ...userDataSync,
    saveRemoteUserDataNow: async () => {
        if (preparationFailure) throw preparationFailure;
    },
    refreshCanvasAfterAgent: async () => {},
    runCanvasEventCatchUp: async () => {},
}));
const mockedStorage = {
    loadDocument: async (identity: { userScope: string }) => {
        if (loadFailure) throw loadFailure;
        return { version: 2 as const, activeId: identity.userScope === "sync-user" ? local[0]?.id || null : null, conversations: identity.userScope === "sync-user" ? local : [] };
    },
    saveDocument: async (identity: { userScope: string }, doc: { conversations: AgentConversationRecord[] }) => {
        if (identity.userScope === "sync-user") local = doc.conversations;
    },
    loadDraft: async (_identity: unknown, id: string) => local.find((item) => item.id === id)?.draft || "",
    saveDraft: async (_identity: unknown, id: string, draft: string) => {
        const target = local.find((item) => item.id === id);
        if (target) target.draft = draft;
    },
    clearDraft: async () => {},
    loadPending: async (identity: { userScope: string }) => (identity.userScope === "sync-user" ? pending : null),
    savePending: async (_identity: unknown, _id: string, value: AgentPendingSubmission) => {
        pending = value;
    },
    clearPending: async () => {
        pending = null;
    },
};
Object.assign(storage.defaultAgentConversationStore, mockedStorage);
mock.module("@/components/agent/agent-chat-ui", () => ({
    ...agentChatUI,
    AgentChatComposer: (props: any) => {
        composer = props;
        return (
            <>
                {props.queuedMessages}
                <textarea value={props.prompt} readOnly />
            </>
        );
    },
    AgentMessageList: ({ messages }: any) => (
        <div>
            {(messages || []).map((item: any) => (
                <div key={item.id}>{item.text}</div>
            ))}
        </div>
    ),
    AgentWorkingMessage: () => null,
    AgentPlanBar: () => null,
    AgentQuestionBar: (props: any) => {
        questionBar = props;
        return null;
    },
}));
mock.module("@/components/agent/agent-skill-library-modal", () => ({
    CanvasAgentSkillLibraryModal: (props: typeof skillLibrary) => {
        skillLibrary = props;
        return null;
    },
}));
mock.module("@/components/agent/agent-panel-settings", () => ({
    AgentPanelSettings: () => null,
}));
mock.module("@/components/agent/use-agent-panel-layout", () => ({
    useAgentPanelLayout: () => ({ style: {}, pointerHandlers: {}, reset: silent, onResizeKeyDown: silent, compact: false }),
}));
mock.module("@/components/agent/agent-live2d-avatar", () => ({ Live2DAvatar: () => null }));
mock.module("@/components/ui/fluid-orb", () => ({ FluidOrb: () => null }));

const { AgentPanel } = await import("@/components/agent/agent-panel");
const { canvasAgentPanelAdapter } = await import("@/components/canvas/agent/canvas-agent-adapter");

function makeRun(runId: string, status: AgentRunSnapshot["status"] = "completed"): AgentRunSnapshot {
    return {
        id: runId,
        conversationId: "shared",
        canvasId: "canvas",
        status,
        permissionMode: "auto",
        revision: 1,
        latestSeq: 1,
        events: [{ eventId: `${runId}:1`, runId, seq: 1, type: "assistant_message", payload: { messageId: `answer-${runId}`, text: `结果-${runId}` }, createdAt: "2026-10-23T00:00:00Z" }],
        createdAt: "2026-10-23T00:00:00Z",
        updatedAt: "2026-10-23T00:00:00Z",
    };
}

function conversation(runId: string, id = "server", draft = ""): AgentConversationRecord {
    const run = makeRun(runId);
    return {
        id,
        serverConversationId: "shared",
        run,
        runs: [run],
        lastEventSeq: 1,
        eventCursors: { [runId]: 1 },
        draft,
        title: "对话",
        messages: [{ id: `answer-${runId}`, role: "assistant", text: `结果-${runId}` }],
        permissionMode: "auto",
        createdAt: run.createdAt,
        updatedAt: run.updatedAt,
    };
}

const capabilities: AgentCapabilities = {
    version: 4,
    scope: { type: "canvas", id: "canvas" },
    agentDefinitionId: "canvas.default",
    agentDefinitionVersion: 2,
    permissionModes: ["request_approval", "auto"],
    contextScopes: ["canvas"],
    skills: true,
    allowUserSkills: true,
    writeTools: true,
    defaultSkills: { count: 0, skills: [] },
    modelRequirements: { text: true, toolCalling: true, vision: true, streamOutput: true },
    availability: { configured: true, readyWorkers: 1, queueReason: "", reason: "" },
};

function makeClient() {
    return {
        async getUISettings() {
            return { defaultSendMode: serverSendMode, revision: 1 };
        },
        async updateUISettings(input: any) {
            serverSendMode = input.defaultSendMode;
            return { defaultSendMode: serverSendMode, revision: (input.revision || 0) + 1 };
        },
        async listConversations(_params?: unknown, signal?: AbortSignal) {
            if (listConversationsOverride) return listConversationsOverride(signal);
            if (!remoteRuns.length) return { items: [] };
            const latest = remoteRuns.at(-1)!;
            return {
                items: [
                    {
                        id: "shared",
                        canvasId: "canvas",
                        title: "对话",
                        latestRunId: latest.id,
                        status: latest.status,
                        scope: { type: "canvas", id: "canvas" },
                        agentDefinitionId: "canvas.default",
                        resumable: true,
                        archived: false,
                        revision: 1,
                        createdAt: latest.createdAt,
                        updatedAt: latest.updatedAt,
                    },
                ],
            };
        },
        async listConversationRuns() {
            return { items: remoteRuns };
        },
        async getConversationQueue(id: string) {
            return {
                conversationId: id,
                canvasId: "canvas",
                revision: 1,
                paused: false,
                awaitingQuestionId,
                latestRunId: local[0]?.run?.id || remoteRuns.at(-1)?.id || "desktop",
                items: [...queueItems],
            };
        },
        async getRun(id: string) {
            const found = remoteRuns.find((item) => item.id === id) || makeRun(id);
            return { run: found };
        },
        async startRun(request: AgentRunRequest) {
            createdRequests.push(request);
            const next = makeRun("first-run", "running");
            remoteRuns = [next];
            return { run: next };
        },
        async continueRun(parentId: string, request: AgentRunRequest) {
            continuedRequests.push({ parentId, request });
            const next = { ...makeRun("local-child", "running"), parentId };
            remoteRuns = [...remoteRuns, next];
            return { run: next };
        },
        async sendMessage(id: string, input: AgentMessageInput) {
            conversationRequests.push(structuredClone(input));
            if (queueMessageOverride) return queueMessageOverride(input);
            const messageId = `message-${input.request.idempotencyKey}`;
            if (input.mode === "queue") {
                queueItems.push({
                    id: messageId,
                    conversationId: id,
                    canvasId: "canvas",
                    prompt: input.request.prompt,
                    revision: 1,
                    sequence: queueItems.length + 1,
                    mode: "queue",
                    status: "queued",
                    createdAt: "",
                    updatedAt: "",
                });
                return { messageId, conversationId: id, queueRevision: 1, delivery: "queued" as const };
            }
            return { messageId, conversationId: id, queueRevision: 1, delivery: "interjected" as const, runId: input.expectedRunId };
        },
        async readEvents(id: string, onEvent: (event: AgentEvent) => void, signal?: AbortSignal) {
            const sub = { id, closed: false, receive: onEvent };
            subscriptions.push(sub);
            await new Promise<void>((resolve) => {
                if (signal?.aborted) {
                    sub.closed = true;
                    resolve();
                } else {
                    signal?.addEventListener(
                        "abort",
                        () => {
                            sub.closed = true;
                            resolve();
                        },
                        { once: true },
                    );
                }
            });
        },
    } as never;
}

const settle = async () => {
    for (let i = 0; i < 4; i++) await new Promise((resolve) => setTimeout(resolve, 15));
};

async function mount(initial: AgentConversationRecord[] = [], remote: AgentRunSnapshot[] = [makeRun("desktop")], mode: "queue" | "interject" = "interject", questionId = "") {
    local = initial;
    remoteRuns = remote;
    pending = null;
    serverSendMode = mode;
    awaitingQuestionId = questionId;
    queueItems.length = 0;
    createdRequests.length = 0;
    continuedRequests.length = 0;
    conversationRequests.length = 0;
    subscriptions.length = 0;
    listConversationsOverride = undefined;
    queueMessageOverride = undefined;
    questionBar = undefined;
    loadFailure = undefined;
    preparationFailure = undefined;
    setActiveUserScope("sync-user");
    useUserStore.setState({ hydrated: true, user: { id: "sync-user", username: "test", displayName: "test", role: "user", status: "active" }, features: { agentSubagentsEnabled: false } as any });
    const channel = createModelChannel({ id: "test", scope: "system", models: ["text"] });
    useConfigStore.setState({ config: normalizeConfigSnapshot({ config: { ...defaultConfig, channels: [channel], model: "test::text", textModel: "test::text" } }).config });
    useGlobalAgentStore.setState({ open: true, prefillRequest: null, canvas: { canvasId: "canvas", nodeCount: 1, selectedNodeIds: [], references: [] } });
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const config = resolveAgentPanelConfig("canvas")!;
    const client = makeClient();
    const context = {
        owner: "sync-test",
        routeKey: "/canvas/canvas",
        declaration: { enabled: true as const, kind: "business" as const, businessType: "canvas", agentDefinitionId: "canvas.default" },
        status: "ready" as const,
        scope: { type: "canvas", id: "canvas" },
        agentDefinitionId: "canvas.default",
        displayName: "画布助手",
    };
    publishAgentPageContext(context);
    await act(async () => {
        root.render(<AgentPanel userId="sync-user" context={context} config={config} adapter={canvasAgentPanelAdapter} client={client} capabilities={capabilities} open onOpen={silent} onClose={silent} />);
        await settle();
    });
    return {
        host,
        close: async () => {
            await act(async () => root.unmount());
            host.remove();
        },
    };
}

afterAll(() => dom.happyDOM.abort());

const externalPrompt = { canvasId: "canvas", userScope: "sync-user", prompt: "为目标分镜表提出拆镜方案，先询问确认", focusNodeIds: ["storyboard-target"] };
function sendExternal(request: { canvasId: string; userScope: string; prompt: string; focusNodeIds?: string[] }): Promise<AgentPrefillOutcome> {
    const input: AgentPrefillInput = { canvasId: request.canvasId, userScope: request.userScope, text: request.prompt, focusNodeIds: request.focusNodeIds, autoSubmit: true };
    return requestAgentPrefill(input);
}

test("canvas composer sends a manually selected skill on the first request", async () => {
    const mounted = await mount([], []);
    try {
        await act(async () => {
            skillLibrary.onToggle("manual-skill");
            composer.onPromptChange("请使用我选的技能");
            await settle();
        });
        await act(async () => {
            composer.onSubmit();
            await settle();
        });
        expect(createdRequests).toHaveLength(1);
        expect(createdRequests[0].skillIds).toEqual(["manual-skill"]);
    } finally {
        await mounted.close();
    }
});

test("submission preparation failure is visible, preserves input and allows retry", async () => {
    const mounted = await mount([conversation("desktop", "local", "保留输入并重试")], [makeRun("desktop")]);
    try {
        preparationFailure = new Error("画布同步失败，请重试");
        await act(async () => {
            composer.onSubmit();
            await settle();
        });
        expect(mounted.host.textContent).toContain("画布同步失败，请重试");
        expect(composer.prompt).toBe("保留输入并重试");
        expect(conversationRequests).toHaveLength(0);
        expect(pending).toBeNull();
        preparationFailure = undefined;
        await act(async () => {
            composer.onSubmit();
            await settle();
        });
        expect(conversationRequests).toHaveLength(1);
        expect(mounted.host.textContent).not.toContain("画布同步失败，请重试");
    } finally {
        preparationFailure = undefined;
        await mounted.close();
    }
});

for (const mode of ["queue", "interject"] as const) {
    test(`opposite send overrides ${mode} once without changing the account default`, async () => {
        const runningRun = makeRun("desktop", "running");
        const current = { ...conversation("desktop", "local", "临时发送"), run: runningRun, runs: [runningRun] };
        const mounted = await mount([current], [runningRun], mode);
        try {
            await act(async () => {
                composer.onSubmit(true);
                await settle();
            });
            expect(conversationRequests).toHaveLength(1);
            expect(conversationRequests[0].mode).toBe(mode === "queue" ? "interject" : "queue");
            expect(serverSendMode).toBe(mode);
            await act(async () => {
                composer.onPromptChange("普通发送");
                await settle();
            });
            await act(async () => {
                composer.onSubmit();
                await settle();
            });
            expect(conversationRequests).toHaveLength(2);
            expect(conversationRequests[1].mode).toBe(mode);
        } finally {
            await mounted.close();
        }
    });
}

test("account queue default applies to prefill and composer sends while preserving drafts", async () => {
    const runningRun = makeRun("desktop", "running");
    const current = { ...conversation("desktop", "local", "未发送的草稿"), run: runningRun, runs: [runningRun] };
    const mounted = await mount([current], [runningRun], "queue");
    try {
        await act(async () => {
            expect(await sendExternal(externalPrompt)).toBe("queued");
            await settle();
        });
        expect(createdRequests).toHaveLength(0);
        expect(conversationRequests[0]).toMatchObject({ mode: "queue", expectedRunId: "desktop", request: { prompt: externalPrompt.prompt, focusNodeIds: ["storyboard-target"] } });
        expect(composer.prompt).toBe("未发送的草稿");
        await act(async () => {
            composer.onSubmit();
            await settle();
        });
        expect(conversationRequests[1]).toMatchObject({ mode: "queue", request: { prompt: "未发送的草稿" } });
        expect(composer.prompt).toBe("");
    } finally {
        await mounted.close();
    }
});

test("question answers bypass queue default and queued words do not hide the pending question", async () => {
    const runningRun = makeRun("desktop", "running");
    runningRun.events = [...(runningRun.events || []), { eventId: "desktop:4", runId: "desktop", seq: 4, type: "user_question", payload: { question: "采用这个方案吗", options: [{ label: "确认" }, { label: "取消" }] }, createdAt: "2026-10-23T00:00:00Z" }];
    runningRun.latestSeq = 4;
    const current = { ...conversation("desktop", "local", "确认"), run: runningRun, runs: [runningRun] };
    current.messages.push({ id: "desktop:4", role: "assistant", text: "", question: { id: "desktop:4", question: "采用这个方案吗", options: [{ label: "确认" }, { label: "取消" }] } });
    const mounted = await mount([current], [runningRun], "queue", "desktop:4");
    try {
        await act(async () => {
            composer.onSubmit();
            await settle();
        });
        expect(conversationRequests[0].mode).toBe("queue");
        expect(conversationRequests[0].replyToQuestionId).toBeUndefined();
        expect(questionBar.question.question).toBe("采用这个方案吗");
        expect(questionBar.disabled).toBe(false);
        await act(async () => {
            questionBar.onAnswer("确认");
            await settle();
        });
        expect(conversationRequests[1]).toMatchObject({ mode: "interject", replyToQuestionId: "desktop:4", request: { prompt: "确认" } });
    } finally {
        await mounted.close();
    }
});

test("external prefill continues the current chat and preserves its composer draft", async () => {
    const mounted = await mount([conversation("desktop", "local", "原来的 Agent 草稿")], [makeRun("desktop")]);
    try {
        let accepted: AgentPrefillOutcome | undefined;
        await act(async () => {
            accepted = await sendExternal(externalPrompt);
            await settle();
        });
        expect(accepted).toBe("sent");
        expect(continuedRequests.length + conversationRequests.length).toBe(1);
        const sent = continuedRequests[0]?.request || conversationRequests[0]?.request;
        expect(sent).toMatchObject({ prompt: externalPrompt.prompt, focusNodeIds: ["storyboard-target"], permissionMode: "auto" });
        expect(createdRequests).toHaveLength(0);
        expect(composer.prompt).toBe("原来的 Agent 草稿");
    } finally {
        await mounted.close();
    }
});

test("external prefill creates only the first run when the current chat is empty", async () => {
    const mounted = await mount([], []);
    try {
        await act(async () => {
            expect(await sendExternal(externalPrompt)).toBe("sent");
            await settle();
        });
        expect(createdRequests).toHaveLength(1);
        expect(createdRequests[0].prompt).toBe(externalPrompt.prompt);
        expect(continuedRequests).toHaveLength(0);
    } finally {
        await mounted.close();
    }
});

test("a prefill without autoSubmit only appends to the composer draft and sends nothing", async () => {
    const mounted = await mount([conversation("desktop", "local", "已有草稿")], [makeRun("desktop")]);
    try {
        let outcome: AgentPrefillOutcome | undefined;
        await act(async () => {
            outcome = await requestAgentPrefill({ canvasId: "canvas", userScope: "sync-user", text: "@[node:n1] " });
            await settle();
        });
        expect(outcome).toBe("prefilled");
        expect(composer.prompt).toBe("已有草稿\n\n@[node:n1] ");
        expect(continuedRequests).toHaveLength(0);
        expect(createdRequests).toHaveLength(0);
        expect(conversationRequests).toHaveLength(0);
    } finally {
        await mounted.close();
    }
});

test("empty cache discovers a cloud conversation in history and opens its messages", async () => {
    const mounted = await mount([], [makeRun("desktop")]);
    try {
        await act(async () => {
            mounted.host.querySelector<HTMLButtonElement>('[aria-label="历史对话"]')!.click();
            await settle();
        });
        expect(mounted.host.textContent).toContain("对话");
    } finally {
        await mounted.close();
    }
});

test("external send rejects stale canvasId", async () => {
    const mounted = await mount([conversation("desktop", "local", "草稿")], [makeRun("desktop")]);
    try {
        expect(await sendExternal({ ...externalPrompt, canvasId: "old-canvas" })).toBe(false);
        expect(continuedRequests).toHaveLength(0);
        expect(createdRequests).toHaveLength(0);
    } finally {
        await mounted.close();
    }
});
