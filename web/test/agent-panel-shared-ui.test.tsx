import { expect, test } from "bun:test";
import { runBunHarness } from "./run-bun-harness";

test("shared Agent panel controls and trace navigation stay isolated", async () => {
    const { exitCode, output } = await runBunHarness(["test", "./test/fixtures/agent-panel-shared-ui.harness.tsx"], 45_000);
    expect(exitCode, output).toBe(0);
    expect(output).toContain("0 fail");
}, 50_000);
