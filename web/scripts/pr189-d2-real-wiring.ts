// PR189 D2-15'：隔离 VM 真实后端 + 真实 WS/HTTP 接线证据脚本（切片 D 补充）。
//
// 运行（由隔离 VM 运维批次执行；本文件不本地执行）：
//   cd web && bun scripts/pr189-d2-real-wiring.ts
//
// 环境变量约定：
//   PR189_BASE_URL  隔离后端入口，缺省 http://localhost:18080（不得硬编码其它主机/凭据）
//   PR189_USER      种子用户（必填）
//   PR189_PASSWORD  种子密码（必填，仅从环境读取，不打印）
//   PR189_CANVAS_ID 种子画布 ID，缺省 canvas
//
// 真实组件（非 mock）：
// - src/services/api/auth.ts login / getAuthSession
// - src/services/api/request.ts http / apiClient（真实 HTTP 调用与 Cookie 会话）
// - src/services/api/user-data.ts getRemoteCanvasProject / applyRemoteCanvasOperations
// - src/services/api/canvas-events.ts getCanvasEventPage
// - src/services/canvas-realtime-client.ts createCanvasRealtimeClient / canvasRealtimeURL（前端真实 WS 客户端约定）
// - src/services/canvas-event-consumer.ts consumeCanvasEvents / notifyCanvasEventChange / 两键配对持久化 / R5 CAS
// - src/stores/canvas/use-canvas-store.ts 真实 store + 真实 flushCanvasStorePersistence
//
// 环境能力替换（输出中逐项 NOTE 声明；不冒充浏览器 UI 证据）：
// - 浏览器存储驱动 → 内存 Map，但经与浏览器相同的 localForageStorageForScope 键域（`...:user:<scope>`）。
// - navigator.locks → BarrierMutex（promise 链独占的 Web Locks 语义等价件）。
// - app sessionEpoch → 常量 EPOCH=1（脚本无登录会话切换；consumer 审计点仍按该值比较）。
// - journal → 最小真实语义缝：仅提供在飞 mutationId 与 ACK 回调；不接 user-data-sync 的完整重放队列。
// - acceptProjection → 最小真实语义缝：直接写真实 useCanvasStore + 真实持久化 flush；不接页面编辑器监听。
// - 浏览器自动 Cookie jar → 脚本从真实 Set-Cookie 捕获会话 Cookie，并为后续真实 HTTP/WS 回送 Cookie 头（不打印值）。
// - 浏览器 UI/React 生命周期 → 不加载；此为 D2-15' 接线级定向场景，不是浏览器双开/切号 UI 实测。
import localforage from "localforage";
import { canonicalize } from "json-canonicalize";

import type { CanvasChangeSet } from "../src/lib/canvas/canvas-changes";
import type { CanvasEventPageDto } from "../src/services/api/canvas-events";
import type { CanvasCatchUpProjectionInput, CanvasEventConsumerDeps, CanvasPairLocks } from "../src/services/canvas-event-consumer";
import type { CanvasRealtimeChange, CanvasRealtimeSnapshot } from "../src/services/canvas-realtime-client";
import type { CanvasProject } from "../src/stores/canvas/use-canvas-store";
import type { CanvasNodeData } from "../src/types/canvas";

type RuntimeProcess = { env: Record<string, string | undefined>; exit?: (code?: number) => void };
type CookieJar = Map<string, string>;

const runtime = (globalThis as unknown as { process?: RuntimeProcess }).process;
const env = runtime?.env ?? {};
const startedAt = performance.now();
const timeline: Array<{ atMs: number; event: string; detail?: string }> = [];
const ok: string[] = [];
const failures: string[] = [];
let blocked = 0;

const WS_TIMEOUT_MS = 10_000;
const CONSUMER_TIMEOUT_MS = 10_000;
const EPOCH = 1;
const DEFAULT_BASE_URL = "http://localhost:18080";

function elapsedMs() {
    return Math.round(performance.now() - startedAt);
}
function mark(event: string, detail?: string) {
    timeline.push({ atMs: elapsedMs(), event, ...(detail ? { detail } : {}) });
}
function maskSecret(value: string | undefined | null) {
    if (!value) return "";
    if (value.length <= 8) return "***";
    return `${value.slice(0, 4)}…${value.slice(-2)}`;
}
function maskUser(value: string) {
    if (value.length <= 3) return "***";
    return `${value.slice(0, 3)}***`;
}
function sanitize(text: string) {
    let next = text;
    const password = env.PR189_PASSWORD;
    if (password) next = next.split(password).join("***");
    return next;
}
function errorReason(error: unknown) {
    if (error instanceof Error) return sanitize(error.message || error.name);
    return sanitize(String(error));
}
function secretReplacer(key: string, value: unknown) {
    if (/password|passwd|secret|token|cookie|authorization/i.test(key)) return "[REDACTED]";
    if (/^(mutationId|operationId)$/.test(key) && typeof value === "string" && value.length > 12) return `${value.slice(0, 8)}…`;
    return value;
}
function jsonLine(label: string, value: unknown) {
    console.log(`JSON ${label} ${JSON.stringify(value, secretReplacer)}`);
}
function assert(condition: unknown, message: string): asserts condition {
    if (!condition) throw new Error(message);
}
function assertSafeInt(value: unknown, name: string, minimum = 0): asserts value is number {
    assert(typeof value === "number" && Number.isSafeInteger(value) && value >= minimum, `${name} 不是安全整数（>=${minimum}）：${String(value)}`);
}
function assertNonEmptyString(value: unknown, name: string): asserts value is string {
    assert(typeof value === "string" && value.trim().length > 0, `${name} 必须是非空字符串`);
}
async function runStep(name: string, operation: () => Promise<void> | void) {
    try {
        await operation();
        ok.push(name);
        console.log(`PASS ${name}`);
        return true;
    } catch (error) {
        failures.push(name);
        console.log(`FAIL ${name}: ${errorReason(error)}`);
        return false;
    }
}
function failNow(name: string, reason: string) {
    failures.push(name);
    console.log(`FAIL ${name}: ${sanitize(reason)}`);
}
function note(text: string) {
    console.log(`NOTE ${text}`);
}
async function withTimeout<T>(promise: Promise<T>, timeoutMs: number, label: string): Promise<T> {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const timeout = new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(new Error(`${label} 超时（${timeoutMs}ms）`)), timeoutMs);
    });
    try {
        return await Promise.race([promise, timeout]);
    } finally {
        if (timer !== undefined) clearTimeout(timer);
    }
}
async function waitFor(predicate: () => Promise<boolean> | boolean, timeoutMs: number, label: string) {
    const deadline = Date.now() + timeoutMs;
    let lastError: unknown;
    while (Date.now() < deadline) {
        try {
            if (await predicate()) return;
        } catch (error) {
            lastError = error;
        }
        await new Promise((resolve) => setTimeout(resolve, 100));
    }
    throw new Error(`${label} 超时（${timeoutMs}ms）${lastError ? `；最后错误：${errorReason(lastError)}` : ""}`);
}
function printTimeline() {
    console.log("TIMELINE begin");
    for (const item of timeline) console.log(`TIMELINE t=${item.atMs}ms ${item.event}${item.detail ? ` ${item.detail}` : ""}`);
    console.log("TIMELINE end");
}
function printSummary() {
    console.log(`SUMMARY ok=${ok.length} fail=${failures.length} blocked=${blocked}`);
}
function exitCode() {
    if (failures.length) return 1;
    if (blocked) return 2;
    return 0;
}
function finish(code = exitCode()) {
    printTimeline();
    printSummary();
    if (runtime?.exit) runtime.exit(code);
    else {
        const fallbackProcess = (globalThis as unknown as { process?: { exitCode?: number } }).process;
        if (fallbackProcess) fallbackProcess.exitCode = code;
    }
    return code;
}
function stop(code: number): never {
    finish(code);
    throw new Error("脚本已终止");
}
function installBrowserCapabilityShims() {
    const storage = new Map<string, string>();
    const local = new Map<string, string>();
    const windowTimers = new Set<ReturnType<typeof setTimeout>>();
    Object.defineProperty(globalThis, "window", {
        configurable: true,
        value: {
            localStorage: {
                getItem: (key: string) => local.get(key) ?? null,
                setItem: (key: string, value: string) => local.set(key, String(value)),
                removeItem: (key: string) => local.delete(key),
            },
            location: { href: `${origin}/` },
            setTimeout: (callback: () => void, delay?: number) => {
                const timer = setTimeout(callback, delay);
                windowTimers.add(timer);
                return timer;
            },
            clearTimeout: (timer: ReturnType<typeof setTimeout>) => {
                windowTimers.delete(timer);
                clearTimeout(timer);
            },
            addEventListener: () => {},
            removeEventListener: () => {},
        },
    });
    localforage.getItem = (async (key: string) => storage.get(key) ?? null) as typeof localforage.getItem;
    localforage.setItem = (async (key: string, value: unknown) => {
        storage.set(String(key), String(value));
        return value;
    }) as typeof localforage.setItem;
    localforage.removeItem = async (key: string) => {
        storage.delete(String(key));
    };
    return { storage, local };
}
function installCookieBridge(apiClient: { interceptors: { request: { use: (fn: (config: unknown) => unknown) => void }; response: { use: (fn: (response: unknown) => unknown) => void } }; defaults: { baseURL?: string; withCredentials?: boolean } }) {
    const jar: CookieJar = new Map();
    const cookieHeader = () => [...jar.entries()].map(([name, value]) => `${name}=${value}`).join("; ");
    const absorb = (headers: unknown) => {
        if (!headers || typeof headers !== "object") return;
        const bag = headers as Record<string, unknown> & { get?: (name: string) => unknown };
        const raw = bag.get?.("set-cookie") ?? bag["set-cookie"] ?? bag["Set-Cookie"];
        const list = Array.isArray(raw) ? raw : raw ? [raw] : [];
        for (const item of list) {
            if (typeof item !== "string") continue;
            const first = item.split(";")[0]?.trim() ?? "";
            const separator = first.indexOf("=");
            if (separator <= 0) continue;
            jar.set(first.slice(0, separator), first.slice(separator + 1));
        }
        // Node/axios 在部分部署下会把多条 Set-Cookie 合并为单串；显式兜底抓取会话 Cookie。
        const combined = list.filter((item): item is string => typeof item === "string").join("\n");
        const sessionMatch = /(?:^|[\r\n,])\s*open_ai_canvas_session=([^;,\s]+)/.exec(combined);
        if (sessionMatch) jar.set("open_ai_canvas_session", sessionMatch[1]!);
    };
    apiClient.interceptors.response.use((response: unknown) => {
        const headers = (response as { headers?: unknown }).headers;
        absorb(headers);
        return response;
    });
    apiClient.interceptors.request.use((config: unknown) => {
        const next = config as { headers?: Record<string, unknown> & { set?: (name: string, value: string) => void } };
        const cookie = cookieHeader();
        if (cookie && next.headers) {
            if (typeof next.headers.set === "function") next.headers.set("Cookie", cookie);
            else next.headers.Cookie = cookie;
        }
        return config;
    });
    return {
        jar,
        absorb,
        cookieHeader,
        install(base: string) {
            if (jar.size) apiClient.defaults.baseURL = base;
        },
    };
}
function pageTop(page: CanvasEventPageDto) {
    return { canvasId: page.canvasId, documentEpoch: page.documentEpoch, revision: page.revision, eventSeq: page.eventSeq, events: page.events.length, nextCursor: page.nextCursor, catchUpState: page.catchUpState };
}
/** 事件查询唯一构造点：after>0 必须携带确认 documentEpoch（生产规则 canvas_events_epoch_required）。 */
function eventPageQuery(after: number, epoch: string | undefined, limit: number) {
    assert(after === 0 || (typeof epoch === "string" && epoch.length > 0), `after>0 事件查询必须携带 documentEpoch（after=${after}）`);
    return { after, ...(after > 0 && epoch ? { epoch } : {}), limit };
}
function eventSummary(event: CanvasEventPageDto["events"][number]) {
    return {
        eventSeq: event.eventSeq,
        documentEpoch: event.documentEpoch,
        revision: event.revision,
        operationId: event.operationId,
        occurredAt: event.occurredAt,
        entities: event.changes?.entities?.length ?? 0,
        fields: Object.keys(event.changes?.fields ?? {}),
        nodeOrder: event.changes?.nodeOrder?.length ?? 0,
        connectionOrder: event.changes?.connectionOrder?.length ?? 0,
        recreated: Object.keys(event.changes?.recreatedEntities ?? {}).length,
        hasReset: Boolean(event.reset),
    };
}
function assertPageShape(page: CanvasEventPageDto, label: string) {
    assert(page.canvasId === canvasId, `${label}: canvasId 不一致（${page.canvasId} != ${canvasId}）`);
    assertNonEmptyString(page.documentEpoch, `${label}.documentEpoch`);
    assertSafeInt(page.revision, `${label}.revision`, 0);
    assertSafeInt(page.eventSeq, `${label}.eventSeq`, 0);
    assert(Array.isArray(page.events), `${label}.events 必须是数组`);
    assert(["contiguous", "epochMismatch", "missingOrStale", "resetRequired"].includes(page.catchUpState), `${label}.catchUpState 非法：${page.catchUpState}`);
    assert(page.nextCursor === null || (typeof page.nextCursor === "string" && page.nextCursor.length > 0), `${label}.nextCursor 必须是 null 或非空不透明字符串`);
    let previous = 0;
    for (const event of page.events) {
        assertSafeInt(event.eventSeq, `${label}.event.eventSeq`, 1);
        assert(event.eventSeq > previous, `${label}: events 非严格递增（${previous} -> ${event.eventSeq}）`);
        previous = event.eventSeq;
        assert(event.documentEpoch === page.documentEpoch, `${label}: event.documentEpoch 与页顶不一致`);
        assertSafeInt(event.revision, `${label}.event.revision`, 0);
        assertNonEmptyString(event.operationId, `${label}.event.operationId`);
        assert(event.changes && typeof event.changes === "object", `${label}.event.changes 缺失`);
    }
}
function sortProjectContent(project: CanvasProject): CanvasProject {
    return {
        ...project,
        nodes: [...project.nodes].sort((left, right) => left.id.localeCompare(right.id)),
        connections: [...project.connections].sort((left, right) => left.id.localeCompare(right.id)),
    };
}
async function sameContentIgnoringOrder(left: CanvasProject, right: CanvasProject) {
    const { canvasContentHash } = await import("@/lib/canvas/canvas-content");
    return (await canvasContentHash(sortProjectContent(left))) === (await canvasContentHash(sortProjectContent(right)));
}
// 与 canvasContentSnapshot 实现同口径的哈希排除项（viewport/updatedAt/revision/remoteContentHash）：
// 这些字段允许左右不同，但会单独打印以便排除误判。
const HASH_EXCLUDED_KEYS = ["viewport", "updatedAt", "revision", "remoteContentHash"] as const;
const MAX_DIFF_ENTRIES = 80;
type ContentDiffEntry = { path: string; status: "missing-left" | "missing-right" | "type" | "value" | "order"; left: unknown; right: unknown };
type ContentDiffReport = {
    total: number;
    truncated: boolean;
    entries: ContentDiffEntry[];
    excluded: Record<string, { left: unknown; right: unknown }>;
    hashExcludedKeys: string[];
    hashes?: { left: string; right: string; sortedLeft: string; sortedRight: string; exact: boolean; orderOnly: boolean };
};
function stableValue(value: unknown) {
    if (value === undefined) return "<missing>";
    try {
        return canonicalize(value) ?? String(value);
    } catch {
        return JSON.stringify(value);
    }
}
function diffValue(value: unknown): unknown {
    if (value === undefined) return "<missing>";
    if (value === null) return null;
    if (typeof value === "string") return value.length > 180 ? `${value.slice(0, 180)}…` : value;
    if (typeof value === "number" || typeof value === "boolean") return value;
    const stable = stableValue(value);
    return `json:${stable.length > 240 ? `${stable.slice(0, 240)}…` : stable}`;
}
function valueType(value: unknown) {
    if (value === null) return "null";
    if (Array.isArray(value)) return "array";
    return typeof value;
}
// canvasContentSnapshot 对顶层空值的归一（空串/空数组/null → undefined）；diff 使用同一口径避免伪差异。
function hashComparableTopValue(key: string, value: unknown) {
    if (key === "projectId" || key === "activeChatId" || key === "starterMode") return value || undefined;
    if (key === "chatSessions" || key === "previsScenes") return Array.isArray(value) && value.length > 0 ? value : undefined;
    if (key === "timeline") return value || undefined;
    return value;
}
function buildContentDiff(left: CanvasProject, right: CanvasProject): ContentDiffReport {
    let total = 0;
    const entries: ContentDiffEntry[] = [];
    const push = (entry: ContentDiffEntry) => {
        total += 1;
        if (entries.length < MAX_DIFF_ENTRIES) entries.push(entry);
    };
    const walk = (path: string, leftValue: unknown, rightValue: unknown, depth: number) => {
        if (leftValue === undefined && rightValue === undefined) return;
        if (leftValue === undefined) {
            push({ path, status: "missing-left", left: "<missing>", right: diffValue(rightValue) });
            return;
        }
        if (rightValue === undefined) {
            push({ path, status: "missing-right", left: diffValue(leftValue), right: "<missing>" });
            return;
        }
        const leftType = valueType(leftValue);
        const rightType = valueType(rightValue);
        if (leftType !== rightType) {
            push({ path, status: "type", left: `${leftType}:${String(diffValue(leftValue))}`, right: `${rightType}:${String(diffValue(rightValue))}` });
            return;
        }
        if (leftType === "object" && depth < 5) {
            const leftRecord = leftValue as Record<string, unknown>;
            const rightRecord = rightValue as Record<string, unknown>;
            for (const key of [...new Set([...Object.keys(leftRecord), ...Object.keys(rightRecord)])].sort()) walk(`${path}.${key}`, leftRecord[key], rightRecord[key], depth + 1);
            return;
        }
        if (leftType === "null") return;
        if (stableValue(leftValue) !== stableValue(rightValue)) push({ path, status: "value", left: diffValue(leftValue), right: diffValue(rightValue) });
    };
    const compareCollection = <T extends { id: string }>(key: "nodes" | "connections", leftItems: T[], rightItems: T[]) => {
        const leftById = new Map(leftItems.map((item) => [item.id, item]));
        const rightById = new Map(rightItems.map((item) => [item.id, item]));
        for (const id of [...new Set([...leftById.keys(), ...rightById.keys()])].sort()) {
            const leftItem = leftById.get(id);
            const rightItem = rightById.get(id);
            if (!leftItem) push({ path: `${key}[${id}]`, status: "missing-left", left: "<missing>", right: diffValue(rightItem) });
            else if (!rightItem) push({ path: `${key}[${id}]`, status: "missing-right", left: diffValue(leftItem), right: "<missing>" });
            else walk(`${key}[${id}]`, leftItem, rightItem, 1);
        }
        const leftOrder = leftItems.map((item) => item.id);
        const rightOrder = rightItems.map((item) => item.id);
        if (leftOrder.join("\u0000") !== rightOrder.join("\u0000")) {
            const sameSet = leftOrder.length === rightOrder.length && leftOrder.every((id) => rightById.has(id));
            push({ path: `${key}.order${sameSet ? "" : " (id-set also differs)"}`, status: "order", left: leftOrder.slice(0, 40), right: rightOrder.slice(0, 40) });
        }
    };
    const excluded: Record<string, { left: unknown; right: unknown }> = {};
    for (const key of HASH_EXCLUDED_KEYS) excluded[key] = { left: diffValue((left as unknown as Record<string, unknown>)[key]), right: diffValue((right as unknown as Record<string, unknown>)[key]) };
    const topKeys = [...new Set([...Object.keys(left), ...Object.keys(right)])].filter((key) => !(HASH_EXCLUDED_KEYS as readonly string[]).includes(key)).sort();
    for (const key of topKeys) {
        if (key === "nodes") compareCollection("nodes", left.nodes ?? [], right.nodes ?? []);
        else if (key === "connections") compareCollection("connections", left.connections ?? [], right.connections ?? []);
        else {
            const leftValue = (left as unknown as Record<string, unknown>)[key];
            const rightValue = (right as unknown as Record<string, unknown>)[key];
            walk(key, hashComparableTopValue(key, leftValue), hashComparableTopValue(key, rightValue), 0);
        }
    }
    return { total, truncated: total > entries.length, entries, excluded, hashExcludedKeys: [...HASH_EXCLUDED_KEYS] };
}
class BarrierMutex implements CanvasPairLocks {
    private tail: Promise<unknown> = Promise.resolve();
    request<T>(name: string, callback: () => Promise<T>): Promise<T> {
        const run = this.tail.then(callback) as Promise<T>;
        this.tail = run.then(
            () => undefined,
            () => undefined,
        );
        return run;
    }
}

const baseUrlInput = (env.PR189_BASE_URL ?? DEFAULT_BASE_URL).trim();
const username = (env.PR189_USER ?? "").trim();
const password = env.PR189_PASSWORD ?? "";
const canvasId = (env.PR189_CANVAS_ID ?? "canvas").trim() || "canvas";
let origin = "";
let apiBase = "";
try {
    const parsed = new URL(baseUrlInput);
    origin = parsed.origin;
    parsed.username = "";
    parsed.password = "";
    parsed.search = "";
    parsed.hash = "";
    const normalized = parsed.toString().replace(/\/+$/, "");
    apiBase = normalized.endsWith("/api") ? normalized : `${normalized}/api`;
    if (runtime) runtime.env.VITE_CANVAS_BACKEND_URL = apiBase;
} catch {
    blocked += 1;
    console.log(`BLOCKED PR189_BASE_URL 不是合法 URL：${baseUrlInput}`);
    stop(2);
}

if (!username || !password) {
    blocked += 1;
    console.log(`BLOCKED 缺少环境变量 ${!username ? "PR189_USER " : ""}${!password ? "PR189_PASSWORD" : ""}`.trim());
    stop(2);
}

console.log(`NOTE 目标隔离 VM：${origin}（api base=${apiBase}；user=${maskUser(username)}；canvas=${canvasId}）`);
console.log("NOTE 环境能力替换 1/7：浏览器 localforage 驱动=内存 Map，键域仍为 localForageStorageForScope（...:user:<scope>）");
console.log("NOTE 环境能力替换 2/7：navigator.locks=BarrierMutex（promise 链独占；Web Locks 语义等价件）");
console.log("NOTE 环境能力替换 3/7：app sessionEpoch=常量 1（脚本无切号；consumer 审计点按此比较）");
console.log("NOTE 环境能力替换 4/7：journal=最小真实语义缝（在飞 mutationId + ACK 回调；不接完整重放队列）");
console.log("NOTE 环境能力替换 5/7：acceptProjection=真实 useCanvasStore 写入 + 真实 flush；不接页面编辑器监听");
console.log("NOTE 环境能力替换 6/7：浏览器自动 Cookie jar=脚本捕获真实 Set-Cookie 并回送 Cookie 头（HTTP/WS 同会话；不打印值）");
console.log("NOTE 环境能力替换 7/7：不加载浏览器 UI/React 生命周期；本脚本是 D2-15' 接线级证据，不是 UI 实测");

type GuardedProcess = RuntimeProcess & { on?: (event: string, listener: (error: unknown) => void) => void };
const guardedProcess = runtime as GuardedProcess | undefined;
const handleFatal = (error: unknown) => {
    failNow("fatal", errorReason(error));
    finish(1);
};
guardedProcess?.on?.("uncaughtException", handleFatal);
guardedProcess?.on?.("unhandledRejection", handleFatal);

installBrowserCapabilityShims();
mark("env", `${origin} canvas=${canvasId}`);

const requestModule = await import("@/services/api/request");
const authModule = await import("@/services/api/auth");
const userDataModule = await import("@/services/api/user-data");
const eventsModule = await import("@/services/api/canvas-events");
const consumerModule = await import("@/services/canvas-event-consumer");
const storeModule = await import("@/stores/canvas/use-canvas-store");
const realtimeModule = await import("@/services/canvas-realtime-client");
const contentModule = await import("@/lib/canvas/canvas-content");
const changesModule = await import("@/lib/canvas/canvas-changes");
const normModule = await import("@/lib/canvas/canvas-document-normalization");
const refModule = await import("@/lib/canvas/canvas-reference-fields");
const userScopeModule = await import("@/lib/user-scope");

requestModule.apiClient.defaults.baseURL = apiBase;
requestModule.apiClient.defaults.withCredentials = true;
const cookies = installCookieBridge(
    requestModule.apiClient as unknown as { interceptors: { request: { use: (fn: (config: unknown) => unknown) => void }; response: { use: (fn: (response: unknown) => unknown) => void } }; defaults: { baseURL?: string; withCredentials?: boolean } },
);
const mutex = new BarrierMutex();
consumerModule.configureCanvasPairLocks(mutex);
const scope = "pr189-d2-real-wiring";
userScopeModule.setActiveUserScope(scope);
const resolvedScope = userScopeModule.getActiveUserScope();
assert(resolvedScope === scope, `scope 未生效：${resolvedScope}`);
note(`scope=${scope}`);
note(`sessionEpoch 环境替换值=${EPOCH}`);
note("组件真实/替换对照：auth/request/user-data/canvas-events/realtime-client/consumer/store=真实；存储/lock/sessionEpoch/journal/acceptProjection=上述能力替换");

let loginUser: { id: string; username: string } | null = null;
const loginOk = await runStep("login.password_cookie", async () => {
    mark("login.start");
    const result = await authModule.login({ username, password });
    assert(result?.user, "登录返回缺少 user");
    assert(result.user.username === username, `登录用户不一致：${result.user.username}`);
    loginUser = result.user;
    assert(cookies.jar.size > 0, "登录成功但未捕获会话 Set-Cookie（无法建立真实 HTTP/WS 会话）");
    cookies.install(apiBase);
    const session = await authModule.getAuthSession();
    assert(session?.user?.id === result.user.id, "登录后 getAuthSession 未返回同一用户（Cookie 未生效）");
    mark("login.ok", `user=${maskUser(result.user.username)} cookieCount=${cookies.jar.size}`);
    jsonLine("login.user", { id: result.user.id, username: maskUser(result.user.username), cookieNames: [...cookies.jar.keys()] });
});
if (!loginOk || !loginUser) stop(1);

const projectHolder: { value: CanvasProject | null } = { value: null };
const projectOk = await runStep("project.read", async () => {
    mark("project.read.start");
    const result = await userDataModule.getRemoteCanvasProject(canvasId);
    assert(result?.project?.id === canvasId, `GET 画布返回 id 不一致：${result?.project?.id}`);
    assertSafeInt(result.project.revision, "project.revision", 0);
    assert(Array.isArray(result.project.nodes) && Array.isArray(result.project.connections), "GET 画布缺少 nodes/connections");
    projectHolder.value = result.project;
    mark("project.read.ok", `revision=${projectHolder.value.revision} nodes=${projectHolder.value.nodes.length}`);
    jsonLine("project.read", { id: projectHolder.value.id, title: projectHolder.value.title, revision: projectHolder.value.revision, nodes: projectHolder.value.nodes.length, connections: projectHolder.value.connections.length });
});
if (!projectOk) stop(1);
const initialProject = projectHolder.value;
assert(initialProject, "project.read 未获取画布");

let initialAllEvents: Array<{ eventSeq: number; documentEpoch: string; revision: number; operationId: string; changes: CanvasChangeSet; occurredAt: string }> = [];
let initialTop: CanvasEventPageDto | null = null;
const fetchAllEvents = async (limit = 200) => {
    let after = 0;
    let epoch: string | undefined;
    const all: typeof initialAllEvents = [];
    let top: CanvasEventPageDto | null = null;
    for (let pageIndex = 0; pageIndex < 200; pageIndex += 1) {
        const page = await eventsModule.getCanvasEventPage(canvasId, eventPageQuery(after, epoch, limit));
        assertPageShape(page, `events.page[${pageIndex}]`);
        if (page.catchUpState !== "contiguous") throw new Error(`事件流非 contiguous：${page.catchUpState}（after=${after} epoch=${epoch ?? "none"}）`);
        top = page;
        all.push(...page.events);
        if (!page.nextCursor) return { events: all, top: page };
        assert(page.events.length > 0, "nextCursor 非空但 events 为空");
        const last = page.events[page.events.length - 1]!;
        after = last.eventSeq;
        epoch = page.documentEpoch;
    }
    throw new Error("事件分页超过 200 页，拒绝继续");
};

const eventsOk = await runStep("events.dto_paging", async () => {
    mark("events.page.start");
    const first = await eventsModule.getCanvasEventPage(canvasId, eventPageQuery(0, undefined, 1));
    assertPageShape(first, "events.first");
    assert(first.catchUpState === "contiguous", `种子事件首页应为 contiguous，实际 ${first.catchUpState}`);
    assert(first.events.length > 0, "after=0 首页无事件（种子画布应有既有事件）");
    jsonLine("events.page.first", pageTop(first));
    jsonLine("events.first_event", eventSummary(first.events[0]!));
    const lastFirst = first.events[first.events.length - 1]!;
    if (first.nextCursor !== null) {
        // nextCursor 仅作不透明续传信号（D2-21）：查询契约用 after=事件行 eventSeq；不解析游标内容当水位。
        mark("events.page.next", `after=${lastFirst.eventSeq} cursor=${first.nextCursor}`);
        const second = await eventsModule.getCanvasEventPage(canvasId, eventPageQuery(lastFirst.eventSeq, first.documentEpoch, 1));
        assertPageShape(second, "events.second");
        assert(second.catchUpState === "contiguous", `续页应为 contiguous，实际 ${second.catchUpState}`);
        assert(second.events.length > 0, "nextCursor 非空但按真游标续页无事件");
        assert(second.events[0]!.eventSeq > lastFirst.eventSeq, "续页事件未推进");
        assert(second.eventSeq >= first.eventSeq, "续页权威 eventSeq 回退");
        jsonLine("events.page.second", pageTop(second));
    } else {
        assert(first.eventSeq === lastFirst.eventSeq, "nextCursor=null 但权威 eventSeq 未收口到最后一事件");
        note("events.paging：种子事件单页完成（nextCursor=null）");
    }
    const full = await fetchAllEvents(200);
    initialAllEvents = full.events;
    initialTop = full.top;
    assert(initialAllEvents.length > 0, "after=0 全量事件为空");
    for (let index = 1; index < initialAllEvents.length; index += 1) {
        assert(initialAllEvents[index]!.eventSeq > initialAllEvents[index - 1]!.eventSeq, `全量事件非严格递增（index=${index}）`);
    }
    mark("events.page.ok", `events=${initialAllEvents.length} topSeq=${initialTop.eventSeq}`);
    jsonLine("events.authority", pageTop(initialTop));
});

const reconstructOk = await runStep("events.reconstruct_vs_get", async () => {
    const fresh = (await userDataModule.getRemoteCanvasProject(canvasId)).project;
    assert(fresh?.id === canvasId, "重建前 GET 画布失败");
    // 生产模型（A′ D2-29）：重放基线=权威引导基（脚本启动时的 initial GET 项目），先经
    // normalize→reference 同一管线再逐事件 apply；纯空壳不再进入可确认基链。
    const authoritativeBase = refModule.projectCanvasReferenceConnections(normModule.normalizeCanvasProject(initialProject));
    let rebuilt = authoritativeBase;
    let ignored = 0;
    const ignoredDetails = { entities: 0, fields: 0, order: 0, recreated: 0 };
    for (const event of initialAllEvents) {
        const application = changesModule.applyCanvasChangeSet(rebuilt, event.changes);
        ignored += application.ignored;
        ignoredDetails.entities += application.ignoredDetails.entities;
        ignoredDetails.fields += application.ignoredDetails.fields;
        ignoredDetails.order += application.ignoredDetails.order;
        ignoredDetails.recreated += application.ignoredDetails.recreated;
        rebuilt = application.project;
    }
    // 两侧完全相同的出口管线：normalize → reference 投影 → canvasContentHash（与检查点/配对同口径）。
    const rebuiltProjected = refModule.projectCanvasReferenceConnections(normModule.normalizeCanvasProject(rebuilt));
    const freshProjected = refModule.projectCanvasReferenceConnections(normModule.normalizeCanvasProject(fresh));
    const rebuiltHash = await contentModule.canvasContentHash(rebuiltProjected);
    const freshHash = await contentModule.canvasContentHash(freshProjected);
    const sortedRebuiltHash = await contentModule.canvasContentHash(sortProjectContent(rebuiltProjected));
    const sortedFreshHash = await contentModule.canvasContentHash(sortProjectContent(freshProjected));
    const exact = rebuiltHash === freshHash;
    const orderOnly = !exact && sortedRebuiltHash === sortedFreshHash;
    const hashes = { left: rebuiltHash, right: freshHash, sortedLeft: sortedRebuiltHash, sortedRight: sortedFreshHash, exact, orderOnly };
    assert(ignored === 0, `事件重建存在 ignored 映射：${JSON.stringify(ignoredDetails)}`);
    if (!exact) {
        const diff = buildContentDiff(rebuiltProjected, freshProjected);
        diff.hashes = hashes;
        jsonLine("reconstruct.diff", diff);
        throw new Error(`权威引导基重放哈希不一致（left=${rebuiltHash} right=${freshHash} orderOnly=${orderOnly} diffEntries=${diff.total}）；详见 JSON reconstruct.diff`);
    }
    jsonLine("reconstruct.hashes", hashes);
    // 非生产模型参考：纯空壳重放只作诊断输出，不参与 PASS/FAIL；生产已无此路径（A′ 引导前置）。
    try {
        let emptyRebuilt = normModule.normalizeCanvasProject({ id: canvasId, nodes: [], connections: [] } as unknown as CanvasProject);
        let emptyIgnored = 0;
        for (const event of initialAllEvents) {
            const application = changesModule.applyCanvasChangeSet(emptyRebuilt, event.changes);
            emptyIgnored += application.ignored;
            emptyRebuilt = application.project;
        }
        const emptyProjected = refModule.projectCanvasReferenceConnections(normModule.normalizeCanvasProject(emptyRebuilt));
        const emptyHash = await contentModule.canvasContentHash(emptyProjected);
        const emptyDiff = emptyHash === freshHash ? null : buildContentDiff(emptyProjected, freshProjected);
        jsonLine("reconstruct.empty_shell_reference", {
            productionPath: false,
            note: "纯空壳重放仅非生产模型参考；A′ 后生产可确认基链已排除空壳",
            ignored: emptyIgnored,
            hashes: { left: emptyHash, right: freshHash, exact: emptyHash === freshHash },
            ...(emptyDiff ? { diff: { total: emptyDiff.total, truncated: emptyDiff.truncated, entries: emptyDiff.entries, excluded: emptyDiff.excluded, hashExcludedKeys: emptyDiff.hashExcludedKeys } } : {}),
        });
    } catch (error) {
        jsonLine("reconstruct.empty_shell_reference", { productionPath: false, note: "纯空壳参考模型诊断失败（不参与 PASS/FAIL）", error: errorReason(error) });
    }
    note("reconstruct：空壳参考输出不参与 PASS/FAIL；生产恢复以权威引导基为准");
    mark("events.reconstruct.ok", `events=${initialAllEvents.length} nodes=${rebuiltProjected.nodes.length}`);
    jsonLine("events.reconstruct", { model: "authoritative-bootstrap", events: initialAllEvents.length, nodes: rebuiltProjected.nodes.length, connections: rebuiltProjected.connections.length, ignored, exactOrder: exact, orderOnly, hashes });
});

const initialAfterLog: number[] = [];
const installedProjections: Array<{ kind: string; eventSeq: number }> = [];
const selfAcks: string[] = [];
let inFlightMutationId: string | null = null;
let baselineContent: CanvasProject = initialProject;
let baselineHash = await contentModule.canvasContentHash(initialProject);

const journalHook = {
    inFlightMutationIds: () => (inFlightMutationId ? [inFlightMutationId] : []),
    onSelfAck: (_canvasId: string, matched: readonly string[]) => {
        selfAcks.push(...matched);
        if (inFlightMutationId && matched.includes(inFlightMutationId)) inFlightMutationId = null;
    },
};

const makePairStore = () => consumerModule.createCanvasConfirmPairStore({ locks: mutex, scopeProvider: () => scope });
const pairStore = makePairStore();
const acceptProjection = async (input: CanvasCatchUpProjectionInput) => {
    mark("consumer.projection", `kind=${input.kind} eventSeq=${input.watermark.eventSeq} nodes=${input.projected.nodes.length}`);
    baselineContent = input.projected;
    baselineHash = await contentModule.canvasContentHash(input.projected);
    installedProjections.push({ kind: input.kind, eventSeq: input.watermark.eventSeq });
    const previous = storeModule.useCanvasStore.getState().openProject(canvasId);
    const nextProject = { ...input.projected, remoteContentHash: baselineHash, viewport: previous?.viewport ?? input.projected.viewport };
    storeModule.useCanvasStore.setState((state) => ({ projects: state.projects.map((item) => (item.id === canvasId ? nextProject : item)) }));
    await storeModule.flushCanvasStorePersistence();
};
const makeDeps = (persist: ReturnType<typeof makePairStore>, afterLog: number[]): CanvasEventConsumerDeps => ({
    scope: () => scope,
    // 环境能力替换：app sessionEpoch 常量（脚本无切号）。
    epochProvider: () => EPOCH,
    // 真实 fetcher：真实 getCanvasEventPage 适配器（非 mock）；仅旁路记录 after 以验证重载续传位点。
    fetcher: async (id, query) => {
        assert(query.after === 0 || (typeof query.epoch === "string" && query.epoch.length > 0), `consumer after>0 事件查询缺少 documentEpoch（after=${query.after}）`);
        afterLog.push(query.after);
        mark("events.fetch", `after=${query.after} epoch=${query.epoch ?? "none"}`);
        return eventsModule.getCanvasEventPage(id, query);
    },
    persist,
    journal: journalHook,
    confirmBaselineAnchor: () => (baselineContent ? { content: baselineContent, remoteContentHash: baselineHash } : null),
    acceptProjection,
});

const consumerInitialOk = await runStep("consumer.initial_after0", async () => {
    mark("consumer.initial.start", `revision=${initialProject.revision}`);
    storeModule.useCanvasStore.setState({ projects: [{ ...initialProject, remoteContentHash: await contentModule.canvasContentHash(initialProject) }] });
    await storeModule.flushCanvasStorePersistence();
    await consumerModule.consumeCanvasEvents(canvasId, makeDeps(pairStore, initialAfterLog));
    assert(initialAfterLog.length > 0 && initialAfterLog[0] === 0, `初始追赶首请求应为 after=0，实际 ${JSON.stringify(initialAfterLog)}`);
    const load = await pairStore.load(canvasId);
    assert(load.checkpoint, "初始追赶后无有效确认检查点");
    const authorityPage = await eventsModule.getCanvasEventPage(canvasId, eventPageQuery(0, undefined, 1));
    assertPageShape(authorityPage, "consumer.authority");
    assert(load.checkpoint.canvasId === authorityPage.canvasId, "检查点 canvasId 不一致");
    assert(load.checkpoint.documentEpoch === authorityPage.documentEpoch, "检查点 documentEpoch 不一致");
    assert(load.checkpoint.eventSeq === authorityPage.eventSeq, `检查点 eventSeq 不一致：${load.checkpoint.eventSeq} != ${authorityPage.eventSeq}`);
    assert(load.checkpoint.revision === authorityPage.revision, `检查点 revision 不一致：${load.checkpoint.revision} != ${authorityPage.revision}`);
    assert(load.paired, "检查点未命中确认基线配对");
    assert(load.paired.builtAtSeq === load.checkpoint.eventSeq, "paired.builtAtSeq 与检查点 eventSeq 不一致");
    assert(load.paired.remoteContentHash === load.checkpoint.baseline.contentHash, "paired hash 与检查点锚不一致");
    assert((await contentModule.canvasContentHash(load.paired.content)) === load.paired.remoteContentHash, "paired content hash 自洽校验失败");
    mark("consumer.initial.checkpoint", `eventSeq=${load.checkpoint.eventSeq} generation=${load.checkpoint.generation}`);
    jsonLine("consumer.checkpoint.initial", { ...load.checkpoint, baseline: load.checkpoint.baseline });
    const fresh = (await userDataModule.getRemoteCanvasProject(canvasId)).project;
    const live = storeModule.useCanvasStore.getState().openProject(canvasId);
    assert(live, "consumer 初始追赶后 store 无画布");
    // 与检查点/配对完全相同的出口管线做严格哈希等价（不是 title/节点计数浅比较）。
    const liveProjected = refModule.projectCanvasReferenceConnections(normModule.normalizeCanvasProject(live));
    const freshProjected = refModule.projectCanvasReferenceConnections(normModule.normalizeCanvasProject(fresh));
    const liveHash = await contentModule.canvasContentHash(liveProjected);
    const freshHash = await contentModule.canvasContentHash(freshProjected);
    const storeHashes = { live: liveHash, fresh: freshHash, checkpoint: load.checkpoint.baseline.contentHash, exact: liveHash === freshHash, checkpointMatches: liveHash === load.checkpoint.baseline.contentHash };
    jsonLine("consumer.store.hashes", storeHashes);
    if (!storeHashes.exact) {
        const diff = buildContentDiff(liveProjected, freshProjected);
        diff.hashes = {
            left: liveHash,
            right: freshHash,
            sortedLeft: await contentModule.canvasContentHash(sortProjectContent(liveProjected)),
            sortedRight: await contentModule.canvasContentHash(sortProjectContent(freshProjected)),
            exact: false,
            orderOnly: false,
        };
        jsonLine("consumer.store.diff", diff);
        throw new Error(`consumer store 与 fresh GET 严格哈希不一致（live=${liveHash} fresh=${freshHash} diffEntries=${diff.total}）；详见 JSON consumer.store.diff`);
    }
    assert(storeHashes.checkpointMatches, `consumer store 哈希与检查点基线锚不一致（store=${liveHash} checkpoint=${load.checkpoint.baseline.contentHash}）`);
    jsonLine("consumer.store.initial", { title: live.title, revision: live.revision, nodes: live.nodes.length, connections: live.connections.length, hash: liveHash });
});

const persistenceOk = await runStep("consumer.persistence_pair_keys", async () => {
    const storage = await (async () => {
        const items: Array<[string, string]> = [];
        // 读取能力替换存储：直接通过 localforage 同键域读回（真实 localForageStorageForScope 键名）。
        const checkpointKey = `${consumerModule.CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY}:user:${scope}`;
        const baselineKey = `${consumerModule.CANVAS_EVENT_CONFIRM_BASELINES_KEY}:user:${scope}`;
        const checkpointRaw = await localforage.getItem(checkpointKey);
        const baselineRaw = await localforage.getItem(baselineKey);
        assert(typeof checkpointRaw === "string" && checkpointRaw.length > 0, `检查点键未落盘：${checkpointKey}`);
        assert(typeof baselineRaw === "string" && baselineRaw.length > 0, `基线键未落盘：${baselineKey}`);
        items.push([checkpointKey, checkpointRaw], [baselineKey, baselineRaw]);
        return items;
    })();
    for (const [key] of storage) mark("storage.write", key);
    const baselineKey = `${consumerModule.CANVAS_EVENT_CONFIRM_BASELINES_KEY}:user:${scope}`;
    const envelope = JSON.parse(String(await localforage.getItem(baselineKey))) as {
        version: number;
        canvases: Record<string, { current: { remoteContentHash: string; builtAtSeq: number; content: CanvasProject; anchored: boolean } | null; previous: unknown }>;
    };
    assert(envelope.version === 2, `基线信封版本非 2：${envelope.version}`);
    const current = envelope.canvases[canvasId]?.current;
    assert(current, "基线信封缺少当前 canvas 世代");
    assert(current.anchored === true, "事件确认基线应为 anchored=true 世代");
    assert(current.builtAtSeq > 0, "事件确认基线 builtAtSeq 应非 0");
    assert((await contentModule.canvasContentHash(current.content)) === current.remoteContentHash, "基线信封 current 内容 hash 不自洽");
    jsonLine("consumer.baseline.envelope", { version: envelope.version, canvasId, current: { builtAtSeq: current.builtAtSeq, remoteContentHash: current.remoteContentHash, anchored: current.anchored, nodes: current.content.nodes.length } });
});

const consumerReady = consumerInitialOk && persistenceOk;

let wsClient: Awaited<ReturnType<typeof realtimeModule.createCanvasRealtimeClient>> | null = null;
let wsSnapshot: CanvasRealtimeSnapshot | null = null;
const wsOk = await runStep("ws.welcome", async () => {
    const cookie = cookies.cookieHeader();
    assert(cookie, "无会话 Cookie，无法完成真实 WS 鉴权");
    const wsURL = realtimeModule.canvasRealtimeURL(apiBase, canvasId, `${origin}/`);
    mark("ws.connect", wsURL);
    const client = realtimeModule.createCanvasRealtimeClient({
        url: wsURL,
        socket: (url) => new WebSocket(url, { headers: { Cookie: cookie } } as unknown as string[]),
        schedule: (callback, delay) => setTimeout(callback, delay),
        clear: (timer) => clearTimeout(timer),
    });
    wsClient = client;
    wsSnapshot = await withTimeout(
        new Promise<CanvasRealtimeSnapshot>((resolve) => {
            const unsubscribe = client.subscribe((snapshot, event) => {
                if (event === "connection" && snapshot.connected) {
                    unsubscribe();
                    resolve(snapshot);
                }
            });
        }),
        WS_TIMEOUT_MS,
        "WS welcome",
    );
    assertNonEmptyString(wsSnapshot.selfId, "WS welcome selfId");
    mark("ws.welcome", `selfId=${maskSecret(wsSnapshot.selfId)}`);
    jsonLine("ws.welcome", { url: wsURL, selfId: maskSecret(wsSnapshot.selfId), peers: wsSnapshot.peers.length, agents: wsSnapshot.agents?.length ?? 0 });
});

let mutationId = "";
let mutationRevision = 0;
let frame: CanvasRealtimeChange | null = null;
let nodeId = "";
if (consumerReady) {
    const checkpointBefore = (await pairStore.load(canvasId)).checkpoint;
    assert(checkpointBefore, "真实变更前无确认检查点");
    const beforeEvents = initialAllEvents;
    const beforeRevision = checkpointBefore.revision;
    nodeId = `pr189-d2-real-${Date.now().toString(36)}-${crypto.randomUUID().slice(0, 8)}`;
    mutationId = `pr189-d2-mutation-${crypto.randomUUID()}`;
    let changePromise: Promise<CanvasRealtimeChange> | null = null;
    if (wsClient) {
        changePromise = new Promise<CanvasRealtimeChange>((resolve, reject) => {
            const timer = setTimeout(() => reject(new Error("WS canvas_changed 超时")), WS_TIMEOUT_MS);
            const unsubscribe = wsClient!.subscribe((snapshot, event) => {
                const change = snapshot.change;
                if (event === "canvas_changed" && change && change.revision > beforeRevision) {
                    clearTimeout(timer);
                    unsubscribe();
                    resolve(change);
                }
            });
        });
        void changePromise.catch(() => undefined);
    }
    const mutationOk = await runStep("mutation.create_node_real", async () => {
        inFlightMutationId = mutationId;
        mark("mutation.start", `baseRevision=${beforeRevision}`);
        const response = await userDataModule.applyRemoteCanvasOperations(canvasId, {
            mutationId,
            baseRevision: beforeRevision,
            operations: [
                {
                    type: "create_node",
                    node: {
                        id: nodeId,
                        type: "text",
                        title: "PR189 D2 real wiring",
                        position: { x: 120, y: 80 },
                        width: 220,
                        height: 120,
                    } as unknown as CanvasNodeData,
                },
            ],
        });
        assert(response?.mutationId === mutationId, `mutationId 回显不一致：${response?.mutationId}`);
        assertSafeInt(response.project?.revision, "mutation.project.revision", 0);
        assert(response.project.revision > beforeRevision, `真实变更未推进 revision：${response.project.revision} <= ${beforeRevision}`);
        mutationRevision = response.project.revision;
        mark("mutation.ok", `revision=${mutationRevision} node=${nodeId}`);
        jsonLine("mutation.response", { mutationId, revision: mutationRevision, nodeId });
    });
    if (!mutationOk) {
        inFlightMutationId = null;
    } else {
        if (changePromise) {
            const frameOk = await runStep("ws.canvas_changed_real", async () => {
                frame = await withTimeout(changePromise!, WS_TIMEOUT_MS, "WS canvas_changed");
                assertSafeInt(frame.revision, "ws.canvas_changed.revision", 1);
                assert(frame.revision > beforeRevision, `WS revision 未推进：${frame.revision}`);
                if (frame.operationId !== undefined) assert(frame.operationId === mutationId, `WS operationId 不一致：${frame.operationId}`);
                mark("ws.canvas_changed", `revision=${frame.revision} eventSeq=${frame.eventSeq ?? "?"}`);
                jsonLine("ws.canvas_changed", { revision: frame.revision, actor: frame.actor, surface: frame.surface, operationId: frame.operationId, documentEpoch: frame.documentEpoch, eventSeq: frame.eventSeq });
            });
            if (!frameOk) frame = null;
        } else {
            failNow("ws.canvas_changed_real", "WS welcome 未建立，无法等待真实 canvas_changed");
        }
        let afterAll: typeof initialAllEvents = [];
        await runStep("events.after_mutation", async () => {
            afterAll = (await fetchAllEvents(200)).events;
            const delta = afterAll.length - beforeEvents.length;
            assert(delta === 1, `真实最小变更应产生恰 1 条新事件，实际 ${delta}`);
            mark("events.after_mutation", `before=${beforeEvents.length} after=${afterAll.length}`);
            jsonLine("events.after_mutation", { before: beforeEvents.length, after: afterAll.length, delta });
        });
        const notifyOk = await runStep("consumer.notify_install", async () => {
            const head = await eventsModule.getCanvasEventPage(canvasId, eventPageQuery(checkpointBefore.eventSeq, checkpointBefore.documentEpoch, 1));
            assertPageShape(head, "events.after_mutation.head");
            if (head.events[0]) jsonLine("events.new_event", eventSummary(head.events[0]));
            const hint = {
                revision: frame?.revision ?? head.revision,
                documentEpoch: frame?.documentEpoch ?? head.documentEpoch,
                eventSeq: frame?.eventSeq ?? head.eventSeq,
            };
            assert(head.eventSeq > checkpointBefore.eventSeq, "真实变更后权威 eventSeq 未前进");
            mark("consumer.notify", `eventSeq=${hint.eventSeq} revision=${hint.revision}`);
            consumerModule.notifyCanvasEventChange(canvasId, hint);
            await waitFor(
                async () => {
                    const current = await pairStore.load(canvasId);
                    return Boolean(current.checkpoint && current.checkpoint.eventSeq >= hint.eventSeq);
                },
                CONSUMER_TIMEOUT_MS,
                "通知驱动追赶",
            );
            const afterCheckpoint = (await pairStore.load(canvasId)).checkpoint;
            assert(afterCheckpoint, "通知追赶后无检查点");
            assert(afterCheckpoint.eventSeq === head.eventSeq, `通知追赶事件位点不一致：${afterCheckpoint.eventSeq} != ${head.eventSeq}`);
            assert(afterCheckpoint.eventSeq > checkpointBefore.eventSeq, "检查点未前进");
            const fresh = (await userDataModule.getRemoteCanvasProject(canvasId)).project;
            const live = storeModule.useCanvasStore.getState().openProject(canvasId);
            assert(live, "store 无画布");
            assert(
                live.nodes.some((node) => node.id === nodeId),
                "store 未安装真实新节点",
            );
            assert(
                fresh.nodes.some((node) => node.id === nodeId),
                "fresh GET 缺少真实新节点",
            );
            assert(selfAcks.includes(mutationId), `事件 ACK 未命中真实 mutationId（selfAcks=${selfAcks.length}）`);
            assert(
                installedProjections.some((item) => item.eventSeq === afterCheckpoint.eventSeq),
                "acceptProjection 未记录本次事件安装",
            );
            mark("consumer.notify.ok", `eventSeq=${afterCheckpoint.eventSeq} acks=${selfAcks.length}`);
            jsonLine("consumer.notify", { checkpoint: afterCheckpoint, ackMatched: selfAcks.includes(mutationId), nodeId, storeNodes: live?.nodes.length ?? 0 });
        });
        if (!notifyOk) {
            // 失败已计数；继续 reload 证据会依赖不成立的前置，直接进入摘要。
        }
    }
} else {
    failNow("consumer.initial_gate", "初始消费/持久化未通过，跳过真实变更场景");
}

const reloadCheckpointBefore = await (async () => {
    try {
        return (await pairStore.load(canvasId)).checkpoint;
    } catch {
        return null;
    }
})();
if (reloadCheckpointBefore && reloadCheckpointBefore.eventSeq > 0) {
    await runStep("consumer.reload_equivalent", async () => {
        consumerModule.disposeCanvasEventCatchUps();
        mark("consumer.reload.start", `checkpointSeq=${reloadCheckpointBefore.eventSeq}`);
        const fresh = (await userDataModule.getRemoteCanvasProject(canvasId)).project;
        baselineContent = fresh;
        baselineHash = await contentModule.canvasContentHash(fresh);
        const pairStoreReload = makePairStore();
        const reloadAfterLog: number[] = [];
        await consumerModule.consumeCanvasEvents(canvasId, makeDeps(pairStoreReload, reloadAfterLog));
        assert(reloadAfterLog.length > 0, "重载消费未发起事件请求");
        assert(reloadAfterLog[0] === reloadCheckpointBefore.eventSeq, `重载首请求 after 不是确认位点：${reloadAfterLog[0]} != ${reloadCheckpointBefore.eventSeq}`);
        assert(reloadAfterLog[0] > 0, "重载 after 不应为 0（配对有效应自确认位点续传）");
        const load = await pairStoreReload.load(canvasId);
        assert(load.checkpoint, "重载后无有效检查点");
        assert(load.paired, "重载后配对基线无效");
        assert(load.checkpoint.eventSeq >= reloadCheckpointBefore.eventSeq, "重载后检查点回退");
        assert(load.paired.builtAtSeq === load.checkpoint.eventSeq, "重载 paired.builtAtSeq 与检查点不一致");
        assert((await contentModule.canvasContentHash(load.paired.content)) === load.paired.remoteContentHash, "重载 paired hash 不自洽");
        const live = storeModule.useCanvasStore.getState().openProject(canvasId);
        assert(live && (await sameContentIgnoringOrder(live, fresh)), "重载后 store 与 fresh GET 不一致");
        mark("consumer.reload.ok", `after=${reloadAfterLog[0]} checkpointSeq=${load.checkpoint.eventSeq}`);
        jsonLine("consumer.reload", { after: reloadAfterLog[0], checkpoint: load.checkpoint, pairedBuiltAtSeq: load.paired.builtAtSeq, nodes: load.paired.content.nodes.length });
    });
} else {
    failNow("consumer.reload_equivalent", "无 eventSeq>0 的确认检查点，无法验证非 0 续传");
}

await runStep("consumer.a_prime_bootstrap_required", async () => {
    // A′ 行为面：无配对/无幸存/无锚且未注入 bootstrap 时，必须 fail-fast（零事件网络、两键零写）。
    const aPrimeScope = `${scope}-a-prime`;
    let fetches = 0;
    const aPrimeStore = consumerModule.createCanvasConfirmPairStore({ locks: mutex, scopeProvider: () => aPrimeScope });
    const error = await consumerModule
        .consumeCanvasEvents(canvasId, {
            scope: () => aPrimeScope,
            epochProvider: () => EPOCH,
            persist: aPrimeStore,
            fetcher: async () => {
                fetches += 1;
                throw new Error("A′ fail-fast 不应发起事件网络请求");
            },
            acceptProjection: async () => {},
        })
        .then(
            () => undefined,
            (caught: unknown) => caught,
        );
    assert(error instanceof consumerModule.CanvasEventBootstrapRequiredError, `A′ 未抛 CanvasEventBootstrapRequiredError（实际 ${errorReason(error)}）`);
    assert(error.reason === "bootstrap-injection-missing", `A′ failure reason 非 injection-missing：${error.reason}`);
    assert(fetches === 0, `A′ fail-fast 仍消费了 ${fetches} 次事件网络`);
    const load = await aPrimeStore.load(canvasId);
    assert(!load.checkpoint, "A′ fail-fast 不应写确认检查点");
    const checkpointRaw = await localforage.getItem(`${consumerModule.CANVAS_EVENT_CONFIRM_CHECKPOINT_KEY}:user:${aPrimeScope}`);
    const baselineRaw = await localforage.getItem(`${consumerModule.CANVAS_EVENT_CONFIRM_BASELINES_KEY}:user:${aPrimeScope}`);
    assert(checkpointRaw === null && baselineRaw === null, "A′ fail-fast 不应写配对两键");
    consumerModule.disposeCanvasEventCatchUps(canvasId);
    jsonLine("consumer.a_prime_bootstrap_required", { reason: error.reason, fetches, checkpointWritten: checkpointRaw !== null, baselineWritten: baselineRaw !== null });
});

// A′ recovery (P2-D2-09 supplementary / P1-D2-04 residue): fully no-baseline + independent draft.
// Three paths in one account scope: (1) bootstrap failure -> fail-fast, (2) real-GET bootstrap after
// retry + zero-event install, (3) idempotent event replay; then real reload consistency.
// Real components: bootstrap = real getRemoteCanvasProject GET; pair store + BarrierMutex + store +
// flush = production. Controlled external boundary: event-page shape (HTTP boundary) for the
// zero-event / idempotent-event cases; the real-backend event stream itself is covered by the
// main scenario above. No baseline is preset to bypass bootstrap on this path.
await runStep("consumer.a_prime_bootstrap_recovery", async () => {
    const recScope = `${scope}-bootrec`;
    const bootStore = consumerModule.createCanvasConfirmPairStore({ locks: mutex, scopeProvider: () => recScope });

    // Remote B = authoritative project from a real GET, never read from the render store.
    const remoteB = (await userDataModule.getRemoteCanvasProject(canvasId)).project;
    assert(remoteB?.id === canvasId, "A′ recovery: 真实 GET 未返回画布");
    assert(Array.isArray(remoteB.nodes) && remoteB.nodes.length > 0, "A′ recovery: 真实 GET 画布无节点");

    // Independent local draft, distinct from remote B, seeded only into the render store.
    const draftNodeId = `pr189-d2-draft-${Date.now().toString(36)}`;
    const localDraft: CanvasProject = {
        ...remoteB,
        title: "LOCAL-DRAFT",
        nodes: [...remoteB.nodes, { id: draftNodeId, type: "text", title: "LOCAL-DRAFT-NODE", position: { x: 1, y: 1 }, width: 10, height: 10 } as unknown as CanvasNodeData],
    };
    storeModule.useCanvasStore.setState((state) => ({ projects: [...state.projects.filter((item) => item.id !== canvasId), localDraft] }));
    await storeModule.flushCanvasStorePersistence();

    const realAuthority = await eventsModule.getCanvasEventPage(canvasId, eventPageQuery(0, undefined, 1));
    assertPageShape(realAuthority, "a_prime.authority");
    const docEpoch = realAuthority.documentEpoch;
    // Controlled zero-event page: authoritative contiguous head with no rows. consumer treats
    // eventSeq=0/after=0 as a full rebuild; requiresAuthoritativeInstall forces one install.
    const zeroEventPage: CanvasEventPageDto = { ...realAuthority, events: [], eventSeq: 0, revision: 0, nextCursor: null, catchUpState: "contiguous" };

    const afterLog: number[] = [];
    let bootstrapReads = 0;
    let seamCalls = 0;
    const makeRecoveryDeps = (
        bootstrap: (id: string) => Promise<CanvasProject | null>,
        fetcher: CanvasEventConsumerDeps["fetcher"],
        persist: ReturnType<typeof consumerModule.createCanvasConfirmPairStore> = bootStore,
    ): CanvasEventConsumerDeps => ({
        scope: () => recScope,
        epochProvider: () => EPOCH,
        persist,
        apply: changesModule.applyCanvasChangeSet,
        fetcher: async (id, query) => {
            afterLog.push(query.after);
            return fetcher(id, query);
        },
        bootstrapProject: (id) => {
            bootstrapReads += 1;
            return bootstrap(id);
        },
        acceptProjection: async (input) => {
            seamCalls += 1;
            // Draft is delivered as `previous`; the authoritative baseline must be remote B only.
            assert(input.previous?.title === "LOCAL-DRAFT", `A′ recovery: 草稿未作为 previous 投递（${input.previous?.title ?? "null"}）`);
            assert(input.projected.title !== "LOCAL-DRAFT", "A′ recovery: 权威基线被本地草稿污染");
            assert(typeof input.projected.createdAt === "string" && input.projected.createdAt.length > 0, "A′ recovery: 引导基线缺 createdAt 身份锚点");
            const hash = await contentModule.canvasContentHash(input.projected);
            const next: CanvasProject = { ...input.projected, remoteContentHash: hash, viewport: input.previous?.viewport ?? input.projected.viewport };
            storeModule.useCanvasStore.setState((state) => ({ projects: state.projects.map((item) => (item.id === canvasId ? next : item)) }));
            await storeModule.flushCanvasStorePersistence();
            mark("a_prime.recovery.seam", `kind=${input.kind} eventSeq=${input.watermark.eventSeq} previous=${input.previous?.title ?? "null"}`);
        },
    });

    // Path 1: bootstrap failure -> fail-fast (zero event network, two keys unwritten, draft intact).
    consumerModule.disposeCanvasEventCatchUps(canvasId);
    let failFetches = 0;
    const failError = await consumerModule
        .consumeCanvasEvents(
            canvasId,
            makeRecoveryDeps(
                async () => {
                    throw new Error("A′ recovery 引导读失败");
                },
                async () => {
                    failFetches += 1;
                    throw new Error("fail-fast: 不应发起事件网络");
                },
            ),
        )
        .then(
            () => undefined,
            (caught: unknown) => caught,
        );
    assert(failError instanceof consumerModule.CanvasEventBootstrapRequiredError, `A′ recovery 未 fail-fast（${errorReason(failError)}）`);
    assert((failError as consumerModule.CanvasEventBootstrapRequiredError).reason === "bootstrap-read-failed", "A′ recovery 失败原因非 bootstrap-read-failed");
    assert(failFetches === 0, "A′ recovery fail-fast 仍消费了事件网络");
    const failLoad = await bootStore.load(canvasId);
    assert(!failLoad.checkpoint, "A′ recovery fail-fast 不应写检查点");
    assert(storeModule.useCanvasStore.getState().openProject(canvasId)!.title === "LOCAL-DRAFT", "A′ recovery fail-fast 不得覆盖草稿");
    jsonLine("a_prime.recovery.failfast", { reason: (failError as consumerModule.CanvasEventBootstrapRequiredError).reason, fetches: failFetches });

    // Path 2: retry with real-GET bootstrap + zero-event page -> authoritative install + checkpoint.
    disposeCanvasEventCatchUps(canvasId);
    const readsBefore = bootstrapReads;
    await consumerModule.consumeCanvasEvents(canvasId, makeRecoveryDeps(async (id) => structuredClone((await userDataModule.getRemoteCanvasProject(id)).project), async () => zeroEventPage as CanvasEventPageDto));
    assert(bootstrapReads === readsBefore + 1, "A′ recovery 重试未触发真实 GET 引导读");
    assert(afterLog[afterLog.length - 1] === 0, "A′ recovery 重建首请求 after 非 0");
    assert(seamCalls === 1, `A′ recovery 零事件安装次数异常（${seamCalls}）`);
    const recoveryCheckpoint = await readCheckpointAfter(recScope);
    assert(recoveryCheckpoint, "A′ recovery 重试后无检查点");
    const recoveryLoad = await bootStore.load(canvasId);
    assert(recoveryLoad.paired, "A′ recovery 重试后配对基线无效");
    const expectedBase = refModule.projectCanvasReferenceConnections(normModule.normalizeCanvasProject(remoteB));
    const expectedHash = await contentModule.canvasContentHash(expectedBase);
    assert(recoveryLoad.paired.remoteContentHash === expectedHash, "A′ recovery 权威基线哈希 != 远端 B 规范投影");
    assert(recoveryLoad.paired.content.createdAt === remoteB.createdAt, "A′ recovery 权威基线 createdAt 与远端 B 不一致");
    assert((await contentModule.canvasContentHash(recoveryLoad.paired.content)) === recoveryLoad.paired.remoteContentHash, "A′ recovery 权威基线哈希不自洽");
    jsonLine("a_prime.recovery.install", { checkpoint: recoveryCheckpoint, expectedHash, previousWasDraft: true });

    // Path 3: idempotent event replay (upsert of an existing remote node) -> no re-install, checkpoint stays consistent.
    disposeCanvasEventCatchUps(canvasId);
    const existingNode = remoteB.nodes[0]!;
    const idempotentPage: CanvasEventPageDto = {
        canvasId,
        documentEpoch: docEpoch,
        revision: 1,
        eventSeq: 1,
        nextCursor: null,
        catchUpState: "contiguous",
        events: [
            {
                eventSeq: 1,
                documentEpoch: docEpoch,
                revision: 1,
                operationId: `pr189-d2-idem-${crypto.randomUUID()}`,
                occurredAt: new Date().toISOString(),
                changes: { entities: [{ key: `node:${existingNode.id}`, value: { ...existingNode } as unknown as Record<string, unknown> }] },
            },
        ],
    };
    const seamsBeforeIdem = seamCalls;
    const readsBeforeIdem = bootstrapReads;
    await consumerModule.consumeCanvasEvents(canvasId, makeRecoveryDeps(async () => structuredClone(remoteB), async () => idempotentPage));
    assert(bootstrapReads === readsBeforeIdem, "A′ recovery 幂等重放有有效配对，引导读必须零调用");
    assert(seamCalls === seamsBeforeIdem, "A′ recovery 幂等事件不应重新安装编辑面");
    const idemLoad = await bootStore.load(canvasId);
    assert(idemLoad.checkpoint!.eventSeq === 1, `A′ recovery 幂等后检查点 eventSeq 异常（${idemLoad.checkpoint!.eventSeq}）`);
    assert(idemLoad.paired && idemLoad.paired.remoteContentHash === expectedHash, "A′ recovery 幂等后权威基线被改写");
    jsonLine("a_prime.recovery.idempotent", { eventSeq: idemLoad.checkpoint!.eventSeq, hash: idemLoad.paired!.remoteContentHash, seams: seamCalls });

    // Real reload: fresh pair-store context reads persisted two keys, no bootstrap, consistent pairing.
    disposeCanvasEventCatchUps(canvasId);
    const reloadStore = consumerModule.createCanvasConfirmPairStore({ locks: mutex, scopeProvider: () => recScope });
    const readsBeforeReload = bootstrapReads;
    const afterBeforeReload = afterLog.length;
    await consumerModule.consumeCanvasEvents(canvasId, makeRecoveryDeps(async () => structuredClone(remoteB), async () => ({ ...zeroEventPage, eventSeq: 1, revision: 1 } as CanvasEventPageDto), reloadStore));
    assert(afterLog[afterBeforeReload] === 1, `A′ recovery 重载首请求 after 非确认位点（${afterLog[afterBeforeReload]}）`);
    assert(bootstrapReads === readsBeforeReload, "A′ recovery 重载配对有效，引导读必须零调用");
    const reloadLoad = await reloadStore.load(canvasId);
    assert(reloadLoad.checkpoint && reloadLoad.checkpoint.eventSeq === 1, "A′ recovery 重载检查点丢失");
    assert(reloadLoad.paired && (await contentModule.canvasContentHash(reloadLoad.paired.content)) === reloadLoad.paired.remoteContentHash, "A′ recovery 重载配对哈希不自洽");
    assert(reloadLoad.paired!.remoteContentHash === expectedHash, "A′ recovery 重载权威基线 != 远端 B");
    jsonLine("a_prime.recovery.reload", { after: afterLog[afterBeforeReload], checkpoint: reloadLoad.checkpoint, hash: reloadLoad.paired!.remoteContentHash });
    note("A′ recovery: 远端 B / 本地草稿(previous) / 权威基线 / 检查点 / 真实重载 一致；事件页形状为受控 HTTP 边界，真实后端事件流由主场景覆盖");
});

async function readCheckpointAfter(recScope: string) {
    return consumerModule.readCanvasEventConfirmCheckpoint(canvasId, recScope);
}

(wsClient as unknown as { close: () => void } | null)?.close();
console.log(`NOTE 真实变更保留在种子画布：canvas=${canvasId} node=${nodeId || "(none)"} mutation=${maskSecret(mutationId || undefined)}`);
note(`events、consumer、checkpoint、WS 原始行见上方 JSON；时间线见下`);
finish(failures.length ? 1 : blocked ? 2 : 0);
