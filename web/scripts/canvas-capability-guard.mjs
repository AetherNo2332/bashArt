// 画布能力层守卫：抓“声明式能力层”之外的手写实现、硬编码与判断散落。
//
// 背景：canvas 的节点能力（类型、尺寸、标签、inputKind、generationMode、连线策略、
// 字段枚举、合同字段）由后端导出的 canvas-capability.generated.json 作为单一事实源，
// 前端只经 lib/canvas/capability-manifest.ts 与 generation-contract.ts 两个门面读取。
// 既有 web/scripts/architecture-guard.mjs 只守 import 方向；本模块补上“能力数据是否
// 被重复声明、门面是否被绕过、判断是否散落”这一类语义守卫。
//
// 两层规则：
// - GATE_RULES 参与基线棘轮，超额度即失败；
// - REPORT_RULES 只提示，永不阻断——它们需要产品决策（例如声明层访问器没人调用，
//   究竟是该接 UI 还是该删声明），不该由脚本替人拍板。
//
// 纪律与后端 baseline.json / 前端 architecture-baseline.json 一致：
// - 每条债务身份 = 规则 + 文件，额度只减不增，行号不进身份；
// - 额度未用满也算失败（改善后必须收紧），避免额度被永久占位；
// - 默认只报告（退出码 0），--gate 才作门禁；避免在修复批次落地前把 CI 打红。
//
// 纯 Node ESM，不引入依赖；复用 architecture-guard.mjs 的注释剥离与 import 提取。

import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { extractImports, stripComments } from "./architecture-guard.mjs";

const IGNORED_DIRS = new Set(["node_modules", "dist", ".git", ".local", "build", "coverage"]);
const SOURCE_FILE_RE = /\.tsx?$/i;
const TEST_FILE_RE = /[._](test|spec)\.[cm]?[jt]sx?$/i;

/** 声明层门面：只有这个文件可以读生成物、可以写节点类型清单。 */
const DECLARATION_FILE = "lib/canvas/capability-manifest.ts";
const DECLARATION_FILES = new Set([DECLARATION_FILE]);

/**
 * 生成物 -> 唯一允许读取它的门面。
 *
 * 全量能力表与首屏 document 子集都归 capability-manifest.ts；节点尺寸/标签小表
 * 归 canvas-node-spec.ts。小表单独成门面，正是为了让常量层不必经由 capability-manifest.ts
 * 静态拉入 540KB 字段表；因此它的读取方也必须单独登记，不能被并回声明层。
 */
const GENERATED_OWNERS = new Map([
    ["canvas-capability.generated.json", DECLARATION_FILE],
    ["canvas-document-contract.generated.json", DECLARATION_FILE],
    ["canvas-node-spec.generated.json", "lib/canvas/canvas-node-spec.ts"],
]);
/** 合同门面：generationSettings / inputBindings / referenceFieldsVersion 的合法深取方。 */
const CONTRACT_OWNER_FILES = new Set(["lib/canvas/generation-contract.ts", "lib/canvas/canvas-reference-fields.ts"]);
/** 只在这些目录里判断“节点能力”，避免把模型能力、素材类型等其他域算进来。 */
const CAPABILITY_SCOPE = ["lib/canvas/", "pages/canvas/", "components/canvas/", "constant/"];

/** 通用媒体类别：只由这些组成的清单属于模型/素材域，不是节点类型清单。 */
const MEDIA_KINDS = new Set(["image", "video", "audio", "text", "character"]);
/** 能力类别值域：switch 的 return 全落在这里才算“能力分派”，否则视为 UI 分派。 */
const ABILITY_KINDS = new Set(["text", "image", "video", "audio", "character"]);
/** 合同字段：必须经门面读取的 metadata 深取键。 */
const CONTRACT_FIELDS = ["generationSettings", "inputBindings", "referenceFieldsVersion"];

export const GATE_RULES = Object.freeze([
    { id: "capability-size-mirror", why: "节点默认尺寸已由 manifest defaultSize 声明；手写 width/height 字面量会与生成物漂移。" },
    { id: "capability-golden-bypass", why: "生成物只允许 capability-manifest.ts 读取；其他文件直连会让类型收窄与 golden 校验失效。" },
    { id: "capability-type-list-mirror", why: "节点类型清单应由 manifest 派生；手写数组会漏掉新增类型。" },
    { id: "capability-type-membership", why: "用 [...].includes(node.type) 判断节点类别等于内联一份类型清单，应走 manifest 能力字段。" },
    { id: "capability-label-mirror", why: "节点标签已由 manifest label 声明；手写标题会与生成物漂移。" },
    { id: "capability-label-dispatch", why: "按节点类型分派标签/图标应读 node-registry；switch 分支会各自漂移。" },
    { id: "capability-dispatch-switch", why: "把节点类型映射成能力类别应走 node-registry / manifest 访问器；switch 分支会各自漂移。" },
    { id: "capability-contract-deep-access", why: "合同字段应经 generation-contract / canvas-reference-fields 门面读取，深取会绕过校验与迁移。" },
]);

export const REPORT_RULES = Object.freeze([
    { id: "capability-dead-accessor", why: "声明层访问器没有生产调用方，说明声明式能力没有真正接上 UI。" },
    { id: "capability-coverage-gap", why: "前端协议覆盖范围与 golden 声明不一致，需要确认是有意收窄还是遗漏。" },
    { id: "capability-unconsumed-flag", why: "manifest 字段级标志在前端无任何消费，声明存在但未生效。" },
]);

const BASELINE_FILENAME = "canvas-capability-baseline.json";
export const BASELINE_VERSION = 1;

export function baselinePathFor(webRoot) {
    return path.join(webRoot, "scripts", BASELINE_FILENAME);
}

export function listSourceFiles(srcRoot) {
    const files = [];
    function visit(dir, relative) {
        for (const entry of readdirSync(dir, { withFileTypes: true })) {
            const nextRelative = relative ? relative + "/" + entry.name : entry.name;
            if (entry.isDirectory()) {
                if (!IGNORED_DIRS.has(entry.name)) visit(path.join(dir, entry.name), nextRelative);
                continue;
            }
            if (entry.isFile() && SOURCE_FILE_RE.test(nextRelative) && !TEST_FILE_RE.test(nextRelative)) files.push(path.join(dir, entry.name));
        }
    }
    visit(srcRoot, "");
    return files.sort();
}

/** 从 types/canvas.ts 的 CanvasNodeType 枚举还原 成员名 -> 字面值。 */
export function readNodeTypeEnum(source) {
    const match = /export enum CanvasNodeType \{([\s\S]*?)\n\}/.exec(source);
    const map = new Map();
    if (!match) return map;
    for (const row of match[1].matchAll(/(\w+)\s*=\s*"([^"]+)"/g)) map.set(row[1], row[2]);
    return map;
}

/** 读 golden：base 类型、尺寸表、标签表、枚举值域。variant 条目单列，不并入 base。 */
export function loadGolden(srcRoot) {
    const goldenPath = path.join(srcRoot, "lib/canvas/canvas-capability.generated.json");
    const golden = JSON.parse(readFileSync(goldenPath, "utf8"));
    const baseEntries = golden.types.filter((entry) => entry.variant === "");
    const sizes = new Map();
    const labels = new Map();
    // 多个类型可共用同一默认尺寸（image/video、submap/script、markdown/svg），按尺寸聚合类型名。
    const sizeKeys = new Map();
    for (const entry of baseEntries) {
        sizes.set(entry.type, entry.defaultSize);
        labels.set(entry.type, entry.label);
        const key = entry.defaultSize.width + "x" + entry.defaultSize.height;
        sizeKeys.set(key, [...(sizeKeys.get(key) ?? []), entry.type]);
    }
    const fieldEnums = new Map();
    const allEnumValues = new Set();
    for (const entry of golden.types) {
        for (const [key, field] of Object.entries(entry.fields ?? {})) {
            if (!field.enum) continue;
            fieldEnums.set(entry.type + "." + key, new Set(field.enum));
            for (const value of field.enum) allEnumValues.add(value);
        }
    }
    return {
        golden,
        baseTypes: baseEntries.map((entry) => entry.type),
        typeSet: new Set(baseEntries.map((entry) => entry.type)),
        sizes,
        labels,
        labelSet: new Set([...labels.values()]),
        sizeKeys,
        fieldEnums,
        allEnumValues,
    };
}

function isCapabilityScope(relative) {
    return CAPABILITY_SCOPE.some((prefix) => relative.startsWith(prefix));
}

function lineOf(source, index) {
    return source.slice(0, index).split("\n").length;
}

/** 括号配对：返回 openIndex 处 "{" 对应的 "}" 下标。 */
function matchBrace(source, openIndex) {
    let depth = 0;
    for (let i = openIndex; i < source.length; i++) {
        if (source[i] === "{") depth += 1;
        else if (source[i] === "}") {
            depth -= 1;
            if (depth === 0) return i;
        }
    }
    return -1;
}

/** 枚举所有 switch(<含 .type 的表达式>) 块，返回 { line, body }。 */
function eachTypeSwitch(source, visit) {
    const switchRe = /switch\s*\(([^)]{0,120})\)\s*\{/g;
    let match;
    while ((match = switchRe.exec(source))) {
        if (!/\.type\b|nodeType\b/.test(match[1])) continue;
        const openIndex = match.index + match[0].length - 1;
        const closeIndex = matchBrace(source, openIndex);
        if (closeIndex < 0) continue;
        visit({ line: lineOf(source, match.index), body: source.slice(openIndex + 1, closeIndex) });
    }
}

function switchCases(body) {
    return [...body.matchAll(/case\s+(?:CanvasNodeType\.(\w+)|"([a-z-]+)")\s*:/g)].map((row) => row[1] || row[2]);
}

/**
 * 能力分派 switch：case 全为内置节点类型，且 return 字面量全落在 inputKind 值域内。
 * 这是“把节点类型当能力类别”的复写形态；返回 {label,icon} 之类 UI 分派不会被命中。
 */
export function findDispatchSwitches(source, nodeTypeEnum, golden) {
    const hits = [];
    eachTypeSwitch(source, ({ line, body }) => {
        const cases = switchCases(body);
        if (cases.length < 3) return;
        const literals = [...body.matchAll(/return\s+"([^"\n]+)"/g)].map((row) => row[1]);
        if (!literals.length) return;
        if (!literals.every((value) => ABILITY_KINDS.has(value))) return;
        const resolved = cases.map((name) => nodeTypeEnum.get(name) ?? name);
        if (!resolved.every((value) => golden.typeSet.has(value))) return;
        hits.push({ line, caseCount: cases.length, outcomes: [...new Set(literals)].sort().join("/") });
    });
    return hits;
}

/**
 * 标签分派 switch：case 全为内置节点类型，且块内字符串字面量与 manifest label 交集 >= 3。
 * 命中即说明“节点类型 -> 显示名”的映射在 UI 层被重写了一遍。
 */
export function findLabelDispatches(source, nodeTypeEnum, golden) {
    const hits = [];
    eachTypeSwitch(source, ({ line, body }) => {
        const cases = switchCases(body);
        if (cases.length < 3) return;
        const resolved = cases.map((name) => nodeTypeEnum.get(name) ?? name);
        if (!resolved.every((value) => golden.typeSet.has(value))) return;
        const literals = new Set([...body.matchAll(/"([^"\n]{1,40})"/g)].map((row) => row[1]));
        const labelHits = [...literals].filter((value) => golden.labelSet.has(value));
        if (labelHits.length < 3) return;
        hits.push({ line, caseCount: cases.length, labelCount: labelHits.length });
    });
    return hits;
}

/** 对单个文件应用全部门禁规则，返回原始命中（未扣额度）。 */
export function scanSource(relative, rawSource, context) {
    const { nodeTypeEnum, golden } = context;
    const findings = [];
    if (!isCapabilityScope(relative)) return findings;
    const source = stripComments(rawSource);
    const isDeclaration = DECLARATION_FILES.has(relative);

    // G1 尺寸镜像：字面量与某个 base 类型的 defaultSize 完全相同。
    for (const match of source.matchAll(/(?<![\w.])width:\s*(\d+)\s*,\s*height:\s*(\d+)/g)) {
        const types = golden.sizeKeys.get(match[1] + "x" + match[2]);
        if (!types) continue;
        findings.push({ rule: "capability-size-mirror", file: relative, line: lineOf(source, match.index), detail: match[1] + "x" + match[2] + " = manifest " + types.join("/") + ".defaultSize" });
    }

    // G2 直连生成物。三份生成物（全量能力表 / 首屏 document 子集 / 节点尺寸标签小表）
    // 各自只允许对应的门面读取，否则类型收窄与后端 golden 比对会失效。
    for (const imported of extractImports(source)) {
        const basename = imported.specifier.split("/").pop();
        const owner = GENERATED_OWNERS.get(basename);
        if (!owner || relative === owner) continue;
        findings.push({ rule: "capability-golden-bypass", file: relative, line: imported.line, detail: imported.specifier });
    }

    // G3 节点类型清单镜像：>=4 个字面量且全部是节点类型，且不是纯媒体类别。
    for (const match of source.matchAll(/\[((?:\s*"[^"\n]{1,40}"\s*,){3,}\s*"[^"\n]{1,40}"\s*,?)\]/g)) {
        const members = [...match[1].matchAll(/"([^"\n]{1,40})"/g)].map((row) => row[1]);
        if (members.length < 4) continue;
        if (!members.every((value) => golden.typeSet.has(value))) continue;
        if (members.every((value) => MEDIA_KINDS.has(value))) continue;
        if (isDeclaration) continue;
        findings.push({ rule: "capability-type-list-mirror", file: relative, line: lineOf(source, match.index), detail: members.length + " 个节点类型：" + members.join(",") });
    }

    // G4 类型成员判断：[...].includes(node.type)。
    for (const match of source.matchAll(/\[((?:\s*"[^"\n]{1,40}"\s*,){1,}\s*"[^"\n]{1,40}"\s*,?)\]\s*\.includes\(\s*(?:node\.type|type|nodeType|\w+\.type)\s*\)/g)) {
        const members = [...match[1].matchAll(/"([^"\n]{1,40})"/g)].map((row) => row[1]);
        if (!members.every((value) => golden.typeSet.has(value))) continue;
        if (members.every((value) => MEDIA_KINDS.has(value))) continue;
        if (isDeclaration) continue;
        findings.push({ rule: "capability-type-membership", file: relative, line: lineOf(source, match.index), detail: "成员判断：" + members.join(",") });
    }

    // G5 标签镜像：[CanvasNodeType.X]: { ... title|label: "..." }
    for (const match of source.matchAll(/\[CanvasNodeType\.(\w+)\]\s*:\s*\{([^{}]{0,400}?)(?:title|label):\s*"([^"]*)"/g)) {
        const type = nodeTypeEnum.get(match[1]);
        const manifestLabel = type ? golden.labels.get(type) : undefined;
        if (manifestLabel === undefined) continue;
        const local = match[3];
        const drifted = local !== manifestLabel;
        findings.push({
            rule: "capability-label-mirror",
            file: relative,
            line: lineOf(source, match.index),
            detail: type + (drifted ? " 已漂移：" : " 镜像：") + JSON.stringify(local) + " vs manifest " + JSON.stringify(manifestLabel),
            drifted,
        });
    }

    // G6 标签分派 switch。
    for (const hit of findLabelDispatches(source, nodeTypeEnum, golden)) {
        findings.push({ rule: "capability-label-dispatch", file: relative, line: hit.line, detail: hit.caseCount + " 个 case 中 " + hit.labelCount + " 个标签复写 manifest.label" });
    }

    // G7 能力分派 switch。
    for (const hit of findDispatchSwitches(source, nodeTypeEnum, golden)) {
        findings.push({ rule: "capability-dispatch-switch", file: relative, line: hit.line, detail: hit.caseCount + " 个 case 映射为 " + hit.outcomes });
    }

    // G8 合同字段深取。
    if (!CONTRACT_OWNER_FILES.has(relative)) {
        for (const field of CONTRACT_FIELDS) {
            for (const match of source.matchAll(new RegExp("metadata\\??\\." + field + "\\b", "g"))) {
                findings.push({ rule: "capability-contract-deep-access", file: relative, line: lineOf(source, match.index), detail: "metadata." + field });
            }
        }
    }
    return findings;
}

export function scanProject({ srcRoot } = {}) {
    const golden = loadGolden(srcRoot);
    const nodeTypeEnum = readNodeTypeEnum(readFileSync(path.join(srcRoot, "types/canvas.ts"), "utf8"));
    const context = { nodeTypeEnum, golden };
    const files = listSourceFiles(srcRoot);
    const findings = [];
    for (const file of files) {
        const relative = path.relative(srcRoot, file).split(path.sep).join("/");
        findings.push(...scanSource(relative, readFileSync(file, "utf8"), context));
    }
    return { fileCount: files.length, findings, golden, nodeTypeEnum };
}

/**
 * 声明层访问器无人调用：说明声明式能力没接上 UI。
 *
 * 可达性按传递闭包算：A 只在声明文件里被 B 调用、B 有真实生产调用方时，A 是活的。
 * 早期版本跳过声明文件本身，把 getVisibleFields（由 isFieldVisible 调用）判成死，
 * 属反向误报——比漏报更糟，因为它会诱导删掉唯一在用的访问器。
 */
export function findDeadAccessors({ srcRoot }) {
    const declaration = stripComments(readFileSync(path.join(srcRoot, DECLARATION_FILE), "utf8"));
    const exported = [...declaration.matchAll(/export function (\w+)/g)].map((row) => row[1]);
    const live = new Set();
    for (const file of listSourceFiles(srcRoot)) {
        const relative = path.relative(srcRoot, file).split(path.sep).join("/");
        if (relative === DECLARATION_FILE) continue;
        const source = stripComments(readFileSync(file, "utf8"));
        for (const name of exported) {
            if (live.has(name)) continue;
            if (new RegExp("\\b" + name + "\\b").test(source)) live.add(name);
        }
    }
    // 声明文件内部调用：bodyOf 用「到下一个 export function 之前」近似函数体，
    // 足以判定同一模块内的转发关系，不引入 AST 依赖。
    const bodyOf = (name) => {
        const start = declaration.indexOf("export function " + name + "(");
        if (start < 0) return "";
        const rest = declaration.slice(start + 1);
        const next = rest.search(/export (function|const|type) /);
        return next < 0 ? declaration.slice(start) : declaration.slice(start, start + 1 + next);
    };
    // 方向必须是"被活函数调用才活"：活函数 A 的函数体里出现 B，说明 B 有调用方。
    // 反过来（A 调用了活函数 B 就算 A 活）会让每个内部复用 getManifestType 的访问器都变活，
    // 规则随即失效——那正是首次尝试的错误方向。
    let grew = true;
    while (grew) {
        grew = false;
        for (const name of [...live]) {
            const body = bodyOf(name);
            for (const callee of exported) {
                if (live.has(callee) || callee === name) continue;
                if (new RegExp("\\b" + callee + "\\b").test(body)) {
                    live.add(callee);
                    grew = true;
                }
            }
        }
    }
    return exported.filter((name) => !live.has(name)).map((name) => ({ id: "capability-dead-accessor", name, detail: name + " 无生产调用方" }));
}

/** 前端协议覆盖范围 vs golden 声明：有差异就要确认是有意收窄还是遗漏。 */
export function findCoverageGaps({ srcRoot, golden }) {
    const declaration = readFileSync(path.join(srcRoot, DECLARATION_FILE), "utf8");
    const gaps = [];
    const collect = (name) => {
        const match = new RegExp("const " + name + " = \\[([^\\]]+)\\] as const").exec(declaration);
        return match ? [...match[1].matchAll(/"([^"]+)"/g)].map((row) => row[1]) : [];
    };
    // variant 条目（如 character/character）也是可引用的独立类型，必须计入比对：
    // 只取 base 条目会让「前端声明了 character」被判成"golden 未声明"，方向刚好反了。
    const allEntries = golden.golden.types;
    const withFlag = (flag) => new Set(allEntries.filter((entry) => entry.connection?.[flag]).map((entry) => entry.type));
    const compare = (label, declared, goldenSet) => {
        const missing = [...goldenSet].filter((value) => !declared.includes(value)).sort();
        const extra = declared.filter((value) => !goldenSet.has(value)).sort();
        if (!missing.length && !extra.length) return;
        gaps.push({ id: "capability-coverage-gap", label, detail: "golden 有而前端未覆盖：" + (missing.join(",") || "无") + "；前端有而 golden 未声明：" + (extra.join(",") || "无") });
    };
    compare("REFERENCE_TARGET_TYPES", collect("REFERENCE_TARGET_TYPES"), withFlag("canTarget"));
    compare("REFERENCE_SOURCE_TYPES", collect("REFERENCE_SOURCE_TYPES"), withFlag("canSource"));
    return gaps;
}

/**
 * manifest 字段级标志在前端有无消费；无消费即“声明存在但未生效”。
 *
 * 只在 import 了声明门面的文件里查：字段对象只能从门面拿到，别处的同名属性
 * （如 canvas-sync-rebase.ts 的局部 projected 变量）不是 manifest 字段标志，
 * 否则会给「已消费」假阳性，把真正的缺口藏起来。
 */
// 只收「声明层内部也没有访问器」的纯数据标志：projected / summary / editable / writable
// 在 capability-manifest.ts 内部被 getVisibleFields / getEditableFields 读取，它们的问题
// 是访问器没人调用（capability-dead-accessor），不是标志本身没人读，重复报会掩盖真因。
// searchable / reference / maxItems 已由声明层访问器消费（getSearchableFields、REFERENCE_FIELD_KEYS、
// getFieldSpec(...).maxItems），消费点在声明文件内，按本规则口径不算「声明层之外无消费」，
// 与 projected / summary / editable / writable 同理不再单列。
const FIELD_FLAGS = ["duplicable", "secret", "wrap", "maxRunes"];
const DECLARATION_IMPORT_RE = /from\s+["'][^"']*capability-manifest["']/;
export function findUnconsumedFlags({ srcRoot }) {
    const consumed = new Set();
    for (const file of listSourceFiles(srcRoot)) {
        const relative = path.relative(srcRoot, file).split(path.sep).join("/");
        if (relative === DECLARATION_FILE) continue;
        const source = stripComments(readFileSync(file, "utf8"));
        if (!DECLARATION_IMPORT_RE.test(source)) continue;
        for (const flag of FIELD_FLAGS) {
            if (consumed.has(flag)) continue;
            if (new RegExp("\\." + flag + "\\b").test(source)) consumed.add(flag);
        }
    }
    return FIELD_FLAGS.filter((flag) => !consumed.has(flag)).map((flag) => ({ id: "capability-unconsumed-flag", name: flag, detail: "字段标志 " + flag + " 在声明层之外无消费" }));
}

export function violationId(finding) {
    return finding.rule + ":" + finding.file;
}

export function loadBaseline(baselinePath) {
    if (!existsSync(baselinePath)) return { version: BASELINE_VERSION, allowances: [] };
    const parsed = JSON.parse(readFileSync(baselinePath, "utf8"));
    if (parsed.version !== BASELINE_VERSION || !Array.isArray(parsed.allowances)) throw new Error(baselinePath + " 必须包含 version=" + BASELINE_VERSION + " 与 allowances 数组");
    const seen = new Set();
    for (const row of parsed.allowances) {
        const valid = row && typeof row.id === "string" && row.id && !/[*?]/.test(row.id) && typeof row.reason === "string" && row.reason.trim() && Number.isInteger(row.max) && row.max >= 1;
        if (!valid) throw new Error(baselinePath + " 存在无效条目: " + JSON.stringify(row?.id ?? row));
        if (seen.has(row.id)) throw new Error(baselinePath + " 存在重复条目: " + row.id);
        seen.add(row.id);
    }
    return { version: BASELINE_VERSION, allowances: parsed.allowances.map((row) => ({ id: row.id, max: row.max, reason: row.reason })) };
}

export function allowanceLimits(baseline) {
    const limits = new Map();
    for (const row of baseline?.allowances ?? []) limits.set(row.id, row.max);
    return limits;
}

/** 只减不增：额度只能下调或删除；新增键与放宽额度都拒绝。 */
export function compareBaselines(previous, current) {
    const before = allowanceLimits(previous);
    const growth = [];
    for (const [id, max] of allowanceLimits(current)) {
        const previousMax = before.get(id) ?? 0;
        if (max > previousMax) growth.push({ id, max, previous: previousMax });
    }
    return growth;
}

/** 按额度放行：同一身份超出额度的部分逐条报告。 */
export function splitByQuota(findings, limits) {
    const counts = new Map();
    const allowed = [];
    const exceeded = [];
    for (const finding of findings) {
        const id = violationId(finding);
        const count = (counts.get(id) ?? 0) + 1;
        counts.set(id, count);
        (count <= (limits.get(id) ?? 0) ? allowed : exceeded).push({ finding, id });
    }
    return { counts, allowed, exceeded };
}

export function formatFinding(finding) {
    return finding.file + ":" + finding.line + ": " + finding.rule + " — " + finding.detail;
}
export function formatStaleBaseline(row) {
    if (!row.actual) return "基线陈旧条目：" + row.id + " — 违规已消失，请从 " + BASELINE_FILENAME + " 删除本条";
    return "基线额度未用满：" + row.id + " — 额度 " + row.max + "，实际 " + row.actual + "，请把 max 下调到 " + row.actual;
}

function summarize(findings) {
    const byRule = new Map();
    for (const finding of findings) byRule.set(finding.rule, (byRule.get(finding.rule) ?? 0) + 1);
    return byRule;
}

function readBaselineAtRevision(base, webRoot) {
    try {
        return execFileSync("git", ["show", base + ":web/scripts/" + BASELINE_FILENAME], { cwd: path.dirname(webRoot), encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
    } catch {
        // 与后端一致：可信 base 还没有该文件时视为规则引入前，不做跨版本比较。
        return null;
    }
}

export function analyze({ srcRoot, baseline = { version: BASELINE_VERSION, allowances: [] } } = {}) {
    const scanned = scanProject({ srcRoot });
    const limits = allowanceLimits(baseline);
    const { counts, allowed, exceeded } = splitByQuota(scanned.findings, limits);
    const violations = exceeded.map((item) => item.finding).sort((a, b) => a.file.localeCompare(b.file) || a.line - b.line || a.rule.localeCompare(b.rule));
    const staleBaseline = baseline.allowances
        .map((row) => ({ ...row, actual: counts.get(row.id) ?? 0 }))
        .filter((row) => row.actual < row.max)
        .sort((a, b) => a.id.localeCompare(b.id));
    return {
        fileCount: scanned.fileCount,
        counts,
        violations,
        staleBaseline,
        allowedCount: allowed.length,
        baselineCount: baseline.allowances.length,
        gateByRule: summarize(scanned.findings),
        reports: [...findDeadAccessors({ srcRoot }), ...findCoverageGaps({ srcRoot, golden: scanned.golden }), ...findUnconsumedFlags({ srcRoot })],
        golden: scanned.golden,
    };
}

function main(argv = process.argv.slice(2)) {
    const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
    let base = null;
    let gate = false;
    let asJson = false;
    for (let i = 0; i < argv.length; i++) {
        const arg = argv[i];
        if (arg === "--base" && argv[i + 1]) {
            base = argv[++i];
            continue;
        }
        if (arg === "--gate") {
            gate = true;
            continue;
        }
        if (arg === "--json") {
            asJson = true;
            continue;
        }
        throw new Error("用法: node scripts/canvas-capability-guard.mjs [--base <git-rev>] [--gate] [--json]");
    }
    const baselinePath = baselinePathFor(webRoot);
    const baseline = loadBaseline(baselinePath);
    const growth = [];
    if (base) {
        const previousBody = readBaselineAtRevision(base, webRoot);
        if (previousBody !== null) growth.push(...compareBaselines(JSON.parse(previousBody), baseline));
    }
    const result = analyze({ srcRoot: path.join(webRoot, "src"), baseline });
    if (asJson) {
        console.log(
            JSON.stringify(
                {
                    fileCount: result.fileCount,
                    gateByRule: Object.fromEntries(result.gateByRule),
                    violations: result.violations,
                    staleBaseline: result.staleBaseline,
                    growth,
                    reports: result.reports,
                    allowedCount: result.allowedCount,
                    baselineCount: result.baselineCount,
                },
                null,
                2,
            ),
        );
        process.exitCode = gate && (result.violations.length || result.staleBaseline.length || growth.length) ? 1 : 0;
        return;
    }
    const summary = [...result.gateByRule].map(([rule, count]) => rule + "=" + count).join(", ");
    console.log("画布能力守卫：扫描 " + result.fileCount + " 个文件，门禁命中 " + summary + "；baseline 冻结 " + result.allowedCount + "/" + result.baselineCount + " 条。");
    if (result.reports.length) {
        console.log("");
        console.log("报告项（不阻断，需产品决策）：");
        for (const row of result.reports) console.log("  " + row.id + " — " + (row.label ? row.label + "：" : "") + row.detail);
    }
    const failures = growth.length + result.violations.length + result.staleBaseline.length;
    if (!failures) {
        if (gate) console.log("门禁通过：无超出 baseline 的违规，且 baseline 额度已用满。");
        else console.log("仅报告模式（退出码 0）。加 --gate 作为门禁。");
        return;
    }
    console.log("");
    for (const row of growth) console.error("基线放宽：" + row.id + " — 额度 " + row.previous + "→" + row.max + "，只减不增，请删除或下调本条");
    for (const finding of result.violations) console.error(formatFinding(finding));
    for (const row of result.staleBaseline) console.error(formatStaleBaseline(row));
    console.error("画布能力守卫" + (gate ? "失败" : "发现") + "：" + failures + " 条。");
    process.exitCode = gate ? 1 : 0;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
    try {
        main();
    } catch (error) {
        console.error(error.message);
        process.exitCode = 1;
    }
}
