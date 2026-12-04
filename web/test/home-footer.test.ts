import { expect, test } from "bun:test";
import { resolve } from "node:path";

// Match the existing DOM harness pattern so SSR imports in other suites cannot cache DOM detection.
test("首页页尾：配置版权、备案开关、空值隐藏和功能入口", async () => {
    const child = Bun.spawn([process.execPath, "test", "./test/fixtures/home-footer.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000, stdout: "pipe", stderr: "pipe" });
    const [exitCode, stdout, stderr] = await Promise.all([child.exited, new Response(child.stdout).text(), new Response(child.stderr).text()]);
    expect(exitCode, stdout + stderr).toBe(0);
}, 35000);
