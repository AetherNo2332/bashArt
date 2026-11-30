import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { AgentContextRing } from "@/components/agent/agent-panel-controls";
import { emptyAgentContextUsage } from "@/lib/agent/context-usage";

test("context indicator retains usage but has no compaction marker", () => {
    const usage = { ...emptyAgentContextUsage("ui-run"), reading: { modelLimitConfigured: true, estimatedInputTokens: 65400, usableInputTokens: 950800, compactAtTokens: 808180, pressureRatio: 65400 / 950800 } };
    const html = renderToStaticMarkup(<AgentContextRing usage={usage} />);
    expect(html).toContain("7%");
    expect(html).not.toContain("agent-context-ring-marker");
    expect(html).not.toContain("--agent-context-marker-angle");
});
