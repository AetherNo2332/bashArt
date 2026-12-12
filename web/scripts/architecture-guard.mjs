// 前端依赖方向守卫。扫描 web/src 下的 .ts/.tsx，锁定禁止的反向依赖：
//   lib/**        -> components/**, pages/**, stores/**
//   services/**   -> components/**, pages/**, stores/**
//   components/** -> pages/**
// stores 方向同样计入 import type：方向违规与是否运行时无关。
// 存量 stores 依赖用 scripts/architecture-baseline.json 精确冻结：身份=文件+module specifier，
// 额度=max（该文件允许对该目标目录 import 几次）。行号只是排版位置，不进身份——否则上方插一行
// 就会让全部下方条目同时变成“陈旧”与“新增”，而棘轮又不允许新增，漂移将无法修复。
// 额度只能下调或删除：新增键、放宽额度、以及额度未用满（改善后未收紧）都失败。
// 纯 Node ESM 实现，不引入依赖；import 路径统一归一化到 src 下的真实落点，
// 因此相对路径无法绕过别名规则。动态 import / export from 同样计入。
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

export const RULES = Object.freeze([
    { from: "lib", forbidden: ["components", "pages", "stores"] },
    { from: "services", forbidden: ["components", "pages", "stores"] },
    { from: "components", forbidden: ["pages"] },
]);

const IGNORED_DIRS = new Set(["node_modules", "dist", ".git", ".local", "build", "coverage"]);
const SOURCE_FILE_RE = /\.tsx?$/i;
const TEST_FILE_RE = /[._](test|spec)\.[cm]?[jt]sx?$/i;

// 每条 pattern 的第二个捕获组都是 module specifier。clause 的负向预查阻止
// 跨越语句边界（分号或下一个 import/export）误抓后面的 from。
const IMPORT_PATTERNS = [
    /\bimport\s+type\s+(?:(?!;|\bimport\b|\bexport\b)[\s\S])*?\bfrom\s*(['"])([^'"\n]+)\1/g,
    /\bimport\s+(?:(?!;|\bimport\b|\bexport\b)[\s\S])*?\bfrom\s*(['"])([^'"\n]+)\1/g,
    /\bimport\s*(['"])([^'"\n]+)\1/g,
    /\bexport\s+(?:type\s+)?(?:(?!;|\bimport\b|\bexport\b)[\s\S])*?\bfrom\s*(['"])([^'"\n]+)\1/g,
    /\bimport\s*\(\s*(['"`])([^'"`\n]+)\1\s*\)/g,
];

/** 把注释替换成等长空白，保持列与行号不变，避免注释里的 import 文本误报。 */
export function stripComments(source) {
    let out = "";
    let quote = null;
    let i = 0;
    const commentAllowed = (index) => index === 0 || /[\s;{}()[\],:=+\-*/%!&|?<>]/.test(source[index - 1]);
    while (i < source.length) {
        const ch = source[i],
            next = source[i + 1];
        if (quote !== null) {
            out += ch;
            if (ch === "\\" && i + 1 < source.length) {
                out += source[i + 1];
                i += 2;
                continue;
            }
            if (ch === quote) quote = null;
            i += 1;
            continue;
        }
        if (ch === "'" || ch === '"' || ch === "`") {
            quote = ch;
            out += ch;
            i += 1;
            continue;
        }
        if (ch === "/" && next === "/" && commentAllowed(i)) {
            while (i < source.length && source[i] !== "\n") {
                out += " ";
                i += 1;
            }
            continue;
        }
        if (ch === "/" && next === "*" && commentAllowed(i)) {
            out += "  ";
            i += 2;
            while (i < source.length && !(source[i] === "*" && source[i + 1] === "/")) {
                out += source[i] === "\n" ? "\n" : " ";
                i += 1;
            }
            if (i < source.length) {
                out += "  ";
                i += 2;
            }
            continue;
        }
        out += ch;
        i += 1;
    }
    return out;
}

/** 返回 { specifier, line }，行号以 import/export 关键字起始行计。 */
export function extractImports(source) {
    const clean = stripComments(source);
    const found = new Map();
    for (const pattern of IMPORT_PATTERNS) {
        pattern.lastIndex = 0;
        let match;
        while ((match = pattern.exec(clean))) {
            const key = `${match.index}:${match[2]}`;
            if (found.has(key)) continue;
            found.set(key, {
                specifier: match[2],
                line: clean.slice(0, match.index).split("\n").length,
            });
        }
    }
    return [...found.values()].sort((a, b) => a.line - b.line);
}

/**
 * 把 specifier 归一到 src 下的顶层目录。@/ 走 tsconfig paths，相对路径
 * 以导入文件所在目录为基准 resolve；裸包名与 src 之外的落点返回 null。
 */
export function resolveImportTarget(specifier, filePath, { srcRoot }) {
    const cleaned = specifier.replace(/[?#].*$/, "");
    let resolved;
    if (cleaned.startsWith("@/")) resolved = path.resolve(srcRoot, cleaned.slice(2));
    else if (cleaned.startsWith("./") || cleaned.startsWith("../")) resolved = path.resolve(path.dirname(filePath), cleaned);
    else return null;
    const relative = path.relative(srcRoot, resolved);
    if (!relative || relative === ".." || relative.startsWith(`..${path.sep}`) || path.isAbsolute(relative)) return null;
    const segments = relative.split(path.sep);
    return { dir: segments[0], relative: segments.join("/"), absolute: resolved };
}

const BASELINE_FILENAME = "architecture-baseline.json";
const BROWSER_BASELINE_FILENAME = "browser-boundary-baseline.json";
export const BASELINE_VERSION = 2;
const EMPTY_LIMITS = new Map();
const LEGACY_LINE_ID_RE = /^(.*?):(\d+):(.+)$/;

/** 债务身份：相对 web/ 的文件路径 + module specifier。行号不进身份。 */
export function violationId(violation) {
    return `${violation.file}:${violation.specifier}`;
}

/** 行号 ID（version=1 历史格式）归一为当前身份，仅用于与 Git 基准做跨版本比较。 */
function legacyViolationId(id) {
    const match = LEGACY_LINE_ID_RE.exec(id);
    return match ? `${match[1]}:${match[3]}` : id;
}

/** 额度表：key=债务身份，value=允许出现次数。 */
export function allowanceLimits(baseline) {
    const limits = new Map();
    for (const row of baseline?.allowances ?? []) limits.set(row.id, row.max);
    return limits;
}

export function baselinePathFor(webRoot) {
    return path.join(webRoot, "scripts", BASELINE_FILENAME);
}

function normalizeAllowances(parsed, label, { allowLegacy }) {
    if (!Array.isArray(parsed?.allowances)) throw new Error(`${label} 必须包含 version=${BASELINE_VERSION} 与 allowances 数组`);
    if (parsed.version === BASELINE_VERSION) {
        const limits = new Map();
        const rows = [];
        for (const row of parsed.allowances) {
            const valid = row && typeof row.id === "string" && row.id && !/[*?]/.test(row.id) && typeof row.reason === "string" && row.reason.trim() && Number.isInteger(row.max) && row.max >= 1;
            if (!valid || limits.has(row.id)) throw new Error(`${label} 存在无效或重复条目: ${JSON.stringify(row?.id ?? row)}`);
            limits.set(row.id, row.max);
            rows.push({ id: row.id, max: row.max, reason: row.reason });
        }
        return rows;
    }
    // version=1（行号 ID）只作为历史格式从 Git 基准读入：按 file:specifier 计数还原额度，
    // 让格式迁移本身不产生棘轮缺口。工作区基线文件必须是当前版本。
    if (parsed.version !== 1 || !allowLegacy) throw new Error(`${label} 必须包含 version=${BASELINE_VERSION} 与 allowances 数组`);
    const legacy = new Map();
    for (const row of parsed.allowances) {
        if (!row || typeof row.id !== "string" || !row.id) throw new Error(`${label} 存在无效条目: ${JSON.stringify(row?.id ?? row)}`);
        const id = legacyViolationId(row.id);
        const previous = legacy.get(id);
        legacy.set(id, { max: (previous?.max ?? 0) + 1, reason: row.reason });
    }
    return [...legacy].map(([id, row]) => ({ id, max: row.max, reason: row.reason }));
}

export function parseBaseline(body, label, { allowLegacy = false } = {}) {
    let parsed;
    try {
        parsed = JSON.parse(body);
    } catch (error) {
        throw new Error(`${label} 不是合法 JSON: ${error.message}`);
    }
    return { version: BASELINE_VERSION, allowances: normalizeAllowances(parsed, label, { allowLegacy }) };
}

export function loadBaseline(baselinePath) {
    if (!existsSync(baselinePath)) return { version: BASELINE_VERSION, allowances: [] };
    return parseBaseline(readFileSync(baselinePath, "utf8"), baselinePath);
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

function displayPath(filePath, { webRoot }) {
    return path.relative(webRoot, filePath).split(path.sep).join("/");
}

function analyzeSourceRaw(source, filePath, options) {
    const relative = path.relative(options.srcRoot, filePath);
    if (!relative || relative.startsWith(`..${path.sep}`) || path.isAbsolute(relative)) return [];
    const sourcePath = relative.split(path.sep).join("/");
    const from = sourcePath.split("/")[0];
    const rule = RULES.find((item) => item.from === from);
    const violations = [];
    for (const imported of extractImports(source)) {
        const target = resolveImportTarget(imported.specifier, filePath, options);
        if (!target) continue;
        const eventBusInternal = target.relative.startsWith("services/event-bus/") && !/^services\/event-bus\/index(?:\.[cm]?[jt]sx?)?$/.test(target.relative) && !sourcePath.startsWith("services/event-bus/");
        const eventBusContractReverse = sourcePath.startsWith("lib/event-bus/") && target.dir === "services";
        if (!rule?.forbidden.includes(target.dir) && !eventBusInternal && !eventBusContractReverse) continue;
        violations.push({
            file: displayPath(filePath, options),
            line: imported.line,
            from,
            to: target.dir,
            specifier: imported.specifier,
        });
    }
    return violations;
}

/** 额度表来源：baseline 优先，其次显式 allowanceLimits（Map）或 allowanceIds（Set，等价额度 1）。 */
function allowanceLimitsFrom(options) {
    if (options.allowanceLimits) return options.allowanceLimits;
    if (options.baseline) return allowanceLimits(options.baseline);
    if (options.allowanceIds) return new Map([...options.allowanceIds].map((id) => [id, 1]));
    return EMPTY_LIMITS;
}

/** 按额度放行：同一身份出现次数不超过额度即视为存量，超出部分逐条报告。 */
function splitByQuota(violations, limits) {
    const counts = new Map();
    const allowed = [];
    const exceeded = [];
    for (const violation of violations) {
        const id = violationId(violation);
        const count = (counts.get(id) ?? 0) + 1;
        counts.set(id, count);
        (count <= (limits.get(id) ?? 0) ? allowed : exceeded).push({ violation, id });
    }
    return { counts, allowed, exceeded };
}

/** 对单个源文件应用规则；传入 baseline/allowanceLimits 时按额度放行存量。 */
export function analyzeSource(source, filePath, options) {
    const limits = allowanceLimitsFrom(options);
    const { exceeded } = splitByQuota(analyzeSourceRaw(source, filePath, options), limits);
    return exceeded.map((item) => item.violation);
}

/** relativePath 是相对 src 的 POSIX 风格路径。 */
export function isSourceFile(relativePath) {
    if (!SOURCE_FILE_RE.test(relativePath) || TEST_FILE_RE.test(relativePath)) return false;
    // src/i18n 是纯语言数据，不参与 import 规则。
    return relativePath.split("/")[0] !== "i18n";
}

export function listSourceFiles(srcRoot) {
    const files = [];
    function visit(dir, relative) {
        for (const entry of readdirSync(dir, { withFileTypes: true })) {
            const nextRelative = relative ? `${relative}/${entry.name}` : entry.name;
            if (entry.isDirectory()) {
                if (!IGNORED_DIRS.has(entry.name)) visit(path.join(dir, entry.name), nextRelative);
                continue;
            }
            if (entry.isFile() && isSourceFile(nextRelative)) files.push(path.join(dir, entry.name));
        }
    }
    visit(srcRoot, "");
    return files.sort();
}

export function scanProject({ srcRoot, webRoot = path.dirname(srcRoot), baselinePath = baselinePathFor(webRoot), baseline = loadBaseline(baselinePath) } = {}) {
    const files = listSourceFiles(srcRoot);
    const limits = allowanceLimits(baseline);
    const raw = [];
    for (const file of files) raw.push(...analyzeSourceRaw(readFileSync(file, "utf8"), file, { srcRoot, webRoot }));
    const { counts, allowed, exceeded } = splitByQuota(raw, limits);
    const violations = exceeded.map((item) => item.violation);
    violations.sort((a, b) => a.file.localeCompare(b.file) || a.line - b.line || a.specifier.localeCompare(b.specifier));
    // 与后端 baseline.json 一致：改善后未收紧额度也算失败，避免额度被永久占位。
    const staleBaseline = baseline.allowances
        .map((row) => ({ ...row, actual: counts.get(row.id) ?? 0 }))
        .filter((row) => row.actual < row.max)
        .sort((a, b) => a.id.localeCompare(b.id));
    return {
        fileCount: files.length,
        violations,
        staleBaseline,
        baselineCount: baseline.allowances.length,
        allowedCount: allowed.length,
    };
}

export function collectViolations(options) {
    return scanProject(options).violations;
}

export function formatViolation(violation) {
    return `${violation.file}:${violation.line}: ${violation.from} 不得 import ${violation.to} — ${violation.specifier}`;
}

export function formatStaleBaseline(row) {
    if (!row.actual) return `基线陈旧条目：${row.id} — 违规已消失，请从 ${BASELINE_FILENAME} 删除本条`;
    return `基线额度未用满：${row.id} — 额度 ${row.max}，实际 ${row.actual}，请把 max 下调到 ${row.actual}`;
}

function readBaselineAtRevision(base, webRoot, filename = BASELINE_FILENAME) {
    try {
        return execFileSync("git", ["show", `${base}:web/scripts/${filename}`], {
            cwd: path.dirname(webRoot),
            encoding: "utf8",
            stdio: ["ignore", "pipe", "pipe"],
        });
    } catch {
        // 与后端一致：可信 base 还没有该文件时视为规则引入前，不做跨版本比较。
        return null;
    }
}

function increasedBrowserAllowances(base, webRoot) {
    const previousBody = readBaselineAtRevision(base, webRoot, BROWSER_BASELINE_FILENAME);
    if (previousBody === null) return [];
    const previous = JSON.parse(previousBody);
    const current = JSON.parse(readFileSync(path.join(webRoot, "scripts", BROWSER_BASELINE_FILENAME), "utf8"));
    return Object.entries(current).flatMap(([rule, files]) =>
        Object.entries(files)
            .filter(([file, count]) => count > (previous[rule]?.[file] ?? 0))
            .map(([file]) => `${BROWSER_BASELINE_FILENAME} 禁止增加 ${rule} 存量：${file}`),
    );
}

function main(argv = process.argv.slice(2)) {
    const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
    let base = null;
    for (let i = 0; i < argv.length; i++) {
        if (argv[i] === "--base" && argv[i + 1]) {
            base = argv[++i];
            continue;
        }
        throw new Error("用法: node scripts/architecture-guard.mjs [--base <git-rev>]");
    }
    const baselinePath = baselinePathFor(webRoot);
    const baseline = loadBaseline(baselinePath);
    const addedToBaseline = [];
    if (base) {
        const previousBody = readBaselineAtRevision(base, webRoot);
        if (previousBody !== null) {
            // 基准可能是 version=1 的行号格式：读入时按 file:specifier 还原额度，格式迁移不产生棘轮缺口。
            const previous = parseBaseline(previousBody, `${base}:web/scripts/${BASELINE_FILENAME}`, { allowLegacy: true });
            addedToBaseline.push(...compareBaselines(previous, baseline));
        }
    }
    const result = scanProject({ srcRoot: path.join(webRoot, "src"), webRoot, baselinePath, baseline });
    const browserIncreases = base ? increasedBrowserAllowances(base, webRoot) : [];
    if (!result.violations.length && !result.staleBaseline.length && !addedToBaseline.length && !browserIncreases.length) {
        console.log(`前端架构守卫通过：扫描 ${result.fileCount} 个文件，禁止方向无新增违规；baseline 冻结 ${result.allowedCount} 条存量。`);
        return;
    }
    for (const row of addedToBaseline) {
        const detail = row.previous ? `额度 ${row.previous}→${row.max}` : `新增条目（额度 ${row.max}）`;
        console.error(`基线放宽：${row.id} — ${detail}，只减不增，请从 ${BASELINE_FILENAME} 删除或下调本条`);
    }
    for (const violation of result.violations) console.error(formatViolation(violation));
    for (const row of result.staleBaseline) console.error(formatStaleBaseline(row));
    for (const increase of browserIncreases) console.error(increase);
    console.error(`前端架构守卫失败：${addedToBaseline.length + result.violations.length + result.staleBaseline.length + browserIncreases.length} 条（扫描 ${result.fileCount} 个文件，baseline 命中 ${result.allowedCount}/${result.baselineCount}）。`);
    process.exitCode = 1;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
    try {
        main();
    } catch (error) {
        console.error(error.message);
        process.exitCode = 1;
    }
}
