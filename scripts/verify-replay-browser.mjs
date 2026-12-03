// Real browser acceptance against an isolated deployment. Credentials arrive
// over stdin and are never written to the browser evidence.
import { readFileSync, writeFileSync, mkdirSync } from "node:fs";
import { resolve, join } from "node:path";
import { pathToFileURL } from "node:url";

const input = JSON.parse(readFileSync(0, "utf8"));
const { chromium } = await import(pathToFileURL(resolve(input.playwrightModule)).href);
mkdirSync(input.output, { recursive: true });
const browser = await chromium.launch({
    executablePath: input.chrome,
    headless: true,
    args: ["--no-sandbox", "--disable-dev-shm-usage"],
});
const report = { passed: false, checks: [], errors: [], requests: [] };
const context = await browser.newContext({ viewport: { width: 1440, height: 1000 } });
await context.addCookies(input.cookies.map(cookie => ({ ...cookie, url: input.base })));
const page = await context.newPage();
page.on("pageerror", error => report.errors.push(error.message));
page.on("response", async response => {
    const url = new URL(response.url());
    if (!url.pathname.startsWith("/api/") || response.request().method() === "GET") return;
    const entry = { method: response.request().method(), path: url.pathname, status: response.status() };
    report.requests.push(entry);
    if (!response.ok()) {
        const payload = await response.json().catch(() => ({}));
        entry.error = payload.error || payload.message;
        entry.reason = payload.reason;
    }
});
const check = (name, passed) => {
    report.checks.push({ name, passed: Boolean(passed) });
    if (!passed) throw new Error(name);
};
const api = async path => {
    const response = await context.request.get(input.base + "/api" + path);
    if (!response.ok()) throw new Error("API evidence read failed: " + response.status());
    const payload = await response.json();
    return payload.data ?? payload;
};
const waitFor = async (predicate, seconds = 90) => {
    const deadline = Date.now() + seconds * 1000;
    while (Date.now() < deadline) {
        if (await predicate()) return;
        await new Promise(resolve => setTimeout(resolve, 300));
    }
    throw new Error("Browser acceptance state timed out");
};
const openCanvas = async id => {
    await page.goto(input.base + "/canvas/" + id + "?agent=1");
    await page.getByRole("button", { name: "重命名画布", exact: true }).waitFor({ timeout: 90000 });
    check("canvas renders through the real authenticated route", !/TypeError|Application Error|Unexpected Application/.test(await page.locator("body").innerText()));
};
const openHistory = async scenario => {
    await page.getByRole("button", { name: "历史对话", exact: true }).click();
    const entry = page.locator(".canvas-agent-history-open").filter({ hasText: scenario });
    await entry.first().waitFor({ timeout: 30000 });
    await entry.first().click();
};
const reopenAgentAfterRefresh = async () => {
    await page.locator("[data-agent-launcher]").click({ timeout: 30000 });
    await page.locator('[data-agent-panel][data-agent-open="true"]').waitFor({ timeout: 30000 });
};
const requireAgentModel = async () => {
    await waitFor(async () => {
        const text = await page.locator('[data-agent-panel][data-agent-open="true"]').innerText();
        return text.includes("CI stub");
    }, 30);
    check("Agent model directory exposes the streaming-capable acceptance model", true);
};

try {
    await openCanvas(input.minimalCanvas);
    await page.getByRole("button", { name: "重命名画布", exact: true }).click();
    const title = page.getByRole("textbox", { name: "画布名称", exact: true });
    await title.fill("Replay browser saved");
    await title.press("Enter");
    await waitFor(async () => (await api("/canvas-projects/" + input.minimalCanvas)).project.title === "Replay browser saved");
    await page.reload();
    await page.getByRole("button", { name: "重命名画布", exact: true }).waitFor({ timeout: 60000 });
    check("minimal API canvas saves and refreshes without adding chatSessions in the fixture",
        (await api("/canvas-projects/" + input.minimalCanvas)).project.title === "Replay browser saved");
    await page.screenshot({ path: join(input.output, "minimal-canvas.png") });
    await page.locator(".canvas-cli-launcher").click({ timeout: 30000 });
    const command = page.locator(".canvas-cli-input");
    await command.fill("ls");
    await command.press("Enter");
    await page.locator(".canvas-cli-entry-receipt").waitFor({ timeout: 30000 });
    const cliReceipt = JSON.parse(await page.locator(".canvas-cli-entry-receipt").innerText());
    check("canvas CLI submits through the live endpoint and shows its receipt",
        typeof cliReceipt?.output === "string" &&
        !cliReceipt.error && await page.locator(".canvas-cli-entry-error").count() === 0);
    await command.press("ArrowUp");
    check("canvas CLI recalls command history", await command.inputValue() === "ls");
    await page.screenshot({ path: join(input.output, "canvas-cli.png") });

    await openCanvas(input.form.canvas);
    check("CLI history is isolated when switching canvases", await page.locator(".canvas-cli-entry").count() === 0);
    await openHistory(input.form.scenario);
    await requireAgentModel();
    await page.getByLabel("验收说明（必填）", { exact: true }).waitFor({ timeout: 30000 });
    await page.reload();
    await reopenAgentAfterRefresh();
    await page.getByLabel("验收说明（必填）", { exact: true }).waitFor({ timeout: 30000 });
    check("structured question survives page refresh", true);
    await page.evaluate(() => {
        window.__replayFormEvents = [];
        for (const type of ["click", "submit", "input", "change"]) document.addEventListener(type, event => {
            if (!event.target.closest?.(".agent-question-bar")) return;
            window.__replayFormEvents.push({ type, tag: event.target.tagName, prevented: event.defaultPrevented });
        });
    });
    await page.getByLabel("验收说明（必填）", { exact: true }).fill("来自真实浏览器的结构化回答");
    await page.getByRole("button", { name: "确认并发送", exact: true }).click();
    await page.waitForTimeout(1000);
    report.formNotices = await page.locator(".ant-message-notice-content").allTextContents();
    report.formDiagnostics = {
        events: await page.evaluate(() => window.__replayFormEvents),
        value: await page.getByLabel("验收说明（必填）", { exact: true }).inputValue().catch(() => null),
        queue: await api("/agent/conversations/" + input.form.run + "/queue"),
        errors: await page.getByRole("alert").allTextContents(),
    };
    writeFileSync(join(input.output, "form-diagnostics.json"), JSON.stringify(report.formDiagnostics, null, 2));
    await waitFor(async () => {
        const items = (await api("/agent/conversations?canvasId=" + input.form.canvas)).items ?? [];
        const latest = items.find(item => item.id === input.form.run);
        if (!latest || latest.latestRunId === input.form.run) return false;
        const run = (await api("/agent/runs/" + latest.latestRunId)).run;
        return run.status === "completed";
    });
    check("form submission resumes through the real queue and Worker", true);
    await page.screenshot({ path: join(input.output, "question-answered.png") });

    await openCanvas(input.approval.canvas);
    await openHistory(input.approval.scenario);
    await page.getByRole("button", { name: "允许此项", exact: true }).first().waitFor({ timeout: 30000 });
    const before = (await api("/canvas-projects/" + input.approval.canvas)).project;
    check("approval preview has no protected canvas writes", before.nodes.length === 0);
    await page.getByRole("button", { name: "允许此项", exact: true }).first().click();
    await page.getByRole("button", { name: "跳过此项", exact: true }).last().click();
    await page.reload();
    await reopenAgentAfterRefresh();
    await page.getByText("已允许", { exact: true }).first().waitFor({ timeout: 30000 });
    await page.getByText("已跳过", { exact: true }).first().waitFor({ timeout: 30000 });
    check("per-operation choices persist through refresh", true);
    await page.getByRole("button", { name: "执行已允许项", exact: true }).click();
    await waitFor(async () => (await api("/agent/runs/" + input.approval.run)).run.status === "completed");
    const nodes = (await api("/canvas-projects/" + input.approval.canvas)).project.nodes;
    check("only the approved operation persists", nodes.length === 1 &&
        nodes[0].title === "ui-accepted" && nodes[0].metadata?.content === "approved");
    await page.screenshot({ path: join(input.output, "approval-completed.png") });
    check("browser records no uncaught errors", report.errors.length === 0);
    report.passed = true;
} catch (error) {
    report.failure = error.message;
    await page.screenshot({ path: join(input.output, "failure.png") }).catch(() => {});
    const failureDOM = await page.locator("body").innerText().catch(error => "DOM unavailable: " + error.message);
    writeFileSync(join(input.output, "failure-dom.txt"), failureDOM.slice(-20000));
} finally {
    writeFileSync(join(input.output, "browser-report.json"), JSON.stringify(report, null, 2));
    await browser.close();
}
console.log(JSON.stringify(report));
if (!report.passed) process.exitCode = 1;
