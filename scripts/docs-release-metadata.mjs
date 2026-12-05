import { readFileSync, writeFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

export function isDocsInput(path) {
  return /^(docs\/(app|components|lib|content\/docs|public)\/|docs\/[^/]+\.(mjs|ts|json)$|docs\/(bun.lock|Dockerfile|\.dockerignore)$|scripts\/[^/]*docs[^/]*$|\.github\/workflows\/docs-)/.test(
    path,
  );
}

export function canPromote(changedPaths) {
  return !changedPaths.some(isDocsInput);
}

export function docsImageRepository(repository) {
  if (!/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repository))
    throw new Error("Expected an owner/repository identity");
  const [owner, repo] = repository.toLowerCase().split("/");
  const name = ["open-ai-canvas", "open-ai-canvas4ai"].includes(repo)
    ? "open-ai-canvas"
    : repo;
  return `ghcr.io/${owner}/${name}-docs`;
}

export function makeManifest(digest, build, repository) {
  const prefix = docsImageRepository(repository) + "@";
  if (
    !digest.startsWith(prefix) ||
    !/^sha256:[a-f0-9]{64}$/.test(digest.slice(prefix.length))
  )
    throw new Error("Invalid documentation repository or digest");
  if (
    build.deploymentContract !== 1 ||
    !/^[a-f0-9]{40}$/.test(build.commit) ||
    build.buildId !== "docs-" + build.commit ||
    !Number.isFinite(Date.parse(build.builtAt))
  )
    throw new Error("Invalid documentation build identity");
  return {
    schemaVersion: 1,
    digest,
    buildId: build.buildId,
    commit: build.commit,
    builtAt: build.builtAt,
    deploymentContract: 1,
  };
}

export function manifestFromLabels(digest, labels, repository) {
  const build = JSON.parse(labels["tv.yingce.docs.build"] || "{}");
  const legacy = /\/(open-ai-canvas|open-ai-canvas4ai)$/i.test(repository);
  const source = labels["org.opencontainers.image.source"];
  if (
    (!source && !legacy) ||
    (source &&
      source.toLowerCase() !== `https://github.com/${repository}`.toLowerCase())
  )
    throw new Error(
      "Documentation image source does not match configured repository",
    );
  const revision = labels["org.opencontainers.image.revision"];
  if ((!revision && !legacy) || (revision && revision !== build.commit))
    throw new Error(
      "Documentation image revision does not match build identity",
    );
  return makeManifest(digest, build, repository);
}

if (
  process.argv[1] &&
  import.meta.url === pathToFileURL(process.argv[1]).href
) {
  if (process.argv[2] === "--image") {
    console.log(docsImageRepository(process.argv[3]));
    process.exit(0);
  }
  if (process.argv[2] === "--can-promote") {
    const paths = readFileSync(process.argv[3], "utf8")
      .split("\0")
      .filter(Boolean);
    process.exit(canPromote(paths) ? 0 : 1);
  }
  if (process.argv[2] === "--validate") {
    const manifest = JSON.parse(readFileSync(process.argv[3], "utf8"));
    if (manifest.schemaVersion !== 1)
      throw new Error("Unsupported documentation snapshot schema");
    console.log(
      JSON.stringify(
        makeManifest(manifest.digest, manifest, process.argv[4]),
        null,
        2,
      ),
    );
    process.exit(0);
  }
  const [digest, labelsFile, repository, output] = process.argv.slice(2);
  const labels = JSON.parse(readFileSync(labelsFile, "utf8"));
  writeFileSync(
    output,
    JSON.stringify(manifestFromLabels(digest, labels, repository), null, 2) +
      "\n",
  );
}
