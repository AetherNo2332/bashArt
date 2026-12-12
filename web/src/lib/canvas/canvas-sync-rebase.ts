import { canonicalize } from "json-canonicalize";
import { getFieldSpec, getTaskContract, isTaskResultKey } from "@/lib/canvas/capability-manifest";
import { mergeSequentialCounters } from "@/lib/canvas/canvas-node-id";
import { projectCanvasReferenceConnections } from "@/lib/canvas/canvas-reference-fields";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";
import { mergeCanvasRichText, mergeCanvasText } from "@/lib/canvas/canvas-text-merge";

const equal = (a: unknown, b: unknown) => canonicalize(a) === canonicalize(b);
const record = (value: unknown): value is Record<string, unknown> => Boolean(value && typeof value === "object" && !Array.isArray(value));
const identified = (items: unknown[]): items is { id: string }[] => items.every((item) => record(item) && typeof item.id === "string");

/** 可测 helper：任务结果 key 的判定完全来自 capability manifest 的 task contract。 */
export function isCanvasTaskResultKey(key: string): boolean {
    return isTaskResultKey(key);
}

// Reapply authored fields to a fresh server baseline. Non-text scalar edits
// keep the current editor's value; authored text uses the common baseline below.
// Absence in an unverified cache is never interpreted as a deletion.
function rebaseValue(before: unknown, remote: unknown, local: unknown, verified: boolean): unknown {
    if (verified && equal(before, local)) return remote;
    if (equal(remote, local)) return remote;
    if (record(remote) && record(local)) {
        const base = record(before) ? before : {};
        const result = { ...remote };
        for (const key of new Set([...Object.keys(base), ...Object.keys(local)])) {
            if (["__proto__", "constructor", "prototype"].includes(key)) throw new Error("无效的画布同步字段");
            const value = rebaseValue(base[key], remote[key], local[key], verified);
            if (value === undefined) delete result[key];
            else result[key] = value;
        }
        return result;
    }
    if (Array.isArray(remote) && Array.isArray(local) && identified(remote) && identified(local) && (before === undefined || (Array.isArray(before) && identified(before)))) {
        const base = new Map((Array.isArray(before) ? before : []).map((item) => [item.id, item]));
        const current = new Map(remote.map((item) => [item.id, item]));
        const edited = new Map(local.map((item) => [item.id, item]));
        const baseOrder = [...base.keys()].filter((id) => edited.has(id));
        const localOrder = local.map((item) => item.id).filter((id) => base.has(id));
        const order = verified && !equal(baseOrder, localOrder) ? [...edited.keys(), ...current.keys()] : [...current.keys(), ...edited.keys()];
        return [...new Set(order)].flatMap((id) => {
            const old = base.get(id);
            const incoming = current.get(id);
            const edit = edited.get(id);
            // Never resurrect a server-deleted object through a late edit.
            if (verified && old && (!incoming || !edit)) return [];
            const value = rebaseValue(old, incoming, edit, verified);
            return value === undefined ? [] : [value];
        });
    }
    if (!verified && local === undefined) return remote;
    return local;
}

export function rebaseCanvasLocalEdits(baseline: CanvasProject | undefined, remote: CanvasProject, local: CanvasProject): CanvasProject {
    const merged = { ...(rebaseValue(baseline, remote, local, Boolean(baseline)) as CanvasProject) };
    const oldNodes = new Map(baseline?.nodes.map((node) => [node.id, node]));
    const remoteNodes = new Map(remote.nodes.map((node) => [node.id, node]));
    const localNodes = new Map(local.nodes.map((node) => [node.id, node]));
    merged.nodes = merged.nodes.map((node) => {
        const old = oldNodes.get(node.id);
        const incoming = remoteNodes.get(node.id);
        if (!incoming) return node;
        const edited = localNodes.get(node.id);
        if (baseline && edited) {
            const text = (before: unknown, other: unknown, current: unknown) => (typeof other === "string" && typeof current === "string" && (before === undefined || typeof before === "string") ? mergeCanvasText(before || "", other, current) : current);
            const metadata = { ...node.metadata };
            // 正文落在 metadata.content 的节点才合并 content：script 的正文在 composerContent
            // （manifest fields.content.path），按类型清单内联判断会把它算成 content 的写者。
            for (const field of ["prompt", "composerContent", ...(getFieldSpec(node.type, "content")?.path === "metadata.content" ? ["content"] : [])] as const) {
                const key = field as "prompt" | "composerContent" | "content";
                if (typeof incoming.metadata?.[key] === "string" && typeof edited.metadata?.[key] === "string") metadata[key] = text(old?.metadata?.[key], incoming.metadata[key], edited.metadata[key]) as string;
            }
            // 三方合并要按字段比较 before/other/current 的原始 spec（只合并 prompt，保留其余字段），
            // 门面只提供整份 spec 的读/校验/投影，没有字段级合并端口，因此这里保留深取。
            if (metadata.generationSettings && incoming.metadata?.generationSettings && edited.metadata?.generationSettings) {
                metadata.generationSettings = { ...metadata.generationSettings, prompt: text(old?.metadata?.generationSettings?.prompt, incoming.metadata.generationSettings.prompt, edited.metadata.generationSettings.prompt) as string };
            }
            // 真实写 richText 的是 text 与 markdown（编辑器只对这两类打开富文本），script 从不写。
            // 这里暂不能改读 manifest 声明：golden 的 fields 里没有 richText（它只是 text 的
            // patchFields 与 taskContract.resultKeys），等价化会让判定恒为 false、静默关掉合并。
            // 依赖后端把 richText 声明进 text/markdown 的 fields 后再收敛。
            if (["text", "markdown"].includes(node.type) && incoming.metadata?.richText?.type === "doc" && edited.metadata?.richText?.type === "doc" && !equal(incoming.metadata.richText, edited.metadata.richText)) {
                const base = old?.metadata?.richText;
                const before = base?.type === "doc" ? base : { type: "doc", content: (old?.metadata?.content || "").split("\n").map((line) => ({ type: "paragraph", ...(line ? { content: [{ type: "text", text: line }] } : {}) })) };
                Object.assign(metadata, mergeCanvasRichText(before, incoming.metadata.richText, edited.metadata.richText));
            }
            node = { ...node, title: text(old?.title, incoming.title, edited.title) as string, metadata: node.metadata || Object.keys(metadata).length ? metadata : undefined };
        }
        const task = getTaskContract();
        const fenceKey = task.fencePath.slice(task.metadataPrefix.length);
        const timestampKey = task.timestampPath.slice(task.metadataPrefix.length);
        const oldMeta = old?.metadata as unknown as Record<string, unknown> | undefined;
        const remoteMeta = incoming.metadata as unknown as Record<string, unknown> | undefined;
        const localMeta = node.metadata as unknown as Record<string, unknown> | undefined;
        const oldTask = oldMeta?.[fenceKey];
        const remoteTask = remoteMeta?.[fenceKey];
        const remoteTime = Date.parse(String(remoteMeta?.[timestampKey] ?? ""));
        const localTime = Date.parse(String(localMeta?.[timestampKey] ?? ""));
        if (remoteTask === oldTask && !(remoteTask && remoteTask === localMeta?.[fenceKey] && Number.isFinite(remoteTime) && (!Number.isFinite(localTime) || remoteTime > localTime))) return node;
        // Task bindings/results follow the server; authored title, prompt and
        // geometry still survive a task replacement or newer terminal result.
        const metadata = { ...node.metadata } as Record<string, unknown>;
        const keys = new Set([...Object.keys(metadata), ...Object.keys(remoteMeta ?? {})]);
        for (const key of keys) {
            if (!isCanvasTaskResultKey(key)) continue;
            const value = remoteMeta?.[key];
            if (value === undefined) delete metadata[key];
            else metadata[key] = value;
        }
        return { ...node, metadata };
    });
    const ids = new Set(merged.nodes.map((node) => node.id));
    // 高水位只增不减，任何“后写覆盖前写”都会把已经发出的编号还回去。
    const idCounters = mergeSequentialCounters(baseline?.idCounters, local.idCounters, remote.idCounters);
    const projected = projectCanvasReferenceConnections({
        ...merged,
        idCounters,
        connections: merged.connections.filter((connection) => ids.has(connection.fromNodeId) && ids.has(connection.toNodeId)),
    });
    return {
        ...projected,
        id: remote.id,
        revision: remote.revision,
        updatedAt: remote.updatedAt,
        remoteContentHash: remote.remoteContentHash,
        viewport: local.viewport,
        connections: projected.connections.filter((connection) => ids.has(connection.fromNodeId) && ids.has(connection.toNodeId)),
        ...(Object.keys(idCounters).length ? { idCounters } : { idCounters: undefined }),
    };
}
