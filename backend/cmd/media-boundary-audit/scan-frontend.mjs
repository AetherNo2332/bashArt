import { readdir, readFile } from "node:fs/promises";
import { join, relative, sep } from "node:path";
import { pathToFileURL } from "node:url";

const [, , root, ...symbols] = process.argv;
const tracked = new Set(symbols);
const { default: config } = await import(pathToFileURL(join(root, "web", "eslint.config.js")).href);
const { parser, parserOptions } = config.find(({ languageOptions }) => languageOptions?.parser).languageOptions;

async function* sourceFiles(directory) {
    for (const entry of await readdir(directory, { withFileTypes: true })) {
        const path = join(directory, entry.name);
        if (entry.isDirectory() && !["testdata", "__tests__", "node_modules"].includes(entry.name) && !entry.name.startsWith(".")) {
            yield* sourceFiles(path);
        } else if (entry.isFile() && /\.(ts|tsx)$/.test(entry.name) && !/\.(test|spec|d)\.tsx?$/.test(entry.name)) {
            yield path;
        }
    }
}

function visit(node, visitorKeys, file, seen, points) {
    // Babel can represent shorthand imports and properties with two nodes at one source position.
    if (node.type === "Identifier" && tracked.has(node.name) && !seen.has(node.range[0])) {
        seen.add(node.range[0]);
        points.push({
            capability: "media.cache",
            symbol: node.name,
            file,
            line: node.loc.start.line,
            owner: file === "web/src/services/resource-blob-cache.ts",
        });
    }
    for (const key of visitorKeys[node.type] ?? []) {
        const children = node[key];
        if (Array.isArray(children)) {
            for (const child of children) {
                if (child) visit(child, visitorKeys, file, seen, points);
            }
        } else if (children) {
            visit(children, visitorKeys, file, seen, points);
        }
    }
}

const points = [];
for await (const path of sourceFiles(join(root, "web", "src"))) {
    const file = relative(root, path).split(sep).join("/");
    const source = await readFile(path, "utf8");
    try {
        const { ast, visitorKeys } = parser.parseForESLint(source, { ...parserOptions, filePath: path });
        visit(ast, visitorKeys, file, new Set(), points);
    } catch (error) {
        throw new Error(`Could not parse ${file}`, { cause: error });
    }
}
process.stdout.write(JSON.stringify(points));
