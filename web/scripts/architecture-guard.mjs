// 前端依赖方向守卫。扫描 web/src 下的 .ts/.tsx，锁定三条反向依赖：
//   lib/**        -> components/**, pages/**
//   services/**   -> components/**, pages/**
//   components/** -> pages/**
// 纯 Node ESM 实现，不引入依赖；import 路径统一归一化到 src 下的真实落点，
// 因此相对路径无法绕过别名规则。import type / 动态 import / export from 同样计入。
import { readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

export const RULES = Object.freeze([
    { from: "lib", forbidden: ["components", "pages"] },
    { from: "services", forbidden: ["components", "pages"] },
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

function displayPath(filePath, { webRoot }) {
    return path.relative(webRoot, filePath).split(path.sep).join("/");
}

/** 对单个源文件应用规则；返回零到多条违规。 */
export function analyzeSource(source, filePath, options) {
    const relative = path.relative(options.srcRoot, filePath);
    if (!relative || relative.startsWith(`..${path.sep}`) || path.isAbsolute(relative)) return [];
    const from = relative.split(path.sep)[0];
    const rule = RULES.find((item) => item.from === from);
    if (!rule) return [];
    const violations = [];
    for (const imported of extractImports(source)) {
        const target = resolveImportTarget(imported.specifier, filePath, options);
        if (!target || !rule.forbidden.includes(target.dir)) continue;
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

export function scanProject({ srcRoot, webRoot = path.dirname(srcRoot) }) {
    const files = listSourceFiles(srcRoot);
    const violations = [];
    for (const file of files) {
        const source = readFileSync(file, "utf8");
        violations.push(...analyzeSource(source, file, { srcRoot, webRoot }));
    }
    violations.sort((a, b) => a.file.localeCompare(b.file) || a.line - b.line || a.specifier.localeCompare(b.specifier));
    return { fileCount: files.length, violations };
}

export function collectViolations(options) {
    return scanProject(options).violations;
}

export function formatViolation(violation) {
    return `${violation.file}:${violation.line}: ${violation.from} 不得 import ${violation.to} — ${violation.specifier}`;
}

function main() {
    const webRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
    const result = scanProject({ srcRoot: path.join(webRoot, "src"), webRoot });
    if (!result.violations.length) {
        console.log(`前端架构守卫通过：扫描 ${result.fileCount} 个文件，三条依赖方向无违规。`);
        return;
    }
    for (const violation of result.violations) console.error(formatViolation(violation));
    console.error(`前端架构守卫失败：${result.violations.length} 条反向依赖违规（扫描 ${result.fileCount} 个文件）。`);
    process.exitCode = 1;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) main();
