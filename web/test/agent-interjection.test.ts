import { expect, test } from "bun:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { AgentChatComposer } from "@/components/canvas/canvas-cloud-agent-chat-ui";
import { canvasThemes } from "@/lib/canvas-theme";

// 自研（2026-09-17）：Agent 运行中插话。
//
// 这条功能的核心是**取消一个此前刻意加上的限制**：运行时输入框本来是禁用的
// （旧代码 `disabled={busy || running || …}`），策略提示词也据此写着「运行中用户无法打字」。
// 所以这里的断言要盯住两件事：入口真的打开了，以及旧前提没有残留在代码里。
test("运行中不再锁死输入框，发送沿用会话消息入口", async () => {
    const panel = await Bun.file(new URL("../src/components/agent/agent-panel.tsx", import.meta.url)).text();
    const controller = await Bun.file(new URL("../src/services/agent/conversation-controller.ts", import.meta.url)).text();
    const events = await Bun.file(new URL("../src/lib/canvas/cloud-agent-events.ts", import.meta.url)).text();
    const combined = panel + controller + events;

    // 默认方式、快捷键反转及未知结果重试由 cloud-agent-panel-sync 的组件用例验证。
    expect(controller).toContain("const receipt = await this.client.sendMessage(target, { ...message, request: pending.request! }, this.signal())");
    // 乐观落进时间线时带插话标记，与「开新一轮」的消息在界面上区分开
    expect(combined).toContain('interjection: "sent"');

    // 输入框的禁用条件里不能再有 running —— 只保留「未就绪 / 历史不可用」这类真不能发的状态
    const composer = panel.match(/<AgentChatComposer[\s\S]*?disabled=\{([^\n]+)\}/)?.[1];
    expect(composer).toBeDefined();
    expect(composer).not.toMatch(/\bbusy\b|\brunning\b/);
    // 停止按钮由 running 驱动，发送按钮由我们自己的请求驱动，两者不再互斥
    expect(panel).toContain("sending={sending || state.busy}");
    expect(panel).toContain("running={running}");

    // 两个 SSE 事件都要处理：回显（多标签页）与未送达退回
    expect(combined).toContain('event.type === "user_interjection"');
    expect(combined).toContain('event.type === "user_interjection_dropped"');
    // 退回时要让文案能被再次发送
    expect(events).toContain("setPrompt?.((current) => (current.trim() ? current : text))");
});

test("输入框运行中同时给出「发送（插话）」与「停止」", async () => {
    const composer = await Bun.file(new URL("../src/components/canvas/canvas-cloud-agent-chat-ui.tsx", import.meta.url)).text();

    for (const sending of [false, true]) {
        const html = renderToStaticMarkup(
            createElement(AgentChatComposer, {
                prompt: "补充镜头要求",
                running: true,
                sending,
                sendMode: "interject",
                placeholder: "输入",
                theme: canvasThemes.light,
                onPromptChange: () => {},
                onSubmit: () => {},
                onStop: () => {},
            }),
        );
        expect(html).toContain('aria-label="停止本轮"');
        const send = html.match(/<button\b[^>]*class="agent-composer-send [^"]*"[^>]*>/)?.[0];
        expect(send).toBeDefined();
        expect(send).toContain('aria-label="插队"');
        expect(send?.includes('disabled=""')).toBe(sending);
    }
    // 插话/未送达要有可见标记
    // 状态标签与上游面板一致，并区分「已送达 / 已撤回」（撤回动作在 U8 接入）。
    expect(composer).toContain('export type AgentInterjectionStatus = "sent" | "delivered" | "undelivered" | "withdrawn";');
    expect(composer).toContain('delivered: "插话已送达"');
    expect(composer).toContain('withdrawn: "插话已撤回"');
    expect(composer).toContain("AGENT_INTERJECTION_LABELS[item.interjection]");
});

test("插话走独立接口，不碰轮次接口", async () => {
    const api = await Bun.file(new URL("../src/services/api/agent.ts", import.meta.url)).text();

    expect(api).toContain("export function sendAgentInterjection(");
    expect(api).toContain("/interjections");
    expect(api).toContain("messageId: string");
});
