import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import { renderToStaticMarkup } from "react-dom/server";
import { AgentContextRing } from "@/components/agent/agent-panel-controls";
import { emptyAgentContextUsage } from "@/lib/agent/context-usage";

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
    ShadowRoot: dom.ShadowRoot,
    ResizeObserver: class {
        observe() {}
        unobserve() {}
        disconnect() {}
    },
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
afterAll(() => {
    for (const [key, descriptor] of originals) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else delete (globalThis as Record<string, unknown>)[key];
    }
    dom.happyDOM.abort();
});

const React = await import("react");
const { act } = React;
const { createRoot } = await import("react-dom/client");

test("context indicator retains usage but has no compaction marker", () => {
    const usage = { ...emptyAgentContextUsage("ui-run"), reading: { modelLimitConfigured: true, estimatedInputTokens: 65400, usableInputTokens: 950800, compactAtTokens: 808180, pressureRatio: 65400 / 950800 } };
    const html = renderToStaticMarkup(<AgentContextRing usage={usage} />);
    expect(html).toContain("7%");
    expect(html).not.toContain("agent-context-ring-marker");
    expect(html).not.toContain("--agent-context-marker-angle");
});

test("the context usage popover opens the full trace view from its footer", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    let navigated = false;
    const usage = emptyAgentContextUsage("ui-run");
    await act(async () =>
        root.render(
            <AgentContextRing
                usage={usage}
                onTrace={() => {
                    navigated = true;
                }}
            />,
        ),
    );
    await act(async () => host.querySelector<HTMLButtonElement>("[data-agent-context-ring]")?.click());
    await act(async () => Promise.resolve());

    const traceButton = [...document.querySelectorAll("button")].find((button) => button.textContent?.includes("查看完整轨迹"));
    expect(traceButton).toBeDefined();
    await act(async () => traceButton?.click());
    expect(navigated).toBe(true);

    await act(async () => root.unmount());
    host.remove();
});
