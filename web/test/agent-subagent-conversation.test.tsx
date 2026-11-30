import { afterAll, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import { renderToStaticMarkup } from "react-dom/server";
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
    getComputedStyle: dom.getComputedStyle.bind(dom),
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
const { CanvasAgentSubagentSettings } = await import("@/components/canvas/agent/canvas-agent-subagent-settings");

afterAll(() => {
    for (const [key, descriptor] of originals) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else delete (globalThis as Record<string, unknown>)[key];
    }
    dom.happyDOM.abort();
});

const baseAgent: AgentSubagent = {
    id: "link",
    parentRunId: "parent",
    childRunId: "child",
    displayName: "编剧<一>",
    roleLabel: "叙事",
    objective: "分析剧情",
    depth: 1,
    writeGranted: false,
    status: "completed",
    messages: [
        { id: "ask", direction: "parent_to_child", kind: "instruction", text: "梳理第一幕冲突", sequence: 1 },
        { id: "report", direction: "child_to_parent", kind: "final_result", text: "建议完善角色动机", sequence: 2 },
    ],
};

// 注：旧 canvas-agent-subagent-conversation.tsx 内部函数 subagentConversationMessages 的 2 条流式去重测试
// 在新只读组件 CanvasAgentSubagentActivity 中已无对应实现，已移除。

test("child activity view preserves reports, directions and stays read-only", async () => {
    mockedSubagents = [baseAgent];
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    try {
        await act(async () => {
            root.render(<CanvasAgentSubagentActivity runId="parent" enabled />);
            await new Promise((resolve) => setTimeout(resolve, 20));
        });
        expect(host.innerHTML).toContain("编剧&lt;一&gt;");
        expect(host.textContent).toContain("分析剧情");
        expect(host.textContent).toContain("父→子");
        expect(host.textContent).toContain("子→父");
        expect(host.textContent).toContain("建议完善角色动机");
        expect(host.querySelector("textarea")).toBeNull();
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});

test("canvas subagent settings retains persisted authorization and disables during a run", () => {
    const html = renderToStaticMarkup(
        <CanvasAgentSubagentSettings available policy={{ canvasId: "canvas-1", enabled: true, writeEnabled: false, revision: 2 }} disabled saving={false} error="授权加载失败" onToggle={() => {}} onToggleWrite={() => {}} onReload={() => {}} />,
    );
    expect(html).toContain('role="switch"');
    expect(html).toContain('aria-checked="true"');
    expect(html).toContain('disabled=""');
    expect(html).toContain("持续生效");
    expect(html).toContain("授权加载失败");
    expect(html).toContain("重新加载");
});

test("waiting children retain their status in activity details", async () => {
    mockedSubagents = [{ ...baseAgent, status: "waiting_approval", writeGranted: true }];
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    try {
        await act(async () => {
            root.render(<CanvasAgentSubagentActivity runId="parent" enabled />);
            await new Promise((resolve) => setTimeout(resolve, 20));
        });
        expect(host.textContent).toContain("waiting_approval");
        expect(host.textContent).toContain("可写画布");
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});
