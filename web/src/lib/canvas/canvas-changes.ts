import type { CanvasConnection, CanvasNodeData } from "@/types/canvas";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";

// 画布变更集类型与应用纪律（PR189 D2 切片 A）。类型镜像后端 commands 域
// contracts.go 的 ChangeSet/EntityChange/FieldChange json 形态；applyCanvasChangeSet
// 是纯函数：只应用服务端合并后的权威 changes，不做二次 diff/收缩/覆盖判断
// （设计文档 §4），未知或畸形映射一律计入 ignored 不抛错。本模块零运行时依赖
// （store 与类型 import 均被编译擦除），不引 services/react；归一化不在此处做——
// 应用后由调用方统一走既有 normalizeCanvasProject 管线（规范化单点，不引入第二套）。

/** 实体变更：key="node:"+id 或 "connection:"+id；delete=按 id 移除（幂等），否则以 value 整体 upsert。 */
export type CanvasEntityChange = {
    key: string;
    value?: Record<string, unknown>;
    delete?: boolean;
};

/** 单字段变更：delete 优先于 value；value 缺省按服务端 null 语义视同置空。 */
export type CanvasFieldChange = {
    value?: unknown;
    delete?: boolean;
};

/** 变更集（镜像后端 ChangeSet json tag）。顺序数组是全量 ID 排序；顺序未变时服务端省略。 */
export type CanvasChangeSet = {
    entities: CanvasEntityChange[];
    fields?: Record<string, CanvasFieldChange>;
    nodeOrder?: string[];
    connectionOrder?: string[];
    /** 同 ID 重建的实体键（与 entities 同源）；true=对象生命周期，整体替换而非字段修补。 */
    recreatedEntities?: Record<string, boolean>;
};

/**
 * 页内多事件变更集按事件数组顺序折叠（设计 §3.2 E1 / §3.3）：entities 原样按序拼接
 * （同 key 后到覆盖、delete 后到生效由 applyCanvasChangeSet 的顺序语义承载），fields 与
 * recreatedEntities 后到覆盖，nodeOrder/connectionOrder 取最后一个定义值；零输入=空 ChangeSet。
 * 只合并容器、不引入过滤或补字段，不用无序 Map；不改入参（容器换新，条目原引用透传）。
 */
export function mergeCanvasChangeSets(list: CanvasChangeSet[]): CanvasChangeSet {
    const merged: CanvasChangeSet = { entities: [] };
    for (const changes of list) {
        if (changes.entities) merged.entities.push(...changes.entities);
        if (changes.fields) merged.fields = { ...(merged.fields ?? {}), ...changes.fields };
        if (changes.nodeOrder !== undefined) merged.nodeOrder = changes.nodeOrder;
        if (changes.connectionOrder !== undefined) merged.connectionOrder = changes.connectionOrder;
        if (changes.recreatedEntities) merged.recreatedEntities = { ...(merged.recreatedEntities ?? {}), ...changes.recreatedEntities };
    }
    return merged;
}

/** 应用结果：applied=本次正常消费的映射数（含幂等空操作）；ignored=因防御原因跳过的映射数（=ignoredDetails 四类合计）。 */
export type CanvasChangeSetApplication = {
    project: CanvasProject;
    applied: number;
    ignored: number;
    /**
     * ignored 按类别明细（D2-24 加法扩展，既有字段与语义不变）：消费者据此逐类处置——
     * entities/fields/recreated=数据承载变更未安装（确认不得推进）；order=指向不存在/已删除实体的
     * 顺序引用项（可证明无数据承载效果，逐类放行+诊断日志）。禁止消费者凭汇总 ignored 猜类型。
     */
    ignoredDetails: { entities: number; fields: number; order: number; recreated: number };
};

type CanvasEntityTarget = { list: "nodes" | "connections"; id: string };

// 与后端 ApplyChanges 同口径按第一个冒号切分：node/connection 前缀 + 非空 ID；
// 其余（project: 前缀、无冒号、空 ID）都是未知键，走防御计数路径。
function parseCanvasEntityKey(key: string): CanvasEntityTarget | undefined {
    const separator = key.indexOf(":");
    if (separator <= 0) return undefined;
    const id = key.slice(separator + 1);
    if (!id) return undefined;
    if (key.startsWith("node:")) return { list: "nodes", id };
    if (key.startsWith("connection:")) return { list: "connections", id };
    return undefined;
}

function upsertCanvasEntity<T extends { id: string }>(list: T[], id: string, value: T): T[] {
    const index = list.findIndex((item) => item.id === id);
    if (index < 0) return [...list, value];
    return [...list.slice(0, index), value, ...list.slice(index + 1)];
}

// 按序重排：未知 ID 与重复项忽略并计数（防御口径，设计 §4）；排序表缺项时
// （服务端全量排序不产出该形态）剩余项按当前相对顺序缀后，不丢项。
function reorderCanvasItems<T extends { id: string }>(list: T[], order: string[]): { list: T[]; unknown: number } {
    const byId = new Map(list.map((item) => [item.id, item]));
    const placed = new Set<string>();
    const ordered: T[] = [];
    let unknown = 0;
    for (const id of order) {
        const item = byId.get(id);
        if (!item || placed.has(id)) {
            unknown += 1;
            continue;
        }
        placed.add(id);
        ordered.push(item);
    }
    return { list: [...ordered, ...list.filter((item) => !placed.has(item.id))], unknown };
}

/**
 * 把服务端权威变更集应用到投影（纯函数）：不改入参，返回新顶层对象（浅拷贝约定——
 * 未被映射触达的子结构原引用透传，触达的数组换新实例）。实体值整体替换写入
 * （D2-13 同构义务保证公共面无内部字段泄漏，前端不做过滤也不做字段修补）；
 * 同名属性直接覆盖，delete 或值缺省置 null——对齐「服务端用 null 表示不存在/删除」
 * 的前端口径（user-data-sync 的 null 语义注释）。归一化单点在应用之后，本函数不做。
 */
export function applyCanvasChangeSet(project: CanvasProject, changes: CanvasChangeSet): CanvasChangeSetApplication {
    let nodes = project.nodes || [];
    let connections = project.connections || [];
    let nodesTouched = false;
    let connectionsTouched = false;
    let applied = 0;
    // ignored 按类别分计数（D2-24）：ignored 汇总值恒等于四类合计，既有语义不变。
    const ignoredDetails = { entities: 0, fields: 0, order: 0, recreated: 0 };
    const fieldPatches: Record<string, unknown> = {};

    // ① entities：key 前缀路由到对应数组；delete=按 id 移除（不在本地投影中为
    // 幂等空操作，仍算消费），否则校验 value.id 与键一致后整体 upsert。
    for (const change of changes.entities || []) {
        const target = parseCanvasEntityKey(change.key || "");
        if (!target) {
            ignoredDetails.entities += 1;
            continue;
        }
        if (change.delete) {
            if (target.list === "nodes") {
                nodes = nodes.filter((item) => item.id !== target.id);
                nodesTouched = true;
            } else {
                connections = connections.filter((item) => item.id !== target.id);
                connectionsTouched = true;
            }
            applied += 1;
            continue;
        }
        const value = change.value;
        // 同后端「变更实体 ID 无效」的校验点；前端防御口径=不抛错、计数跳过。
        if (!value || typeof value.id !== "string" || value.id !== target.id) {
            ignoredDetails.entities += 1;
            continue;
        }
        if (target.list === "nodes") {
            nodes = upsertCanvasEntity(nodes, target.id, value as CanvasNodeData);
            nodesTouched = true;
        } else {
            connections = upsertCanvasEntity(connections, target.id, value as CanvasConnection);
            connectionsTouched = true;
        }
        applied += 1;
    }

    // ② fields：同名属性覆盖；delete 或值缺省 → 置 null（服务端 null 语义=不存在）。
    for (const [key, change] of Object.entries(changes.fields || {})) {
        if (key === "nodes" || key === "connections") {
            // 实体数组名是后端也拒绝的非法变更字段，绝不让它经 fields 污染投影。
            ignoredDetails.fields += 1;
            continue;
        }
        applied += 1;
        fieldPatches[key] = change && !change.delete && change.value !== undefined ? change.value : null;
    }

    // ③ 顺序数组：按全量序列重排；映射存在即计消费，未知 ID 计数在忽略侧。
    if (changes.nodeOrder !== undefined) {
        const reordered = reorderCanvasItems(nodes, changes.nodeOrder);
        nodes = reordered.list;
        nodesTouched = true;
        ignoredDetails.order += reordered.unknown;
        applied += 1;
    }
    if (changes.connectionOrder !== undefined) {
        const reordered = reorderCanvasItems(connections, changes.connectionOrder);
        connections = reordered.list;
        connectionsTouched = true;
        ignoredDetails.order += reordered.unknown;
        applied += 1;
    }

    // ④ recreatedEntities：同 ID 重建=对象生命周期。整体替换的结构效果由上面
    // entities 通道承载；此表只作标记消费（不动 undo 栈，设计 §4 登记待复审）。
    for (const [key, recreated] of Object.entries(changes.recreatedEntities || {})) {
        if (!recreated || !parseCanvasEntityKey(key)) {
            ignoredDetails.recreated += 1;
            continue;
        }
        applied += 1;
    }

    const next: CanvasProject = { ...project };
    if (nodesTouched) next.nodes = nodes;
    if (connectionsTouched) next.connections = connections;
    for (const [key, value] of Object.entries(fieldPatches)) (next as Record<string, unknown>)[key] = value;
    const ignored = ignoredDetails.entities + ignoredDetails.fields + ignoredDetails.order + ignoredDetails.recreated;
    return { project: next, applied, ignored, ignoredDetails };
}
