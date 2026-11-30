import { expect, test } from "bun:test";

// 设置页与画布 Agent 设置里的「长期记忆」使用上游记忆文件面板：模式切换、待确认修改、编辑与历史，
// 只走 /agent/memory 接口；旧经验库接口（/agent/memories）与导出入口已退役。
test("memory settings pane uses the memory document API only", async () => {
    const pane = await Bun.file(new URL("../src/pages/settings/agent-memory-pane.tsx", import.meta.url)).text();
    for (const call of ["getAgentMemory", "updateAgentMemoryMode", "decideAgentMemoryRevision", "undoAgentMemoryRevision", "saveAgentMemory", "listAgentMemoryRevisions"]) {
        expect(pane).toContain(call);
    }
    expect(pane).toContain('ariaLabel={t("account.settings.memory.mode")}');
    expect(pane).not.toContain("agent-memories");
    expect(pane).not.toContain("exportAgentMemories");
    const api = await Bun.file(new URL("../src/services/api/agent-memory.ts", import.meta.url)).text();
    expect(api).toContain('"/agent/memory"');
    expect(api).not.toContain("/agent/memories");
    // 公共 Agent 设置面板已不再挂接旧记忆面板；长期记忆统一由账户设置页承载。
    expect(await Bun.file(new URL("../src/pages/settings/index.tsx", import.meta.url)).text()).toContain('import AgentMemoryPane from "./agent-memory-pane"');
});
