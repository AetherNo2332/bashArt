import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { AgentWelcome } from "@/components/canvas/canvas-agent-welcome";
import { AgentChatComposer } from "@/components/canvas/canvas-cloud-agent-chat-ui";
import { AgentMessageQueueList } from "@/components/canvas/canvas-agent-message-queue";
import type { AgentMessageQueue } from "@/services/api/agent";
import { AgentHeader } from "@/components/canvas/canvas-cloud-agent-panel";
import { agentPermissionVisual } from "@/components/canvas/canvas-cloud-agent-settings";
import { canvasThemes } from "@/lib/canvas-theme";
import { DEFAULT_CANVAS_APPEARANCE, agentCopy, usesBuiltInStudioAvatar } from "@/lib/canvas/agent-appearance";
import { i18n } from "@/i18n";

const noop = () => {};

test("pending messages expose their first preview and accessible actions without expanding", () => {
    const queue: AgentMessageQueue = {
        conversationId: "test",
        canvasId: "test",
        revision: 1,
        paused: false,
        latestRunId: "test",
        items: [
            { id: "1", conversationId: "test", canvasId: "test", sequence: 1, revision: 1, mode: "queue", status: "queued", prompt: "先补充第二场", createdAt: "", updatedAt: "" },
            { id: "2", conversationId: "test", canvasId: "test", sequence: 2, revision: 1, mode: "queue", status: "queued", prompt: "再补充第三场", createdAt: "", updatedAt: "" },
        ],
    };
    const html = renderToStaticMarkup(<AgentMessageQueueList queue={queue} onEdit={async () => true} onPromote={async () => true} onRemove={async () => true} onResume={async () => true} onRetry={noop} />);
    expect(html).toContain("先补充第二场");
    expect(html).not.toContain("再补充第三场");
    expect(html).toContain('aria-expanded="false"');
    for (const label of ["编辑待发消息", "插队发送", "移除待发消息"]) expect(html).toContain(`aria-label="${label}"`);
});

test("Skills uses only an icon and active color while retaining its accessible count and dialog state", () => {
    const html = renderToStaticMarkup(
        <AgentHeader theme={canvasThemes.dark} hasMessages statusLabel="运行中" statusColor="green" onNew={noop} onHistory={noop} onSettings={noop} onCollapse={noop} onExport={noop} exporting={false} skillsOpen selectedSkillCount={3} onSkills={noop} />,
    );
    const skillsButton = html.match(/<button\b[^>]*class="[^"]*\bagent-header-skills\b[^"]*"[^>]*>[\s\S]*?<\/button>/)?.[0];
    expect(skillsButton).toBeDefined();
    expect(skillsButton).toContain("lucide-sparkles");
    expect(skillsButton).toContain(`color:${canvasThemes.dark.accent.primary}`);
    expect(skillsButton).not.toContain("Skills(3)");
    expect(skillsButton).not.toContain("<span>Skills");
    expect(html).toContain('aria-label="打开 Skills 技能库，已启用 3 个"');
    expect(html).toContain('aria-expanded="true"');
    expect(html).toContain('aria-haspopup="dialog"');
    expect(html).toContain('aria-label="更多 Agent 操作"');
    expect(html).not.toContain('aria-label="导出 Agent 调试记录"');
});

test("Studio welcome uses the configured name and the current canvas inventory", async () => {
    await i18n.changeLanguage("zh-CN");
    const html = renderToStaticMarkup(<AgentWelcome appearance={{ ...DEFAULT_CANVAS_APPEARANCE, agentName: "我的<工作室>" }} nodeCount={2} onChooseSkill={noop} onDraftPrompt={noop} />);
    expect(html).toContain("和 我的&lt;工作室&gt;，让灵感成为作品");
    expect(html).toContain("2 个节点");
    expect(html).toContain("一起梳理当前画布");
    expect(html.match(/type="button"/g)).toHaveLength(5);
});

test("only canvas review is disabled on an empty canvas and custom copy takes precedence", async () => {
    await i18n.changeLanguage("zh-CN");
    const html = renderToStaticMarkup(<AgentWelcome appearance={{ ...DEFAULT_CANVAS_APPEARANCE, welcomeTitle: "自定义 {agentName}" }} nodeCount={0} onChooseSkill={noop} onDraftPrompt={noop} />);
    expect(html).toContain("自定义 Studio");
    expect(html.match(/disabled=""/g)).toHaveLength(1);
    expect(html).toContain("拆解剧本分镜");
    expect(html).toContain("打磨提示词");
});

test("the keyboard preference appears for new turns and yields to queue controls during a run", () => {
    const render = (running: boolean) => renderToStaticMarkup(<AgentChatComposer prompt="草稿" running={running} sendMode="queue" placeholder="聊聊想法" theme={canvasThemes.dark} onPromptChange={noop} onSubmit={noop} />);
    expect(render(false)).toContain('aria-label="发送快捷键"');
    expect(render(true)).not.toContain('aria-label="发送快捷键"');
});

test("assistant template replacement treats names literally", () => {
    expect(agentCopy("{agentName} / {agentName}", "$&小鱼")).toBe("$&小鱼 / $&小鱼");
});

test("the built-in Studio mascot replaces the default orb and empty bundle while preserving uploaded avatars", () => {
    expect(usesBuiltInStudioAvatar(DEFAULT_CANVAS_APPEARANCE)).toBe(true);
    expect(usesBuiltInStudioAvatar({ ...DEFAULT_CANVAS_APPEARANCE, avatarBundleResourceId: "custom-bundle" })).toBe(false);
    expect(usesBuiltInStudioAvatar({ ...DEFAULT_CANVAS_APPEARANCE, avatarType: "live2d" })).toBe(false);
    expect(usesBuiltInStudioAvatar({ ...DEFAULT_CANVAS_APPEARANCE, avatarType: "orb" })).toBe(true);
});

test("permission modes have distinct icons, not just distinct colors", () => {
    const icons = (["read_only", "request_approval", "auto"] as const).map((mode) => {
        const Icon = agentPermissionVisual(mode).icon;
        return renderToStaticMarkup(<Icon />);
    });
    expect(new Set(icons).size).toBe(3);
    expect(icons[0]).toContain("lucide-lock-keyhole");
    expect(icons[1]).toContain("lucide-shield-check");
    expect(icons[2]).toContain("lucide-play");
});

test("cloud Agent starts in automatic approval mode", async () => {
    const source = await Bun.file(new URL("../src/components/canvas/canvas-cloud-agent-panel.tsx", import.meta.url)).text();
    expect(source).toContain('useState<AgentPermissionMode>("auto")');
});

test("compact send button preserves empty-draft and sending guards", () => {
    for (const [prompt, sending, disabled] of [
        ["", false, true],
        ["故事灵感", false, false],
        ["故事灵感", true, true],
    ] as const) {
        const html = renderToStaticMarkup(<AgentChatComposer prompt={prompt} sending={sending} placeholder="聊聊想法" theme={canvasThemes.dark} onPromptChange={noop} onSubmit={noop} />);
        const button = html.match(/<button\b[^>]*class="agent-composer-send [^"]*"[^>]*>/)?.[0];
        expect(button).toBeDefined();
        expect(button).toContain("h-7");
        expect(button?.includes('disabled=""')).toBe(disabled);
        expect(button).not.toContain("box-shadow:");
    }
});
