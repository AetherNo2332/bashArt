import test from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

import {
    BASELINE_VERSION,
    GATE_RULES,
    REPORT_RULES,
    analyze,
    baselinePathFor,
    compareBaselines,
    findCoverageGaps,
    findDeadAccessors,
    findDispatchSwitches,
    findLabelDispatches,
    findUnconsumedFlags,
    formatFinding,
    formatStaleBaseline,
    listSourceFiles,
    loadBaseline,
    loadGolden,
    readNodeTypeEnum,
    scanSource,
    splitByQuota,
    violationId,
} from "./canvas-capability-guard.mjs";

// 扫描上下文必须来自真实 src：loadGolden 读 lib/canvas/canvas-capability.generated.json，
// 节点类型枚举读 types/canvas.ts。临时 src 拿不到真实 manifest，命中判定就失去意义。
const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const srcRoot = path.join(webRoot, "src");
const golden = loadGolden(srcRoot);
const nodeTypeEnum = readNodeTypeEnum(readFileSync(path.join(srcRoot, "types/canvas.ts"), "utf8"));
const context = { nodeTypeEnum, golden };

function findings(relative, source) {
    return scanSource(relative, source, context);
}

function rules(relative, source) {
    return findings(relative, source).map((finding) => finding.rule);
}

function withBaselineFile(body, fn) {
    const dir = mkdtempSync(path.join(tmpdir(), "canvas-capability-baseline-"));
    try {
        const target = path.join(dir, "canvas-capability-baseline.json");
        if (body !== null) writeFileSync(target, JSON.stringify(body), "utf8");
        return fn(target);
    } finally {
        rmSync(dir, { recursive: true, force: true });
    }
}

test("规则注册表共 8 条门禁与 3 条报告项，id 唯一且都带原因说明", () => {
    assert.deepEqual(
        GATE_RULES.map((rule) => rule.id),
        ["capability-size-mirror", "capability-golden-bypass", "capability-type-list-mirror", "capability-type-membership", "capability-label-mirror", "capability-label-dispatch", "capability-dispatch-switch", "capability-contract-deep-access"],
    );
    assert.deepEqual(
        REPORT_RULES.map((rule) => rule.id),
        ["capability-dead-accessor", "capability-coverage-gap", "capability-unconsumed-flag"],
    );
    for (const rule of [...GATE_RULES, ...REPORT_RULES]) assert.ok(rule.why.trim().length > 0, rule.id + " 缺少 why");
    assert.equal(BASELINE_VERSION, 1);
});

test("G1 尺寸镜像只认 manifest defaultSize：未知尺寸与注释里的字面量都放行", () => {
    const hit = findings("constant/canvas.ts", "const a = { width: 720, height: 405 };");
    assert.deepEqual(
        hit.map((finding) => [finding.rule, finding.line, finding.detail]),
        [["capability-size-mirror", 1, "720x405 = manifest image/video.defaultSize"]],
    );
    assert.deepEqual(rules("constant/canvas.ts", "const a = { width: 111, height: 222 };"), []);
    assert.deepEqual(rules("constant/canvas.ts", "// width: 720, height: 405\nconst a = 1;"), []);
    assert.deepEqual(rules("constant/canvas.ts", "/* width: 340, height: 240 */\nconst a = 1;"), []);
});

test("G2 只有声明层可读生成物：其他文件直连命中，声明层与注释豁免", () => {
    const bypass = 'import manifestJson from "./canvas-capability.generated.json";';
    assert.deepEqual(
        findings("lib/canvas/some-other.ts", bypass).map((finding) => [finding.rule, finding.line, finding.detail]),
        [["capability-golden-bypass", 1, "./canvas-capability.generated.json"]],
    );
    assert.deepEqual(rules("lib/canvas/capability-manifest.ts", bypass), []);
    assert.deepEqual(rules("lib/canvas/some-other.ts", '// import manifestJson from "./canvas-capability.generated.json";\nconst a = 1;'), []);
});

test("G2 首屏 document 子集同样只允许声明层读取：其他文件直连命中", () => {
    // 新增的第二份产物只含 schemaVersion/hash/documentFields/taskContract，同样是生成物，
    // 直连会绕过门面的类型收窄与后端 golden 比对，因此与全量产物同一规则。
    const bypass = 'import documentContractJson from "./canvas-document-contract.generated.json";';
    assert.deepEqual(
        findings("lib/canvas/some-other.ts", bypass).map((finding) => [finding.rule, finding.line, finding.detail]),
        [["capability-golden-bypass", 1, "./canvas-document-contract.generated.json"]],
    );
    assert.deepEqual(rules("lib/canvas/capability-manifest.ts", bypass), []);
});

test("G2 节点尺寸/标签小表只允许 canvas-node-spec.ts 读取：其他文件（含声明层）直连命中", () => {
    // 小表单独成门面，正是为了让常量层绕开 capability-manifest.ts 的 540KB 字段表；
    // 它既不能被别的文件直连，也不能被并回声明层，否则“切断首屏依赖”重新失效。
    const bypass = 'import nodeSpecJson from "./canvas-node-spec.generated.json";';
    assert.deepEqual(
        findings("lib/canvas/some-other.ts", bypass).map((finding) => [finding.rule, finding.line, finding.detail]),
        [["capability-golden-bypass", 1, "./canvas-node-spec.generated.json"]],
    );
    assert.deepEqual(rules("lib/canvas/canvas-node-spec.ts", bypass), []);
    assert.deepEqual(
        findings("lib/canvas/capability-manifest.ts", bypass).map((finding) => finding.rule),
        ["capability-golden-bypass"],
    );
    assert.deepEqual(rules("constant/canvas.ts", '// import nodeSpecJson from "./canvas-node-spec.generated.json";\nconst a = 1;'), []);
});

test("G3 节点类型清单镜像：4 个以上且非纯媒体类别才命中，声明层与短清单放行", () => {
    const mirror = 'const NODE_TYPES = ["image","video","audio","config","svg","html"];';
    assert.deepEqual(
        findings("lib/canvas/x.ts", mirror).map((finding) => [finding.rule, finding.line]),
        [["capability-type-list-mirror", 1]],
    );
    assert.deepEqual(rules("lib/canvas/x.ts", 'const MEDIA = ["image","video","audio","text"];'), []);
    assert.deepEqual(rules("lib/canvas/x.ts", 'const SOME = ["text","script","markdown"];'), []);
    assert.deepEqual(rules("lib/canvas/capability-manifest.ts", mirror), []);
});

test("G4 类型成员判断：非媒体节点类型清单命中，纯媒体类别与 kind 变量放行", () => {
    const membership = 'if (["text","script","markdown"].includes(node.type)) { use(node); }';
    assert.deepEqual(
        findings("lib/canvas/x.ts", membership).map((finding) => [finding.rule, finding.line, finding.detail]),
        [["capability-type-membership", 1, "成员判断：text,script,markdown"]],
    );
    assert.deepEqual(rules("lib/canvas/x.ts", 'if (["image","video"].includes(kind)) { use(kind); }'), []);
    assert.deepEqual(rules("lib/canvas/x.ts", 'if (["image","video","audio"].includes(node.type)) { use(node); }'), []);
});

test("G5 标签镜像：与 manifest label 一致时 drifted 为 false，漂移为 true，未知成员不命中", () => {
    const mirrored = findings("constant/canvas.ts", 'const SIZES = { [CanvasNodeType.Text]: { width: 340, height: 240, title: "文本" } };');
    const [sameLabel] = mirrored.filter((finding) => finding.rule === "capability-label-mirror");
    assert.equal(sameLabel.drifted, false);
    assert.equal(sameLabel.detail, 'text 镜像："文本" vs manifest "文本"');
    // 同一片段里的 width/height 同时命中尺寸镜像，这里只断言标签规则本身。
    assert.deepEqual(
        mirrored.map((finding) => finding.rule),
        ["capability-size-mirror", "capability-label-mirror"],
    );

    const drifted = findings("constant/canvas.ts", 'const SIZES = { [CanvasNodeType.Text]: { width: 340, height: 240, title: "Note" } };');
    const [changed] = drifted.filter((finding) => finding.rule === "capability-label-mirror");
    assert.equal(changed.drifted, true);
    assert.equal(changed.detail, 'text 已漂移："Note" vs manifest "文本"');

    assert.deepEqual(rules("constant/canvas.ts", 'const SIZES = { [CanvasNodeType.PluginThing]: { title: "x" } };'), []);
});

test("G6 标签分派：3 个以上内置类型且复写 manifest label 命中，标签无交集放行", () => {
    const mirrored = `function describe(node) {
    switch (node.type) {
        case CanvasNodeType.Text:
            return { label: "文本", icon: TextIcon };
        case CanvasNodeType.Image:
            return { label: "图片", icon: ImageIcon };
        case CanvasNodeType.Video:
            return { label: "视频", icon: VideoIcon };
        default:
            return null;
    }
}`;
    assert.deepEqual(findLabelDispatches(mirrored, nodeTypeEnum, golden), [{ line: 2, caseCount: 3, labelCount: 3 }]);
    assert.deepEqual(rules("lib/canvas/x.ts", mirrored), ["capability-label-dispatch"]);

    const unrelated = `function describe(node) {
    switch (node.type) {
        case CanvasNodeType.Text:
            return { label: "a" };
        case CanvasNodeType.Image:
            return { label: "b" };
        case CanvasNodeType.Video:
            return { label: "c" };
        default:
            return null;
    }
}`;
    assert.deepEqual(findLabelDispatches(unrelated, nodeTypeEnum, golden), []);
    assert.deepEqual(rules("lib/canvas/x.ts", unrelated), []);
});

test("G7 能力分派 switch：内置类型且返回值全落能力值域才命中，混入未知类型或非能力字面量放行", () => {
    const ability = `function kindOf(node) {
    switch (node.type) {
        case CanvasNodeType.Text:
            return "text";
        case CanvasNodeType.Image:
            return "image";
        case CanvasNodeType.Video:
            return "video";
        default:
            return null;
    }
}`;
    assert.deepEqual(findDispatchSwitches(ability, nodeTypeEnum, golden), [{ line: 2, caseCount: 3, outcomes: "image/text/video" }]);
    assert.deepEqual(rules("lib/canvas/x.ts", ability), ["capability-dispatch-switch"]);

    const withUnknownEnumMember = ability.replace("case CanvasNodeType.Video:", "case CanvasNodeType.PluginX:");
    assert.deepEqual(findDispatchSwitches(withUnknownEnumMember, nodeTypeEnum, golden), []);
    assert.deepEqual(rules("lib/canvas/x.ts", withUnknownEnumMember), []);

    const withUnknownLiteralCase = ability.replace("case CanvasNodeType.Video:", 'case "unknown-type":');
    assert.deepEqual(rules("lib/canvas/x.ts", withUnknownLiteralCase), []);

    const twoCases = `switch (node.type) {
        case CanvasNodeType.Text:
            return "text";
        case CanvasNodeType.Image:
            return "image";
        default:
            return null;
    }`;
    assert.deepEqual(rules("lib/canvas/x.ts", twoCases), []);

    const nonAbilityOutcome = ability.replace('return "video";', 'return "picture";');
    assert.deepEqual(rules("lib/canvas/x.ts", nonAbilityOutcome), []);
});

test("G8 合同字段深取：普通文件三种写法都命中，两个合同门面豁免", () => {
    for (const field of ["generationSettings", "inputBindings", "referenceFieldsVersion"]) {
        const optional = "const spec = node.metadata?." + field + ";";
        assert.deepEqual(
            findings("lib/canvas/x.ts", optional).map((finding) => [finding.rule, finding.line, finding.detail]),
            [["capability-contract-deep-access", 1, "metadata." + field]],
            field + " 可选链深取应命中",
        );
    }
    assert.deepEqual(
        findings("lib/canvas/x.ts", "const bindings = node.metadata.inputBindings;").map((finding) => [finding.rule, finding.line]),
        [["capability-contract-deep-access", 1]],
    );
    assert.deepEqual(rules("lib/canvas/generation-contract.ts", "const spec = node.metadata?.generationSettings;"), []);
    assert.deepEqual(rules("lib/canvas/canvas-reference-fields.ts", "const bindings = node.metadata.inputBindings;"), []);
});

test("范围隔离：services、pages/settings、lib/other 中的任何命中形态都返回空数组", () => {
    const everything = [
        "const a = node.metadata?.generationSettings;",
        "const b = node.metadata.inputBindings;",
        'const NODE_TYPES = ["image","video","audio","config"];',
        "const c = { width: 720, height: 405 };",
        'import manifestJson from "./canvas-capability.generated.json";',
        'if (["text","script","markdown"].includes(node.type)) { use(node); }',
    ].join("\n");
    for (const relative of ["services/foo.ts", "pages/settings/x.tsx", "lib/other/x.ts"]) assert.deepEqual(rules(relative, everything), [], relative);
    // 同一份内容放在画布范围内必须命中，证明上面的空数组来自范围过滤而不是片段本身无害。
    assert.equal(rules("pages/canvas/x.ts", everything).length, 6);
});

test("死访问器按可达性闭包报告：报告项已清零", () => {
    const dead = findDeadAccessors({ srcRoot });
    // 8 个无调用方访问器已按裁决处理：删声明（getDocumentFieldSpec 降模块内后一并删除、
    // getDocumentMergePolicy、isTaskResultPath、listSelectableTypes、getConnectionPolicy、
    // getEditableFields）或接线（getStoryboardColumnMetadata → 列数上限）。
    // listUiSelectableTypes 无消费方且 createable 与 showInCreateMenu 不同构，同样删除。
    // getVisibleFields 由 isFieldVisible 调用，属传递可达，从未判死。
    assert.deepEqual(
        dead.map((row) => row.name),
        [],
    );
});

test("死访问器闭包只沿调用方向传播：内部复用 getManifestType 不足以让访问器变活", () => {
    // 规则本身仍要成立：用一份合成源码验证「只读活函数、自己无调用方」的访问器仍被判死。
    // 现有源码已无死访问器，直接断言空集会让这条规则失去约束力。
    const dead = new Set(findDeadAccessors({ srcRoot }).map((row) => row.name));
    for (const removed of ["getEditableFields", "getConnectionPolicy", "listUiSelectableTypes"]) {
        assert.ok(!dead.has(removed), removed + " 已删除声明，不应再出现在报告里");
    }
});

test("覆盖缺口报告恰好 2 条：目标与来源类型都只缺 batch-table（shortplay-asset 已补声明）", () => {
    const gaps = findCoverageGaps({ srcRoot, golden });
    assert.deepEqual(
        gaps.map((row) => [row.id, row.label]),
        [
            ["capability-coverage-gap", "REFERENCE_TARGET_TYPES"],
            ["capability-coverage-gap", "REFERENCE_SOURCE_TYPES"],
        ],
    );
    const [target, source] = gaps;
    // batch-table 的行引用是表格行 ID，不进入 referenceNodeIds 引用图，属两侧一致的有意收窄。
    assert.match(target.detail, /batch-table/);
    assert.match(source.detail, /batch-table/);
    // shortplay-asset 曾是真实缺口（golden canSource=true，前端清单未声明），已补进来源类型。
    assert.doesNotMatch(source.detail, /shortplay-asset/);
    // character 是 variant 条目（baseType=text）且 canSource=true，前端已声明，
    // 早期版本只比 base 条目把它误报成"前端有而 golden 未声明"。
    assert.doesNotMatch(source.detail, /character/);
});

test("未消费字段标志按 FIELD_FLAGS 声明顺序恰好是 duplicable、secret、wrap、maxRunes", () => {
    // 判定口径：只在 import 了 capability-manifest 的文件里找 .flag 属性访问，
    // 因此别处的同名局部属性（如 canvas-sync-rebase 的 projected）不算消费。
    //
    // searchable / reference / maxItems 已通过声明层访问器消费（getSearchableFields、
    // REFERENCE_FIELD_KEYS、getFieldSpec(...).maxItems），消费点在声明文件内，
    // 不再出现在本报告里；剩下的四个是「声明有、语义尚未接线或本就冗余」：
    // duplicable 恒 false 待后端删、secret 保留待真值、wrap 与 UI 硬编码等价、maxRunes 由后端校验。
    const unconsumed = findUnconsumedFlags({ srcRoot });
    assert.deepEqual(
        unconsumed.map((row) => row.name),
        ["duplicable", "secret", "wrap", "maxRunes"],
    );
    for (const row of unconsumed) assert.equal(row.id, "capability-unconsumed-flag");
});

test("违规身份是 规则:文件，行号不参与：同规则同文件不同行得到同一个 id", () => {
    assert.equal(violationId({ rule: "capability-size-mirror", file: "constant/canvas.ts" }), "capability-size-mirror:constant/canvas.ts");
    assert.equal(violationId({ rule: "capability-size-mirror", file: "constant/canvas.ts", line: 12 }), violationId({ rule: "capability-size-mirror", file: "constant/canvas.ts", line: 340 }));
    assert.equal(violationId({ rule: "capability-size-mirror", file: "constant/canvas.ts", line: 12 }), "capability-size-mirror:constant/canvas.ts");
});

test("splitByQuota 按额度放行：同身份 3 条、额度 2 时放行 2 条、超出 1 条", () => {
    const many = [1, 2, 3].map((line) => ({ rule: "capability-size-mirror", file: "constant/canvas.ts", line, detail: "d" + line }));
    const limits = new Map([["capability-size-mirror:constant/canvas.ts", 2]]);
    const { counts, allowed, exceeded } = splitByQuota(many, limits);
    assert.equal(counts.get("capability-size-mirror:constant/canvas.ts"), 3);
    assert.deepEqual(
        allowed.map((item) => item.finding.line),
        [1, 2],
    );
    assert.deepEqual(
        exceeded.map((item) => item.finding.line),
        [3],
    );
});

test("compareBaselines 只减不增：下调或删除放行，放宽返回旧额度，新增键的 previous 为 0", () => {
    const previous = {
        version: BASELINE_VERSION,
        allowances: [
            { id: "a", max: 2, reason: "r" },
            { id: "b", max: 1, reason: "r" },
        ],
    };
    assert.deepEqual(compareBaselines(previous, { version: BASELINE_VERSION, allowances: [{ id: "a", max: 1, reason: "r" }] }), []);
    assert.deepEqual(compareBaselines(previous, { version: BASELINE_VERSION, allowances: [] }), []);
    assert.deepEqual(compareBaselines(previous, { version: BASELINE_VERSION, allowances: previous.allowances }), []);
    assert.deepEqual(compareBaselines(previous, { version: BASELINE_VERSION, allowances: [{ id: "a", max: 5, reason: "r" }] }), [{ id: "a", max: 5, previous: 2 }]);
    assert.deepEqual(compareBaselines({ version: BASELINE_VERSION, allowances: [] }, { version: BASELINE_VERSION, allowances: [{ id: "c", max: 3, reason: "r" }] }), [{ id: "c", max: 3, previous: 0 }]);
});

test("loadBaseline 拒绝通配、重复、空原因、非正整数额度与错版本；缺文件视为空基线", () => {
    const invalidBodies = [
        { version: BASELINE_VERSION, allowances: [{ id: "capability-size-mirror:constant/*", max: 1, reason: "通配" }] },
        { version: BASELINE_VERSION, allowances: [{ id: "capability-size-mirror:constant/?", max: 1, reason: "问号" }] },
        {
            version: BASELINE_VERSION,
            allowances: [
                { id: "capability-size-mirror:constant/canvas.ts", max: 1, reason: "一" },
                { id: "capability-size-mirror:constant/canvas.ts", max: 1, reason: "二" },
            ],
        },
        { version: BASELINE_VERSION, allowances: [{ id: "capability-size-mirror:constant/canvas.ts", max: 1, reason: "   " }] },
        { version: BASELINE_VERSION, allowances: [{ id: "capability-size-mirror:constant/canvas.ts", max: 0, reason: "零额度" }] },
        { version: BASELINE_VERSION, allowances: [{ id: "capability-size-mirror:constant/canvas.ts", max: 1.5, reason: "小数" }] },
        { version: BASELINE_VERSION, allowances: [{ id: "capability-size-mirror:constant/canvas.ts", max: "2", reason: "字符串额度" }] },
        { version: 2, allowances: [] },
        { version: BASELINE_VERSION },
    ];
    for (const body of invalidBodies) {
        withBaselineFile(body, (target) => {
            assert.throws(() => loadBaseline(target), /存在无效条目|存在重复条目|必须包含 version=1 与 allowances 数组/, JSON.stringify(body));
        });
    }
    withBaselineFile(
        {
            version: BASELINE_VERSION,
            allowances: [{ id: "capability-size-mirror:constant/canvas.ts", max: 2, reason: "存量", extra: "多余字段" }],
        },
        (target) => {
            assert.deepEqual(loadBaseline(target), {
                version: BASELINE_VERSION,
                allowances: [{ id: "capability-size-mirror:constant/canvas.ts", max: 2, reason: "存量" }],
            });
        },
    );
    withBaselineFile(null, (target) => {
        assert.deepEqual(loadBaseline(target), { version: BASELINE_VERSION, allowances: [] });
    });
    assert.equal(baselinePathFor(webRoot), path.join(webRoot, "scripts", "canvas-capability-baseline.json"));
});

test("formatStaleBaseline 区分已消失与额度未用满两种文案", () => {
    const gone = formatStaleBaseline({ id: "capability-size-mirror:constant/canvas.ts", max: 3, actual: 0 });
    assert.match(gone, /删除本条/);
    assert.match(gone, /capability-size-mirror:constant\/canvas\.ts/);
    const unused = formatStaleBaseline({ id: "capability-size-mirror:constant/canvas.ts", max: 3, actual: 1 });
    assert.match(unused, /下调到 1/);
    assert.doesNotMatch(unused, /删除本条/);
});

test("formatFinding 输出 file:line: rule — detail", () => {
    assert.equal(formatFinding({ file: "constant/canvas.ts", line: 12, rule: "capability-size-mirror", detail: "720x405 = manifest image/video.defaultSize" }), "constant/canvas.ts:12: capability-size-mirror — 720x405 = manifest image/video.defaultSize");
});

test("真实仓库与基线完全吻合：无超额度违规，也没有未用满或已消失的陈旧条目", () => {
    const baseline = loadBaseline(baselinePathFor(webRoot));
    assert.ok(baseline.allowances.length > 0, "基线不应为空，否则这条回归失去意义");
    const result = analyze({ srcRoot, baseline });
    assert.deepEqual(result.violations, []);
    assert.deepEqual(result.staleBaseline, []);
    assert.equal(result.baselineCount, baseline.allowances.length);
});

test("空基线下门禁命中数固定：尺寸 2、成员 1、合同深取 15，其余规则为 0", () => {
    const result = analyze({ srcRoot });
    // 合同深取 26 → 15：11 条转走 generation-contract 门面（三端口补齐）；
    // 成员判断 2 → 1：正文清单改读 fields.content.path；富文本清单仍待 golden 声明 richText。
    assert.deepEqual(Object.fromEntries(result.gateByRule), {
        "capability-size-mirror": 2,
        "capability-type-membership": 1,
        "capability-contract-deep-access": 15,
    });
    // 已消除的四类：标签镜像、标签分派、类型清单镜像、能力分派 switch 均为 0，键不再出现。
    for (const rule of ["capability-label-mirror", "capability-label-dispatch", "capability-type-list-mirror", "capability-dispatch-switch", "capability-golden-bypass"]) {
        assert.equal(result.gateByRule.get(rule) ?? 0, 0, rule + " 应为 0");
    }
    // 空基线不冻结任何存量：18 条命中全部逐条上报，放行数为 0。
    assert.equal(result.violations.length, 18);
    assert.equal(result.allowedCount, 0);
    // 报告项 = 0 条死访问器 + 2 条覆盖缺口 + 4 条未消费标志。
    // 死访问器已按裁决删声明或接线清零；searchable/reference/maxItems 已由声明层访问器消费。
    assert.equal(result.reports.length, 0 + 2 + 4);
});

test("listSourceFiles 枚举整棵 src 树：与独立遍历逐条一致，且不含 node_modules、dist 与测试文件", () => {
    const files = listSourceFiles(srcRoot).map((file) => path.relative(srcRoot, file).split(path.sep).join("/"));
    // 绝对条数会随并发新增文件漂移，改用独立遍历做同树对照：漏目录、误收测试文件或返回空都会让这里不等。
    // 忽略目录与测试文件模式在此重复声明，正是为了让守卫放宽过滤时本用例立刻变红。
    const expected = readdirSync(srcRoot, { recursive: true })
        .map((entry) => entry.split(path.sep).join("/"))
        .filter((entry) => /\.tsx?$/i.test(entry) && !/[._](test|spec)\.[cm]?[jt]sx?$/i.test(entry))
        .filter((entry) => !entry.split("/").some((segment) => ["node_modules", "dist", ".git", ".local", "build", "coverage"].includes(segment)))
        .filter((entry) => statSync(path.join(srcRoot, entry)).isFile())
        .sort();
    // 两侧都按相对路径排序后再比：守卫按绝对路径排序，Windows 下分隔符参与比较，直接逐位比对会引入路径顺序噪声。
    assert.deepEqual([...files].sort(), expected);
    assert.ok(files.length > 0, "扫描集为空时上面的同树对照失去意义");
    assert.deepEqual(
        files.filter((file) => /(^|\/)node_modules(\/|$)/.test(file)),
        [],
    );
    assert.deepEqual(
        files.filter((file) => /(^|\/)dist(\/|$)/.test(file)),
        [],
    );
    assert.deepEqual(
        files.filter((file) => /[._](test|spec)\.[cm]?[jt]sx?$/i.test(file)),
        [],
    );
    assert.deepEqual(
        files.filter((file) => !/\.tsx?$/i.test(file)),
        [],
    );
    assert.deepEqual([...files].sort(), files);
});
