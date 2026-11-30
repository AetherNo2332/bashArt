import { afterAll, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import type { AgentSubagent } from "@/services/api/agent-subagent";

const dom = new Window({ url: "http://localhost/" });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    SVGElement: dom.SVGElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}

const React = await import("react");
const { act } = React;
const { createRoot } = await import("react-dom/client");
const subagentApi = await import("@/services/api/agent-subagent");

let mockedSubagents: AgentSubagent[] = [];
mock.module("@/services/api/agent-subagent", () => ({
    ...subagentApi,
    listAgentSubagents: async () => mockedSubagents,
}));

const { CanvasAgentSubagentActivity } = await import("@/components/canvas/agent/canvas-agent-subagent-activity");

afterAll(() => {
    for (const [key, descriptor] of originals) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else delete (globalThis as Record<string, unknown>)[key];
    }
    dom.happyDOM.abort();
});

async function mountActivity(runId: string | undefined, enabled: boolean) {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    await act(async () => {
        root.render(<CanvasAgentSubagentActivity runId={runId} enabled={enabled} />);
        await new Promise((resolve) => setTimeout(resolve, 20));
    });
    return {
        host,
        close: async () => {
            await act(async () => root.unmount());
            host.remove();
        },
    };
}

test("empty or disabled subagent activity creates no markup", async () => {
    mockedSubagents = [];
    const empty = await mountActivity("parent-1", true);
    try {
        expect(empty.host.innerHTML).toBe("");
    } finally {
        await empty.close();
    }

    mockedSubagents = [{ id: "director", parentRunId: "p", childRunId: "c1", displayName: "导演", roleLabel: "导演", objective: "分镜", depth: 1, status: "running", messages: [] }];
    const disabled = await mountActivity("parent-1", false);
    try {
        expect(disabled.host.innerHTML).toBe("");
    } finally {
        await disabled.close();
    }
});

test("collaborators render accessible buttons with status and switch selection on click", async () => {
    mockedSubagents = [
        {
            id: "director",
            parentRunId: "parent-1",
            childRunId: "c1",
            displayName: "导演",
            roleLabel: "镜头策划",
            objective: "梳理镜头节奏",
            depth: 1,
            status: "running",
            messages: [{ id: "m1", direction: "child_to_parent", kind: "progress", text: "正在评估开场", sequence: 1 }],
        },
        {
            id: "writer",
            parentRunId: "parent-1",
            childRunId: "c2",
            displayName: "编剧",
            roleLabel: "叙事",
            objective: "核对人物动机",
            depth: 1,
            status: "waiting_approval",
            messages: [{ id: "m2", direction: "child_to_parent", kind: "final_result", text: "动机已补充", sequence: 1 }],
        },
    ];
    const mounted = await mountActivity("parent-1", true);
    try {
        const section = mounted.host.querySelector('section[aria-label="协作代理"]');
        expect(section).not.toBeNull();
        const buttons = [...mounted.host.querySelectorAll("button")];
        expect(buttons).toHaveLength(2);
        expect(buttons[0].textContent).toContain("导演 · running");
        expect(buttons[0].getAttribute("aria-pressed")).toBe("true");
        expect(buttons[1].textContent).toContain("编剧 · waiting_approval");
        expect(buttons[1].getAttribute("aria-pressed")).toBe("false");
        expect(mounted.host.textContent).toContain("梳理镜头节奏");

        await act(async () => {
            buttons[1].click();
        });
        expect(buttons[0].getAttribute("aria-pressed")).toBe("false");
        expect(buttons[1].getAttribute("aria-pressed")).toBe("true");
        expect(mounted.host.textContent).toContain("核对人物动机");
        expect(mounted.host.textContent).toContain("动机已补充");
    } finally {
        await mounted.close();
    }
});
